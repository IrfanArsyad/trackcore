package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
)

// router mounts the module like the server does, with a fake authentication
// middleware selecting the principal from the X-Test-Principal header.
func router(e env) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var p *auth.Principal
			switch req.Header.Get("X-Test-Principal") {
			case "sa":
				p, _ = authFrom(serverAdmin(e.ta))
			case "admin":
				p, _ = authFrom(tenantAdmin(e.ta))
			}
			if p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Route("/api/v1", func(r chi.Router) { e.m.Routes(r) })
	return r
}

func do(t *testing.T, h http.Handler, who, method, path, body string) (*http.Response, []byte) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if who != "" {
		req.Header.Set("X-Test-Principal", who)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Result(), b
}

func TestHTTPRoutesAuthorizationAndShapes(t *testing.T) {
	reg := testRegistry(t)
	e := newEnv(t, func(d *Deps) { d.Registry = reg })
	h := router(e)

	saOnly := []struct{ method, path, body string }{
		{"GET", "/api/v1/admin/settings/schema", ""},
		{"GET", "/api/v1/admin/settings", ""},
		{"PUT", "/api/v1/admin/settings", `{"server.name":"X"}`},
		{"GET", "/api/v1/admin/modules", ""},
		{"PUT", "/api/v1/admin/modules/reports", `{"enabled":false}`},
		{"GET", "/api/v1/admin/statistics", ""},
		{"GET", "/api/v1/admin/health", ""},
		{"GET", "/api/v1/admin/backups", ""},
		{"POST", "/api/v1/admin/backups", ""},
	}
	for _, c := range saOnly {
		if res, _ := do(t, h, "", c.method, c.path, c.body); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s anonymous: %d", c.method, c.path, res.StatusCode)
		}
		if res, _ := do(t, h, "admin", c.method, c.path, c.body); res.StatusCode != http.StatusForbidden {
			t.Fatalf("%s %s tenant admin: %d", c.method, c.path, res.StatusCode)
		}
	}
	// tenant admins may read their own audit log
	if res, b := do(t, h, "admin", "GET", "/api/v1/admin/audit", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"items"`) {
		t.Fatalf("tenant admin audit: %d %s", res.StatusCode, b)
	}
	if res, _ := do(t, h, "sa", "GET", "/api/v1/admin/audit?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", ""); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("inverted audit range: %d", res.StatusCode)
	}

	res, b := do(t, h, "sa", "PUT", "/api/v1/admin/settings", `{"server.name":"Fleet HQ","ui.speedUnit":"kn"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put settings: %d %s", res.StatusCode, b)
	}
	var view SettingsView
	_ = json.Unmarshal(b, &view)
	if view.Values["server.name"] != "Fleet HQ" {
		t.Fatalf("view: %s", b)
	}
	if res, b = do(t, h, "sa", "PUT", "/api/v1/admin/settings", `{"server.name":5}`); res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(b), "server.name") {
		t.Fatalf("invalid setting: %d %s", res.StatusCode, b)
	}
	if res, _ = do(t, h, "sa", "PUT", "/api/v1/admin/settings", `not json`); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed body: %d", res.StatusCode)
	}
	if res, b = do(t, h, "sa", "PUT", "/api/v1/admin/modules/forwarding", `{"enabled":false}`); res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"restartRequired":true`) {
		t.Fatalf("disable module: %d %s", res.StatusCode, b)
	}
	if res, _ = do(t, h, "sa", "PUT", "/api/v1/admin/modules/reports", `{}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("missing enabled: %d", res.StatusCode)
	}
	if res, _ = do(t, h, "sa", "PUT", "/api/v1/admin/modules/platform", `{"enabled":false}`); res.StatusCode != http.StatusConflict {
		t.Fatalf("required module: %d", res.StatusCode)
	}

	res, b = do(t, h, "sa", "POST", "/api/v1/admin/backups", "")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create backup: %d %s", res.StatusCode, b)
	}
	var info BackupInfo
	_ = json.Unmarshal(b, &info)
	res, b = do(t, h, "sa", "GET", "/api/v1/admin/backups/"+info.Name+"/download", "")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(b), backupMagic) ||
		!strings.Contains(res.Header.Get("Content-Disposition"), info.Name) {
		t.Fatalf("download: %d %v", res.StatusCode, res.Header)
	}
	if res, _ = do(t, h, "admin", "GET", "/api/v1/admin/backups/"+info.Name+"/download", ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("tenant admin download: %d", res.StatusCode)
	}
	if res, _ = do(t, h, "sa", "GET", "/api/v1/admin/backups/..%2F..%2Fetc%2Fpasswd/download", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("traversal download: %d", res.StatusCode)
	}
	if res, _ = do(t, h, "sa", "POST", "/api/v1/admin/backups/"+info.Name+"/restore", `{"confirm":"yes"}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("restore without phrase: %d", res.StatusCode)
	}
	if res, _ = do(t, h, "sa", "DELETE", "/api/v1/admin/backups/"+info.Name, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", res.StatusCode)
	}
	if res, _ = do(t, h, "sa", "GET", "/api/v1/admin/jobs", ""); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("jobs without scheduler: %d", res.StatusCode)
	}
	if res, b = do(t, h, "sa", "GET", "/api/v1/admin/health", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"database"`) {
		t.Fatalf("health: %d %s", res.StatusCode, b)
	}
	if res, b = do(t, h, "sa", "GET", "/api/v1/admin/statistics", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"runtime"`) {
		t.Fatalf("statistics: %d %s", res.StatusCode, b)
	}
}
