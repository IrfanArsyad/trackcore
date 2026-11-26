package geofences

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
	adminP := pgtest.Admin(h.ta)
	api := router(m, adminP)

	// create with upstream WKT, read back both representations
	rec, body := do(t, api, http.MethodPost, "/geofences", `{"name":"Depot","area":"CIRCLE (55.75414 37.6204, 100)","speedLimit":13.9,"attributes":{"dwellSeconds":60}}`)
	if rec.Code != http.StatusCreated || body["type"] != "circle" || body["area"] != "CIRCLE (55.75414 37.6204, 100)" {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	id := body["id"].(string)
	geom, _ := json.Marshal(body["geometry"])
	if string(geom) != `{"coordinates":[37.6204,55.75414],"type":"Point"}` {
		t.Fatalf("geometry: %s", geom)
	}
	// GeoJSON polygon create
	rec, body = do(t, api, http.MethodPost, "/geofences", `{"name":"Zone","geometry":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}}`)
	if rec.Code != http.StatusCreated || body["area"] != "POLYGON ((0.0 0.0, 0.0 1.0, 1.0 1.0, 0.0 0.0))" {
		t.Fatalf("POST polygon: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, api, http.MethodGet, "/geofences/"+id, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d", rec.Code)
	}
	// full geometry update (map editing)
	rec, body = do(t, api, http.MethodPut, "/geofences/"+id, `{"geometry":{"type":"LineString","coordinates":[[37.6,55.7],[37.7,55.8]]},"type":"corridor","width":50}`)
	if rec.Code != http.StatusOK || body["type"] != "corridor" || body["width"] != 50.0 || body["area"] != "LINESTRING (55.7 37.6, 55.8 37.7)" {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, api, http.MethodGet, "/geofences?q=zone&limit=10", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Zone"`) || strings.Contains(rec.Body.String(), "Depot") {
		t.Fatalf("list: %s", rec.Body)
	}

	// validation / error envelope
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/geofences", `{"name":"x","geometry":{"type":"Polygon","coordinates":[[[0,0],[1,1],[1,0],[0,1],[0,0]]]}}`},
		{http.MethodPost, "/geofences", `{"name":"x","area":"CIRCLE (1 2, 0)"}`},
		{http.MethodPost, "/geofences", `{"name":"x","area":"CIRCLE (1 2, 10)","bogus":1}`},
		{http.MethodPut, "/geofences/" + id, `{"width":0.5}`},
	} {
		rec, body := do(t, api, c.method, c.path, c.body)
		if rec.Code != http.StatusUnprocessableEntity || body["error"] == nil {
			t.Fatalf("%s %s %s: %d %s", c.method, c.path, c.body, rec.Code, rec.Body)
		}
	}
	rec, _ = do(t, api, http.MethodPost, "/geofences", `{"name":`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed: %d", rec.Code)
	}
	rec, _ = do(t, api, http.MethodGet, "/geofences/not-a-uuid", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}

	// visits endpoint
	dev := h.device(t, h.ta, nil)
	q := url.Values{"deviceId": {dev.String()}, "from": {t0.Add(-time.Hour).Format(time.RFC3339)}, "to": {t0.Add(time.Hour).Format(time.RFC3339)}}
	rec, _ = do(t, api, http.MethodGet, "/geofences/visits?"+q.Encode(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("visits: %d %s", rec.Code, rec.Body)
	}
	rec, _ = do(t, api, http.MethodGet, "/geofences/visits?deviceId="+dev.String(), "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("visits without range: %d", rec.Code)
	}

	// authorization through HTTP
	rec, _ = do(t, router(m, nil), http.MethodGet, "/geofences", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon: %d", rec.Code)
	}
	viewer := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer}
	rec, _ = do(t, router(m, viewer), http.MethodPost, "/geofences", `{"name":"x","area":"CIRCLE (1 2, 10)"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d", rec.Code)
	}
	rec, _ = do(t, router(m, viewer), http.MethodGet, "/geofences/"+id, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("viewer unlinked get: %d", rec.Code)
	}
	other := router(m, pgtest.Admin(h.tb))
	rec, _ = do(t, other, http.MethodGet, "/geofences/"+id, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant get: %d", rec.Code)
	}
	rec, _ = do(t, other, http.MethodDelete, "/geofences/"+id, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete: %d", rec.Code)
	}
	rec, _ = do(t, other, http.MethodGet, "/geofences/visits?"+q.Encode(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant visits: %d", rec.Code)
	}
	rec, _ = do(t, api, http.MethodDelete, "/geofences/"+id, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
}
