package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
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

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestHTTPRoutes(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	m := &Module{Service: h.svc}
	var _ module.EnricherProvider = m
	if len(m.Enrichers()) != 1 || m.Manifest().ID != "telemetry" || m.Manifest().Dependencies[0] != "positions" {
		t.Fatal("module wiring")
	}
	adm := router(m, pgtest.Admin(h.ta))

	rec, body := do(t, adm, http.MethodGet, "/telemetry/sensors", "")
	if rec.Code != http.StatusOK || len(body["sensors"].([]any)) < 80 || body["families"] == nil || body["units"] == nil {
		t.Fatalf("sensors: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, router(m, nil), http.MethodGet, "/telemetry/sensors", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous sensors: %d", rec.Code)
	}

	// calibration CRUD over HTTP
	create := `{"deviceId":"` + dev.String() + `","sourceKey":"adc1","targetKey":"fuel","method":"table","points":[[0,0],[4,100]],"unit":"l"}`
	rec, body = do(t, adm, http.MethodPost, "/telemetry/calibrations", create)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := body["id"].(string)
	if rec, body := do(t, adm, http.MethodPost, "/telemetry/calibrations", create); rec.Code != http.StatusConflict || errCode(body) != "conflict" {
		t.Fatalf("dup: %d %s", rec.Code, rec.Body)
	}
	if rec, body := do(t, adm, http.MethodPost, "/telemetry/calibrations", `{"deviceId":"`+dev.String()+`","sourceKey":"adc1","targetKey":"adc1","method":"linear"}`); rec.Code != http.StatusUnprocessableEntity || errCode(body) != "validation_failed" {
		t.Fatalf("invalid: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, adm, http.MethodPost, "/telemetry/calibrations", `{"bogus":1}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/telemetry/calibrations?deviceId="+dev.String(), ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/telemetry/calibrations/"+id, ""); rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodGet, "/telemetry/calibrations/not-a-uuid", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
	rec, body = do(t, adm, http.MethodPut, "/telemetry/calibrations/"+id, `{"sourceKey":"adc1","targetKey":"fuel","method":"linear","factor":25}`)
	if rec.Code != http.StatusOK || body["method"] != "linear" || body["factor"] != 25.0 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	// other tenant gets 404 for every calibration route
	other := router(m, pgtest.Admin(h.tb))
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/telemetry/calibrations/" + id, ""},
		{http.MethodPut, "/telemetry/calibrations/" + id, `{"sourceKey":"adc1","targetKey":"fuel","method":"linear"}`},
		{http.MethodDelete, "/telemetry/calibrations/" + id, ""},
		{http.MethodGet, "/telemetry/calibrations?deviceId=" + dev.String(), ""},
	} {
		if rec, _ := do(t, other, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant %s %s: %d", c.method, c.path, rec.Code)
		}
	}
	viewer := user(h.ta, auth.RoleViewer)
	h.access.link(viewer.UserID, dev)
	if rec, _ := do(t, router(m, viewer), http.MethodDelete, "/telemetry/calibrations/"+id, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer delete: %d", rec.Code)
	}
	if rec, _ := do(t, adm, http.MethodDelete, "/telemetry/calibrations/"+id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}

	// series
	h.reader.put(h.ta, dev,
		contracts.Position{ID: 1, FixTime: t0, Attributes: map[string]any{"power": 12.5}},
		contracts.Position{ID: 2, FixTime: t0.Add(3 * time.Minute), Attributes: map[string]any{"power": 12.9}})
	q := url.Values{"deviceId": {dev.String()}, "keys": {"power,rssi"}, "from": {t0.Format(time.RFC3339)},
		"to": {t0.Add(4 * time.Minute).Format(time.RFC3339)}, "bucket": {"1m"}}
	rec, _ = do(t, adm, http.MethodGet, "/telemetry/series?"+q.Encode(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("series: %d %s", rec.Code, rec.Body)
	}
	var res SeriesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 || len(res.Series[0].Points) != 4 || res.Series[0].Points[1].Value != nil ||
		res.Series[0].Points[3].Value != 12.9 || res.Series[1].Points[0].Value != nil {
		t.Fatalf("series body: %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"value":null`) {
		t.Fatalf("explicit nulls missing: %s", rec.Body)
	}
	for _, bad := range []url.Values{
		{"keys": {"power"}, "from": q["from"], "to": q["to"]},                                                // no device
		{"deviceId": q["deviceId"], "keys": {"power"}, "to": q["to"]},                                        // no from
		{"deviceId": q["deviceId"], "keys": {"power"}, "from": q["from"], "to": q["to"], "bucket": {"soon"}}, // bad bucket
		{"deviceId": q["deviceId"], "from": q["from"], "to": q["to"]},                                        // no keys
	} {
		if rec, body := do(t, adm, http.MethodGet, "/telemetry/series?"+bad.Encode(), ""); rec.Code != http.StatusUnprocessableEntity || errCode(body) != "validation_failed" {
			t.Fatalf("bad series %v: %d %s", bad, rec.Code, rec.Body)
		}
	}
	if rec, _ := do(t, router(m, pgtest.Admin(h.tb)), http.MethodGet, "/telemetry/series?"+q.Encode(), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant series: %d", rec.Code)
	}
	if d, err := parseBucket("300"); err != nil || d != 5*time.Minute {
		t.Fatalf("bare seconds bucket: %v %v", d, err)
	}
}
