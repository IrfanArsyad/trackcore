package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/metrics"
)

func TestHealthReadinessMetrics(t *testing.T) {
	m := New(Deps{Metrics: metrics.New(), Version: "test", MetricsToken: "s3cret"})
	r := chi.NewRouter()
	m.RootRoutes(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("healthz %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 503 {
		t.Fatalf("not started must be unready, got %d", rec.Code)
	}
	m.SetReady(true)
	m.AddCheck("listeners", func(context.Context) error { return nil })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 200 {
		t.Fatalf("ready %d %s", rec.Code, rec.Body)
	}
	m.AddCheck("database", func(context.Context) error { return errors.New("down") })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	var body struct {
		Ready  bool
		Checks map[string]string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 503 || body.Ready || body.Checks["database"] != "down" {
		t.Fatalf("failing check: %d %+v", rec.Code, body)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 401 {
		t.Fatalf("metrics without token: %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || len(rec.Body.String()) == 0 {
		t.Fatalf("metrics: %d", rec.Code)
	}
}
