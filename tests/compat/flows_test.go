package compat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// TestManagerLoginFlow (TC-29-004): Traccar Manager / traccar-web session
// flow against the adapter with every real module behind it.
func TestManagerLoginFlow(t *testing.T) {
	s := newStack(t)
	c := s.client()
	// app start: server info and session probe
	srv := c.must(200, "GET", "/api/server", nil).obj(t)
	if srv["version"] != "6.17.0" || srv["newServer"] != false {
		t.Fatalf("server %v", srv)
	}
	c.must(404, "GET", "/api/session", nil)
	if r := c.do("POST", "/api/session", url.Values{"email": {adminEmail}, "password": {"wrong-password"}}); r.status != 401 {
		t.Fatalf("bad login %d", r.status)
	}
	u := c.login(adminEmail, adminPass)
	if u["administrator"] != true || u["email"] != adminEmail || num(u["id"]) < 1 {
		t.Fatalf("user %v", u)
	}
	if got := c.must(200, "GET", "/api/session", nil).obj(t); got["id"] != u["id"] {
		t.Fatalf("session user %v", got)
	}
	// device management with cookie session and no CSRF header (upstream clients)
	d := c.must(200, "POST", "/api/devices", map[string]any{"name": "Manager phone", "uniqueId": "mgr-0001", "category": "person"}).obj(t)
	id := int64(num(d["id"]))
	var legacy int64
	err := s.app.DB.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT legacy_id FROM devices WHERE unique_id='mgr-0001'`).Scan(&legacy)
	})
	if err != nil || legacy != id {
		t.Fatalf("upstream id %d must be the native legacy_id %d (%v)", id, legacy, err)
	}
	if d["status"] != "offline" && d["status"] != "unknown" || num(d["positionId"]) != 0 || num(d["groupId"]) != 0 {
		t.Fatalf("device %v", d)
	}
	g := c.must(200, "POST", "/api/groups", map[string]any{"name": "Field"}).obj(t)
	d["groupId"] = g["id"]
	d["attributes"] = map[string]any{"speedLimit": 60}
	d2 := c.must(200, "PUT", fmt.Sprintf("/api/devices/%d", id), d).obj(t)
	if d2["groupId"] != g["id"] || !near(num(d2["attributes"].(map[string]any)["speedLimit"]), 60) {
		t.Fatalf("updated device %v", d2)
	}
	// live: socket snapshot then incremental updates
	ws := strings.Replace(s.srv.URL, "http", "ws", 1) + "/api/socket"
	hdr := http.Header{}
	for _, ck := range c.http.Jar.Cookies(mustURL(s.srv.URL)) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	first := readMsg(t, ctx, conn)
	if _, ok := first["positions"]; !ok || len(first) != 1 {
		t.Fatalf("snapshot %v", first)
	}
	ts := time.Now().UTC().Truncate(time.Second)
	if st := s.osmandQuery(http.MethodGet, "mgr-0001", url.Values{"lat": {"52.52"}, "lon": {"13.405"}, "timestamp": {fmt.Sprint(ts.Unix())},
		"speed": {"12.5"}, "bearing": {"270"}, "altitude": {"34"}, "accuracy": {"4"}, "batt": {"77"}}); st != 200 {
		t.Fatalf("osmand %d", st)
	}
	gotPos, gotDev := false, false
	for !(gotPos && gotDev) {
		m := readMsg(t, ctx, conn)
		if raw, ok := m["positions"]; ok {
			var ps []map[string]any
			_ = json.Unmarshal(raw, &ps)
			if len(ps) == 1 && num(ps[0]["deviceId"]) == float64(id) {
				if !near(num(ps[0]["speed"]), 12.5) || ps[0]["fixTime"] != ts.Format("2006-01-02T15:04:05.000+00:00") {
					t.Fatalf("live position %v", ps[0])
				}
				gotPos = true
			}
		}
		if raw, ok := m["devices"]; ok {
			var ds []map[string]any
			_ = json.Unmarshal(raw, &ds)
			if len(ds) == 1 && num(ds[0]["id"]) == float64(id) {
				gotDev = true
			}
		}
	}
	// REST view of the same data
	var pos map[string]any
	eventually(t, 10*time.Second, "latest position", func() bool {
		l := c.must(200, "GET", fmt.Sprintf("/api/positions?deviceId=%d", id), nil).list(t)
		if len(l) == 1 {
			pos = l[0]
		}
		return pos != nil
	})
	if !near(num(pos["speed"]), 12.5) || !near(num(pos["course"]), 270) || num(pos["latitude"]) != 52.52 ||
		num(pos["attributes"].(map[string]any)["batteryLevel"]) != 77 {
		t.Fatalf("position %v", pos)
	}
	dev := c.must(200, "GET", fmt.Sprintf("/api/devices/%d", id), nil).obj(t)
	if dev["status"] != "online" || num(dev["positionId"]) != num(pos["id"]) {
		t.Fatalf("device after position %v (position %v)", dev, pos["id"])
	}
	// commands: catalogue and send (OsmAnd has no TCP channel → queued/failed natively, never dual dispatch)
	// OsmAnd supports only "custom", as upstream.
	types := c.must(200, "GET", fmt.Sprintf("/api/commands/types?deviceId=%d", id), nil).list(t)
	if len(types) != 1 || types[0]["type"] != "custom" {
		t.Fatalf("OsmAnd command types %v", types)
	}
	saved := c.must(200, "POST", "/api/commands", map[string]any{"description": "Ping", "type": "custom", "attributes": map[string]any{"data": "ping"}}).obj(t)
	c.must(204, "POST", "/api/permissions", fmt.Sprintf(`{"deviceId":%d,"commandId":%v}`, id, saved["id"]))
	if l := c.must(200, "GET", fmt.Sprintf("/api/commands?deviceId=%d", id), nil).list(t); len(l) != 1 || l[0]["id"] != saved["id"] {
		t.Fatalf("saved commands linked to device %v", l)
	}
	// /commands/send lists the linked commands the protocol supports (custom for OsmAnd)
	if l := c.must(200, "GET", fmt.Sprintf("/api/commands/send?deviceId=%d", id), nil).list(t); len(l) != 1 || l[0]["id"] != saved["id"] {
		t.Fatalf("sendable commands for device %v", l)
	}
	r := c.do("POST", "/api/commands/send", map[string]any{"deviceId": id, "type": "custom", "attributes": map[string]any{"data": "ping"}})
	if r.status != 200 && r.status != 202 && r.status != 400 {
		t.Fatalf("send command %d %s", r.status, r.body)
	}
	// reports in upstream units
	from := url.QueryEscape(ts.Add(-time.Hour).Format(time.RFC3339))
	to := url.QueryEscape(ts.Add(time.Hour).Format(time.RFC3339))
	route := c.must(200, "GET", fmt.Sprintf("/api/reports/route?deviceId=%d&from=%s&to=%s", id, from, to), nil, "Accept", "application/json").list(t)
	if len(route) != 1 || !near(num(route[0]["speed"]), 12.5) {
		t.Fatalf("route report %v", route)
	}
	// token login (Manager "token" mode) and logout
	tok := string(c.must(200, "POST", "/api/session/token", url.Values{}).body)
	if !strings.HasPrefix(tok, "tct_") {
		t.Fatalf("token %q", tok)
	}
	c.must(204, "DELETE", "/api/session", nil)
	c.must(401, "GET", "/api/devices", nil)
	c2 := s.client()
	if u := c2.must(200, "GET", "/api/session?token="+url.QueryEscape(tok), nil).obj(t); u["email"] != adminEmail {
		t.Fatalf("token session %v", u)
	}
	c2.must(200, "GET", "/api/devices", nil)
	// Basic authentication (scripts)
	c3 := s.client()
	c3.basic = "Basic " + base64.StdEncoding.EncodeToString([]byte(adminEmail+":"+adminPass))
	if l := c3.must(200, "GET", "/api/devices", nil).list(t); len(l) != 1 {
		t.Fatalf("basic devices %v", l)
	}
	// health
	if r := c3.do("GET", "/api/health", nil); r.status != 200 || string(r.body) != "OK" {
		t.Fatalf("health %d %q", r.status, r.body)
	}
}

func mustURL(s string) *url.URL {
	u, _ := url.Parse(s)
	return u
}

func readMsg(t *testing.T, ctx context.Context, c *websocket.Conn) map[string]json.RawMessage {
	t.Helper()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("socket message %q: %v", b, err)
		}
		if len(m) == 0 { // keepalive
			continue
		}
		return m
	}
}

// TestTraccarClientOsmAnd (TC-29-004): the request shapes of current
// Traccar Client releases (query GET, form POST, JSON body of the
// background-geolocation SDK) through the real osmand adapter, read back
// through the upstream API with upstream units.
func TestTraccarClientOsmAnd(t *testing.T) {
	s := newStack(t)
	c := s.client()
	c.login(adminEmail, adminPass)
	d := c.must(200, "POST", "/api/devices", map[string]any{"name": "Phone", "uniqueId": "860000000000001"}).obj(t)
	id := int64(num(d["id"]))
	base := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	// 1. Traccar Client Android (query string, speed in knots, timestamp in seconds)
	if st := s.osmandQuery(http.MethodGet, "860000000000001", url.Values{"lat": {"48.8566"}, "lon": {"2.3522"},
		"timestamp": {fmt.Sprint(base.Unix())}, "speed": {"5.4"}, "bearing": {"90.5"}, "altitude": {"35"}, "accuracy": {"8"},
		"batt": {"64.0"}, "charge": {"true"}}); st != 200 {
		t.Fatalf("query GET %d", st)
	}
	// 2. older clients: POST with form body, ISO timestamp
	if st := s.osmandQuery(http.MethodPost, "860000000000001", url.Values{"lat": {"48.8570"}, "lon": {"2.3530"},
		"timestamp": {base.Add(time.Minute).Format("2006-01-02T15:04:05Z")}, "speed": {"0"}, "hdop": {"1.2"}}); st != 200 {
		t.Fatalf("form POST %d", st)
	}
	// 3. Traccar Client 9.x JSON
	js := fmt.Sprintf(`{"location":{"timestamp":"%s","coords":{"latitude":48.858,"longitude":2.354,"accuracy":3.5,"speed":2.5,"heading":180,"altitude":40},
		"is_moving":true,"odometer":1500.5,"event":"motionchange","battery":{"level":0.55,"is_charging":false},"activity":{"type":"walking"}},
		"device_id":"860000000000001"}`, base.Add(2*time.Minute).Format("2006-01-02T15:04:05.000Z"))
	if st := s.osmandJSON(js); st != 200 {
		t.Fatalf("JSON %d", st)
	}
	// unknown device refused (no auto registration)
	if st := s.osmandQuery(http.MethodGet, "999999", url.Values{"lat": {"1"}, "lon": {"1"}}); st == 200 {
		t.Fatalf("unknown device accepted")
	}
	from := url.QueryEscape(base.Add(-time.Minute).Format(time.RFC3339))
	to := url.QueryEscape(base.Add(10 * time.Minute).Format(time.RFC3339))
	var ps []map[string]any
	eventually(t, 10*time.Second, "three positions", func() bool {
		ps = c.must(200, "GET", fmt.Sprintf("/api/positions?deviceId=%d&from=%s&to=%s", id, from, to), nil).list(t)
		return len(ps) == 3
	})
	q, f, j := ps[0], ps[1], ps[2]
	if q["protocol"] != "osmand" || !near(num(q["speed"]), 5.4) || !near(num(q["course"]), 90.5) || num(q["accuracy"]) != 8 ||
		q["fixTime"] != base.Format("2006-01-02T15:04:05.000+00:00") || num(q["attributes"].(map[string]any)["batteryLevel"]) != 64 {
		t.Fatalf("query position %v", q)
	}
	if !near(num(f["speed"]), 0) || num(f["attributes"].(map[string]any)["hdop"]) != 1.2 {
		t.Fatalf("form position %v", f)
	}
	// JSON speed is m/s in the SDK: upstream converts to knots (2.5 m/s = 4.8596 kn)
	if !near(num(j["speed"]), 2.5*1.94384) || num(j["latitude"]) != 48.858 || j["attributes"].(map[string]any)["motion"] != true {
		t.Fatalf("json position %v", j)
	}
	if num(j["attributes"].(map[string]any)["totalDistance"]) <= 0 || num(j["attributes"].(map[string]any)["distance"]) <= 0 {
		t.Fatalf("distance attributes %v", j["attributes"])
	}
	// exports through native history
	kml := c.must(200, "GET", fmt.Sprintf("/api/positions/kml?deviceId=%d&from=%s&to=%s", id, from, to), nil)
	if !strings.Contains(string(kml.body), "<kml") {
		t.Fatalf("kml %s", kml.body)
	}
}

// TestCrossTenantDenied: a second tenant (and an unlinked user of the same
// tenant) never sees or changes tenant A objects through the adapter.
func TestCrossTenantDenied(t *testing.T) {
	s := newStack(t)
	a := s.client()
	a.login(adminEmail, adminPass)
	d := a.must(200, "POST", "/api/devices", map[string]any{"name": "A-1", "uniqueId": "tenant-a-1"}).obj(t)
	g := a.must(200, "POST", "/api/geofences", map[string]any{"name": "A-zone", "area": "CIRCLE (10 10, 100)"}).obj(t)
	id := int64(num(d["id"]))
	// tenant B through native tenants API (server admin)
	r := a.do("GET", "/api/v1/session", nil)
	var sess struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.Unmarshal(r.body, &sess)
	a.must(201, "POST", "/api/v1/tenants", map[string]any{"name": "Tenant B", "admin": map[string]any{"email": "b@example.test",
		"name": "B", "password": "Other-Strong-Pass-2"}}, "X-CSRF-Token", sess.CSRFToken)
	b := s.client()
	b.login("b@example.test", "Other-Strong-Pass-2")
	if l := b.must(200, "GET", "/api/devices", nil).list(t); len(l) != 0 {
		t.Fatalf("tenant B sees %v", l)
	}
	b.must(404, "GET", fmt.Sprintf("/api/devices/%d", id), nil)
	b.must(404, "PUT", fmt.Sprintf("/api/devices/%d", id), map[string]any{"name": "pwned", "uniqueId": "tenant-a-1"})
	b.must(404, "DELETE", fmt.Sprintf("/api/devices/%d", id), nil)
	b.must(404, "GET", fmt.Sprintf("/api/geofences/%v", g["id"]), nil)
	if r := b.do("GET", fmt.Sprintf("/api/positions?deviceId=%d", id), nil); r.status == 200 {
		t.Fatalf("positions of foreign device: %s", r.body)
	}
	if r := b.do("POST", "/api/permissions", fmt.Sprintf(`{"deviceId":%d,"geofenceId":%v}`, id, g["id"])); r.status == 204 {
		t.Fatal("cross-tenant link accepted")
	}
	// same tenant, unlinked user: upstream "Device access denied" (400)
	a.must(200, "POST", "/api/users", map[string]any{"name": "Op", "email": "op@example.test", "password": "Operator-Pass-3"})
	o := s.client()
	o.login("op@example.test", "Operator-Pass-3")
	if l := o.must(200, "GET", "/api/devices", nil).list(t); len(l) != 0 {
		t.Fatalf("unlinked user sees %v", l)
	}
	if r := o.must(400, "GET", fmt.Sprintf("/api/devices/%d", id), nil); string(r.body) != "Device access denied" {
		t.Fatalf("denial body %q", r.body)
	}
	// linking the device makes it visible (native permission graph)
	users := a.must(200, "GET", "/api/users", nil).list(t)
	var opID any
	for _, u := range users {
		if u["email"] == "op@example.test" {
			opID = u["id"]
		}
	}
	a.must(204, "POST", "/api/permissions", fmt.Sprintf(`{"userId":%v,"deviceId":%d}`, opID, id))
	if l := o.must(200, "GET", "/api/devices", nil).list(t); len(l) != 1 || num(l[0]["id"]) != float64(id) {
		t.Fatalf("linked user sees %v", l)
	}
	if l := a.must(200, "GET", fmt.Sprintf("/api/devices?userId=%v", opID), nil).list(t); len(l) != 1 {
		t.Fatalf("admin view of user devices %v", l)
	}
	// a socket of tenant B never receives tenant A updates
	ws := strings.Replace(s.srv.URL, "http", "ws", 1) + "/api/socket"
	hdr := http.Header{}
	for _, ck := range b.http.Jar.Cookies(mustURL(s.srv.URL)) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	_ = readMsg(t, ctx, conn) // snapshot
	s.osmandQuery(http.MethodGet, "tenant-a-1", url.Values{"lat": {"10"}, "lon": {"10"}, "timestamp": {fmt.Sprint(time.Now().Unix())}})
	for {
		_, msg, err := conn.Read(ctx)
		if err != nil {
			break // timeout: nothing leaked
		}
		if string(msg) != "{}" {
			t.Fatalf("tenant B received %s", msg)
		}
	}
	// cross-origin cookie WebSocket refused
	hdr.Set("Origin", "https://evil.example")
	if _, res, err := websocket.Dial(context.Background(), ws, &websocket.DialOptions{HTTPHeader: hdr}); err == nil || res.StatusCode != 403 {
		t.Fatalf("cross-origin socket accepted")
	}
}
