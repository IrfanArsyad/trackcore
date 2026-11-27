package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
)

// maxNativeBody bounds one buffered in-process native response.
const maxNativeBody = 8 << 20

// nativeClient performs in-process GET requests against the native /api/v1
// handler on behalf of the principal in ctx. The handler is the
// context-principal router built by the wiring from every enabled module's
// authenticated routes (compatibility.NativeFromRegistry): each tool call
// therefore runs the same handler, service authorisation (auth.Access /
// DeviceAccess) and tenant RLS as the UI would for this user.
type nativeClient struct {
	h atomic.Pointer[http.Handler]
}

func (n *nativeClient) set(h http.Handler) {
	if h == nil {
		n.h.Store(nil)
		return
	}
	n.h.Store(&h)
}

func (n *nativeClient) handler() http.Handler {
	if p := n.h.Load(); p != nil {
		return *p
	}
	return nil
}

// nativeError is a decoded native error envelope.
type nativeError struct {
	Status  int
	Code    string
	Message string
}

func (e *nativeError) Error() string { return e.Code + ": " + e.Message }

var errNoNative = errors.New("assistant: native API not wired")

// get performs GET path?q and decodes the JSON body into out.
func (n *nativeClient) get(ctx context.Context, path string, q url.Values, out any) error {
	h := n.handler()
	if h == nil {
		return errNoNative
	}
	if _, ok := auth.FromContext(ctx); !ok {
		return &nativeError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	}
	target := path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	// ctx descends from the chat request and still carries the outer chi
	// routing state; a fresh routing context is required (and parallel tool
	// calls must not share one).
	ctx = context.WithValue(ctx, chi.RouteCtxKey, (*chi.Context)(nil))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	rec := &bufWriter{h: http.Header{}}
	h.ServeHTTP(rec, req)
	if rec.over {
		return &nativeError{Status: http.StatusInsufficientStorage, Code: "too_large", Message: "result too large; narrow the query"}
	}
	status := rec.status
	if status == 0 {
		status = http.StatusOK
	}
	if status/100 != 2 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.buf.Bytes(), &env)
		ne := &nativeError{Status: status, Code: env.Error.Code, Message: env.Error.Message}
		if ne.Code == "" {
			ne.Code = http.StatusText(status)
		}
		return ne
	}
	if out == nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(rec.buf.Bytes()))
	dec.UseNumber()
	return dec.Decode(out)
}

// bufWriter is a minimal bounded buffering http.ResponseWriter.
type bufWriter struct {
	h      http.Header
	status int
	buf    bytes.Buffer
	over   bool
}

func (w *bufWriter) Header() http.Header { return w.h }
func (w *bufWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}
func (w *bufWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.buf.Len()+len(b) > maxNativeBody {
		w.over = true
		return 0, errors.New("assistant: native response too large")
	}
	return w.buf.Write(b)
}
