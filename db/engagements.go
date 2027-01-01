package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // client time zones must resolve in images without tzdata
)

// Engagement is the authorization on file for testing one client (company).
type Engagement struct {
	ID             int64                 `json:"id"`
	CompanyID      int64                 `json:"company_id"`
	CompanyName    string                `json:"company_name"`
	Reference      string                `json:"reference"`
	Basis          string                `json:"basis"` // signed_document | owned_system
	SignatoryName  string                `json:"signatory_name"`
	SignatoryTitle string                `json:"signatory_title"`
	DocumentName   string                `json:"document_name"`
	DocumentSHA256 string                `json:"document_sha256"`
	SignedOn       string                `json:"signed_on"`
	ValidFrom      string                `json:"valid_from"`
	ValidUntil     string                `json:"valid_until"`
	Timezone       string                `json:"timezone"`
	WindowDays     int                   `json:"window_days"`            // bit 0 = Sunday
	WindowStart    *int                  `json:"window_start,omitempty"` // minutes after midnight; nil = all day
	WindowEnd      *int                  `json:"window_end,omitempty"`
	CreatedBy      string                `json:"created_by"`
	CreatedAt      time.Time             `json:"created_at"`
	ClosedAt       *time.Time            `json:"closed_at,omitempty"`
	ClosedBy       string                `json:"closed_by"`
	ClosedReason   string                `json:"closed_reason"`
	Exclusions     []EngagementExclusion `json:"exclusions"`
}

// EngagementExclusion is a target the client placed off limits. Only kinds that
// the network layer enforces are accepted.
type EngagementExclusion struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Pattern   string    `json:"pattern"`
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// EngagementEvent is one append-only log row.
type EngagementEvent struct {
	ID           int64     `json:"id"`
	At           time.Time `json:"at"`
	CompanyID    *int64    `json:"company_id,omitempty"`
	EngagementID *int64    `json:"engagement_id,omitempty"`
	TaskID       *int64    `json:"task_id,omitempty"`
	Event        string    `json:"event"`
	Actor        string    `json:"actor"`
	Detail       string    `json:"detail"`
}

var (
	ErrEngagementNotActive = errors.New("engagement record not found or no longer in force")
	ErrCompanyHasRecord    = errors.New("this client has an engagement record, which is kept as evidence; the client cannot be deleted")
)

// EngagementValidationError is a client-correctable input error.
type EngagementValidationError struct{ Message string }

func (e *EngagementValidationError) Error() string { return e.Message }

// EngagementRefusal says why work is not authorized now.
type EngagementRefusal struct {
	CompanyID    int64
	EngagementID int64
	Reason       string
}

func (e *EngagementRefusal) Error() string { return e.Reason }

func engagementInvalid(format string, args ...any) error {
	return &EngagementValidationError{Message: fmt.Sprintf(format, args...)}
}

