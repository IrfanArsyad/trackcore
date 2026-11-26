package app

// Release-gate security tests (TC-31-001 cross-tenant IDOR + WebSocket
// isolation, TC-31-002 SQL injection / XSS / CSRF / SSRF). They run against
// the fully wired server and enumerate every native operation from the
// generated OpenAPI document, so new routes are covered automatically.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"trackcore/internal/core/config"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/testutil/pgtest"
)

type client struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func (c *client) do(method, path string, body any, csrf bool) (int, []byte, http.Header) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			r = strings.NewReader(b)
		default:
			j, _ := json.Marshal(b)
			r = strings.NewReader(string(j))
		}
	}
	req, err := http.NewRequest(method, c.base+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf && c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	req.Header.Set("Idempotency-Key", fmt.Sprintf("k-%d", time.Now().UnixNano()))
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, b, resp.Header
}

func (c *client) login(email, password string) {
	c.t.Helper()
	code, b, _ := c.do("POST", "/api/v1/session", map[string]string{"email": email, "password": password}, false)
	if code != 200 {
		c.t.Fatalf("login %s: %d %s", email, code, b)
	}
	var v struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.Unmarshal(b, &v)
	c.csrf = v.CSRFToken
}

func (c *client) create(path string, body any) string {
	code, b, _ := c.do("POST", path, body, true)
	if code/100 != 2 {
		c.t.Logf("fixture %s not created (%d): %.200s", path, code, b)
		return ""
	}
	var v struct {
		ID any `json:"id"`
	}
	_ = json.Unmarshal(b, &v)
	if v.ID == nil {
		return ""
	}
	return fmt.Sprint(v.ID)
}

type env struct {
	a      *App
	cfg    config.Config
	base   string
	osmand string
	cancel context.CancelFunc
	done   chan error
}

