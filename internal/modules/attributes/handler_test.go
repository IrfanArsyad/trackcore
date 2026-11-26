package attributes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/testutil/pgtest"
)

func router(m *Module, p *auth.Principal) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	m.Routes(r)
	return r
}

func do(t *testing.T, h http.Handler, method, target, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestHTTPRoutes(t *testing.T) {
	h := newHarness(t)
	m := &Module{Service: h.svc}
	mf := m.Manifest()
	if mf.ID != "attributes" || mf.Required || len(mf.Dependencies) != 2 || len(m.Enrichers()) != 1 || len(m.Links()) != 2 {
		t.Fatalf("manifest: %+v", mf)
	}
	adm := router(m, pgtest.Admin(h.ta))

	rec, body := do(t, adm, http.MethodPost, "/attributes/computed", `{"description":"km/h","attribute":"speedKmh","expression":"speed * 3.6","type":"number","priority":1}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := body["id"].(string)
	rec, body = do(t, adm, http.MethodPost, "/attributes/computed", `{"attribute":"x","expression":"speed >","type":"boolean"}`)
	if rec.Code != http.StatusUnprocessableEntity || body["error"].(map[string]any)["code"] != "validation_failed" {
		t.Fatalf("compile error: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, adm, http.MethodPost, "/attributes/computed", `{"attribute":"x","expression":"1","type":"number","bogus":1}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodPost, "/attributes/computed", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed: %d", rec.Code)
	}
	rec, body = do(t, adm, http.MethodGet, "/attributes/computed?limit=10", "")
	if rec.Code != http.StatusOK || len(body["items"].([]any)) != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/attributes/computed?deviceId=bad", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad deviceId: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/attributes/computed/"+id, ""); rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/attributes/computed/not-a-uuid", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
	rec, body = do(t, adm, http.MethodPut, "/attributes/computed/"+id, `{"attribute":"speedKmh","expression":"speed * 3.6 + 0.0","type":"number"}`)
	if rec.Code != http.StatusOK || body["expression"] != "speed * 3.6 + 0.0" {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}

	dev := h.device(t, h.ta, nil)
	h.pos.latest[dev] = contracts.Position{ID: 3, TenantID: h.ta, DeviceID: dev, Speed: 10, FixTime: time.Now().UTC(), Attributes: map[string]any{}}
	rec, body = do(t, adm, http.MethodPost, "/attributes/computed/test", `{"deviceId":"`+dev.String()+`","expression":"speed * 3.6","type":"number"}`)
	if rec.Code != http.StatusOK || body["result"] != 36.0 || body["type"] != "number" {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	rec, body = do(t, adm, http.MethodPost, "/attributes/computed/convert-jexl", `{"expression":"ignition ? speed > 5 : false"}`)
	if rec.Code != http.StatusOK || body["supported"] != true || body["cel"] == "" {
		t.Fatalf("convert: %d %s", rec.Code, rec.Body)
	}
	rec, body = do(t, adm, http.MethodPost, "/attributes/computed/convert-jexl", `{"expression":"var x = 1"}`)
	if rec.Code != http.StatusOK || body["supported"] != false || len(body["diagnostics"].([]any)) == 0 {
		t.Fatalf("convert unsupported: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, adm, http.MethodPost, "/attributes/computed/convert-jexl", `{"expression":""}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("convert empty: %d", rec.Code)
	}

	// unauthenticated, unlinked, cross-tenant, viewer
	anon := router(m, nil)
	if rec, _ := do(t, anon, http.MethodGet, "/attributes/computed", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon: %d", rec.Code)
	}
	op := router(m, &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator})
	if rec, _ := do(t, op, http.MethodGet, "/attributes/computed/"+id, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unlinked: %d", rec.Code)
	}
	other := router(m, pgtest.Admin(h.tb))
	if rec, _ := do(t, other, http.MethodDelete, "/attributes/computed/"+id, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete: %d", rec.Code)
	}
	viewer := router(m, &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer})
	if rec, _ := do(t, viewer, http.MethodPost, "/attributes/computed", `{"attribute":"x","expression":"1","type":"number"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodDelete, "/attributes/computed/"+id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
}
