package events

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

func get(t *testing.T, h http.Handler, target string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestHTTPRoutes(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	h.deliver(t, h.ta, contracts.Position{ID: 1, DeviceID: dev, FixTime: t0, Attributes: map[string]any{"alarm": "sos,powerCut"}})
	m := &Module{Service: h.svc}
	admin := router(m, pgtest.Admin(h.ta))
	q := url.Values{"deviceId": {dev.String()}, "from": {t0.Add(-time.Hour).Format(time.RFC3339)}, "to": {t0.Add(time.Hour).Format(time.RFC3339)}}

	rec, _ := get(t, admin, "/events?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /events: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Items []contracts.Event `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 2 || list.Items[0].Attributes["alarm"] != "sos" {
		t.Fatalf("list body: %s", rec.Body)
	}
	q2 := url.Values{"type": {"alarm"}, "from": q["from"], "to": q["to"], "limit": {"1"}}
	rec, body := get(t, admin, "/events?"+q2.Encode())
	if rec.Code != http.StatusOK || body["nextCursor"] == nil {
		t.Fatalf("paged list: %d %s", rec.Code, rec.Body)
	}
	q2.Set("cursor", body["nextCursor"].(string))
	rec, _ = get(t, admin, "/events?"+q2.Encode())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "powerCut") {
		t.Fatalf("second page: %s", rec.Body)
	}
	id := list.Items[0].ID
	rec, body = get(t, admin, "/events/"+id.String())
	if rec.Code != http.StatusOK || body["type"] != "alarm" || body["legacyId"] == nil {
		t.Fatalf("GET /events/{id}: %d %s", rec.Code, rec.Body)
	}

	// validation
	for _, target := range []string{
		"/events?from=2026-03-02T00:00:00Z",                                       // missing to
		"/events?from=2026-03-02T00:00:00Z&to=2026-03-01T00:00:00Z",               // inverted
		"/events?from=2026-01-01T00:00:00Z&to=2026-12-01T00:00:00Z",               // too long
		"/events?from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z&type=bogus",    // unknown type
		"/events?from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z&deviceId=nope", // bad id
		"/events?from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z&limit=0",       // bad limit
		"/events?from=2026-03-02T00:00:00Z&to=2026-03-03T00:00:00Z&cursor=***",    // bad cursor
	} {
		rec, body := get(t, admin, target)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: want 4xx validation, got %d %s", target, rec.Code, rec.Body)
		}
		if body["error"] == nil {
			t.Fatalf("%s: error envelope missing", target)
		}
	}
	if rec, _ := get(t, admin, "/events/not-a-uuid"); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
	if rec, _ := get(t, admin, "/events/"+uuid.NewString()); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id: %d", rec.Code)
	}

	// authorization
	if rec, _ := get(t, router(m, nil), "/events?"+q.Encode()); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	op := router(m, &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator})
	if rec, _ := get(t, op, "/events?"+q.Encode()); rec.Code != http.StatusNotFound {
		t.Fatalf("unlinked operator: %d", rec.Code)
	}
	if rec, _ := get(t, op, "/events/"+id.String()); rec.Code != http.StatusNotFound {
		t.Fatalf("unlinked operator get: %d", rec.Code)
	}
	adminB := router(m, pgtest.Admin(h.tb))
	if rec, _ := get(t, adminB, "/events?"+q.Encode()); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant list: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := get(t, adminB, "/events/"+id.String()); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant get: %d", rec.Code)
	}
}
