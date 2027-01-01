package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func testEngagement(companyID int64) Engagement {
	start, end := 18*60, 2*60
	return Engagement{CompanyID: companyID, Reference: "OO-1", Basis: "signed_document", SignatoryName: "A. Signatory",
		DocumentName: "authorization.pdf", DocumentSHA256: strings.Repeat("ab", 32), SignedOn: "2027-01-01",
		ValidFrom: "2027-01-04", ValidUntil: "2027-01-15", Timezone: "America/Chicago",
		WindowDays: 0b0111110, WindowStart: &start, WindowEnd: &end} // Mon-Fri 18:00-02:00
}

func TestEngagementCheckWindow(t *testing.T) {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	e := testEngagement(1)
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	allDay := testEngagement(1)
	allDay.WindowStart, allDay.WindowEnd = nil, nil
	sameDay := testEngagement(1)
	nine, five := 9*60, 17*60
	sameDay.WindowStart, sameDay.WindowEnd = &nine, &five
	closed := testEngagement(1)
	now := time.Now()
	closed.ClosedAt = &now
	for _, c := range []struct {
		name string
		e    Engagement
		at   string // local
		want string // part of the refusal, "" when allowed
	}{
		{"monday evening", e, "2027-01-04 18:00", ""},
		{"before opening", e, "2027-01-04 17:59", "outside the testing window"},
		{"after midnight belongs to the night before", e, "2027-01-05 01:59", ""},
		{"closing minute", e, "2027-01-05 02:00", "outside the testing window"},
		{"friday night runs into saturday", e, "2027-01-09 01:00", ""},
		{"saturday evening", e, "2027-01-09 19:00", "outside the testing window"},
		{"night that began before the authorization", e, "2027-01-04 01:00", "outside the testing window"},
		{"before the first day", e, "2027-01-03 19:00", "starts on 2027-01-04"},
		{"last evening", e, "2027-01-15 23:59", ""},
		{"never past the last day", e, "2027-01-16 00:30", "ended on 2027-01-15"},
		{"all day", allDay, "2027-01-06 04:00", ""},
		{"all day on a closed day", allDay, "2027-01-10 12:00", "outside the testing window"},
		{"same-day window", sameDay, "2027-01-06 09:00", ""},
		{"same-day window closed", sameDay, "2027-01-06 17:00", "outside the testing window"},
		{"closed record", closed, "2027-01-04 19:00", "no longer in force"},
	} {
		at, err := time.ParseInLocation("2006-01-02 15:04", c.at, loc)
		if err != nil {
			t.Fatal(err)
		}
		r := c.e.Check(at.UTC())
		if (r == nil) != (c.want == "") || r != nil && !strings.Contains(r.Reason, c.want) {
			t.Errorf("%s: got %v, want %q", c.name, r, c.want)
		}
	}
}