// Validate normalizes a new record and checks it.
func (e *Engagement) Validate() error {
	for _, s := range []*string{&e.Reference, &e.Basis, &e.SignatoryName, &e.SignatoryTitle, &e.DocumentName, &e.DocumentSHA256, &e.SignedOn, &e.ValidFrom, &e.ValidUntil, &e.Timezone} {
		*s = strings.TrimSpace(*s)
		if len(*s) > 500 {
			return engagementInvalid("a field is longer than 500 characters")
		}
	}
	e.DocumentSHA256 = strings.ToLower(e.DocumentSHA256)
	if e.Reference == "" {
		return engagementInvalid("reference is required")
	}
	if e.SignatoryName == "" {
		return engagementInvalid("the name of the person who authorized the testing is required")
	}
	from, err := time.Parse(time.DateOnly, e.ValidFrom)
	if err != nil {
		return engagementInvalid("valid_from must be a date (YYYY-MM-DD)")
	}
	until, err := time.Parse(time.DateOnly, e.ValidUntil)
	if err != nil {
		return engagementInvalid("valid_until must be a date (YYYY-MM-DD)")
	}
	if until.Before(from) {
		return engagementInvalid("the authorization ends before it starts")
	}
	if e.SignedOn != "" {
		if _, err := time.Parse(time.DateOnly, e.SignedOn); err != nil {
			return engagementInvalid("signed_on must be a date (YYYY-MM-DD)")
		}
	}
	switch e.Basis {
	case "signed_document":
		if e.DocumentName == "" || e.SignedOn == "" {
			return engagementInvalid("a signed document needs its file name and signing date")
		}
		if len(e.DocumentSHA256) != 64 || strings.Trim(e.DocumentSHA256, "0123456789abcdef") != "" {
			return engagementInvalid("a signed document needs its SHA-256 fingerprint")
		}
	case "owned_system":
		e.DocumentName, e.DocumentSHA256, e.SignedOn = "", "", ""
	default:
		return engagementInvalid("basis must be signed_document or owned_system")
	}
	// LoadLocation reads "" as UTC and "Local" as the server's zone.
	if _, err := time.LoadLocation(e.Timezone); err != nil || e.Timezone == "" || e.Timezone == "Local" {
		return engagementInvalid("unknown time zone %q", e.Timezone)
	}
	if e.WindowDays < 1 || e.WindowDays > 127 {
		return engagementInvalid("choose at least one testing day")
	}
	if (e.WindowStart == nil) != (e.WindowEnd == nil) {
		return engagementInvalid("give both a start and an end time, or neither")
	}
	if e.WindowStart != nil {
		if *e.WindowStart < 0 || *e.WindowStart > 1439 || *e.WindowEnd < 0 || *e.WindowEnd > 1439 || *e.WindowStart == *e.WindowEnd {
			return engagementInvalid("the testing window times are not valid")
		}
	}
	return nil
}

func (e *Engagement) windowText() string {
	var days []string
	for d := range 7 {
		if e.WindowDays&(1<<d) != 0 {
			days = append(days, time.Weekday(d).String()[:3])
		}
	}
	hours := "all day"
	if e.WindowStart != nil {
		hours = fmt.Sprintf("%02d:%02d-%02d:%02d", *e.WindowStart/60, *e.WindowStart%60, *e.WindowEnd/60, *e.WindowEnd%60)
	}
	return strings.Join(days, ", ") + " " + hours + " " + e.Timezone
}

// Check returns nil when the record authorizes testing at now. Dates include
// both ends, in the record's time zone. A window that crosses midnight belongs
// to the day it starts on, but never runs past valid_until.
func (e *Engagement) Check(now time.Time) *EngagementRefusal {
	refuse := func(format string, args ...any) *EngagementRefusal {
		return &EngagementRefusal{CompanyID: e.CompanyID, EngagementID: e.ID,
			Reason: fmt.Sprintf("%s (%s): ", e.CompanyName, e.Reference) + fmt.Sprintf(format, args...)}
	}
	if e.ClosedAt != nil {
		return refuse("the authorization is no longer in force")
	}
	loc, err := time.LoadLocation(e.Timezone)
	if err != nil {
		return refuse("the time zone %q cannot be read", e.Timezone)
	}
	local := now.In(loc)
	today := local.Format(time.DateOnly)
	if today < e.ValidFrom {
		return refuse("the authorization starts on %s", e.ValidFrom)
	}
	if today > e.ValidUntil {
		return refuse("the authorization ended on %s", e.ValidUntil)
	}
	on := func(d time.Weekday) bool { return e.WindowDays&(1<<int(d)) != 0 }
	minute := local.Hour()*60 + local.Minute()
	yesterday := (local.Weekday() + 6) % 7
	open := false
	switch {
	case e.WindowStart == nil:
		open = on(local.Weekday())
	case *e.WindowStart < *e.WindowEnd:
		open = on(local.Weekday()) && minute >= *e.WindowStart && minute < *e.WindowEnd
	case minute >= *e.WindowStart:
		open = on(local.Weekday())
	case minute < *e.WindowEnd:
		// The night must have begun inside the authorization too.
		open = on(yesterday) && local.AddDate(0, 0, -1).Format(time.DateOnly) >= e.ValidFrom
	}
	if !open {
		return refuse("outside the testing window (%s); it is %s there now", e.windowText(), local.Format("Mon 15:04"))
	}
	return nil
}

