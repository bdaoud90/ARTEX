package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
)

// Engagement gate: a task runs only while every client it is linked to has an
// authorization in force and the testing window is open. It is checked when a
// task is created, admitted or dequeued, before each sandbox command and
// connection, and periodically for running tasks. Exclusions are enforced as
// block rules, see db.TaskInterceptRulesSplitContext.

const engagementCheckInterval = 30 * time.Second

// engagementNow is a variable so that tests can choose the time.
var engagementNow = time.Now

// engagementRequired is on unless ARTEX_REQUIRE_ENGAGEMENT is exactly "off".
// Exclusions on a record apply either way.
func engagementRequired() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("ARTEX_REQUIRE_ENGAGEMENT")), "off")
}

func checkTaskEngagement(ctx context.Context, pg *db.DB, taskID int64) error {
	if !engagementRequired() {
		return nil
	}
	if pg == nil {
		return errors.New("no database")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return pg.CheckTaskEngagement(ctx, taskID, engagementNow())
}

// guardTaskEngagement checks a task and records a refusal. action completes the
// log text, for example "resume".
func guardTaskEngagement(ctx context.Context, pg *db.DB, task, action, actor string) error {
	if !engagementRequired() {
		return nil
	}
	tid, err := strconv.ParseInt(task, 10, 64)
	if err != nil || tid <= 0 {
		return fmt.Errorf("invalid task id %q", task)
	}
	err = checkTaskEngagement(ctx, pg, tid)
	logEngagementRefusal(pg, err, tid, "task_refused", action, actor)
	return err
}

// logEngagementRefusal records err when it is a refusal. A read error is not
// one: the caller still refuses the work, but there is no decision to record.
func logEngagementRefusal(pg *db.DB, err error, taskID int64, event, action, actor string) {
	var refusal *db.EngagementRefusal
	if !errors.As(err, &refusal) {
		return
	}
	ev := db.EngagementEvent{Event: event, Actor: actor, Detail: action + ": " + refusal.Reason}
	if refusal.CompanyID > 0 {
		ev.CompanyID = &refusal.CompanyID
	}
	if refusal.EngagementID > 0 {
		ev.EngagementID = &refusal.EngagementID
	}
	if taskID > 0 {
		ev.TaskID = &taskID
	}
	// The work is refused even if its caller goes away, so record it regardless.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pg.AddEngagementRefusal(ctx, ev); err != nil {
		log.Printf("[engagement] task %d: refusal not recorded (%s): %v", taskID, ev.Detail, err)
	}
}

// guardNewTaskEngagement checks the clients of a task about to be created.
// callerID is the verified task that creates it, or 0.
func (s *Server) guardNewTaskEngagement(ctx context.Context, companyIDs []int64, callerID int64, actor string) error {
	if !engagementRequired() {
		return nil
	}
	if callerID > 0 {
		if err := guardTaskEngagement(ctx, s.m.pg, strconv.FormatInt(callerID, 10), "create a subtask", actor); err != nil {
			return err
		}
		if len(companyIDs) == 0 {
			return nil
		}
	}
	err := s.m.pg.CheckCompaniesEngagement(ctx, companyIDs, engagementNow())
	logEngagementRefusal(s.m.pg, err, 0, "task_refused", "create a task", actor)
	return err
}

// engagementErrStatus is 409 for a refusal and fallback for any other error.
func engagementErrStatus(err error, fallback int) int {
	var refusal *db.EngagementRefusal
	if errors.As(err, &refusal) {
		return http.StatusConflict
	}
	return fallback
}

func (s *Server) holdQueuedForEngagement(t *Task) bool {
	if !engagementRequired() {
		return false
	}
	tid, err := strconv.ParseInt(t.ID, 10, 64)
	if err == nil {
		err = checkTaskEngagement(s.ctx, s.m.pg, tid)
	}
	if err == nil {
		s.engagementHeld.Delete(t.ID)
		return false
	}
	if _, held := s.engagementHeld.LoadOrStore(t.ID, true); !held {
		logEngagementRefusal(s.m.pg, err, tid, "task_refused", "start from the queue", "system")
		s.engine.emitActivity(t, db.Activity{Worker: "system", Kind: "text",
			Summary: "Waiting in the queue: " + err.Error(),
			Detail:  "The task starts when its engagement record allows it."})
	}
	return true
}

// enforceEngagements pauses running tasks that are no longer authorized. It does
// not resume them: an operator decides that.
func (s *Server) enforceEngagements(all bool) {
	if !engagementRequired() || s.m == nil || s.m.pg == nil {
		return
	}
	for _, t := range s.m.List() {
		state := t.lifecycleSnapshot()
		if state.stopped() || state.Queued || s.engine.IsDeleting(t.ID) || (!all && !s.engine.Started(t.ID)) {
			continue
		}
		tid, err := strconv.ParseInt(t.ID, 10, 64)
		if err != nil {
			continue
		}
		var refusal *db.EngagementRefusal
		if err := checkTaskEngagement(s.ctx, s.m.pg, tid); err == nil {
			continue
		} else if !errors.As(err, &refusal) {
			// Commands are refused while the record cannot be read.
			log.Printf("[engagement] task %s: %v", t.ID, err)
			continue
		}
		s.stopForEngagement(t, tid, refusal)
	}
}

