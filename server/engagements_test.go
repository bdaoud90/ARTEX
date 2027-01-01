package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/sandbox"
)

const engagementBody = `{"reference":"OO-1","basis":"owned_system","signatory_name":"Lab owner","valid_from":"2027-01-04",
 "valid_until":"2027-01-15","timezone":"UTC","window_days":127,"window_start":540,"window_end":1020,
 "exclusions":[{"kind":"domain_suffix","pattern":"*.Pay.lab.test"}]}`

type engagementFixture struct {
	*gateServer
	t       *testing.T
	company int64
	now     time.Time
}

func newEngagementFixture(t *testing.T) *engagementFixture {
	t.Setenv("ARTEX_REQUIRE_ENGAGEMENT", "")
	f := &engagementFixture{gateServer: newGateServer(t), t: t, now: time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)}
	old := engagementNow
	engagementNow = func() time.Time { return f.now }
	t.Cleanup(func() { engagementNow = old })
	code, out := f.do(t, "POST", "/api/companies", fmt.Sprintf(`{"name":"Lab %d","scope":["lab.test"]}`, time.Now().UnixNano()))
	if code != 201 {
		t.Fatalf("create company: %d %v", code, out)
	}
	f.company = int64(out["id"].(float64))
	t.Cleanup(func() {
		tx, err := f.m.pg.Begin()
		if err != nil {
			t.Error(err)
			return
		}
		defer tx.Rollback() //nolint:errcheck
		for _, q := range []string{
			`SET LOCAL session_replication_role = replica`, // the history triggers refuse deletes
			`DELETE FROM engagement_events`, `DELETE FROM engagement_exclusions`, `DELETE FROM engagements`,
			`SET LOCAL session_replication_role = origin`,
			fmt.Sprintf(`DELETE FROM companies WHERE id=%d`, f.company),
		} {
			if _, err := tx.Exec(q); err != nil {
				t.Errorf("%s: %v", q, err)
				return
			}
		}
		if err := tx.Commit(); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *engagementFixture) record() {
	f.t.Helper()
	if code, out := f.do(f.t, "POST", fmt.Sprintf("/api/companies/%d/engagements", f.company), engagementBody); code != 201 {
		f.t.Fatalf("create record: %d %v", code, out)
	}
}

func (f *engagementFixture) createTask(company string) (int, map[string]any) {
	code, out := f.do(f.t, "POST", "/api/tasks", `{"description":"d","goal":"Check https://lab.test for auth bypass and record verified evidence of each confirmed issue.  ","skip_goal_decomposition":true`+company+`}`)
	if id, ok := out["id"].(string); ok {
		f.cleanupTask(f.t, id)
	}
	return code, out
}

func (f *engagementFixture) events(event string) []db.EngagementEvent {
	f.t.Helper()
	var out []db.EngagementEvent
	for _, company := range []int64{f.company, 0} {
		list, err := f.m.pg.EngagementEvents(context.Background(), company, 100)
		if err != nil {
			f.t.Fatal(err)
		}
		for _, ev := range list {
			if ev.Event == event {
				out = append(out, ev)
			}
		}
	}
	return out
}

func TestEngagementGateTaskCreation(t *testing.T) {
	f := newEngagementFixture(t)
	link := fmt.Sprintf(`,"company_ids":[%d]`, f.company)
	before := len(f.m.List())
	refused := func(company, want string) {
		t.Helper()
		code, out := f.createTask(company)
		if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), want) {
			t.Fatalf("got %d %v, want 409 with %q", code, out, want)
		}
	}
	refused("", "no client is linked")
	refused(link, "no authorization on file")
	f.record()
	f.now = f.now.Add(10 * time.Hour)
	refused(link, "outside the testing window")
	if len(f.m.List()) != before {
		t.Fatal("a refused request left a task behind")
	}
	if evs := f.events("task_refused"); len(evs) != 3 || evs[0].Actor == "system" {
		t.Fatalf("refusals = %+v", evs)
	}
	f.now = f.now.Add(-10 * time.Hour)
	if code, out := f.createTask(link); code != 201 {
		t.Fatalf("authorized task: %d %v", code, out)
	}
	if code, _ := f.do(t, "DELETE", fmt.Sprintf("/api/companies/%d", f.company), ""); code != http.StatusConflict {
		t.Errorf("delete client with a record: %d", code)
	}
}

