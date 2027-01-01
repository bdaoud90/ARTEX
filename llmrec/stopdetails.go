package llmrec

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
)

// StopDetails is what a provider says about a refused call: the stop_details object
// Anthropic sends next to stop_reason "refusal". Both fields can be empty, also on a
// refusal. Category is a provider value that may be unknown here; Explanation is for
// display only.
type StopDetails struct {
	Category    string
	Explanation string
}

type stopDetailsSinkContextKey struct{}

// WithStopDetailsSink attaches a callback that receives the stop details of every
// refused call made under ctx, right after the stop sink. It is called with empty
// details when the provider sent none.
//
// Norma decodes the stop reason but not stop_details, so they are read from the end of
// the response as received, whether LLM recording is on or off.
func WithStopDetailsSink(ctx context.Context, sink func(StopDetails)) context.Context {
	return context.WithValue(ctx, stopDetailsSinkContextKey{}, sink)
}

// stopTailSize holds the last events of a stream, or the whole body of an atomic reply
// that was refused before any output.
const stopTailSize = 8 << 10

type stopTailContextKey struct{}

// stopTail keeps the end of the latest response of one call.
type stopTail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *stopTail) reset() {
	t.mu.Lock()
	t.buf = t.buf[:0]
	t.mu.Unlock()
}

func (t *stopTail) write(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= stopTailSize {
		t.buf = append(t.buf[:0], p[len(p)-stopTailSize:]...)
		return
	}
	if over := len(t.buf) + len(p) - stopTailSize; over > 0 {
		t.buf = t.buf[:copy(t.buf, t.buf[over:])]
	}
	t.buf = append(t.buf, p...)
}

// details decodes the last stop_details object. The key cannot come from the model's
// own text: there its quotes are escaped.
func (t *stopTail) details() StopDetails {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := []byte(`"stop_details"`)
	i := bytes.LastIndex(t.buf, key)
	if i < 0 {
		return StopDetails{}
	}
	rest, ok := bytes.CutPrefix(bytes.TrimLeft(t.buf[i+len(key):], " \t\r\n"), []byte(":"))
	if !ok {
		return StopDetails{}
	}
	var d struct {
		Category    string `json:"category"`
		Explanation string `json:"explanation"`
	}
	if json.NewDecoder(bytes.NewReader(rest)).Decode(&d) != nil {
		return StopDetails{}
	}
	return StopDetails{Category: d.Category, Explanation: d.Explanation}
}

// withStopTail attaches a stopTail when ctx has a stop details sink to serve.
func withStopTail(ctx context.Context) context.Context {
	if sink, _ := ctx.Value(stopDetailsSinkContextKey{}).(func(StopDetails)); sink == nil {
		return ctx
	}
	return context.WithValue(ctx, stopTailContextKey{}, &stopTail{})
}

// TeeStopTail mirrors the end of a response body for the stop details sink of ctx. The
// HTTP transport calls it for every attempt; only the latest one is kept. It returns rc
// unchanged when nobody asked for the details.
func TeeStopTail(ctx context.Context, rc io.ReadCloser) io.ReadCloser {
	t, _ := ctx.Value(stopTailContextKey{}).(*stopTail)
	if t == nil || rc == nil {
		return rc
	}
	t.reset()
	return &stopTailBody{ReadCloser: rc, t: t}
}

type stopTailBody struct {
	io.ReadCloser
	t *stopTail
}

func (b *stopTailBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.t.write(p[:n])
	}
	return n, err
}

// reportStopDetails hands the details of a refused call to the sink of ctx.
func reportStopDetails(ctx context.Context, stopReason string) {
	if stopReason != "refusal" {
		return
	}
	sink, _ := ctx.Value(stopDetailsSinkContextKey{}).(func(StopDetails))
	t, _ := ctx.Value(stopTailContextKey{}).(*stopTail)
	if sink != nil && t != nil {
		sink(t.details())
	}
}
