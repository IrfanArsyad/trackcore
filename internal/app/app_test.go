package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/testutil/pgtest"
)

func testConfig(t *testing.T, dsn string) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Database.DSN = config.Secret(dsn)
	cfg.Database.MigrateDSN = config.Secret(dsn)
	cfg.Database.AutoMigrate = false
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = freePort(t)
	cfg.Server.DataDir = t.TempDir()
	cfg.Media.Path = filepath.Join(cfg.Server.DataDir, "media")
	cfg.Backup.Path = filepath.Join(cfg.Server.DataDir, "backups")
	cfg.Security.SecureCookies = false
	cfg.Security.SetupToken.Value = "test-setup-token-0123456789"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return cfg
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

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestAssembleAndOpenAPI wires every module against a real database and
// checks that contracts/openapi.json matches the mounted routes.
func TestAssembleAndOpenAPI(t *testing.T) {
	db := pgtest.New(t)
	a, err := Open(context.Background(), testConfig(t, db.DSN), quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	order, err := a.Registry.Order()
	if err != nil || len(order) < 30 {
		t.Fatalf("module graph: %d modules, %v", len(order), err)
	}
	routes := a.RouteList()
	for _, want := range []string{"GET /api/v1/devices", "POST /api/v1/session", "GET /api/v1/tracking/snapshot",
		"GET /api/v1/history/route", "POST /api/v1/commands/send", "GET /api/v1/admin/protocols", "GET /api/v1/reports/{kind}"} {
		found := false
		for _, r := range routes {
			if r == want {
				found = true
			}
		}
		if !found {
			t.Errorf("route %s not mounted", want)
		}
	}
	b, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	_, self, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(self), "..", "..", "contracts", "openapi.json")
	want, _ := os.ReadFile(path)
	got := normalizeVersion(b)
	if os.Getenv("UPDATE_OPENAPI") != "" {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
		t.Fatalf("contracts/openapi.json is out of date; regenerate with UPDATE_OPENAPI=1 go test ./internal/app -run TestAssembleAndOpenAPI")
	}
}

func normalizeVersion(b []byte) []byte {
	return bytes.Replace(b, []byte(`"version": "test"`), []byte(`"version": "native"`), 1)
}

// TestRunLifecycle starts the full server, exercises health, setup, login,
// an authenticated call and graceful shutdown.
func TestRunLifecycle(t *testing.T) {
	db := pgtest.New(t)
	cfg := testConfig(t, db.DSN)
	a, err := Open(context.Background(), cfg, quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	base := "http://127.0.0.1:" + itoa(cfg.Server.Port)
	waitReady(t, base)

	post := func(path, body string, hdr map[string]string, c *http.Client) *http.Response {
		req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	jar := newJar()
	c := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	resp := post("/api/v1/setup", `{"setupToken":"test-setup-token-0123456789","email":"root@example.test","name":"Root","password":"Very-Strong-Pass-1","tenantName":"T"}`, nil, c)
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("setup: %d %s", resp.StatusCode, b)
	}
	resp.Body.Close()
	resp = post("/api/v1/session", `{"email":"root@example.test","password":"Very-Strong-Pass-1"}`, nil, c)
	var login struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&login)
	resp.Body.Close()
	if resp.StatusCode != 200 || login.CSRFToken == "" {
		t.Fatalf("login: %d csrf=%q", resp.StatusCode, login.CSRFToken)
	}
	resp = post("/api/v1/devices", `{"uniqueId":"app-test-1","name":"App test"}`, map[string]string{"X-CSRF-Token": login.CSRFToken}, c)
	if resp.StatusCode != 201 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("create device: %d %s", resp.StatusCode, b)
	}
	resp.Body.Close()
	r, err := c.Get(base + "/api/v1/nope")
	if err != nil || r.StatusCode != 404 || !strings.Contains(r.Header.Get("Content-Type"), "json") {
		t.Fatalf("api 404 must be JSON: %v %v", r.StatusCode, err)
	}
	r.Body.Close()
	r, _ = c.Get(base + "/fleet")
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("SPA fallback: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	r.Body.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("shutdown timed out")
	}
}

func waitReady(t *testing.T, base string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		r, err := http.Get(base + "/readyz")
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("server not ready")
}
