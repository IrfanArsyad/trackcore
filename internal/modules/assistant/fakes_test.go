package assistant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"trackcore/internal/core/egress"
)

func testPolicy() egress.Policy { return egress.Policy{AllowPrivate: true} }

// recorded is one request seen by a fake provider.
type recorded struct {
	Header http.Header
	Body   map[string]any
	Raw    string
}

// fakeProvider is an httptest server answering scripted responses in order
// (the last script entry repeats).
type fakeProvider struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	reqs   []recorded
	script []func(w http.ResponseWriter, r *http.Request, n int)
}

func newFakeProvider(t *testing.T, script ...func(w http.ResponseWriter, r *http.Request, n int)) *fakeProvider {
	f := &fakeProvider{t: t, script: script}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		n := len(f.reqs)
		f.reqs = append(f.reqs, recorded{Header: r.Header.Clone(), Body: body, Raw: string(raw)})
		step := f.script[len(f.script)-1]
		if n < len(f.script) {
			step = f.script[n]
		}
		f.mu.Unlock()
		step(w, r, n)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) add(step func(w http.ResponseWriter, r *http.Request, n int)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append(f.script, step)
}

func (f *fakeProvider) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

// ---------------------------------------------------------------- Anthropic SSE

func writeSSE(w http.ResponseWriter, events ...map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev["type"], b)
		if fl != nil {
			fl.Flush()
		}
	}
}

func msgStart(model string) map[string]any {
	return map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_test", "type": "message", "role": "assistant",
		"model": model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 100, "output_tokens": 1, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 900}}}
}

func msgEnd(stop string, extra map[string]any) []map[string]any {
	delta := map[string]any{"stop_reason": stop, "stop_sequence": nil}
	for k, v := range extra {
		delta[k] = v
	}
	return []map[string]any{{"type": "message_delta", "delta": delta, "usage": map[string]any{"output_tokens": 42}}, {"type": "message_stop"}}
}

type fakeCall struct{ id, name, input string }

// anthropicToolTurn streams a thinking block, a short text and tool_use
// blocks whose input arrives in two input_json_delta fragments.
func anthropicToolTurn(calls ...fakeCall) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, _ int) {
		evs := []map[string]any{msgStart("claude-opus-5-5"),
			{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}},
			{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "plan"}},
			{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "signature_delta", "signature": "sig-abc"}},
			{"type": "content_block_stop", "index": 0},
			{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "text", "text": ""}},
			{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": "Checking. "}},
			{"type": "content_block_stop", "index": 1},
		}
		for i, c := range calls {
			idx := i + 2
			half := len(c.input) / 2
			evs = append(evs,
				map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": map[string]any{}}},
				map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": c.input[:half]}},
				map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": c.input[half:]}},
				map[string]any{"type": "content_block_stop", "index": idx})
		}
		writeSSE(w, append(evs, msgEnd("tool_use", nil)...)...)
	}
}

func anthropicTextTurn(parts ...string) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, _ int) {
		evs := []map[string]any{msgStart("claude-opus-5-5"),
			{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}}}
		for _, p := range parts {
			evs = append(evs, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": p}})
		}
		evs = append(evs, map[string]any{"type": "content_block_stop", "index": 0})
		writeSSE(w, append(evs, msgEnd("end_turn", nil)...)...)
	}
}

func anthropicRefusal(partial string) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, _ int) {
		evs := []map[string]any{msgStart("claude-opus-5-5"),
			{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}},
			{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": partial}},
			{"type": "content_block_stop", "index": 0},
			{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "toolu_r", "name": "list_devices", "input": map[string]any{}}},
			{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"query":"x`}},
		}
		writeSSE(w, append(evs, msgEnd("refusal", map[string]any{"stop_details": map[string]any{"type": "refusal", "category": "cyber", "explanation": "declined"}})...)...)
	}
}

// ---------------------------------------------------------------- OpenAI SSE

func writeOAChunks(w http.ResponseWriter, chunks ...map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	for _, c := range chunks {
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if fl != nil {
			fl.Flush()
		}
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func oaDelta(delta map[string]any, finish any) map[string]any {
	return map[string]any{"id": "chatcmpl-1", "object": "chat.completion.chunk", "model": "gpt-test",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
}

func oaToolCallStream(name, args string) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, _ int) {
		half := len(args) / 2
		writeOAChunks(w,
			oaDelta(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_1", "type": "function",
				"function": map[string]any{"name": name, "arguments": ""}}}}, nil),
			oaDelta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": args[:half]}}}}, nil),
			oaDelta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": args[half:]}}}}, nil),
			oaDelta(map[string]any{}, "tool_calls"),
			map[string]any{"id": "chatcmpl-1", "choices": []any{}, "usage": map[string]any{"prompt_tokens": 300, "completion_tokens": 20}},
		)
	}
}

func oaTextStream(parts ...string) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, _ int) {
		var cs []map[string]any
		for _, p := range parts {
			cs = append(cs, oaDelta(map[string]any{"content": p}, nil))
		}
		cs = append(cs, oaDelta(map[string]any{}, "stop"),
			map[string]any{"id": "chatcmpl-1", "choices": []any{}, "usage": map[string]any{"prompt_tokens": 400, "completion_tokens": 10}})
		writeOAChunks(w, cs...)
	}
}

// ---------------------------------------------------------------- SSE client

type sseEvent struct {
	Name string
	Data map[string]any
}

func parseSSE(t *testing.T, raw string) []sseEvent {
	t.Helper()
	var out []sseEvent
	for _, frame := range strings.Split(raw, "\n\n") {
		if strings.TrimSpace(frame) == "" || strings.HasPrefix(frame, ":") {
			continue
		}
		lines := strings.Split(frame, "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "event: ") || !strings.HasPrefix(lines[1], "data: ") {
			t.Fatalf("bad SSE frame %q", frame)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &d); err != nil {
			t.Fatalf("bad SSE data %q: %v", lines[1], err)
		}
		out = append(out, sseEvent{Name: strings.TrimPrefix(lines[0], "event: "), Data: d})
	}
	return out
}

func names(evs []sseEvent) string {
	var n []string
	for _, e := range evs {
		n = append(n, e.Name)
	}
	return strings.Join(n, ",")
}

func textOf(evs []sseEvent) string {
	var b strings.Builder
	for _, e := range evs {
		if e.Name == "text" {
			b.WriteString(e.Data["delta"].(string))
		}
	}
	return b.String()
}

// syncBuffer collects log output from concurrent goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }
