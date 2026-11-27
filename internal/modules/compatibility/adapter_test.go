package compatibility

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

func TestUnitConversionsAndTimes(t *testing.T) {
	if !near(Knots(10), 19.4384) || !near(Mps(19.4384), 10) {
		t.Fatalf("knots %v mps %v", Knots(10), Mps(19.4384))
	}
	if got := FormatTime(time.Date(2026, 1, 2, 3, 4, 5, 678e6, time.FixedZone("X", 3600))); got != "2026-01-02T02:04:05.678+00:00" {
		t.Fatalf("format %s", got)
	}
	for in, want := range map[string]string{
		"2026-01-02T03:04:05Z":          "2026-01-02T03:04:05Z",
		"2026-01-02T03:04:05.123+00:00": "2026-01-02T03:04:05.123Z",
		"2026-01-02T05:04:05.000+0200":  "2026-01-02T03:04:05Z",
		"2026-01-02T03:04:05.000 00:00": "2026-01-02T03:04:05Z", // form-decoded '+'
		"1767323045000":                 "2026-01-02T03:04:05Z",
	} {
		tm, err := ParseUpstreamTime(in)
		if err != nil || tm.Format(time.RFC3339Nano) != want {
			t.Errorf("%s → %v %v", in, tm.Format(time.RFC3339Nano), err)
		}
	}
	if _, err := ParseUpstreamTime("yesterday"); err == nil {
		t.Fatal("invalid time accepted")
	}
}

func TestAuthenticationModes(t *testing.T) {
	h := newHarness(t)
	h.stdNative()
	// unauthenticated
	res, _ := h.do("GET", "/api/devices", nil, "token", "")
	if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") != "" {
		t.Fatalf("anonymous: %d %v", res.StatusCode, res.Header)
	}
	res, _ = h.do("GET", "/api/devices", nil, "token", "", "Accept", "text/html")
	if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") != `Basic realm="api"` {
		t.Fatalf("browser anonymous: %d %v", res.StatusCode, res.Header)
	}
	// wrong bearer
	if res, _ = h.do("GET", "/api/devices", nil, "token", "tct_bogus"); res.StatusCode != 401 {
		t.Fatalf("bogus token %d", res.StatusCode)
	}
	// GET /api/session without session → 404 (upstream)
	if res, _ = h.do("GET", "/api/session", nil, "token", ""); res.StatusCode != 404 {
		t.Fatalf("session probe %d", res.StatusCode)
	}
	// Basic auth: one login, then cached session
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin@example.com:secret-pass"))
	for i := 0; i < 3; i++ {
		res, b := h.do("GET", "/api/devices", nil, "token", "", "Authorization", basic)
		if res.StatusCode != 200 || len(asList(t, b)) != 1 {
			t.Fatalf("basic %d %s", res.StatusCode, b)
		}
	}
	if h.auth.logins != 1 {
		t.Fatalf("basic credentials verified %d times, want 1 (cached session)", h.auth.logins)
	}
	c := h.nat.last("GET", "/devices")
	if c.Header.Get("Authorization") != "" || !strings.Contains(c.Header.Get("Cookie"), sessionCookieName+"=sess-") {
		t.Fatalf("basic credential must be forwarded as the session cookie: %v", c.Header)
	}
	bad := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin@example.com:wrong"))
	if res, _ = h.do("GET", "/api/devices", nil, "token", "", "Authorization", bad); res.StatusCode != 401 {
		t.Fatalf("bad basic %d", res.StatusCode)
	}
	// form login → cookie session → CSRF token forwarded natively on writes
	res, _ = h.do("POST", "/api/session", "email=admin%40example.com&password=secret-pass", "token", "")
	var cookie string
	for _, ck := range res.Cookies() {
		if ck.Name == sessionCookieName {
			cookie = ck.Value
		}
	}
	if res.StatusCode != 200 || cookie == "" {
		t.Fatalf("login %d cookie %q", res.StatusCode, cookie)
	}
	res, _ = h.do("PUT", "/api/devices/10", obj{"name": "X"}, "token", "", "Cookie", sessionCookieName+"="+cookie)
	if res.StatusCode != 200 {
		t.Fatalf("cookie write %d", res.StatusCode)
	}
	if c := h.nat.last("PUT", "/devices/"); c.Header.Get("X-CSRF-Token") != "csrf-"+cookie {
		t.Fatalf("csrf not forwarded: %v", c.Header)
	}
	// cross-site cookie writes are refused before reaching the native API
	h.nat.reset()
	res, _ = h.do("PUT", "/api/devices/10", obj{"name": "X"}, "token", "", "Cookie", sessionCookieName+"="+cookie, "Origin", "https://evil.example")
	if res.StatusCode != 403 || len(h.nat.calls) != 0 {
		t.Fatalf("cross-site write %d calls %d", res.StatusCode, len(h.nat.calls))
	}
	res, _ = h.do("DELETE", "/api/devices/10", nil, "token", "", "Cookie", sessionCookieName+"="+cookie, "Sec-Fetch-Site", "cross-site")
	if res.StatusCode != 403 {
		t.Fatalf("sec-fetch cross-site %d", res.StatusCode)
	}
	// same-origin browser write allowed
	res, _ = h.do("PUT", "/api/devices/10", obj{"name": "Y"}, "token", "", "Cookie", sessionCookieName+"="+cookie, "Origin", h.srv.URL)
	if res.StatusCode != 200 {
		t.Fatalf("same-origin write %d", res.StatusCode)
	}
	// TOTP challenge as upstream
	res, _ = h.do("POST", "/api/session", "email=user%40example.com&password=user-pass", "token", "")
	if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") != "TOTP" {
		t.Fatalf("totp %d %v", res.StatusCode, res.Header)
	}
	res, _ = h.do("POST", "/api/session", "email=user%40example.com&password=user-pass&code=123456", "token", "")
	if res.StatusCode != 200 {
		t.Fatalf("totp login %d", res.StatusCode)
	}
	// logout invalidates the cookie
	res, _ = h.do("DELETE", "/api/session", nil, "token", "", "Cookie", sessionCookieName+"="+cookie)
	if res.StatusCode != 204 {
		t.Fatalf("logout %d", res.StatusCode)
	}
	if res, _ = h.do("GET", "/api/devices", nil, "token", "", "Cookie", sessionCookieName+"="+cookie); res.StatusCode != 401 {
		t.Fatalf("after logout %d", res.StatusCode)
	}
}

