package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/core/httpx"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestSettingsSchemaAndValidation(t *testing.T) {
	e := newEnv(t, nil)
	s := e.m.Settings
	sa := serverAdmin(e.ta)

	defs, err := s.Schema(sa)
	if err != nil || len(defs) < 30 {
		t.Fatalf("schema: %d %v", len(defs), err)
	}
	seen := map[string]bool{}
	for _, d := range defs {
		if seen[d.Key] || d.Type == "" || (d.Scope != ScopePublic && d.Scope != ScopeAdmin) {
			t.Fatalf("bad def %+v", d)
		}
		seen[d.Key] = true
	}
	for _, k := range []string{"map.defaultLatitude", "map.layers", "device.defaultAttributes", "registration", "geocoder.url", "ui.timezone", "server.announcement"} {
		if !seen[k] {
			t.Fatalf("schema misses %s", k)
		}
	}

	invalid := map[string]json.RawMessage{
		"map.defaultLatitude":      raw(`91`),
		"map.defaultZoom":          raw(`"ten"`),
		"registration":             raw(`"yes"`),
		"ui.speedUnit":             raw(`"furlongs"`),
		"ui.timezone":              raw(`"Mars/Olympus"`),
		"ui.language":              raw(`"English!"`),
		"map.tileUrl":              raw(`"javascript:alert(1)"`),
		"map.layers":               raw(`["osm", ""]`),
		"limits.deviceLimit":       raw(`1.5`),
		"device.defaultAttributes": raw(`[1,2]`),
		"server.name":              raw(`"bad\u0007name"`),
		"no.such.key":              raw(`1`),
	}
	_, err = s.Update(sa, invalid)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != "validation_failed" {
		t.Fatalf("want validation error, got %v", err)
	}
	if fields, _ := he.Details.([]httpx.FieldError); len(fields) != len(invalid) {
		t.Fatalf("want %d field errors, got %+v", len(invalid), he.Details)
	}
	// all-or-nothing: one bad key rejects the valid ones too
	if _, err := s.Update(sa, map[string]json.RawMessage{"server.name": raw(`"ok"`), "map.defaultZoom": raw(`99`)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("mixed update: %v", err)
	}
	var name string
	if ok, _ := s.Get(context.Background(), "server.name", &name); !ok || name != "TrackCore" {
		t.Fatalf("partial write leaked: %q", name)
	}
	if _, err := s.Update(sa, map[string]json.RawMessage{}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("empty update: %v", err)
	}
	big := `{"k":"` + strings.Repeat("a", 20<<10) + `"}`
	if _, err := s.Update(sa, map[string]json.RawMessage{"device.defaultAttributes": raw(big)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("oversized object accepted: %v", err)
	}
}

func TestSettingsUpdateGetAndReset(t *testing.T) {
	e := newEnv(t, nil)
	s := e.m.Settings
	sa := serverAdmin(e.ta)
	ctx := context.Background()

	var lat float64
	if ok, err := s.Get(ctx, "map.defaultLatitude", &lat); !ok || err != nil || lat != -6.2 {
		t.Fatalf("default from config: %v %v %v", lat, ok, err)
	}
	if ok, _ := s.Get(ctx, "unknown.key", &lat); ok {
		t.Fatal("unknown key reported as set")
	}
	view, err := s.Update(sa, map[string]json.RawMessage{
		"map.defaultLatitude":      raw(`-6.3`),
		"ui.timezone":              raw(`"Asia/Jakarta"`),
		"map.tileUrl":              raw(`"https://{s}.tile.example.org/{z}/{x}/{y}.png"`),
		"map.layers":               raw(`[" osm ", "satellite"]`),
		"device.defaultAttributes": raw(`{"speedLimit": 22.2}`),
		"limits.deviceLimit":       raw(`10`),
		"server.announcement":      raw(`"Maintenance\nSunday"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Values["ui.timezone"] != "Asia/Jakarta" || len(view.Overrides) != 7 {
		t.Fatalf("view: %+v", view)
	}
	// cache invalidated on write: Get sees new values immediately
	if ok, _ := s.Get(ctx, "map.defaultLatitude", &lat); !ok || lat != -6.3 {
		t.Fatalf("after update: %v", lat)
	}
	var layers []string
	_, _ = s.Get(ctx, "map.layers", &layers)
	if len(layers) != 2 || layers[0] != "osm" {
		t.Fatalf("layers not normalised: %v", layers)
	}
	var attrs map[string]any
	if ok, _ := s.Get(ctx, "device.defaultAttributes", &attrs); !ok || attrs["speedLimit"] != 22.2 {
		t.Fatalf("defaultAttributes: %v", attrs)
	}
	var limit int
	_, _ = s.Get(ctx, "limits.deviceLimit", &limit)
	if limit != 10 {
		t.Fatalf("int setting: %d", limit)
	}
	// public view excludes admin keys
	pub, err := e.m.PublicSettings(ctx)
	if err != nil || pub["map.defaultLatitude"] != -6.3 {
		t.Fatalf("public: %v %v", pub, err)
	}
	if _, leaked := pub["device.defaultAttributes"]; leaked {
		t.Fatal("admin-scope key exposed publicly")
	}
	all, _ := s.All(ctx)
	if _, ok := all["device.defaultAttributes"]; !ok {
		t.Fatal("All misses admin keys")
	}
	// null resets to default
	if _, err := s.Update(sa, map[string]json.RawMessage{"map.defaultLatitude": raw(`null`)}); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Get(ctx, "map.defaultLatitude", &lat)
	if lat != -6.2 {
		t.Fatalf("reset: %v", lat)
	}
	// external change is picked up after Invalidate (and after the TTL)
	e.db.Exec(t, `UPDATE server_settings SET value='"UTC"' WHERE key='ui.timezone'`)
	var tz string
	_, _ = s.Get(ctx, "ui.timezone", &tz)
	if tz != "Asia/Jakarta" {
		t.Fatalf("cache should still hold old value, got %s", tz)
	}
	s.Invalidate()
	_, _ = s.Get(ctx, "ui.timezone", &tz)
	if tz != "UTC" {
		t.Fatalf("after invalidate: %s", tz)
	}
	// every effective change is audited server-level with old/new values
	var n int
	var details []byte
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='settings.update' AND tenant_id IS NULL`).Scan(&n); err != nil || n != 8 {
		t.Fatalf("audit rows: %d %v", n, err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT details FROM audit_log WHERE action='settings.update' AND object_id='map.defaultLatitude' AND (details->>'reset')::bool`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	_ = json.Unmarshal(details, &d)
	if d["old"] != -6.3 || d["new"] != nil {
		t.Fatalf("audit details: %v", d)
	}
}

func TestSettingsAuthorization(t *testing.T) {
	e := newEnv(t, nil)
	s := e.m.Settings
	if _, err := s.View(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := s.View(tenantAdmin(e.ta)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin view: %v", err)
	}
	if _, err := s.Update(tenantAdmin(e.ta), map[string]json.RawMessage{"server.name": raw(`"x"`)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin update: %v", err)
	}
	if _, err := s.Schema(operator(e.ta)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("operator schema: %v", err)
	}
	ro := serverAdmin(e.ta)
	p, _ := authFrom(ro)
	p.Readonly = true
	if _, err := s.Update(ro, map[string]json.RawMessage{"server.name": raw(`"x"`)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly server admin: %v", err)
	}
}