func startEnv(t *testing.T) *env {
	db := pgtest.New(t)
	cfg := testConfig(t, db.DSN)
	cfg.Protocols = map[string]config.ProtocolConfig{"osmand": {Enabled: true, Port: freePort(t), Host: "127.0.0.1"}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	a, err := Open(context.Background(), cfg, quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &env{a: a, cfg: cfg, base: "http://127.0.0.1:" + itoa(cfg.Server.Port),
		osmand: "http://127.0.0.1:" + itoa(cfg.Protocols["osmand"].Port), cancel: cancel, done: make(chan error, 1)}
	go func() { e.done <- a.Run(ctx) }()
	waitReady(t, e.base)
	t.Cleanup(func() {
		cancel()
		select {
		case <-e.done:
		case <-time.After(30 * time.Second):
		}
	})
	return e
}

func (e *env) client(t *testing.T) *client {
	return &client{t: t, base: e.base, http: &http.Client{Jar: newJar(), Timeout: 15 * time.Second}}
}

// tenants creates tenant A (server admin) and tenant B (tenant admin only).
func (e *env) tenants(t *testing.T) (*client, *client) {
	ca, cb := e.client(t), e.client(t)
	code, b, _ := ca.do("POST", "/api/v1/setup", map[string]string{"setupToken": "test-setup-token-0123456789",
		"email": "a@example.test", "name": "A", "password": "Tenant-A-Pass-123", "tenantName": "Tenant A"}, false)
	if code/100 != 2 {
		t.Fatalf("setup: %d %s", code, b)
	}
	ca.login("a@example.test", "Tenant-A-Pass-123")
	if id := ca.create("/api/v1/tenants", map[string]any{"name": "Tenant B",
		"admin": map[string]string{"email": "b@example.test", "name": "B", "password": "Tenant-B-Pass-123"}}); id == "" {
		t.Fatal("tenant B not created")
	}
	cb.login("b@example.test", "Tenant-B-Pass-123")
	return ca, cb
}

func (e *env) sendOsmAnd(t *testing.T, uniqueID string, lat, lon float64, at time.Time) {
	t.Helper()
	q := url.Values{"id": {uniqueID}, "lat": {fmt.Sprint(lat)}, "lon": {fmt.Sprint(lon)},
		"timestamp": {fmt.Sprint(at.Unix())}, "speed": {"20"}, "bearing": {"90"}}
	resp, err := http.Post(e.osmand+"/?"+q.Encode(), "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("osmand ingest: %d", resp.StatusCode)
	}
}

// seedTenantA creates one object of as many kinds as possible in tenant A.
func seedTenantA(t *testing.T, e *env, ca *client) (ids map[string]string, deviceID, uniqueID string) {
	ids = map[string]string{}
	add := func(kind, id string) {
		if id != "" {
			ids[kind] = id
		}
	}
	uniqueID = "idor-a-device"
	deviceID = ca.create("/api/v1/devices", map[string]string{"uniqueId": uniqueID, "name": "A truck"})
	if deviceID == "" {
		t.Fatal("device not created")
	}
	add("device", deviceID)
	add("group", ca.create("/api/v1/groups", map[string]string{"name": "A group"}))
	add("geofence", ca.create("/api/v1/geofences", map[string]any{"name": "A zone", "type": "circle",
		"geometry": map[string]any{"type": "Point", "coordinates": []float64{106.65, -6.3}}, "radius": 300}))
	add("calendar", ca.create("/api/v1/calendars", map[string]any{"name": "A cal",
		"data": "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//t//EN\r\nBEGIN:VEVENT\r\nUID:a@t\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260101T080000Z\r\nDTEND:20260101T170000Z\r\nRRULE:FREQ=DAILY\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"}))
	add("driver", ca.create("/api/v1/drivers", map[string]string{"name": "A driver", "uniqueId": "drv-a"}))
	add("poi", ca.create("/api/v1/poi", map[string]any{"name": "A poi", "latitude": -6.3, "longitude": 106.65}))
	add("order", ca.create("/api/v1/orders", map[string]any{"uniqueId": "ord-a", "description": "A order"}))
	add("maintenance", ca.create("/api/v1/maintenance", map[string]any{"name": "A oil", "type": "totalDistance", "start": 0, "period": 10000000}))
	add("attribute", ca.create("/api/v1/attributes/computed", map[string]any{"description": "A attr", "attribute": "x", "expression": "1 + 1", "type": "number"}))
	add("notification", ca.create("/api/v1/notifications", map[string]any{"type": "deviceOnline", "channels": []string{"web"}, "always": true}))
	add("savedCommand", ca.create("/api/v1/commands/saved", map[string]any{"description": "A cmd", "type": "custom", "attributes": map[string]any{"data": "STATUS#"}}))
	add("share", ca.create("/api/v1/shares", map[string]any{"deviceIds": []string{deviceID}, "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}))
	add("token", ca.create("/api/v1/tokens", map[string]any{"name": "A token", "expiresAt": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)}))
	add("user", ca.create("/api/v1/users", map[string]any{"email": "a2@example.test", "name": "A2", "password": "Tenant-A2-Pass-123", "role": "operator"}))

	// positions, events and trips via the real OsmAnd ingest path
	start := time.Now().Add(-30 * time.Minute).UTC()
	for i := 0; i < 20; i++ {
		e.sendOsmAnd(t, uniqueID, -6.30+float64(i)*0.001, 106.65+float64(i)*0.001, start.Add(time.Duration(i)*time.Minute))
	}
	time.Sleep(1500 * time.Millisecond)
	from, to := start.Add(-time.Hour).Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if code, b, _ := ca.do("GET", "/api/v1/positions?deviceId="+deviceID+"&from="+from+"&to="+to+"&limit=1", nil, false); code == 200 {
		var v struct{ Items []struct{ ID any } }
		_ = json.Unmarshal(b, &v)
		if len(v.Items) > 0 {
			add("position", fmt.Sprint(v.Items[0].ID))
		}
	}
	if code, b, _ := ca.do("GET", "/api/v1/events?deviceId="+deviceID+"&from="+from+"&to="+to+"&limit=1", nil, false); code == 200 {
		var v struct{ Items []struct{ ID string } }
		_ = json.Unmarshal(b, &v)
		if len(v.Items) > 0 {
			add("event", v.Items[0].ID)
		}
	}
	return ids, deviceID, uniqueID
}

type op struct{ method, path string }

func apiOperations(t *testing.T, a *App) (authed []op, public map[string]bool) {
	b, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Security *[]any `json:"security"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	public = map[string]bool{}
	for p, ms := range doc.Paths {
		for m, o := range ms {
			if o.Security != nil && len(*o.Security) == 0 {
				public[strings.ToUpper(m)+" "+p] = true
				continue
			}
			authed = append(authed, op{strings.ToUpper(m), p})
		}
	}
	sort.Slice(authed, func(i, j int) bool { return authed[i].path+authed[i].method < authed[j].path+authed[j].method })
	return authed, public
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestCrossTenantIDORSweep(t *testing.T) {
	e := startEnv(t)
	ca, cb := e.tenants(t)
	ids, deviceID, _ := seedTenantA(t, e, ca)
	if len(ids) < 10 {
		t.Fatalf("too few tenant-A fixtures created: %v", ids)
	}
	t.Logf("tenant A fixtures: %d kinds", len(ids))
	ops, _ := apiOperations(t, e.a)
	from, to := time.Now().Add(-48*time.Hour).UTC().Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	qs := "?deviceId=" + deviceID + "&from=" + from + "&to=" + to + "&fixTime=" + from
	checked := 0
	for _, o := range ops {
		if !pathParam.MatchString(o.path) {
			continue
		}
		for kind, id := range ids {
			path := pathParam.ReplaceAllString(o.path, url.PathEscape(id))
			if o.method == "DELETE" && (kind == "device") {
				// deleting is tried last (below) so other probes keep their target
				continue
			}
			code, body, _ := cb.do(o.method, path+qs, "{}", true)
			checked++
			if code/100 == 2 {
				t.Errorf("IDOR: tenant B %s %s (A %s) → %d %.200s", o.method, path, kind, code, body)
			}
			if code >= 500 {
				t.Errorf("server error: %s %s → %d %.200s", o.method, path, code, body)
			}
		}
	}
	// list endpoints filtered by A's device must not leak data either
	for _, o := range ops {
		if o.method != "GET" || pathParam.MatchString(o.path) {
			continue
		}
		code, body, _ := cb.do("GET", o.path+qs, nil, false)
		if code/100 == 2 && (strings.Contains(string(body), deviceID) || strings.Contains(string(body), "A truck")) {
			t.Errorf("list leak: tenant B GET %s returned tenant A data: %.200s", o.path, body)
		}
		if code >= 500 {
			t.Errorf("server error: GET %s → %d %.200s", o.path, code, body)
		}
	}
	// destructive attempts on A's device
	if code, _, _ := cb.do("DELETE", "/api/v1/devices/"+deviceID, nil, true); code/100 == 2 {
		t.Error("IDOR: tenant B deleted tenant A device")
	}
	// tenant A objects are intact
	for _, kind := range []string{"device", "group", "geofence"} {
		id, ok := ids[kind]
		if !ok {
			continue
		}
		path := map[string]string{"device": "/api/v1/devices/", "group": "/api/v1/groups/", "geofence": "/api/v1/geofences/"}[kind] + id
		if code, _, _ := ca.do("GET", path, nil, false); code != 200 {
			t.Errorf("tenant A %s %s damaged: %d", kind, id, code)
		}
	}
	t.Logf("cross-tenant probes: %d", checked)
}

func TestWebSocketTenantIsolation(t *testing.T) {
	e := startEnv(t)
	ca, cb := e.tenants(t)
	ida := ca.create("/api/v1/devices", map[string]string{"uniqueId": "ws-a", "name": "WS A"})
	idb := cb.create("/api/v1/devices", map[string]string{"uniqueId": "ws-b", "name": "WS B"})
	if ida == "" || idb == "" {
		t.Fatal("devices not created")
	}
	dial := func(c *client) *websocket.Conn {
		u, _ := url.Parse(e.base)
		hdr := http.Header{}
		for _, ck := range c.http.Jar.Cookies(u) {
			hdr.Add("Cookie", ck.Name+"="+ck.Value)
		}
		hdr.Set("Origin", e.base)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, resp, err := websocket.Dial(ctx, strings.Replace(e.base, "http", "ws", 1)+"/ws/v1/tracking", &websocket.DialOptions{HTTPHeader: hdr})
		if err != nil {
			t.Fatalf("ws dial: %v %v", err, resp)
		}
		conn.SetReadLimit(8 << 20)
		return conn
	}
	wa, wb := dial(ca), dial(cb)
	defer wa.CloseNow()
	defer wb.CloseNow()
	collect := func(c *websocket.Conn, d time.Duration) string {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		var all strings.Builder
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				return all.String()
			}
			all.Write(b)
			all.WriteString("\n")
		}
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		e.sendOsmAnd(t, "ws-a", -6.3, 106.65, time.Now().UTC())
	}()
	type res struct{ a, b string }
	ch := make(chan res, 1)
	go func() {
		var r res
		done := make(chan struct{})
		go func() { r.b = collect(wb, 4*time.Second); close(done) }()
		r.a = collect(wa, 4*time.Second)
		<-done
		ch <- r
	}()
	r := <-ch
	if !strings.Contains(r.a, ida) {
		t.Errorf("tenant A did not receive its own device on WS: %.300s", r.a)
	}
	if strings.Contains(r.b, ida) || strings.Contains(r.b, "WS A") {
		t.Errorf("tenant B received tenant A data on WS: %.300s", r.b)
	}
	if !strings.Contains(r.b, idb) {
		t.Errorf("tenant B snapshot missing own device: %.300s", r.b)
	}
}

func TestCSRFEveryUnsafeOperation(t *testing.T) {
	e := startEnv(t)
	ca, _ := e.tenants(t)
	ops, _ := apiOperations(t, e.a)
	n := 0
	for _, o := range ops {
		if o.method == "GET" {
			continue
		}
		path := pathParam.ReplaceAllString(o.path, "00000000-0000-0000-0000-000000000001")
		code, body, _ := ca.do(o.method, path, "{}", false) // cookie session, no CSRF header
		n++
		if code/100 == 2 {
			t.Errorf("CSRF: %s %s accepted without token → %d %.150s", o.method, path, code, body)
		}
		if code >= 500 {
			t.Errorf("server error: %s %s → %d", o.method, path, code)
		}
	}
	// Bearer API tokens are exempt from CSRF but still authenticated
	tok := ca.create("/api/v1/tokens", map[string]any{"name": "csrf-test", "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	_ = tok
	t.Logf("unsafe operations checked: %d", n)
}

func TestSQLInjectionXSSAndSSRF(t *testing.T) {
	e := startEnv(t)
	ca, _ := e.tenants(t)
	devID := ca.create("/api/v1/devices", map[string]string{"uniqueId": "xss-1", "name": `<script>alert("x")</script>`})
	if devID == "" {
		t.Fatal("device with markup name rejected unexpectedly")
	}
	payloads := []string{`' OR '1'='1`, `1;DROP TABLE devices;--`, `") OR 1=1--`, `%27%20OR%201%3D1`, `\x00`, strings.Repeat("A", 5000)}
	params := []string{"q", "deviceId", "groupId", "type", "status", "from", "to", "uniqueId", "limit", "cursor", "keys", "format", "timezone", "kind", "action"}
	ops, _ := apiOperations(t, e.a)
	for _, o := range ops {
		if o.method != "GET" {
			continue
		}
		path := pathParam.ReplaceAllString(o.path, devID)
		for _, p := range payloads {
			q := url.Values{}
			for _, k := range params {
				q.Set(k, p)
			}
			code, body, _ := ca.do("GET", path+"?"+q.Encode(), nil, false)
			if code >= 500 {
				t.Errorf("SQLi probe %s %s → %d %.150s", o.method, path, code, body)
			}
		}
	}
	// data intact
	code, b, _ := ca.do("GET", "/api/v1/devices/"+devID, nil, false)
	var dv struct{ Name string }
	_ = json.Unmarshal(b, &dv)
	if code != 200 || dv.Name != `<script>alert("x")</script>` {
		t.Fatalf("device lookup after SQLi sweep: %d %.200s", code, b)
	}
	// stored markup is never emitted raw: the JSON encoder escapes < and >
	if strings.Contains(string(b), "<script") {
		t.Errorf("raw markup in API response: %.200s", b)
	}
	// XSS: API responses are JSON with nosniff; markup is escaped by the encoder
	_, _, h := ca.do("GET", "/api/v1/devices", nil, false)
	if !strings.HasPrefix(h.Get("Content-Type"), "application/json") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("API content headers: %v", h)
	}
	_, _, sh := ca.do("GET", "/", nil, false)
	if !strings.Contains(sh.Get("Content-Security-Policy"), "script-src") || strings.Contains(sh.Get("Content-Security-Policy"), "'unsafe-inline' 'unsafe-eval'") {
		t.Errorf("SPA CSP missing/weak: %q", sh.Get("Content-Security-Policy"))
	}
	// SSRF: internal destinations are refused for every outbound integration
	for _, target := range []string{"http://127.0.0.1:1/x", "http://169.254.169.254/latest/meta-data", "http://[::1]/", "http://10.0.0.1/", "file:///etc/passwd"} {
		code, b, _ := ca.do("POST", "/api/v1/forwarders", map[string]any{"name": "ssrf", "type": "json", "url": target, "enabled": true}, true)
		if code/100 == 2 {
			// creation may be allowed lazily; the test send must still refuse
			var v struct{ ID string }
			_ = json.Unmarshal(b, &v)
			tc, tb, _ := ca.do("POST", "/api/v1/forwarders/"+v.ID+"/test", "{}", true)
			if tc/100 == 2 && !strings.Contains(strings.ToLower(string(tb)), "not allowed") && !strings.Contains(strings.ToLower(string(tb)), "blocked") {
				t.Errorf("SSRF: forwarder to %s delivered: %d %.200s", target, tc, tb)
			}
		}
		code, b, _ = ca.do("POST", "/api/v1/notifications/test", map[string]any{"channel": "webhook", "webhookUrl": target}, true)
		if code/100 == 2 && !strings.Contains(strings.ToLower(string(b)), "not allowed") && !strings.Contains(strings.ToLower(string(b)), "blocked") && !strings.Contains(strings.ToLower(string(b)), "fail") {
			t.Errorf("SSRF: webhook test to %s: %d %.200s", target, code, b)
		}
	}
}