func TestErrorMapping(t *testing.T) {
	h := newHarness(t)
	h.stdNative()
	// unknown id: admin → 404, other users → 400 "<Type> access denied" (upstream checkPermission)
	if res, _ := h.do("GET", "/api/devices/999", nil); res.StatusCode != 404 {
		t.Fatalf("admin unknown %d", res.StatusCode)
	}
	res, b := h.do("GET", "/api/devices/999", nil, "token", userToken)
	if res.StatusCode != 400 || string(b) != "Device access denied" {
		t.Fatalf("user unknown %d %q", res.StatusCode, b)
	}
	// native denial (invisible object) maps identically
	h.nat.on(http.MethodGet, "/geofences/{id}", func(r *http.Request, _ obj) (int, any) { return 404, httpx.NotFound("geofence") })
	res, b = h.do("GET", "/api/geofences/40", nil, "token", userToken)
	if res.StatusCode != 400 || string(b) != "Geofence access denied" {
		t.Fatalf("invisible geofence %d %q", res.StatusCode, b)
	}
	// native validation → 400 text with field details
	h.nat.on(http.MethodPost, "/drivers", func(r *http.Request, _ obj) (int, any) {
		return 422, httpx.Invalid("uniqueId", "required")
	})
	res, b = h.do("POST", "/api/drivers", obj{"name": "x"})
	if res.StatusCode != 400 || !strings.Contains(string(b), "uniqueId: required") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("validation %d %q", res.StatusCode, b)
	}
	// native forbidden (read-only) → 400 like upstream SecurityException
	h.nat.on(http.MethodPost, "/orders", func(r *http.Request, _ obj) (int, any) { return 403, httpx.Forbidden("read-only account") })
	if res, b = h.do("POST", "/api/orders", obj{"uniqueId": "x"}); res.StatusCode != 400 || string(b) != "read-only account" {
		t.Fatalf("forbidden %d %q", res.StatusCode, b)
	}
	// malformed JSON
	if res, _ = h.do("POST", "/api/devices", "{bad", "Content-Type", "application/json"); res.StatusCode != 400 {
		t.Fatalf("malformed %d", res.StatusCode)
	}
	// unsupported JEXL is rejected with diagnostics, never stored
	h.nat.reset()
	res, b = h.do("POST", "/api/attributes/computed", obj{"attribute": "x", "expression": "new('java.lang.String')", "type": "string"})
	if res.StatusCode != 400 || !strings.Contains(string(b), "Unsupported JEXL expression") || exactCall(h, "POST", "/attributes/computed") {
		t.Fatalf("jexl %d %q", res.StatusCode, b)
	}
	// permissions: owner must be the first key; mixed key sets rejected
	if res, _ = h.do("POST", "/api/permissions/bulk", `[{"userId":2,"deviceId":10},{"userId":2,"groupId":20}]`, "Content-Type", "application/json"); res.StatusCode != 400 {
		t.Fatalf("mixed bulk %d", res.StatusCode)
	}
	if res, _ = h.do("POST", "/api/permissions", `{"geofenceId":40,"deviceId":10}`, "Content-Type", "application/json"); res.StatusCode != 204 {
		t.Fatalf("reverse order %d", res.StatusCode)
	}
	if in := bodyOf(t, h.nat.last("POST", "/permissions")); in["ownerType"] != "geofence" {
		t.Fatalf("order not preserved: %v", in)
	}
	// user ↔ order links (upstream tc_user_order) map to the native graph
	if res, _ = h.do("POST", "/api/permissions", `{"userId":2,"orderId":90}`, "Content-Type", "application/json"); res.StatusCode != 204 {
		t.Fatalf("user→order link %d", res.StatusCode)
	}
	if in := bodyOf(t, h.nat.last("POST", "/permissions")); in["ownerType"] != "user" || in["propertyType"] != "order" ||
		in["ownerId"] != h.uUser.String() || in["propertyId"] != h.ord.String() {
		t.Fatalf("user→order link body: %v", in)
	}
	if res, _ = h.do("GET", "/api/permissions?userId=2&deviceId=10", nil, "token", userToken); res.StatusCode != 400 {
		t.Fatalf("permissions list for non-admin %d", res.StatusCode)
	}
	// offline command queue → 202 like upstream
	if res, _ = h.do("POST", "/api/commands/send", obj{"deviceId": 10, "type": "custom", "attributes": obj{"data": "offline"}}); res.StatusCode != 202 {
		t.Fatalf("queued command %d", res.StatusCode)
	}
	// native unavailable → 503
	h.m.SetNative(nil)
	if res, _ = h.do("GET", "/api/devices", nil); res.StatusCode != 503 {
		t.Fatalf("no native %d", res.StatusCode)
	}
}