func TestEngagementGateRunningTask(t *testing.T) {
	f := newEngagementFixture(t)
	f.record()
	task := f.newTask(t, db.TaskCreateOptions{CompanyIDs: []int64{f.company}})
	ctx := context.Background()
	info := taskSandboxRunInfo(f.m.pg, t.TempDir(), task.ID)
	runCtx := agent.WithSandboxRunInfo(ctx, info)

	fresh, err := agent.CurrentSandboxRunInfo(runCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.ScopeDomains) == 0 || !slices.Contains(fresh.DenyRules, sandbox.DenyRule{Kind: "domain_suffix", Pattern: "pay.lab.test"}) {
		t.Fatalf("policy = %v, deny %v", fresh.ScopeDomains, fresh.DenyRules)
	}
	policy := agent.SandboxEgressPolicy(agent.WithSandboxRunInfo(ctx, fresh))
	if _, err := policy.Check(ctx, "db.pay.lab.test", 443, "tcp"); err == nil || !strings.Contains(err.Error(), "pay.lab.test") {
		t.Errorf("excluded host: %v", err)
	}

	// A running task is left alone inside the window and paused outside it.
	f.s.ctx = ctx // the fixture's own context is already cancelled
	f.s.engine.started.Store(task.ID, true)
	f.s.enforceEngagements(false)
	if task.lifecycleSnapshot().Paused {
		t.Fatal("paused inside the window")
	}
	f.now = f.now.Add(10 * time.Hour)
	for range 3 {
		if _, err := agent.CurrentSandboxRunInfo(runCtx); err == nil || !strings.Contains(err.Error(), "outside the testing window") {
			t.Fatalf("command outside the window: %v", err)
		}
	}
	if evs := f.events("task_refused"); len(evs) != 1 {
		t.Errorf("repeated refusals = %+v", evs)
	}
	f.s.enforceEngagements(false)
	f.s.enforceEngagements(false)
	if !task.lifecycleSnapshot().Paused {
		t.Fatal("still running outside the window")
	}
	if evs := f.events("task_stopped"); len(evs) != 1 || evs[0].TaskID == nil || strconv.FormatInt(*evs[0].TaskID, 10) != task.ID {
		t.Errorf("stops = %+v", evs)
	}
	f.s.engine.started.Delete(task.ID)

	code, out := f.do(t, "POST", "/api/tasks/"+task.ID+"/control", `{"action":"resume"}`)
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), "outside the testing window") {
		t.Errorf("resume: %d %v", code, out)
	}
	if _, err := f.s.admitTask(task, "resume"); err == nil || !strings.Contains(err.Error(), "outside the testing window") {
		t.Errorf("admission: %v", err)
	}
	if !f.s.holdQueuedForEngagement(task) {
		t.Error("a queued task would start outside the window")
	}
	f.now = f.now.Add(-10 * time.Hour)
	if f.s.holdQueuedForEngagement(task) {
		t.Error("a queued task is held inside the window")
	}
}

func TestEngagementGateSpawnedTask(t *testing.T) {
	f := newEngagementFixture(t)
	f.record()
	caller := f.newTask(t, db.TaskCreateOptions{CompanyIDs: []int64{f.company}})
	spawn := func(taskID string) string {
		t.Helper()
		ctx := context.Background()
		if taskID != "" {
			ctx = intercept.WithTargetScope(ctx, intercept.TargetScope{TaskID: taskID})
		}
		// parent_ref is written by the model and must not lend authorization.
		in, _ := json.Marshal(map[string]any{"description": "sub", "goal": "look at lab.test", "parent_ref": caller.ID})
		res, err := f.s.toolSpawnTask().Call(ctx, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.Flatten()
	}
	if out := spawn(""); !strings.Contains(out, "no client is linked") {
		t.Errorf("spawn from a chat without a client: %s", out)
	}
	out := spawn(caller.ID)
	id, ok := strings.CutPrefix(out, "task created: ")
	if !ok {
		t.Fatalf("spawn: %s", out)
	}
	f.cleanupTask(t, id)
	if err := guardTaskEngagement(context.Background(), f.m.pg, id, "start", "system"); err != nil {
		t.Errorf("subtask of an authorized task: %v", err)
	}
	f.now = f.now.Add(10 * time.Hour)
	if out := spawn(caller.ID); !strings.Contains(out, "outside the testing window") {
		t.Errorf("spawn outside the window: %s", out)
	}
}

func TestEngagementRequiredByDefault(t *testing.T) {
	for v, want := range map[string]bool{"": true, "on": true, "0": true, "false": true, "off": false, " OFF ": false} {
		t.Setenv("ARTEX_REQUIRE_ENGAGEMENT", v)
		if engagementRequired() != want {
			t.Errorf("%q: got %v", v, !want)
		}
	}
}