func TestEngagementValidate(t *testing.T) {
	for name, edit := range map[string]func(*Engagement){
		"no signatory":     func(e *Engagement) { e.SignatoryName = " " },
		"no reference":     func(e *Engagement) { e.Reference = "" },
		"no document":      func(e *Engagement) { e.DocumentName = "" },
		"bad fingerprint":  func(e *Engagement) { e.DocumentSHA256 = "abc" },
		"unknown basis":    func(e *Engagement) { e.Basis = "verbal" },
		"ends before":      func(e *Engagement) { e.ValidUntil = "2027-01-01" },
		"server time zone": func(e *Engagement) { e.Timezone = "Local" },
		"no time zone":     func(e *Engagement) { e.Timezone = "" },
		"no days":          func(e *Engagement) { e.WindowDays = 0 },
		"half a window":    func(e *Engagement) { e.WindowEnd = nil },
		"empty window":     func(e *Engagement) { e.WindowEnd = e.WindowStart },
	} {
		e := testEngagement(1)
		edit(&e)
		var invalid *EngagementValidationError
		if err := e.Validate(); !errors.As(err, &invalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	own := testEngagement(1)
	own.Basis, own.DocumentName, own.DocumentSHA256, own.SignedOn = "owned_system", "", "", ""
	if err := own.Validate(); err != nil {
		t.Errorf("owned system: %v", err)
	}
}

func TestEngagementRecordLifecycle(t *testing.T) {
	d := openScratchMigratedDB(t, "engagements")
	ctx := context.Background()
	company, _, err := d.Companies().UpsertCompany("Acme", "")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := d.Companies().UpsertCompany("Other", "")
	if err != nil {
		t.Fatal(err)
	}
	open := time.Date(2027, 1, 6, 1, 0, 0, 0, time.UTC) // Tue 19:00 in Chicago

	task := func(parent int64, companies ...int64) int64 {
		t.Helper()
		opts := TaskCreateOptions{CompanyIDs: companies, CompanyScopeByAgent: parent != 0}
		created, err := d.CreateTaskWithOptions("t", "g", opts)
		if err != nil {
			t.Fatal(err)
		}
		if parent > 0 {
			if err := d.InheritTaskEngagement(ctx, created.ID, parent); err != nil {
				t.Fatal(err)
			}
		}
		return created.ID
	}
	refused := func(id int64, want string) {
		t.Helper()
		var r *EngagementRefusal
		if err := d.CheckTaskEngagement(ctx, id, open); !errors.As(err, &r) || !strings.Contains(r.Reason, want) {
			t.Fatalf("task %d: got %v, want refusal with %q", id, err, want)
		}
	}
	linked, unlinked := task(0, company), task(0)
	refused(unlinked, "no client is linked")
	refused(linked, "no authorization on file")

	e := testEngagement(company)
	e.Exclusions = []EngagementExclusion{{Kind: "domain_suffix", Pattern: "payments.acme.test"}}
	first, err := d.CreateEngagement(ctx, e, "bilal")
	if err != nil {
		t.Fatal(err)
	}
	child, mixed := task(linked), task(0, company, other)
	for _, id := range []int64{linked, child} {
		if err := d.CheckTaskEngagement(ctx, id, open); err != nil {
			t.Fatalf("task %d: %v", id, err)
		}
	}
	refused(mixed, "Other: no authorization on file")

	if err := d.AddEngagementExclusion(ctx, first, EngagementExclusion{Kind: "exact_ip", Pattern: "192.0.2.10"}, "bilal"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{linked, child} {
		block, _, err := d.Assets().TaskInterceptRulesSplit(id)
		if err != nil || len(block) != 2 || block[0].Pattern != "payments.acme.test" || block[1].Pattern != "192.0.2.10" {
			t.Fatalf("task %d block rules = %+v, %v", id, block, err)
		}
	}
	if block, _, err := d.Assets().TaskInterceptRulesSplit(unlinked); err != nil || len(block) != 0 {
		t.Fatalf("another client's exclusions leaked: %+v, %v", block, err)
	}

	// History cannot be rewritten, and the client cannot be deleted under it.
	for _, q := range []string{
		`UPDATE engagements SET valid_until='2030-01-01'`,
		`UPDATE engagements SET closed_at=now(), signatory_name='x'`,
		`DELETE FROM engagement_exclusions`,
		`UPDATE engagement_events SET actor='x'`,
		`DELETE FROM engagement_events`,
	} {
		if _, err := d.Exec(q); err == nil || !strings.Contains(err.Error(), "cannot be changed or deleted") {
			t.Errorf("%s: got %v", q, err)
		}
	}
	if err := d.Companies().DeleteCompany(company); !errors.Is(err, ErrCompanyHasRecord) {
		t.Errorf("delete company: %v", err)
	}
	if err := d.Companies().DeleteCompany(other); err != nil {
		t.Errorf("delete company without a record: %v", err)
	}

	e.Reference, e.Exclusions = "OO-2", nil
	second, err := d.CreateEngagement(ctx, e, "bilal")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RevokeEngagement(ctx, first, "x", "bilal"); !errors.Is(err, ErrEngagementNotActive) {
		t.Errorf("revoke a superseded record: %v", err)
	}
	if err := d.RevokeEngagement(ctx, second, "client withdrew", "bilal"); err != nil {
		t.Fatal(err)
	}
	refused(linked, "no authorization on file")
	refused(child, "no authorization on file")
	records, err := d.CompanyEngagements(ctx, company)
	if err != nil || len(records) != 2 || records[0].ClosedReason != "client withdrew" || len(records[1].Exclusions) != 2 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	events, err := d.EngagementEvents(ctx, company, 50)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range events {
		got = append(got, ev.Event+"/"+ev.Actor)
	}
	if want := "revoked/bilal created/bilal superseded/bilal exclusion_added/bilal created/bilal"; strings.Join(got, " ") != want {
		t.Errorf("events = %v", got)
	}
}
