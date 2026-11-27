package assistant

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

// sseWriter writes `event: <name>\ndata: <json>\n\n` frames and flushes each
// one. It is safe for concurrent use (parallel tool calls, heartbeat).
type sseWriter struct {
	mu     sync.Mutex
	w      http.ResponseWriter
	rc     *http.ResponseController
	failed bool
	// onFail is called once when a write fails (client gone).
	onFail func()
}

func newSSE(w http.ResponseWriter) *sseWriter {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // disable nginx response buffering
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	s := &sseWriter{w: w, rc: http.NewResponseController(w)}
	// Streams may outlive the server write timeout; clear the deadline.
	_ = s.rc.SetWriteDeadline(time.Time{})
	_ = s.rc.Flush()
	return s
}

var errClientGone = errors.New("assistant: client disconnected")

// write sends one frame; the caller holds mu.
func (s *sseWriter) write(b []byte) error {
	if s.failed {
		return errClientGone
	}
	_, err := s.w.Write(b)
	if err == nil {
		err = s.rc.Flush()
	}
	if err != nil {
		s.failed = true
		if s.onFail != nil {
			s.onFail()
		}
		return errClientGone
	}
	return nil
}

func (s *sseWriter) event(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	buf := make([]byte, 0, len(name)+len(b)+16)
	buf = append(buf, "event: "...)
	buf = append(buf, name...)
	buf = append(buf, "\ndata: "...)
	buf = append(buf, b...) // json.Marshal never emits raw newlines
	buf = append(buf, "\n\n"...)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(buf)
}

// comment writes an SSE comment line (ignored by clients) as a keep-alive.
func (s *sseWriter) comment() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.write([]byte(": ping\n\n"))
}

// heartbeat writes a keep-alive comment every d until stop is closed.
func (s *sseWriter) heartbeat(d time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.comment()
		}
	}
}