func (s *Server) stopForEngagement(t *Task, tid int64, refusal *db.EngagementRefusal) {
	cause := agent.Causef("engagement_not_authorized", "The task is not authorized to run now", "%s", refusal.Reason)
	if _, err := s.applyTaskControlWithCause(t, "pause", cause); err != nil {
		log.Printf("[engagement] task %s: pause: %v", t.ID, err)
		if !t.lifecycleSnapshot().Paused {
			return // tried again on the next pass
		}
	}
	logEngagementRefusal(s.m.pg, refusal, tid, "task_stopped", "paused", "system")
	s.engine.emitActivity(t, db.Activity{Worker: "system", Kind: "text",
		Summary: "Paused: " + refusal.Reason,
		Detail:  "The engagement record does not authorize testing now. Resume the task once it does."})
}

func (s *Server) runEngagementMonitor() {
	tick := time.NewTicker(engagementCheckInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
			s.enforceEngagements(false)
		}
	}
}

// authorizedTaskSandboxRunInfo is taskSandboxRunInfoCheckedContext for a caller
// about to run something for the task. It fails when the task is not authorized.
func authorizedTaskSandboxRunInfo(ctx context.Context, pg *db.DB, dataDir, taskID string) (agent.SandboxRunInfo, error) {
	if err := guardTaskEngagement(ctx, pg, taskID, "run a command or connect", "system"); err != nil {
		return agent.SandboxRunInfo{TaskID: taskID}, err
	}
	return taskSandboxRunInfoCheckedContext(ctx, pg, dataDir, taskID)
}

type engagementReq struct {
	db.Engagement
	Exclusions []engagementExclusionReq `json:"exclusions"`
}

type engagementExclusionReq struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	Note    string `json:"note"`
}

// exclusion canonicalizes the pattern to what enforcement compares against.
func (q engagementExclusionReq) exclusion() (db.EngagementExclusion, error) {
	rule := assetInterceptRuleReq{Kind: strings.TrimSpace(q.Kind), Pattern: q.Pattern}
	switch rule.Kind {
	case "exact_domain", "domain_suffix", "exact_ip", "cidr":
	default:
		return db.EngagementExclusion{}, fmt.Errorf("exclusion kind must be exact_domain, domain_suffix, exact_ip or cidr")
	}
	if err := validateAssetInterceptRuleReq(&rule); err != nil {
		return db.EngagementExclusion{}, fmt.Errorf("exclusion %q: %w", q.Pattern, err)
	}
	if err := sandbox.CheckDenyRule(sandbox.DenyRule{Kind: rule.Kind, Pattern: rule.Pattern}); err != nil {
		return db.EngagementExclusion{}, fmt.Errorf("exclusion %q: %w", q.Pattern, err)
	}
	return db.EngagementExclusion{Kind: rule.Kind, Pattern: rule.Pattern, Note: strings.TrimSpace(q.Note)}, nil
}

func writeEngagementErr(w http.ResponseWriter, err error) {
	var invalid *db.EngagementValidationError
	switch {
	case errors.As(err, &invalid):
		writeErr(w, 400, err.Error())
	case errors.Is(err, db.ErrCompanyNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, db.ErrEngagementNotActive):
		writeErr(w, 409, err.Error())
	default:
		writeErr(w, 500, err.Error())
	}
}

// companyEngagements returns the records, the log and the present state of a client.
func (s *Server) companyEngagements(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad company id")
		return
	}
	records, err := pg.CompanyEngagements(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	events, err := pg.EngagementEvents(r.Context(), id, 200)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	reason := ""
	if err := pg.CheckCompaniesEngagement(r.Context(), []int64{id}, engagementNow()); err != nil {
		var refusal *db.EngagementRefusal
		if !errors.As(err, &refusal) {
			writeEngagementErr(w, err)
			return
		}
		reason = refusal.Reason
	}
	writeJSON(w, 200, map[string]any{
		"required": engagementRequired(), "authorized": reason == "", "reason": reason,
		"records": records, "events": events,
	})
}

func (s *Server) createEngagement(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad company id")
		return
	}
	var req engagementReq
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	e := req.Engagement
	e.CompanyID, e.Exclusions = id, nil
	for _, q := range req.Exclusions {
		x, err := q.exclusion()
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		e.Exclusions = append(e.Exclusions, x)
	}
	newID, err := pg.CreateEngagement(r.Context(), e, s.approver(r))
	if err != nil {
		writeEngagementErr(w, err)
		return
	}
	go s.enforceEngagements(false) // the new record may be narrower
	writeJSON(w, 201, map[string]any{"id": newID})
}

func (s *Server) addEngagementExclusion(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad engagement id")
		return
	}
	var req engagementExclusionReq
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	x, err := req.exclusion()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := pg.AddEngagementExclusion(r.Context(), id, x, s.approver(r)); err != nil {
		writeEngagementErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"ok": true})
}

func (s *Server) revokeEngagement(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad engagement id")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	if req.Reason = strings.TrimSpace(req.Reason); req.Reason == "" {
		writeErr(w, 400, "a reason is required")
		return
	}
	if err := pg.RevokeEngagement(r.Context(), id, req.Reason, s.approver(r)); err != nil {
		writeEngagementErr(w, err)
		return
	}
	go s.enforceEngagements(false)
	writeJSON(w, 200, map[string]any{"ok": true})
}
