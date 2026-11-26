// Package compat holds the TC-29 full-stack compatibility tests: the
// Traccar REST/WebSocket adapter wired against every real module
// (internal/app) and PostgreSQL, Traccar Client (OsmAnd) and Traccar Manager
// flows, the database importer and the differential harness against an
// isolated reference Traccar 6.17.0 (diff_test.go, TRACKCORE_TEST_DIFF=1).
package compat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/app"
	"trackcore/internal/core/config"
	"trackcore/internal/core/httpx"
	"trackcore/internal/modules/compatibility"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/testutil/pgtest"
)

const (
	adminEmail = "admin@example.test"
	adminPass  = "Very-Strong-Pass-1"
)

// stack is a running TrackCore (all modules, workers, device listeners)
// with the compatibility adapter mounted in front of it.
type stack struct {
	t      *testing.T
	app    *app.App
	cfg    config.Config
	compat *compatibility.Module
	srv    *httptest.Server
	db     *pgtest.DB
	osmand string // http://127.0.0.1:<port>
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func quietLog() *slog.Logger {
	if os.Getenv("TRACKCORE_TEST_VERBOSE") != "" {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newStack(t *testing.T) *stack {
	t.Helper()
	db := pgtest.New(t)
	cfg := config.Default()
	cfg.Database.DSN = config.Secret(db.DSN)
	cfg.Database.MigrateDSN = config.Secret(db.DSN)
	cfg.Database.AutoMigrate = false
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = freePort(t)
	cfg.Server.DataDir = t.TempDir()
	cfg.Server.EnableTraccarAPI = true
	cfg.Media.Path = filepath.Join(cfg.Server.DataDir, "media")
	cfg.Backup.Path = filepath.Join(cfg.Server.DataDir, "backups")
	cfg.Security.SecureCookies = false
	cfg.Security.Argon2Memory, cfg.Security.Argon2Time, cfg.Security.Argon2Threads = 19*1024, 1, 1
	cfg.Security.LoginMaxAttempts = 1000
	cfg.Geocoder.Enabled = false
	cfg.Notifications.SMTP.Host, cfg.Notifications.SMTP.From = "smtp.invalid", "noreply@example.test" // mail channel available (never delivered in tests)
	cfg.Outbox.PollInterval = config.Duration{Duration: 50 * time.Millisecond}
	cfg.Tracking.WSBatchInterval = config.Duration{Duration: 20 * time.Millisecond}
	cfg.Filter.Future = config.Duration{Duration: 0}
	cfg.Tracking.RetentionDays = 0 // imported 2025 history must not be purged by the retention job
	port := freePort(t)
	cfg.Protocols = map[string]config.ProtocolConfig{"osmand": {Enabled: true, Port: port, Host: "127.0.0.1"}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(context.Background(), cfg, quietLog(), foundation.Build{Version: "compat-test"})
	if err != nil {
		t.Fatal(err)
	}
	native, ok := a.Native().(http.Handler)
	if !ok {
		t.Fatal("app.Native is not an http.Handler")
	}
	mod := compatibility.New(compatibility.Deps{DB: a.DB, Auth: a.Identity.Service, CSRFToken: a.Identity.Service.CSRFToken,
		DeviceAccess: a.Devices.Service, Bus: a.Bus, Config: cfg, Version: "compat-test", KeepAlive: time.Hour})
	mod.SetNative(native)
	root := chi.NewRouter()
	root.Use(httpx.RequestIDMiddleware, httpx.ClientIPMiddleware(nil), httpx.Recoverer)
	mod.RootRoutes(root)
	root.NotFound(a.Handler.ServeHTTP)
	srv := httptest.NewServer(root)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	s := &stack{t: t, app: a, cfg: cfg, compat: mod, srv: srv, db: db, osmand: fmt.Sprintf("http://127.0.0.1:%d", port)}
	t.Cleanup(func() {
		srv.Close()
		_ = mod.Stop(context.Background())
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("app did not stop")
		}
	})
	deadline := time.Now().Add(30 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("osmand listener not ready: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := a.Identity.Service.BootstrapAdmin(context.Background(), adminEmail, "Admin", adminPass, "Tenant A"); err != nil {
		t.Fatal(err)
	}
	return s
}

// client is an upstream API client (cookie jar like Traccar Manager).
type client struct {
	t     *testing.T
	base  string
	http  *http.Client
	basic string
	token string
}

func (s *stack) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: s.t, base: s.srv.URL, http: &http.Client{Jar: jar, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %d %q: %v", r.status, r.body, err)
	}
	return v
}

func (r resp) obj(t *testing.T) map[string]any {
	t.Helper()
	m, ok := r.json(t).(map[string]any)
	if !ok {
		t.Fatalf("not an object: %s", r.body)
	}
	return m
}

func (r resp) list(t *testing.T) []map[string]any {
	t.Helper()
	l, ok := r.json(t).([]any)
	if !ok {
		t.Fatalf("not a list: %d %s", r.status, r.body)
	}
	out := make([]map[string]any, 0, len(l))
	for _, e := range l {
		m, _ := e.(map[string]any)
		out = append(out, m)
	}
	return out
}

func (c *client) do(method, path string, body any, hdr ...string) resp {
	c.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case url.Values:
		rd, ct = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	case string:
		rd, ct = strings.NewReader(b), "application/json"
	default:
		enc, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(enc), "application/json"
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if c.basic != "" {
		req.Header.Set("Authorization", c.basic)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: b}
}

func (c *client) must(status int, method, path string, body any, hdr ...string) resp {
	c.t.Helper()
	r := c.do(method, path, body, hdr...)
	if r.status != status {
		c.t.Fatalf("%s %s: %d (want %d): %s", method, path, r.status, status, r.body)
	}
	return r
}

func (c *client) login(email, password string) map[string]any {
	c.t.Helper()
	return c.must(200, "POST", "/api/session", url.Values{"email": {email}, "password": {password}}).obj(c.t)
}

// osmandQuery sends one Traccar Client (OsmAnd) query-string position.
func (s *stack) osmandQuery(method, uniqueID string, params url.Values) int {
	s.t.Helper()
	params.Set("id", uniqueID)
	var req *http.Request
	if method == http.MethodGet {
		req, _ = http.NewRequest(method, s.osmand+"/?"+params.Encode(), nil)
	} else {
		req, _ = http.NewRequest(method, s.osmand+"/", strings.NewReader(params.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// osmandJSON sends one Traccar Client 9.x JSON (background geolocation) position.
func (s *stack) osmandJSON(body string) int {
	s.t.Helper()
	res, err := http.Post(s.osmand+"/", "application/json", strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func eventually(t *testing.T, timeout time.Duration, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func num(v any) float64 {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case float64:
		return x
	}
	return 0
}
