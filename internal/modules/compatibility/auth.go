package compatibility

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// Upstream authentication (SecurityRequestFilter / SessionResource):
//
//   - session cookie (TrackCore tc_session, issued by POST /api/session or
//     GET /api/session?token=);
//   - Authorization: Bearer <TrackCore API token> (upstream tokens are
//     opaque server-side tokens; TrackCore tokens `tct_…` are issued by
//     POST /api/session/token);
//   - Authorization: Basic base64(email:password) on every request (as
//     upstream LoginService.login(scheme, credentials)). The password is
//     verified through Authenticator.Login; the resulting session is cached
//     in memory under an HMAC of the credentials for basicTTL so that each
//     request does not create a new session row;
//   - ?token= on the /api/socket upgrade (Authenticator handles it).
//
// CSRF: upstream has no CSRF tokens. For cookie sessions on unsafe methods
// the adapter rejects cross-site browser requests (Origin not same host /
// server.publicUrl / security.allowedOrigins, or Sec-Fetch-Site:
// cross-site) and forwards the session's own CSRF token to the native API.

type reqCtx struct {
	p   *auth.Principal
	ids *idCache
}

type reqKey struct{}

func rc(ctx context.Context) *reqCtx {
	v, _ := ctx.Value(reqKey{}).(*reqCtx)
	return v
}

// errNoCredential marks requests without any credential.
var errNoCredential = errors.New("no credential")

// authenticate resolves the principal and credential of an upstream request.
func (m *Module) authenticate(r *http.Request) (*auth.Principal, credential, error) {
	if m.d.Auth == nil {
		return nil, credential{}, httpx.Unavailable("authenticator not wired")
	}
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, val, _ := strings.Cut(h, " ")
		val = strings.TrimSpace(val)
		switch strings.ToLower(scheme) {
		case "basic":
			return m.basicLogin(r, val)
		case "bearer":
			p, err := m.d.Auth.Authenticate(r)
			if err != nil {
				return nil, credential{}, err
			}
			return p, credential{bearer: val}, nil
		default:
			return nil, credential{}, httpx.ErrUnauthenticated
		}
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil, credential{}, errNoCredential
	}
	p, err := m.d.Auth.Authenticate(r)
	if err != nil {
		return nil, credential{}, err
	}
	return p, credential{cookie: c.Value}, nil
}

// basicLogin authenticates Basic credentials (cached session per credential).
func (m *Module) basicLogin(r *http.Request, val string) (*auth.Principal, credential, error) {
	raw, err := base64.StdEncoding.DecodeString(val)
	if err != nil {
		return nil, credential{}, httpx.ErrUnauthenticated
	}
	email, password, ok := strings.Cut(string(raw), ":")
	if !ok || email == "" || password == "" || len(raw) > 2048 {
		return nil, credential{}, httpx.ErrUnauthenticated
	}
	key := m.basic.key(email, password)
	if cookie, ok := m.basic.get(key, m.d.Now()); ok {
		probe := r.Clone(r.Context())
		probe.Header = r.Header.Clone()
		probe.Header.Del("Authorization")
		probe.Header.Del("Cookie")
		probe.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
		if p, err := m.d.Auth.Authenticate(probe); err == nil {
			return p, credential{cookie: cookie}, nil
		}
		m.basic.drop(key)
	}
	lr := r.Clone(r.Context())
	lr.Header = r.Header.Clone()
	lr.Header.Del("Authorization")
	lr.Header.Del("Cookie")
	rec := newRecorder()
	p, err := m.d.Auth.Login(rec, lr, email, password, "")
	if err != nil {
		return nil, credential{}, err
	}
	cookie := cookieFrom(rec.Header())
	if cookie == "" {
		return nil, credential{}, httpx.ErrUnauthenticated
	}
	m.basic.put(key, cookie, m.d.Now())
	return p, credential{cookie: cookie}, nil
}

// cookieFrom extracts the tc_session value from Set-Cookie headers.
func cookieFrom(h http.Header) string {
	for _, sc := range h.Values("Set-Cookie") {
		c, err := http.ParseSetCookie(sc)
		if err == nil && c.Name == sessionCookieName && c.Value != "" && c.MaxAge >= 0 {
			return c.Value
		}
	}
	return ""
}

func isUnsafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// originAllowed applies the cross-site policy for cookie credentials.
func (m *Module) originAllowed(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" { // non-browser clients (Traccar Manager, scripts)
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pu, err := url.Parse(m.d.Config.Server.PublicURL); err == nil && pu.Host != "" && strings.EqualFold(pu.Host, u.Host) {
		return true
	}
	for _, a := range m.d.Config.Security.AllowedOrigins {
		a = strings.TrimRight(a, "/")
		if a == "*" || strings.EqualFold(a, strings.TrimRight(origin, "/")) {
			return true
		}
		if strings.HasPrefix(a, "*.") && strings.HasSuffix(strings.ToLower(u.Hostname()), strings.ToLower(a[1:])) {
			return true
		}
	}
	return false
}

// authed wraps an upstream handler that requires authentication.
func (m *Module) authed(next func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, cred, err := m.authenticate(r)
		if err != nil {
			writeUnauthorized(w, r)
			return
		}
		if cred.cookie != "" && isUnsafe(r.Method) && !m.originAllowed(r) {
			writeUpstreamError(w, r, http.StatusForbidden, "Cross-site request rejected")
			return
		}
		next(w, m.withPrincipal(r, p, cred))
	}
}

// optional resolves the principal when present (PermitAll endpoints).
func (m *Module) optional(next func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p, cred, err := m.authenticate(r); err == nil {
			if !(cred.cookie != "" && isUnsafe(r.Method) && !m.originAllowed(r)) {
				r = m.withPrincipal(r, p, cred)
			}
		}
		next(w, r)
	}
}

func (m *Module) withPrincipal(r *http.Request, p *auth.Principal, cred credential) *http.Request {
	ctx := auth.WithPrincipal(r.Context(), p)
	ctx = withCredential(ctx, cred)
	ctx = context.WithValue(ctx, reqKey{}, &reqCtx{p: p, ids: newIDCache(m.ids, p.TenantID)})
	return r.WithContext(ctx)
}

// ---------------------------------------------------------------- basic cache

type basicEntry struct {
	cookie  string
	expires time.Time
}

type basicCache struct {
	secret []byte
	ttl    time.Duration
	max    int
	mu     sync.Mutex
	m      map[string]basicEntry
}

func newBasicCache(ttl time.Duration, max int) *basicCache {
	s := make([]byte, 32)
	_, _ = rand.Read(s)
	return &basicCache{secret: s, ttl: ttl, max: max, m: map[string]basicEntry{}}
}

func (c *basicCache) key(email, password string) string {
	h := hmac.New(sha256.New, c.secret)
	h.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	h.Write([]byte{0})
	h.Write([]byte(password))
	return string(h.Sum(nil))
}

func (c *basicCache) get(k string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || !now.Before(e.expires) {
		delete(c.m, k)
		return "", false
	}
	return e.cookie, true
}

func (c *basicCache) put(k, cookie string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= c.max {
		for kk, e := range c.m {
			if !now.Before(e.expires) || len(c.m) >= c.max {
				delete(c.m, kk)
			}
			if len(c.m) < c.max/2 {
				break
			}
		}
	}
	c.m[k] = basicEntry{cookie: cookie, expires: now.Add(c.ttl)}
}

func (c *basicCache) drop(k string) {
	c.mu.Lock()
	delete(c.m, k)
	c.mu.Unlock()
}
