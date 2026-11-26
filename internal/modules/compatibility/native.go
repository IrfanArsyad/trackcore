package compatibility

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// credential is the authenticated credential of the upstream request; it is
// forwarded to the native handler so that native authentication (identity
// Middleware: session, CSRF, token checks) runs on every translated call.
type credential struct {
	cookie string // tc_session value
	bearer string // API token
}

type credKey struct{}

func withCredential(ctx context.Context, c credential) context.Context {
	return context.WithValue(ctx, credKey{}, c)
}

func credentialFrom(ctx context.Context) credential {
	c, _ := ctx.Value(credKey{}).(credential)
	return c
}

type extraKey struct{}

// withExtraHeaders adds headers to the next native call made with ctx.
func withExtraHeaders(ctx context.Context, h http.Header) context.Context {
	return context.WithValue(ctx, extraKey{}, h)
}

func extraHeaders(ctx context.Context) http.Header {
	h, _ := ctx.Value(extraKey{}).(http.Header)
	return h
}

// sessionCookieName is the identity session cookie (identity.CookieName);
// duplicated to keep the module free of identity imports.
const sessionCookieName = "tc_session"

// maxNativeBody bounds buffered native responses (exports may be large).
const maxNativeBody = 256 << 20

// nativeResponse is a buffered native response.
type nativeResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

// recorder is a minimal buffering http.ResponseWriter.
type recorder struct {
	h      http.Header
	status int
	buf    bytes.Buffer
	over   bool
}

func newRecorder() *recorder { return &recorder{h: http.Header{}} }

func (r *recorder) Header() http.Header { return r.h }
func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
}
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.buf.Len()+len(b) > maxNativeBody {
		r.over = true
		return 0, errors.New("compatibility: native response too large")
	}
	return r.buf.Write(b)
}

// nativeError is a decoded native error envelope.
type nativeError struct {
	Status  int
	Code    string
	Message string
	Details json.RawMessage
}

func (e *nativeError) Error() string {
	return fmt.Sprintf("native %d %s: %s", e.Status, e.Code, e.Message)
}

// call performs an in-process request against the native handler on behalf
// of the principal in ctx. body is JSON-encoded unless it is []byte.
func (m *Module) call(ctx context.Context, src *http.Request, method, path string, q url.Values, body any) (*nativeResponse, error) {
	h := m.nativeHandler()
	if h == nil {
		return nil, httpx.Unavailable("native API not wired")
	}
	target := m.d.NativePrefix + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		rd, ct = bytes.NewReader(b), "application/json"
	case rawBody:
		rd, ct = bytes.NewReader(b.data), b.contentType
	default:
		enc, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		rd, ct = bytes.NewReader(enc), "application/json"
	}
	// The upstream request context carries the root router's chi route
	// context; the native router must route with a fresh one.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, (*chi.Context)(nil))
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		req.Body = http.NoBody
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("Accept", "application/json")
	if src != nil {
		req.RemoteAddr = src.RemoteAddr
		req.Host = src.Host
		for _, k := range []string{"X-Request-ID", "User-Agent", "Accept-Language"} {
			if v := src.Header.Get(k); v != "" {
				req.Header.Set(k, v)
			}
		}
		// Origin is never forwarded: the adapter applied its own cross-site policy.
	}
	for k, vs := range extraHeaders(ctx) {
		req.Header[http.CanonicalHeaderKey(k)] = vs
	}
	cred := credentialFrom(ctx)
	switch {
	case cred.bearer != "":
		req.Header.Set("Authorization", "Bearer "+cred.bearer)
	case cred.cookie != "":
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cred.cookie})
		if p, ok := auth.FromContext(ctx); ok && m.d.CSRFToken != nil && method != http.MethodGet && method != http.MethodHead {
			if tok, err := m.d.CSRFToken(ctx, p); err == nil && tok != "" {
				req.Header.Set("X-CSRF-Token", tok)
			}
		}
	}
	rec := newRecorder()
	h.ServeHTTP(rec, req)
	if rec.over {
		return nil, httpx.ErrTooLarge
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return &nativeResponse{Status: rec.status, Header: rec.h, Body: rec.buf.Bytes()}, nil
}

// rawBody sends pre-encoded bytes with an explicit content type.
type rawBody struct {
	data        []byte
	contentType string
}

// asError converts a non-2xx native response into a *nativeError.
func (r *nativeResponse) asError() error {
	if r.Status >= 200 && r.Status < 300 {
		return nil
	}
	ne := &nativeError{Status: r.Status}
	var env struct {
		Error struct {
			Code    string          `json:"code"`
			Message string          `json:"message"`
			Details json.RawMessage `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(r.Body, &env) == nil {
		ne.Code, ne.Message, ne.Details = env.Error.Code, env.Error.Message, env.Error.Details
	}
	if ne.Message == "" {
		ne.Message = http.StatusText(r.Status)
	}
	return ne
}

// jsonCall performs call and decodes a 2xx JSON response into out.
func (m *Module) jsonCall(ctx context.Context, src *http.Request, method, path string, q url.Values, body, out any) (int, error) {
	res, err := m.call(ctx, src, method, path, q, body)
	if err != nil {
		return 0, err
	}
	if err := res.asError(); err != nil {
		return res.Status, err
	}
	if out != nil && len(bytes.TrimSpace(res.Body)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(res.Body))
		dec.UseNumber()
		if err := dec.Decode(out); err != nil {
			return res.Status, fmt.Errorf("compatibility: decode native %s %s: %w", method, path, err)
		}
	}
	return res.Status, nil
}

// obj is a decoded JSON object.
type obj = map[string]any

// listPageLimit is the page size used when draining native lists.
const listPageLimit = 500

// maxListItems bounds the total number of items an upstream list returns
// (upstream returns unbounded lists; TrackCore keeps a hard cap).
const maxListItems = 100_000

// listAll drains a native {items,nextCursor} list.
func (m *Module) listAll(ctx context.Context, src *http.Request, path string, q url.Values) ([]obj, error) {
	if q == nil {
		q = url.Values{}
	}
	q = cloneValues(q)
	if q.Get("limit") == "" {
		q.Set("limit", fmt.Sprint(listPageLimit))
	}
	var out []obj
	for page := 0; ; page++ {
		var l struct {
			Items      []obj  `json:"items"`
			NextCursor string `json:"nextCursor"`
		}
		if _, err := m.jsonCall(ctx, src, http.MethodGet, path, q, nil, &l); err != nil {
			return nil, err
		}
		out = append(out, l.Items...)
		if l.NextCursor == "" || len(out) >= maxListItems {
			break
		}
		q.Set("cursor", l.NextCursor)
	}
	if len(out) > maxListItems {
		out = out[:maxListItems]
	}
	return out, nil
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// pathEscape escapes one path segment.
func pathEscape(s string) string { return url.PathEscape(strings.TrimSpace(s)) }
