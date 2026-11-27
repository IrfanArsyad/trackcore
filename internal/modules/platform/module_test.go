package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
)

func TestHealthReadinessMetrics(t *testing.T) {
	m := New(Deps{Metrics: metrics.New(), Version: "test", MetricsToken: "s3cret"})
	r := chi.NewRouter()
	m.RootRoutes(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("healthz %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 503 {
		t.Fatalf("not started must be unready, got %d", rec.Code)
	}
	m.SetReady(true)
	m.AddCheck("listeners", func(context.Context) error { return nil })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 200 {
		t.Fatalf("ready %d %s", rec.Code, rec.Body)
	}
	m.AddCheck("database", func(context.Context) error { return errors.New("down") })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	var body struct {
		Ready  bool
		Checks map[string]string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 503 || body.Ready || body.Checks["database"] != "down" {
		t.Fatalf("failing check: %d %+v", rec.Code, body)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 401 {
		t.Fatalf("metrics without token: %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || len(rec.Body.String()) == 0 {
		t.Fatalf("metrics: %d", rec.Code)
	}
}

func TestMetricsAccessPolicy(t *testing.T) {
	get := func(m *Module, remote, auth string, mw ...func(http.Handler) http.Handler) int {
		r := chi.NewRouter()
		r.Use(mw...)
		m.RootRoutes(r)
		req := httptest.NewRequest("GET", "/metrics", nil)
		req.RemoteAddr = remote
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	// default: open (unchanged behaviour)
	if c := get(New(Deps{Metrics: metrics.New()}), "203.0.113.9:4000", ""); c != 200 {
		t.Fatalf("open metrics: %d", c)
	}
	// allowlist only
	m := New(Deps{Metrics: metrics.New(), MetricsAllowedCIDRs: []string{"10.0.0.0/8", "127.0.0.1", "2001:db8::/32"}})
	for remote, want := range map[string]int{"10.1.2.3:1": 200, "127.0.0.1:1": 200, "[::ffff:127.0.0.1]:1": 200,
		"[2001:db8::5]:1": 200, "192.168.1.1:1": 403, "garbage": 403} {
		if c := get(m, remote, ""); c != want {
			t.Fatalf("%s: %d want %d", remote, c, want)
		}
	}
	// X-Forwarded-For is honoured only through the trusted-proxy middleware
	proxied := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Forwarded-For", "10.9.9.9")
			next.ServeHTTP(w, r)
		})
	}
	if c := get(m, "172.16.0.2:1", "", proxied); c != 403 {
		t.Fatalf("untrusted XFF accepted: %d", c)
	}
	if c := get(m, "172.16.0.2:1", "", proxied, httpx.ClientIPMiddleware([]string{"172.16.0.0/12"})); c != 200 {
		t.Fatalf("trusted proxy XFF: %d", c)
	}
	// token and allowlist combined: both required
	both := New(Deps{Metrics: metrics.New(), MetricsToken: "s3cret", MetricsAllowedCIDRs: []string{"10.0.0.0/8"}})
	if c := get(both, "10.0.0.1:1", "Bearer s3cret"); c != 200 {
		t.Fatalf("both ok: %d", c)
	}
	if c := get(both, "10.0.0.1:1", "Bearer wrong"); c != 401 {
		t.Fatalf("bad token: %d", c)
	}
	if c := get(both, "192.0.2.1:1", "Bearer s3cret"); c != 403 {
		t.Fatalf("outside allowlist: %d", c)
	}
}