func TestListFiltersAndPrincipalForwarding(t *testing.T) {
	h := newHarness(t)
	h.stdNative()
	second := h.nat.put("/devices", 11, obj{"uniqueId": "222", "name": "Car", "status": "offline", "attributes": obj{}})
	_ = second
	_, b := h.do("GET", "/api/devices?uniqueId=222", nil)
	if l := asList(t, b); len(l) != 1 || int64Of(l[0]["id"]) != 11 {
		t.Fatalf("uniqueId filter %v", l)
	}
	_, b = h.do("GET", "/api/devices?id=10&id=999", nil)
	if l := asList(t, b); len(l) != 1 || int64Of(l[0]["id"]) != 10 {
		t.Fatalf("id filter %v", l)
	}
	// userId → native permission links of that user
	_, b = h.do("GET", "/api/devices?userId=2", nil)
	if l := asList(t, b); len(l) != 1 || int64Of(l[0]["id"]) != 10 {
		t.Fatalf("userId filter %v", l)
	}
	if c := h.nat.last("GET", "/permissions"); c.Query["ownerId"][0] != h.uUser.String() {
		t.Fatalf("%v", c.Query)
	}
	_, b = h.do("GET", "/api/devices?keyword=car&limit=1&excludeAttributes=true", nil)
	if l := asList(t, b); len(l) != 1 || l[0]["attributes"] != nil {
		t.Fatalf("keyword/limit/excludeAttributes %v", l)
	}
	if c := h.nat.last("GET", "/devices"); c.Query["q"][0] != "car" {
		t.Fatalf("keyword not forwarded %v", c.Query)
	}
	// every native call carries the caller's principal (native authorization)
	h.nat.mu.Lock()
	defer h.nat.mu.Unlock()
	for _, c := range h.nat.calls {
		if c.Principal == nil || c.Principal.UserID != h.uAdmin || c.Header.Get("Authorization") != "Bearer "+adminToken {
			t.Fatalf("call %s %s without principal/credential", c.Method, c.Path)
		}
	}
}

