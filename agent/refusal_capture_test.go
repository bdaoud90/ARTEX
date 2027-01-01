package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/llmrec"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/llm"
)

// runRefused runs one turn against an Anthropic endpoint that answers with the given SSE
// events, with LLM recording off, and returns the terminal reason and the result row.
func runRefused(t *testing.T, events ...string) (string, db.Activity) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		for _, ev := range events {
			_, _ = io.WriteString(w, "data: "+ev+"\n\n")
		}
	}))
	defer srv.Close()
	cfg := Config{Format: llm.FormatAnthropic, BaseURL: srv.URL, APIKey: "k", Model: "m"}
	prov, err := cfg.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	rec := llmrec.Wrap(prov, nil, "m", "p", "", "", func() bool { return false })
	var result db.Activity
	_, reason, err := captureRun(context.Background(), agentcore.Options{Provider: rec}, "go", func(a db.Activity) {
		if a.Kind == "result" {
			result = a
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(reason), result
}

const (
	sseStart = `{"type":"message_start","message":{"usage":{"input_tokens":41}}}`
	sseStop  = `{"type":"message_stop"}`
)

func TestCaptureRunReportsRefusalWithProviderDetails(t *testing.T) {
	reason, got := runRefused(t, sseStart,
		`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"Declined\u0020for cyber."}},"usage":{"output_tokens":0}}`,
		sseStop)
	if reason != string(ReasonProviderRefusal) || !got.IsError {
		t.Fatalf("reason=%q is_error=%v, want a refusal flagged as an error", reason, got.IsError)
	}
	if !strings.Contains(got.Summary, "category cyber") || strings.HasSuffix(got.Summary, "…") {
		t.Fatalf("summary = %q", got.Summary)
	}
	if !strings.Contains(got.Detail, "`cyber`") || !strings.Contains(got.Detail, "Declined for cyber.") {
		t.Fatalf("detail lacks the provider's details:\n%s", got.Detail)
	}
}

// Text streamed before the refusal must not stand as the result, and a refusal without
// details is still one.
func TestCaptureRunReportsRefusalAfterPartialText(t *testing.T) {
	reason, got := runRefused(t, sseStart,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"I will start by"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":null,"explanation":null}},"usage":{"output_tokens":4}}`,
		sseStop)
	if reason != string(ReasonProviderRefusal) || !got.IsError {
		t.Fatalf("reason=%q is_error=%v, want a refusal flagged as an error", reason, got.IsError)
	}
	if !strings.Contains(got.Summary, "provider refusal (stop_reason refusal)") {
		t.Fatalf("partial text hides the refusal: %q", got.Summary)
	}
	if !strings.Contains(got.Detail, "I will start by") || strings.Contains(got.Detail, "Refusal category") {
		t.Fatalf("detail:\n%s", got.Detail)
	}
}

func TestCaptureRunKeepsOrdinaryResult(t *testing.T) {
	reason, got := runRefused(t, sseStart,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"all done"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_details":null},"usage":{"output_tokens":4}}`,
		sseStop)
	if reason != "completed" || got.IsError || got.Summary != "all done" {
		t.Fatalf("reason=%q result=%+v", reason, got)
	}
}
