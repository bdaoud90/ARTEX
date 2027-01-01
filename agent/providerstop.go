package agent

import (
	"context"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/llmpolicy"
	"github.com/Autumn-27/artex/llmrec"
	"github.com/Autumn-27/norma/harness"
)

// IsRefusalStop reports whether a provider stop reason means the provider's
// safety system declined the request rather than the model ending its turn.
// Anthropic returns stop_reason "refusal" with an empty or partial message;
// OpenAI-compatible endpoints return finish_reason "content_filter", which Norma
// passes through unmapped.
func IsRefusalStop(stopReason string) bool {
	return llmpolicy.IsRefusalStop(stopReason)
}

// ReasonProviderRefusal is the terminal reason captureRun reports for a run whose last
// model call the provider declined. The harness has no reason of its own for it and ends
// such a run as ReasonCompleted.
const ReasonProviderRefusal harness.TerminalReason = "provider_refusal"

// stopTracker keeps the stop reason of the latest model call of one run. The
// harness does not expose it: a refused turn has no text and no tool calls, so it
// ends as ReasonCompleted, the same as a model that chose to stop.
type stopTracker struct {
	mu      sync.Mutex
	last    string
	details llmrec.StopDetails
}

func (t *stopTracker) set(stopReason string) {
	t.mu.Lock()
	t.last, t.details = stopReason, llmrec.StopDetails{}
	t.mu.Unlock()
}

func (t *stopTracker) setDetails(d llmrec.StopDetails) {
	t.mu.Lock()
	t.details = d
	t.mu.Unlock()
}

func (t *stopTracker) get() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last
}

type stopTrackerKey struct{}

// WithStopTracker attaches a fresh stop tracker to ctx and subscribes it to the
// LLM recorder's stop sink, so every model call made under the returned context
// updates it. captureRunSession installs one per run; a nested run gets its own.
func WithStopTracker(ctx context.Context) context.Context {
	t := &stopTracker{}
	ctx = context.WithValue(ctx, stopTrackerKey{}, t)
	return llmrec.WithStopDetailsSink(llmrec.WithStopSink(ctx, t.set), t.setDetails)
}

// LastStopReason returns the stop reason of the latest model call made under ctx
// by the run that owns it, or "" when none was observed.
func LastStopReason(ctx context.Context) string {
	if t, _ := ctx.Value(stopTrackerKey{}).(*stopTracker); t != nil {
		return t.get()
	}
	return ""
}

// lastStopDetails returns what the provider said about the latest model call when it
// was a refusal, as display text on one line each.
func lastStopDetails(ctx context.Context) llmrec.StopDetails {
	t, _ := ctx.Value(stopTrackerKey{}).(*stopTracker)
	if t == nil {
		return llmrec.StopDetails{}
	}
	t.mu.Lock()
	d := t.details
	t.mu.Unlock()
	return llmrec.StopDetails{
		Category:    firstLine(strings.ReplaceAll(d.Category, "`", ""), 60),
		Explanation: firstLine(d.Explanation, 500),
	}
}

// refusedRun reports whether a run that the harness calls completed ended on a model
// call the provider declined.
func refusedRun(ctx context.Context, term *harness.Terminal) bool {
	return term.Reason == harness.ReasonCompleted && term.Err == nil && IsRefusalStop(LastStopReason(ctx))
}
