package llmrec

import (
	"strings"
	"testing"
)

func TestStopTailDetails(t *testing.T) {
	full := `{"stop_reason":"refusal","stop_details": {"type":"refusal","category":"cyber","explanation":"why"}}`
	want := StopDetails{Category: "cyber", Explanation: "why"}
	for name, tc := range map[string]struct {
		chunks []string
		want   StopDetails
	}{
		"split across reads":  {[]string{full[:30], full[30:60], full[60:]}, want},
		"after a long stream": {[]string{strings.Repeat("x", stopTailSize-10), strings.Repeat("y", 50), full}, want},
		"one oversized read":  {[]string{strings.Repeat("x", 3*stopTailSize) + full}, want},
		"null":                {[]string{`{"stop_details":null}`}, StopDetails{}},
		"absent":              {[]string{`{"stop_reason":"refusal"}`}, StopDetails{}},
		"cut off":             {[]string{full[:50]}, StopDetails{}},
		"quoted by the model": {[]string{`{"text":"\"stop_details\":{\"category\":\"bio\"}"}`}, StopDetails{}},
		"unknown category":    {[]string{`{"stop_details":{"category":"new_one","explanation":null}}`}, StopDetails{Category: "new_one"}},
	} {
		tail := &stopTail{}
		for _, c := range tc.chunks {
			tail.write([]byte(c))
		}
		if got := tail.details(); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
		if len(tail.buf) > stopTailSize {
			t.Errorf("%s: tail grew to %d bytes", name, len(tail.buf))
		}
	}
}