func TestSocketEnvelope(t *testing.T) {
	h := newHarness(t)
	h.stdNative()
	bus := eventbus.NewBus()
	t.Cleanup(bus.Close)
	h.m.d.Bus = bus
	other := uuid.New()
	h.m.d.DeviceAccess = fakeDeviceAccess{visible: map[uuid.UUID]bool{h.dev: true}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/socket?token=" + adminToken
	// unauthenticated upgrade refused
	if _, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.srv.URL, "http")+"/api/socket", nil); err == nil || res.StatusCode != 401 {
		t.Fatalf("anonymous socket: %v", err)
	}
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	read := func() map[string]json.RawMessage {
		t.Helper()
		_, b, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	snap := read()
	var ps []obj
	_ = json.Unmarshal(snap["positions"], &ps)
	if len(snap) != 1 || len(ps) != 1 || int64Of(ps[0]["deviceId"]) != 10 || !near(numOr(ps[0]["speed"], 0), Knots(10)) {
		t.Fatalf("snapshot %v", snap)
	}
	// invisible device and other tenant are filtered; visible updates arrive
	pub := func(typ string, tenant uuid.UUID, data any) {
		env, err := eventbus.New(typ, 1, tenant, time.Now(), data)
		if err != nil {
			t.Fatal(err)
		}
		bus.Publish(env)
	}
	hidden := uuid.New()
	pos := func(dev uuid.UUID, id int64) contracts.PositionCreated {
		return contracts.PositionCreated{Latest: true, Position: contracts.Position{ID: id, DeviceID: dev, Speed: 5, FixTime: time.Now().UTC(),
			ServerTime: time.Now().UTC(), DeviceTime: time.Now().UTC(), Attributes: map[string]any{}}}
	}
	pub(contracts.TopicPositionLive, h.tenant, pos(hidden, 1))
	pub(contracts.TopicPositionLive, other, pos(h.dev, 2))
	pub(contracts.TopicPositionLive, h.tenant, pos(h.dev, 3))
	m := read()
	_ = json.Unmarshal(m["positions"], &ps)
	if len(ps) != 1 || int64Of(ps[0]["id"]) != 3 || int64Of(ps[0]["deviceId"]) != 10 || !near(numOr(ps[0]["speed"], 0), Knots(5)) {
		t.Fatalf("position update %v", m)
	}
	pub(contracts.TopicEventCreated, h.tenant, contracts.Event{ID: h.evt, LegacyID: 500, DeviceID: h.dev, Type: "alarm",
		EventTime: time.Now(), Attributes: map[string]any{"alarm": "sos"}})
	m = read()
	var evs []obj
	_ = json.Unmarshal(m["events"], &evs)
	if len(evs) != 1 || int64Of(evs[0]["id"]) != 500 || evs[0]["type"] != "alarm" {
		t.Fatalf("event update %v", m)
	}
	pub(contracts.TopicDeviceStatus, h.tenant, contracts.DeviceStatusChanged{DeviceID: h.dev, Status: "offline"})
	m = read()
	var ds []obj
	_ = json.Unmarshal(m["devices"], &ds)
	if len(ds) != 1 || int64Of(ds[0]["id"]) != 10 {
		t.Fatalf("device update %v", m)
	}
	// client messages are accepted
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"logs":true}`)); err != nil {
		t.Fatal(err)
	}
	// revoked session closes the socket
	tid := h.admin.TokenID
	pub(contracts.TopicSessionRevoked, h.tenant, contracts.SessionRevoked{UserID: h.uAdmin, TokenID: &tid})
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("revocation close: %v", err)
	}
	// module stop closes remaining sockets
	conn2, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = read2(t, ctx, conn2)
	_ = h.m.Stop(ctx)
	if _, _, err := conn2.Read(ctx); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("stop close: %v", err)
	}
	res, err := http.Get(h.srv.URL + "/api/socket?token=" + adminToken)
	if err == nil && res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("socket after stop %d", res.StatusCode)
	}
}

func read2(t *testing.T, ctx context.Context, c *websocket.Conn) []byte {
	t.Helper()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type fakeDeviceAccess struct{ visible map[uuid.UUID]bool }

func (f fakeDeviceAccess) CanReadDevice(_ context.Context, _ *auth.Principal, id uuid.UUID) error {
	if f.visible[id] {
		return nil
	}
	return httpx.ErrNotFound
}
func (f fakeDeviceAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}
func (f fakeDeviceAccess) VisibleDevices(context.Context, *auth.Principal) ([]uuid.UUID, bool, error) {
	var out []uuid.UUID
	for id := range f.visible {
		out = append(out, id)
	}
	return out, false, nil
}

var _ = httptest.NewRecorder

func exactCall(h *harness, method, path string) bool {
	h.nat.mu.Lock()
	defer h.nat.mu.Unlock()
	for _, c := range h.nat.calls {
		if c.Method == method && c.Path == path {
			return true
		}
	}
	return false
}