const engagementCols = `e.id, e.company_id, c.name, e.reference, e.basis, e.signatory_name, e.signatory_title,
 e.document_name, e.document_sha256, COALESCE(to_char(e.signed_on,'YYYY-MM-DD'),''), to_char(e.valid_from,'YYYY-MM-DD'),
 to_char(e.valid_until,'YYYY-MM-DD'), e.timezone, e.window_days, e.window_start, e.window_end, e.created_by, e.created_at,
 e.closed_at, e.closed_by, e.closed_reason`

type engagementQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func queryEngagements(ctx context.Context, q engagementQuerier, where string, args ...any) ([]Engagement, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+engagementCols+` FROM engagements e JOIN companies c ON c.id=e.company_id `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Engagement{}
	for rows.Next() {
		e := Engagement{Exclusions: []EngagementExclusion{}}
		if err := rows.Scan(&e.ID, &e.CompanyID, &e.CompanyName, &e.Reference, &e.Basis, &e.SignatoryName, &e.SignatoryTitle,
			&e.DocumentName, &e.DocumentSHA256, &e.SignedOn, &e.ValidFrom, &e.ValidUntil, &e.Timezone, &e.WindowDays,
			&e.WindowStart, &e.WindowEnd, &e.CreatedBy, &e.CreatedAt, &e.ClosedAt, &e.ClosedBy, &e.ClosedReason); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ActiveEngagements returns the records in force, one per client at most.
func (d *DB) ActiveEngagements(ctx context.Context) ([]Engagement, error) {
	return queryEngagements(ctx, d, `WHERE e.closed_at IS NULL ORDER BY c.name, e.id`)
}

// CompanyEngagements returns every record of a client, newest first, with
// exclusions.
func (d *DB) CompanyEngagements(ctx context.Context, companyID int64) ([]Engagement, error) {
	list, err := queryEngagements(ctx, d, `WHERE e.company_id=$1 ORDER BY e.id DESC`, companyID)
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for i := range list {
		at[list[i].ID] = i
	}
	rows, err := d.QueryContext(ctx, `SELECT x.engagement_id, x.id, x.kind, x.pattern, x.note, x.created_by, x.created_at
 FROM engagement_exclusions x JOIN engagements e ON e.id=x.engagement_id WHERE e.company_id=$1 ORDER BY x.id`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var eid int64
		var x EngagementExclusion
		if err := rows.Scan(&eid, &x.ID, &x.Kind, &x.Pattern, &x.Note, &x.CreatedBy, &x.CreatedAt); err != nil {
			return nil, err
		}
		if i, ok := at[eid]; ok {
			list[i].Exclusions = append(list[i].Exclusions, x)
		}
	}
	return list, rows.Err()
}

// CreateEngagement stores a validated record and closes the one it replaces.
func (d *DB) CreateEngagement(ctx context.Context, e Engagement, actor string) (int64, error) {
	if err := e.Validate(); err != nil {
		return 0, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	var locked int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM companies WHERE id=$1 FOR UPDATE`, e.CompanyID).Scan(&locked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrCompanyNotFound
		}
		return 0, err
	}
	var oldID int64
	err = tx.QueryRowContext(ctx, `UPDATE engagements SET closed_at=now(), closed_by=$2, closed_reason=$3
 WHERE company_id=$1 AND closed_at IS NULL RETURNING id`, e.CompanyID, actor, "superseded by "+e.Reference).Scan(&oldID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var signed any
	if e.SignedOn != "" {
		signed = e.SignedOn
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO engagements(company_id, reference, basis, signatory_name, signatory_title,
 document_name, document_sha256, signed_on, valid_from, valid_until, timezone, window_days, window_start, window_end, created_by)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9::date,$10::date,$11,$12,$13,$14,$15) RETURNING id`,
		e.CompanyID, e.Reference, e.Basis, e.SignatoryName, e.SignatoryTitle, e.DocumentName, e.DocumentSHA256, signed,
		e.ValidFrom, e.ValidUntil, e.Timezone, e.WindowDays, e.WindowStart, e.WindowEnd, actor).Scan(&id); err != nil {
		return 0, err
	}
	for _, x := range e.Exclusions {
		if err := insertEngagementExclusion(ctx, tx, id, x, actor); err != nil {
			return 0, err
		}
	}
	if oldID > 0 {
		if err := insertEngagementEvent(ctx, tx, EngagementEvent{CompanyID: &e.CompanyID, EngagementID: &oldID, Event: "superseded", Actor: actor, Detail: "Replaced by " + e.Reference}); err != nil {
			return 0, err
		}
	}
	detail := fmt.Sprintf("%s, authorized by %s, %s to %s, %s, %d exclusion(s)", e.Reference, e.SignatoryName, e.ValidFrom, e.ValidUntil, e.windowText(), len(e.Exclusions))
	if err := insertEngagementEvent(ctx, tx, EngagementEvent{CompanyID: &e.CompanyID, EngagementID: &id, Event: "created", Actor: actor, Detail: detail}); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

type engagementExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertEngagementExclusion(ctx context.Context, q engagementExecer, id int64, x EngagementExclusion, actor string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO engagement_exclusions(engagement_id, kind, pattern, note, created_by)
 VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, x.Kind, x.Pattern, x.Note, actor)
	return err
}

func insertEngagementEvent(ctx context.Context, q engagementExecer, ev EngagementEvent) error {
	if ev.Actor == "" {
		ev.Actor = "system"
	}
	_, err := q.ExecContext(ctx, `INSERT INTO engagement_events(company_id, engagement_id, task_id, event, actor, detail)
 VALUES ($1,$2,$3,$4,$5,$6)`, ev.CompanyID, ev.EngagementID, ev.TaskID, ev.Event, ev.Actor, ev.Detail)
	return err
}

// AddEngagementEvent appends one log row.
func (d *DB) AddEngagementEvent(ctx context.Context, ev EngagementEvent) error {
	return insertEngagementEvent(ctx, d, ev)
}

// changeActiveEngagement runs fn on a record in force, under its row lock.
func (d *DB) changeActiveEngagement(ctx context.Context, id int64, fn func(tx *sql.Tx, companyID int64) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var companyID int64
	if err := tx.QueryRowContext(ctx, `SELECT company_id FROM engagements WHERE id=$1 AND closed_at IS NULL FOR UPDATE`, id).Scan(&companyID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEngagementNotActive
		}
		return err
	}
	if err := fn(tx, companyID); err != nil {
		return err
	}
	return tx.Commit()
}

// AddEngagementExclusion adds a canonicalized exclusion to a record in force.
func (d *DB) AddEngagementExclusion(ctx context.Context, id int64, x EngagementExclusion, actor string) error {
	return d.changeActiveEngagement(ctx, id, func(tx *sql.Tx, companyID int64) error {
		if err := insertEngagementExclusion(ctx, tx, id, x, actor); err != nil {
			return err
		}
		return insertEngagementEvent(ctx, tx, EngagementEvent{CompanyID: &companyID, EngagementID: &id, Event: "exclusion_added", Actor: actor, Detail: x.Kind + " " + x.Pattern})
	})
}

// RevokeEngagement ends a record now.
func (d *DB) RevokeEngagement(ctx context.Context, id int64, reason, actor string) error {
	return d.changeActiveEngagement(ctx, id, func(tx *sql.Tx, companyID int64) error {
		if _, err := tx.ExecContext(ctx, `UPDATE engagements SET closed_at=now(), closed_by=$2, closed_reason=$3 WHERE id=$1`, id, actor, reason); err != nil {
			return err
		}
		return insertEngagementEvent(ctx, tx, EngagementEvent{CompanyID: &companyID, EngagementID: &id, Event: "revoked", Actor: actor, Detail: reason})
	})
}

// EngagementEvents returns the newest log rows. companyID 0 selects rows that
// belong to no client, such as a refused task with no client linked.
func (d *DB) EngagementEvents(ctx context.Context, companyID int64, limit int) ([]EngagementEvent, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, at, company_id, engagement_id, task_id, event, actor, detail
 FROM engagement_events WHERE company_id IS NOT DISTINCT FROM NULLIF($1::bigint,0) ORDER BY id DESC LIMIT $2`, companyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EngagementEvent{}
	for rows.Next() {
		var ev EngagementEvent
		if err := rows.Scan(&ev.ID, &ev.At, &ev.CompanyID, &ev.EngagementID, &ev.TaskID, &ev.Event, &ev.Actor, &ev.Detail); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// engagementTaskCompanies selects the clients that govern task $1: those
// inherited from the task that created it and those an operator linked. A link
// only an agent made counts when there is no other, because it grants no egress
// and must not decide for an operator's choice.
const engagementTaskCompanies = `WITH firm AS (
  SELECT company_id FROM engagement_task_companies WHERE task_id=$1
  UNION SELECT company_id FROM task_scope WHERE task_id=$1 AND kind='company' AND company_id IS NOT NULL AND approved_by_operator
), governing AS (
  SELECT company_id FROM firm
  UNION SELECT company_id FROM task_scope WHERE task_id=$1 AND kind='company' AND company_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM firm)
)`

// TaskEngagementCompanies returns the ids of the clients that govern a task.
func (d *DB) TaskEngagementCompanies(ctx context.Context, taskID int64) ([]int64, error) {
	rows, err := d.QueryContext(ctx, engagementTaskCompanies+` SELECT company_id FROM governing ORDER BY 1`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// InheritTaskEngagement makes the clients that govern the caller govern the
// task it created.
func (d *DB) InheritTaskEngagement(ctx context.Context, taskID, callerID int64) error {
	ids, err := d.TaskEngagementCompanies(ctx, callerID)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `INSERT INTO engagement_task_companies(task_id, company_id) SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING`, taskID, ids)
	return err
}

// CheckCompaniesEngagement returns an *EngagementRefusal unless every client has
// a record that authorizes testing at now.
func (d *DB) CheckCompaniesEngagement(ctx context.Context, ids []int64, now time.Time) error {
	if len(ids) == 0 {
		return &EngagementRefusal{Reason: "no client is linked, so there is no authorization on file. Choose a client that has an engagement record"}
	}
	list, err := queryEngagements(ctx, d, `WHERE e.closed_at IS NULL AND e.company_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	byCompany := map[int64]*Engagement{}
	for i := range list {
		byCompany[list[i].CompanyID] = &list[i]
	}
	for _, id := range ids {
		e := byCompany[id]
		if e == nil {
			var name string
			if err := d.QueryRowContext(ctx, `SELECT name FROM companies WHERE id=$1`, id).Scan(&name); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrCompanyNotFound
				}
				return err
			}
			return &EngagementRefusal{CompanyID: id, Reason: name + ": no authorization on file"}
		}
		if r := e.Check(now); r != nil {
			return r
		}
	}
	return nil
}

