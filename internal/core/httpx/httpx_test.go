package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestErrorEnvelope(t *testing.T) {
	h := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, Invalid("name", "required"))
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 422 {
		t.Fatalf("status %d", rec.Code)
	}
	var env struct {
		Error struct {
			Code, Message, RequestID string
			Details                  []FieldError
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != "validation_failed" || env.Error.RequestID == "" || env.Error.RequestID != rec.Header().Get("X-Request-ID") || env.Error.Details[0].Field != "name" {
		t.Fatalf("envelope %+v", env)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := map[error]int{
		pgx.ErrNoRows:                           404,
		errors.New("db exploded"):               500,
		ErrForbidden.WithCause(errors.New("x")): 403,
		NotFound("device"):                      404,
		ErrRateLimited:                          429,
	}
	for err, want := range cases {
		if got := AsError(err).Status; got != want {
			t.Errorf("%v → %d want %d", err, got, want)
		}
	}
	if !errors.Is(NotFound("device"), ErrNotFound) || !errors.Is(Forbidden("x"), ErrForbidden) {
		t.Fatal("errors.Is by code failed")
	}
	// internal causes must never reach the client
	rec := httptest.NewRecorder()
	WriteError(rec, httptest.NewRequest("GET", "/", nil), errors.New("password=secret"))
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatal("internal error leaked")
	}
}

func TestDecodeStrictAndLimits(t *testing.T) {
	type in struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	run := func(body, ct string, max int64) error {
		var v in
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		return Decode(httptest.NewRecorder(), r, &v, max)
	}
	if err := run(`{"name":"a","n":1}`, "application/json", 0); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]string{
		`{"name":"a","extra":1}`:   "validation_failed",
		`{"n":"x"}`:                "validation_failed",
		`{bad`:                     "bad_request",
		``:                         "bad_request",
		`{"name":"a"}{"name":"b"}`: "bad_request",
	} {
		if err := run(body, "application/json", 0); AsError(err).Code != want {
			t.Errorf("%q → %v want %s", body, err, want)
		}
	}
	if err := run(`{"name":"`+strings.Repeat("x", 100)+`"}`, "application/json", 20); AsError(err).Code != "payload_too_large" {
		t.Errorf("limit: %v", err)
	}
	if err := run(`{}`, "text/plain", 0); AsError(err).Status != 415 {
		t.Errorf("content type: %v", err)
	}
}

func TestPagination(t *testing.T) {
	r := httptest.NewRequest("GET", "/?limit=5000", nil)
	p, err := ParsePage(r, 50, 100)
	if err != nil || p.Limit != 100 || p.Offset != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	next := p.Next(101)
	if next == "" || p.Next(100) != "" {
		t.Fatal("next cursor logic")
	}
	r2 := httptest.NewRequest("GET", "/?cursor="+next, nil)
	p2, _ := ParsePage(r2, 50, 100)
	if p2.Offset != 100 {
		t.Fatalf("offset %d", p2.Offset)
	}
	for _, q := range []string{"?limit=0", "?limit=x", "?cursor=!!", "?cursor=LTE"} {
		if _, err := ParsePage(httptest.NewRequest("GET", "/"+q, nil), 50, 100); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
}

func TestTimeRange(t *testing.T) {
	ok := httptest.NewRequest("GET", "/?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00%2B07:00", nil)
	f, to, err := TimeRange(ok, 48*time.Hour)
	if err != nil || to.Location() != time.UTC || !to.After(f) {
		t.Fatalf("%v %v %v", f, to, err)
	}
	for _, q := range []string{"?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", "?from=x&to=y", "?to=2026-01-01T00:00:00Z", "?from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z"} {
		if _, _, err := TimeRange(httptest.NewRequest("GET", "/"+q, nil), 48*time.Hour); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
}

func TestClientIPTrustedProxyOnly(t *testing.T) {
	var got string
	h := ClientIPMiddleware([]string{"10.0.0.0/8"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r.Context()) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:1234"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != "203.0.113.9" {
		t.Fatalf("untrusted peer spoofed XFF: %s", got)
	}
	r.RemoteAddr = "10.1.1.1:1234"
	r.Header.Set("X-Forwarded-For", "198.51.100.7, 10.2.2.2")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != "198.51.100.7" {
		t.Fatalf("trusted proxy XFF: %s", got)
	}
}

func TestKeyedLimiter(t *testing.T) {
	l := NewKeyedLimiter(1, 2, 2, time.Minute)
	if !l.Allow("a") || !l.Allow("a") || l.Allow("a") {
		t.Fatal("burst not enforced")
	}
	if !l.Allow("b") {
		t.Fatal("independent key blocked")
	}
	if l.Allow("c") {
		t.Fatal("key exhaustion must fail closed")
	}
}

func TestRecovererAndSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("x") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("code=%d headers=%v", rec.Code, rec.Header())
	}
}
