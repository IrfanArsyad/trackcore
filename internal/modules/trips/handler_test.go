package trips

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	dev := h.device(t, h.ta)
	h.deliver(t, h.ta, withDevice(fixtureDay(dev).ps, dev)...)
	m := &Module{Service: h.svc}
	admin := router(m, pgtest.Admin(h.ta))
	q := url.Values{"deviceId": {dev.String()}, "from": {t0.Format(time.RFC3339)}, "to": {t0.Add(2 * time.Hour).Format(time.RFC3339)}}

	rec, body := do(t, admin, http.MethodGet, "/trips?"+q.Encode(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /trips: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Items []contracts.Trip `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 2 || list.Items[0].Distance != 12000 || body["items"] == nil {
		t.Fatalf("trips body: %s", rec.Body)
	}
	rec, _ = do(t, admin, http.MethodGet, "/stops?"+q.Encode(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"idle":true`) {
		t.Fatalf("GET /stops: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodGet, "/trips/summary?"+q.Encode(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"trips":2`) {
		t.Fatalf("GET /trips/summary: %d %s", rec.Code, rec.Body)
	}

	// validation and authorization
	rec, body = do(t, admin, http.MethodGet, "/trips?from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z", "")
	if rec.Code != http.StatusUnprocessableEntity || body["error"] == nil {
		t.Fatalf("missing deviceId: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodGet, "/trips?deviceId=nope&from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad deviceId: %d", rec.Code)
	}
	rec, _ = do(t, admin, http.MethodGet, "/stops?deviceId="+dev.String()+"&from=2026-03-02T00:00:00Z", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing to: %d", rec.Code)
	}
	rec, _ = do(t, router(m, pgtest.Admin(h.tb)), http.MethodGet, "/trips?"+q.Encode(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET: %d", rec.Code)
	}
	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	rec, _ = do(t, router(m, op), http.MethodGet, "/trips/summary?"+q.Encode(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unlinked operator: %d", rec.Code)
	}
	rec, _ = do(t, router(m, nil), http.MethodGet, "/trips?"+q.Encode(), "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}

	// recalculation
	body1 := `{"deviceId":"` + dev.String() + `","from":"2026-03-02T08:00:00Z","to":"2026-03-02T10:00:00Z"}`
	rec, body = do(t, admin, http.MethodPost, "/trips/recalculate", body1)
	if rec.Code != http.StatusOK || body["changed"] != false || body["version"] != float64(4) {
		t.Fatalf("POST /trips/recalculate: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, admin, http.MethodPost, "/trips/recalculate", `{"deviceId":"`+dev.String()+`","extra":1}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	rec, _ = do(t, admin, http.MethodPost, "/trips/recalculate", `{"deviceId":`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON: %d", rec.Code)
	}
	rec, _ = do(t, router(m, op), http.MethodPost, "/trips/recalculate", body1)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator recalculation: %d", rec.Code)
	}
}
