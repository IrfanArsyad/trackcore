package calendars

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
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

func do(t *testing.T, h http.Handler, method, target, contentType, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func jsonBody(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func TestHTTPRoutes(t *testing.T) {
	h := newHarness(t)
	m := &Module{Service: h.svc}
	if mf := m.Manifest(); mf.ID != "calendars" || mf.Required || len(mf.Dependencies) != 1 || mf.Dependencies[0] != "identity" {
		t.Fatalf("manifest: %+v", mf)
	}
	admin := router(m, pgtest.Admin(h.ta))

	rec, body := do(t, admin, http.MethodPost, "/calendars", "application/json", jsonBody(map[string]any{"name": "Shifts", "data": workHours}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := body["id"].(string)

	rec, body = do(t, admin, http.MethodPost, "/calendars", "application/json", jsonBody(map[string]any{"name": "Bad", "data": "BEGIN:VCALENDAR\r\nEND:VCALENDAR"}))
	if rec.Code != http.StatusUnprocessableEntity || errCode(body) != "validation_failed" {
		t.Fatalf("invalid create: %d %s", rec.Code, rec.Body)
	}
	rec, body = do(t, admin, http.MethodPost, "/calendars", "application/json", `{"name":"x","data":"y","bogus":1}`)
	if rec.Code != http.StatusUnprocessableEntity || errCode(body) != "validation_failed" {
		t.Fatalf("unknown field: %d %s", rec.Code, rec.Body)
	}

	rec, body = do(t, admin, http.MethodGet, "/calendars", "", "")
	if rec.Code != http.StatusOK || len(body["items"].([]any)) != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodGet, "/calendars?limit=abc", "", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad limit: %d", rec.Code)
	}
	rec, body = do(t, admin, http.MethodGet, "/calendars/"+id, "", "")
	if rec.Code != http.StatusOK || body["name"] != "Shifts" || body["data"] != workHours {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodGet, "/calendars/not-a-uuid", "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}

	rec, body = do(t, admin, http.MethodPost, "/calendars/"+id+"/check", "application/json", `{"time":"2026-06-02T08:00:00Z"}`)
	if rec.Code != http.StatusOK || body["active"] != true || len(body["periods"].([]any)) != 1 {
		t.Fatalf("check active: %d %s", rec.Code, rec.Body)
	}
	p := body["periods"].([]any)[0].(map[string]any)
	if p["start"] != "2026-06-02T07:00:00Z" || p["end"] != "2026-06-02T15:00:00Z" || p["summary"] != "Working hours" {
		t.Fatalf("period: %v", p)
	}
	rec, body = do(t, admin, http.MethodPost, "/calendars/"+id+"/check", "application/json", `{"time":"2026-06-06T08:00:00Z"}`)
	if rec.Code != http.StatusOK || body["active"] != false {
		t.Fatalf("check inactive: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodPost, "/calendars/"+id+"/check", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("check now: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodPost, "/calendars/"+id+"/check", "application/json", `{"time":"yesterday"}`)
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("check bad time: %d %s", rec.Code, rec.Body)
	}

	rec, body = do(t, admin, http.MethodPut, "/calendars/"+id, "application/json", `{"name":"Renamed"}`)
	if rec.Code != http.StatusOK || body["name"] != "Renamed" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}

	// import
	rec, body = do(t, admin, http.MethodPost, "/calendars/import?name=Imported", "text/calendar; charset=utf-8", workHours)
	if rec.Code != http.StatusCreated || body["name"] != "Imported" {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodPost, "/calendars/import", "application/json", workHours)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("import content type: %d", rec.Code)
	}
	rec, _ = do(t, admin, http.MethodPost, "/calendars/import", "text/calendar", strings.Repeat("X", MaxDataBytes+10))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("import too large: %d", rec.Code)
	}
	rec, body = do(t, admin, http.MethodPost, "/calendars/import", "text/calendar", "not a calendar")
	if rec.Code != http.StatusUnprocessableEntity || errCode(body) != "validation_failed" {
		t.Fatalf("import garbage: %d %s", rec.Code, rec.Body)
	}

	// authorization at the HTTP boundary
	anon := router(m, nil)
	if rec, _ := do(t, anon, http.MethodGet, "/calendars", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	viewer := router(m, &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer})
	if rec, _ := do(t, viewer, http.MethodPost, "/calendars", "application/json", jsonBody(map[string]any{"name": "v", "data": workHours})); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d", rec.Code)
	}
	if rec, _ := do(t, viewer, http.MethodGet, "/calendars/"+id, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unlinked viewer get: %d", rec.Code)
	}
	other := router(m, pgtest.Admin(h.tb))
	if rec, _ := do(t, other, http.MethodPost, "/calendars/"+id+"/check", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant check: %d", rec.Code)
	}
	if rec, _ := do(t, other, http.MethodDelete, "/calendars/"+id, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete: %d", rec.Code)
	}

	if rec, _ := do(t, admin, http.MethodDelete, "/calendars/"+id, "", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec, _ := do(t, admin, http.MethodGet, "/calendars/"+id, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", rec.Code)
	}
}
