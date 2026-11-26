package foundation

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/parity"
)

func serve(t *testing.T, p *auth.Principal, path string) (int, map[string]any) {
	t.Helper()
	m := New(Build{Version: "test"}, parity.FS)
	r := chi.NewRouter()
	m.Routes(r)
	req := httptest.NewRequest("GET", path, nil)
	if p != nil {
		req = req.WithContext(auth.WithPrincipal(context.Background(), p))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestParityRequiresServerAdmin(t *testing.T) {
	if code, _ := serve(t, nil, "/admin/parity"); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	admin := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleAdmin}
	if code, _ := serve(t, admin, "/admin/parity"); code != 403 {
		t.Fatalf("tenant admin: %d", code)
	}
}

func TestPinnedInventory(t *testing.T) {
	sa := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleAdmin, ServerAdmin: true}
	code, body := serve(t, sa, "/admin/parity")
	if code != 200 {
		t.Fatalf("code %d", code)
	}
	pin := body["pin"].(map[string]any)
	if pin["tag"] != "v6.17.0" || pin["commit"] != "45ae7321fe56688ca26f2f5b62e6dbb7a4737562" {
		t.Fatalf("pin: %v", pin)
	}
	counts := body["counts"].(map[string]any)
	if counts["api"].(float64) < 100 || counts["ports"].(float64) < 260 || counts["feature-matrix"].(float64) != 241 {
		t.Fatalf("counts: %v", counts)
	}
	code, file := serve(t, sa, "/admin/parity/ports")
	if code != 200 || len(file["rows"].([]any)) < 260 {
		t.Fatalf("ports file: %d", code)
	}
	if code, _ := serve(t, sa, "/admin/parity/../../etc/passwd"); code != 404 {
		t.Fatalf("traversal: %d", code)
	}
}