// CheckTaskEngagement is CheckCompaniesEngagement for the clients of a task.
func (d *DB) CheckTaskEngagement(ctx context.Context, taskID int64, now time.Time) error {
	ids, err := d.TaskEngagementCompanies(ctx, taskID)
	if err != nil {
		return err
	}
	return d.CheckCompaniesEngagement(ctx, ids, now)
}

// taskEngagementExclusions returns the exclusions that bind a task as block
// rules. Negative ids keep them apart from stored task rules.
func (d *DB) taskEngagementExclusions(ctx context.Context, taskID int64) ([]AssetInterceptRule, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.QueryContext(ctx, engagementTaskCompanies+` SELECT x.id, x.kind, x.pattern, e.reference
 FROM governing g JOIN engagements e ON e.company_id=g.company_id AND e.closed_at IS NULL
 JOIN engagement_exclusions x ON x.engagement_id=e.id ORDER BY x.id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AssetInterceptRule
	for rows.Next() {
		var id int64
		var ref string
		r := AssetInterceptRule{Enabled: true, Action: "block"}
		if err := rows.Scan(&id, &r.Kind, &r.Pattern, &ref); err != nil {
			return nil, err
		}
		r.ID, r.Note = -id, "Excluded by engagement "+ref
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddEngagementRefusal appends a refusal. Repeats of one event on the same task
// within a minute are dropped: one blocked task can retry many times a second.
func (d *DB) AddEngagementRefusal(ctx context.Context, ev EngagementEvent) error {
	if ev.TaskID != nil {
		var repeated bool
		if err := d.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engagement_events
 WHERE task_id=$1 AND event=$2 AND actor=$3 AND at > now() - interval '1 minute')`, *ev.TaskID, ev.Event, ev.Actor).Scan(&repeated); err != nil {
			return err
		}
		if repeated {
			return nil
		}
	}
	return insertEngagementEvent(ctx, d, ev)
}
