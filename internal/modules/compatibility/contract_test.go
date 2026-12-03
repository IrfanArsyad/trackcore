package compatibility

import (
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// stdNative installs the non-CRUD native endpoints used by the adapter.
func (h *harness) stdNative() {
	n := h.nat
	pos := func(id int64) obj {
		return obj{"id": id, "deviceId": h.dev.String(), "protocol": "osmand", "serverTime": "2026-01-02T03:04:06Z",
			"deviceTime": "2026-01-02T03:04:05Z", "fixTime": "2026-01-02T03:04:05.123Z", "valid": true, "latitude": 52.1,
			"longitude": 13.4, "altitude": 30.0, "speed": 10.0, "course": 90.0, "accuracy": 5.0, "address": nil,
			"attributes": obj{"batteryLevel": 80}, "distance": 12.5, "totalDistance": 1000.0, "geofenceIds": []any{h.geo.String()}}
	}
	n.on(http.MethodGet, "/positions", func(r *http.Request, _ obj) (int, any) {
		return 200, httpx.NewList([]obj{pos(7001)}, "")
	})
	n.on(http.MethodGet, "/positions/{id}", func(r *http.Request, _ obj) (int, any) { return 200, pos(7001) })
	n.on(http.MethodDelete, "/positions", func(r *http.Request, _ obj) (int, any) { return 204, nil })
	n.on(http.MethodPut, "/positions/accumulators/{id}", func(r *http.Request, _ obj) (int, any) { return 204, nil })
	n.on(http.MethodGet, "/history/export", func(r *http.Request, _ obj) (int, any) {
		return 200, rawBody{data: []byte("<kml/>"), contentType: "application/vnd.google-earth.kml+xml"}
	})
	n.on(http.MethodGet, "/events/{id}", func(r *http.Request, _ obj) (int, any) {
		return 200, obj{"id": h.evt.String(), "legacyId": 500, "deviceId": h.dev.String(), "type": "geofenceEnter",
			"eventTime": "2026-01-02T03:04:05Z", "positionId": 7001, "geofenceId": h.geo.String(), "attributes": obj{}}
	})
	n.on(http.MethodGet, "/commands/types", func(r *http.Request, _ obj) (int, any) {
		return 200, httpx.NewList([]obj{{"type": "custom", "attributes": []any{}}, {"type": "engineStop"}}, "")
	})
	n.on(http.MethodPost, "/commands/send", func(r *http.Request, b obj) (int, any) {
		if r.Header.Get("Idempotency-Key") == "" {
			return 400, httpx.BadRequest("Idempotency-Key required")
		}
		st := "dispatched"
		if strOf(mapOf(b["attributes"])["data"]) == "offline" {
			return 201, obj{"id": uuid.NewString(), "type": "custom", "state": "authorized", "queuedOffline": true, "attributes": b["attributes"]}
		}
		return 201, obj{"id": uuid.NewString(), "type": b["type"], "state": st, "attributes": b["attributes"]}
	})
	n.on(http.MethodGet, "/notifications/types", func(r *http.Request, _ obj) (int, any) {
		return 200, httpx.NewList([]string{"geofenceEnter", "alarm"}, "")
	})
	n.on(http.MethodGet, "/notifications/channels", func(r *http.Request, _ obj) (int, any) {
		return 200, httpx.NewList([]obj{{"channel": "web"}, {"channel": "mail"}}, "")
	})
	n.on(http.MethodPost, "/notifications/test", func(r *http.Request, _ obj) (int, any) { return 204, nil })
	n.on(http.MethodPost, "/shares", func(r *http.Request, _ obj) (int, any) {
		return 201, obj{"id": "77777777-7777-4777-8777-777777777777", "token": "share-token-1"}
	})
	n.on(http.MethodPost, "/attributes/computed/convert-jexl", func(r *http.Request, b obj) (int, any) {
		e := strOf(b["expression"])
		if strings.Contains(e, "new(") {
			return 200, obj{"cel": "", "supported": false, "diagnostics": []obj{{"severity": "error", "message": "object construction", "position": 0}}}
		}
		return 200, obj{"cel": strings.ReplaceAll(e, "speed", "attributes.speed"), "supported": true, "diagnostics": []obj{}}
	})
	n.on(http.MethodPost, "/attributes/computed/test", func(r *http.Request, b obj) (int, any) {
		return 200, obj{"result": true, "type": "boolean"}
	})
	n.on(http.MethodGet, "/permissions", func(r *http.Request, _ obj) (int, any) {
		if r.URL.Query().Get("ownerType") == "user" && r.URL.Query().Get("propertyType") == "device" {
			return 200, httpx.NewList([]obj{{"ownerType": "user", "ownerId": h.uUser.String(), "propertyType": "device", "propertyId": h.dev.String()}}, "")
		}
		return 200, httpx.NewList([]obj{}, "")
	})
	for _, p := range []string{"/permissions", "/permissions/bulk"} {
		n.on(http.MethodPost, p, func(r *http.Request, _ obj) (int, any) { return 204, nil })
		n.on(http.MethodDelete, p, func(r *http.Request, _ obj) (int, any) { return 204, nil })
	}
	n.on(http.MethodGet, "/server/info", func(r *http.Request, _ obj) (int, any) {
		return 200, obj{"version": "1.2.3", "setupRequired": false, "registration": true, "oidcEnabled": false, "oidcForce": false,
			"map": obj{"defaultLatitude": -6.2, "defaultLongitude": 106.8, "defaultZoom": 11, "tileUrl": "https://tile/{z}/{x}/{y}.png"}}
	})
	n.on(http.MethodGet, "/admin/settings", func(r *http.Request, _ obj) (int, any) {
		return 200, obj{"values": obj{"server.announcement": "hello", "ui.speedUnit": "kn"}}
	})
	n.on(http.MethodPut, "/admin/settings", func(r *http.Request, _ obj) (int, any) { return 200, obj{} })
	n.on(http.MethodGet, "/location/geocode", func(r *http.Request, _ obj) (int, any) {
		return 200, obj{"address": "Main Street 1"}
	})
	n.on(http.MethodGet, "/account", func(r *http.Request, _ obj) (int, any) {
		uid := h.uAdmin
		if c := r.Context(); c != nil {
			if p := rc(c); p != nil {
				uid = p.p.UserID
			}
		}
		for _, coll := range []uuid.UUID{uid} {
			if o := h.nat.get("/users", coll); o != nil {
				return 200, o
			}
		}
		return 404, httpx.NotFound("user")
	})
	n.on(http.MethodPost, "/tokens", func(r *http.Request, _ obj) (int, any) { return 201, obj{"id": uuid.NewString(), "token": "tct_new"} })
	n.on(http.MethodDelete, "/tokens/{id}", func(r *http.Request, _ obj) (int, any) { return 204, nil })
	n.on(http.MethodPost, "/account/totp", func(r *http.Request, _ obj) (int, any) { return 200, obj{"secret": "JBSWY3DPEHPK3PXP"} })
	n.on(http.MethodPost, "/register", func(r *http.Request, b obj) (int, any) {
		return 201, obj{"user": obj{"legacyId": 3, "name": b["name"], "email": b["email"], "deviceLimit": -1, "userLimit": 0}}
	})
	n.on(http.MethodPost, "/password/reset", func(r *http.Request, _ obj) (int, any) { return 202, obj{} })
	n.on(http.MethodPost, "/password/update", func(r *http.Request, _ obj) (int, any) { return 204, nil })
	n.on(http.MethodGet, "/reports/{kind}", func(r *http.Request, _ obj) (int, any) {
		if r.URL.Query().Get("format") == "xlsx" {
			return 200, rawBody{data: []byte("PK"), contentType: xlsxType}
		}
		d := h.dev.String()
		items := map[string][]obj{
			"route":  {pos(7001)},
			"events": {{"legacyId": 500, "deviceId": d, "type": "alarm", "eventTime": "2026-01-02T03:04:05Z", "positionId": 7001, "attributes": obj{"alarm": "sos"}}},
			"trips": {{"deviceId": d, "deviceName": "Truck", "startTime": "2026-01-02T03:00:00Z", "endTime": "2026-01-02T04:00:00Z",
				"distance": 1000.0, "averageSpeed": 10.0, "maxSpeed": 20.0, "duration": 3600, "startLat": 1.0, "startLon": 2.0, "endLat": 3.0, "endLon": 4.0}},
			"stops": {{"deviceId": d, "deviceName": "Truck", "startTime": "2026-01-02T03:00:00Z", "endTime": "2026-01-02T03:10:00Z",
				"duration": 600, "engineHours": 60, "latitude": 1.0, "longitude": 2.0, "positionId": 7001}},
			"summary": {{"deviceId": d, "deviceName": "Truck", "distance": 1000.0, "averageSpeed": 10.0, "maxSpeed": 20.0, "engineHours": 3600,
				"startTime": "2026-01-02T00:00:00Z", "endTime": "2026-01-03T00:00:00Z"}},
			"geofences": {{"deviceId": d, "deviceName": "Truck", "geofenceId": h.geo.String(), "startTime": "2026-01-02T03:00:00Z", "endTime": "2026-01-02T03:10:00Z"}},
			"combined":  {{"deviceId": d, "deviceName": "Truck", "route": [][2]float64{{13.4, 52.1}}, "events": []obj{}, "positions": []obj{pos(7001)}}},
		}
		return 200, obj{"kind": "x", "items": items[chiParam(r, "kind")]}
	})
	n.on(http.MethodGet, "/admin/statistics", func(r *http.Request, _ obj) (int, any) {
		return 200, obj{"days": []obj{{"day": "2026-01-02", "activeDevices": 3, "messagesStored": 42, "protocols": obj{"osmand": 42}}}}
	})
	n.on(http.MethodGet, "/admin/audit", func(r *http.Request, _ obj) (int, any) {
		return 200, httpx.NewList([]obj{{"id": 9, "occurredAt": "2026-01-02T03:04:05Z", "actorId": h.uAdmin.String(), "actorEmail": "admin@example.com",
			"action": "device.create", "objectType": "device", "objectId": h.dev.String(), "ip": "10.0.0.1"}}, "")
	})
}

func chiParam(r *http.Request, name string) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if name == "kind" && len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

type contractCase struct {
	op     string
	method string
	path   string
	body   any
	hdr    []string
	status int
	check  func(t *testing.T, h *harness, b []byte)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// TestUpstreamContract exercises every supported upstream operation
// (parity/upstream/api.csv; COVERAGE.csv rows reference these subtests)
// against a fake native API and asserts the request translation (legacy
// ids → UUIDs, units, field names) and the upstream response shape.
func TestUpstreamContract(t *testing.T) {
	h := newHarness(t)
	h.stdNative()
	cases := contractCases()
	seen := map[string]bool{}
	for _, c := range cases {
		c := c
		seen[c.op] = true
		t.Run(c.op, func(t *testing.T) {
			parent := h.t
			h.t = t
			defer func() { h.t = parent }()
			res, b := h.do(c.method, c.path, c.body, c.hdr...)
			if res.StatusCode != c.status {
				t.Fatalf("%s %s: status %d, want %d: %s", c.method, c.path, res.StatusCode, c.status, b)
			}
			if c.check != nil {
				c.check(t, h, b)
			}
		})
		// restore fixtures mutated by deletes
		h.reseed()
	}
	if len(seen) != len(cases) {
		t.Fatalf("duplicate contract operations")
	}
}

// reseed restores fixtures deleted by a case.
func (h *harness) reseed() {
	for coll, id := range map[string]uuid.UUID{"/devices": h.dev, "/groups": h.grp, "/calendars": h.cal, "/geofences": h.geo,
		"/drivers": h.drv, "/maintenance": h.mnt, "/commands/saved": h.cmd, "/notifications": h.ntf, "/orders": h.ord,
		"/attributes/computed": h.attr, "/users": h.uUser} {
		if h.nat.get(coll, id) == nil {
			h.t.Logf("reseed %s", coll)
			legacy := map[string]int64{"/devices": 10, "/groups": 20, "/calendars": 30, "/geofences": 40, "/drivers": 50, "/maintenance": 60,
				"/commands/saved": 70, "/notifications": 80, "/orders": 90, "/attributes/computed": 95, "/users": 2}[coll]
			h.nat.put(coll, legacy, obj{"id": id.String(), "name": "restored", "attributes": obj{}})
		}
	}
	h.nat.reset()
}

// contractCases lists one case per supported upstream operation.
func contractCases() []contractCase {
	return []contractCase{
		// ---- share (native public shares)
		{op: "postShareDevice", method: "POST", path: "/api/share/device", body: "deviceId=10&expiration=2030-01-01T00%3A00%3A00.000Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "share-token-1" {
					t.Fatalf("token %q", b)
				}
				in := bodyOf(t, h.nat.last("POST", "/shares"))
				ids, _ := in["deviceIds"].([]any)
				if len(ids) != 1 || ids[0] != h.dev.String() || in["expiresAt"] != "2030-01-01T00:00:00Z" || in["groupIds"] != nil {
					t.Fatalf("native share %v", in)
				}
			}},
		{op: "postShareGroup", method: "POST", path: "/api/share/group", body: "groupId=20", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				in := bodyOf(t, h.nat.last("POST", "/shares"))
				ids, _ := in["groupIds"].([]any)
				if string(b) != "share-token-1" || len(ids) != 1 || ids[0] != h.grp.String() || in["expiresAt"] != nil {
					t.Fatalf("token %q, native share %v", b, in)
				}
			}},
		// ---- session
		{op: "postSession", method: "POST", path: "/api/session", body: "email=admin%40example.com&password=secret-pass", hdr: []string{"token", ""}, status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				u := asObj(t, b)
				if int64Of(u["id"]) != 1 || u["administrator"] != true || u["email"] != "admin@example.com" || u["map"] != "osm" {
					t.Fatalf("user %v", u)
				}
				if mapOf(u["attributes"])["speedUnit"] != "kn" || int64Of(u["zoom"]) != 12 {
					t.Fatalf("preferences not mapped: %v", u)
				}
			}},
		{op: "getSession", method: "GET", path: "/api/session?token=" + adminToken, hdr: []string{"token", ""}, status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if int64Of(asObj(t, b)["id"]) != 1 {
					t.Fatal(string(b))
				}
			}},
		{op: "deleteSession", method: "DELETE", path: "/api/session", status: 204},
		{op: "postSessionToken", method: "POST", path: "/api/session/token", body: "expiration=2030-01-01T00%3A00%3A00.000%2B00%3A00", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "tct_new" {
					t.Fatalf("token %q", b)
				}
				if in := bodyOf(t, h.nat.last("POST", "/tokens")); !strings.HasPrefix(strOf(in["expiresAt"]), "2030-01-01T00:00:00") {
					t.Fatalf("expiresAt %v", in)
				}
			}},
		{op: "postSessionTokenRevoke", method: "POST", path: "/api/session/token/revoke", body: "token=" + adminToken, status: 204,
			check: func(t *testing.T, h *harness, b []byte) {
				if c := h.nat.last("DELETE", "/tokens/"); c == nil || c.Path != "/tokens/"+h.admin.TokenID.String() {
					t.Fatalf("revoke call %+v", c)
				}
			}},
		{op: "getSessionOpenidAuth", method: "GET", path: "/api/session/openid/auth", status: 303},
		{op: "getSessionOpenidCallback", method: "GET", path: "/api/session/openid/callback?code=x&state=y", status: 303},
		// ---- server
		{op: "getServer", method: "GET", path: "/api/server", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			s := asObj(t, b)
			if s["version"] != UpstreamVersion || s["registration"] != true || s["announcement"] != "hello" || !near(numOr(s["latitude"], 0), -6.2) {
				t.Fatalf("server %v", s)
			}
		}},
		{op: "putServer", method: "PUT", path: "/api/server", body: obj{"announcement": "maintenance", "zoom": 9}, status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				in := bodyOf(t, h.nat.last("PUT", "/admin/settings"))
				if in["server.announcement"] != "maintenance" || int64Of(in["map.defaultZoom"]) != 9 {
					t.Fatalf("settings %v", in)
				}
			}},
		{op: "getServerGeocode", method: "GET", path: "/api/server/geocode?latitude=52.1&longitude=13.4", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "Main Street 1" {
					t.Fatal(string(b))
				}
				if c := h.nat.last("GET", "/location/geocode"); c.Query["lat"][0] != "52.1" {
					t.Fatalf("%v", c.Query)
				}
			}},
		{op: "getServerTimezones", method: "GET", path: "/api/server/timezones", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l, _ := decodeJSON(t, b).([]any); len(l) < 300 {
				t.Fatalf("zones %d", len(l))
			}
		}},
		{op: "getHealth", method: "GET", path: "/api/health", status: 500}, // no database wired in unit tests
		// ---- users
		{op: "getUsers", method: "GET", path: "/api/users", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l := asList(t, b); len(l) != 2 || int64Of(l[0]["id"]) != 1 || int64Of(l[1]["id"]) != 2 {
				t.Fatalf("%v", l)
			}
		}},
		{op: "postUsers", method: "POST", path: "/api/users", body: obj{"name": "New", "email": "new@example.com", "password": "pw-12345678",
			"administrator": false, "userLimit": 5, "attributes": obj{"speedUnit": "kmh", "language": "de"}}, status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				in := bodyOf(t, h.nat.last("POST", "/users"))
				if in["role"] != "manager" || mapOf(in["preferences"])["speedUnit"] != "kmh" || mapOf(in["attributes"])["language"] != "de" {
					t.Fatalf("native user %v", in)
				}
			}},
		{op: "getUsersId", method: "GET", path: "/api/users/2", status: 200},
		{op: "putUsersId", method: "PUT", path: "/api/users/2", body: obj{"id": 2, "name": "User 2", "email": "user@example.com", "administrator": true,
			"latitude": 1.5, "attributes": obj{}}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			in := bodyOf(t, h.nat.last("PUT", "/users/"))
			if in["role"] != "admin" || numOr(mapOf(in["attributes"])["traccar.latitude"], 0) != 1.5 {
				t.Fatalf("native %v", in)
			}
			if u := asObj(t, b); numOr(u["latitude"], 0) != 1.5 || u["administrator"] != true {
				t.Fatalf("up %v", u)
			}
		}},
		{op: "deleteUsersId", method: "DELETE", path: "/api/users/2", status: 204},
		{op: "postUsersTotp", method: "POST", path: "/api/users/totp", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if string(b) != "JBSWY3DPEHPK3PXP" {
				t.Fatal(string(b))
			}
		}},
		// ---- devices
		{op: "getDevices", method: "GET", path: "/api/devices", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			d := asList(t, b)[0]
			if int64Of(d["id"]) != 10 || int64Of(d["groupId"]) != 20 || int64Of(d["calendarId"]) != 0 || int64Of(d["positionId"]) != 7001 {
				t.Fatalf("device %v", d)
			}
			if d["phone"] != nil || d["lastUpdate"] != "2026-01-02T03:04:05.678+00:00" || !near(numOr(mapOf(d["attributes"])["speedLimit"], 0), Knots(25)) {
				t.Fatalf("device fields %v", d)
			}
		}},
		{op: "postDevices", method: "POST", path: "/api/devices", body: obj{"name": "Van", "uniqueId": "999", "groupId": 20, "calendarId": 30,
			"attributes": obj{"speedLimit": 50}}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			in := bodyOf(t, h.nat.last("POST", "/devices"))
			if in["groupId"] != h.grp.String() || in["calendarId"] != h.cal.String() || !near(numOr(mapOf(in["attributes"])["speedLimit"], 0), Mps(50)) {
				t.Fatalf("native %v", in)
			}
			if d := asObj(t, b); int64Of(d["groupId"]) != 20 || !near(numOr(mapOf(d["attributes"])["speedLimit"], 0), 50) {
				t.Fatalf("round trip %v", d)
			}
		}},
		{op: "getDevicesId", method: "GET", path: "/api/devices/10", status: 200},
		{op: "putDevicesId", method: "PUT", path: "/api/devices/10", body: obj{"id": 10, "name": "Truck 2", "uniqueId": "123456789012345", "groupId": 0, "phone": nil},
			status: 200, check: func(t *testing.T, h *harness, b []byte) {
				in := bodyOf(t, h.nat.last("PUT", "/devices/"))
				if v, ok := in["groupId"]; !ok || v != nil || in["phone"] != "" {
					t.Fatalf("native %v", in)
				}
			}},
		{op: "deleteDevicesId", method: "DELETE", path: "/api/devices/10", status: 204},
		{op: "putDevicesIdAccumulators", method: "PUT", path: "/api/devices/10/accumulators", body: obj{"deviceId": 10, "totalDistance": 1500.5, "hours": 3600000},
			status: 204, check: func(t *testing.T, h *harness, b []byte) {
				c := h.nat.last("PUT", "/positions/accumulators/")
				if c.Path != "/positions/accumulators/"+h.dev.String() || numOr(bodyOf(t, c)["totalDistance"], 0) != 1500.5 {
					t.Fatalf("%+v", c)
				}
			}},
		// ---- groups
		{op: "getGroups", method: "GET", path: "/api/groups", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if g := asList(t, b)[0]; int64Of(g["id"]) != 20 || int64Of(g["groupId"]) != 0 || g["name"] != "Fleet" {
				t.Fatalf("%v", g)
			}
		}},
		{op: "postGroups", method: "POST", path: "/api/groups", body: obj{"name": "Sub", "groupId": 20}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if in := bodyOf(t, h.nat.last("POST", "/groups")); in["parentId"] != h.grp.String() {
				t.Fatalf("%v", in)
			}
		}},
		{op: "getGroupsId", method: "GET", path: "/api/groups/20", status: 200},
		{op: "putGroupsId", method: "PUT", path: "/api/groups/20", body: obj{"id": 20, "name": "Fleet 2"}, status: 200},
		{op: "deleteGroupsId", method: "DELETE", path: "/api/groups/20", status: 204},
		// ---- password
		{op: "postPasswordReset", method: "POST", path: "/api/password/reset", body: "email=user%40example.com", hdr: []string{"token", ""}, status: 204},
		{op: "postPasswordUpdate", method: "POST", path: "/api/password/update", body: "token=abc&password=new-password-1", hdr: []string{"token", ""}, status: 204,
			check: func(t *testing.T, h *harness, b []byte) {
				if in := bodyOf(t, h.nat.last("POST", "/password/update")); in["token"] != "abc" || in["password"] != "new-password-1" {
					t.Fatalf("%v", in)
				}
			}},
		// ---- permissions
		{op: "getPermissions", method: "GET", path: "/api/permissions?userId=2&deviceId=10", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l := asList(t, b); len(l) != 1 || int64Of(l[0]["userId"]) != 2 || int64Of(l[0]["deviceId"]) != 10 {
				t.Fatalf("%v", l)
			}
		}},
		{op: "postPermissions", method: "POST", path: "/api/permissions", body: `{"deviceId":10,"geofenceId":40}`, hdr: []string{"Content-Type", "application/json"}, status: 204,
			check: func(t *testing.T, h *harness, b []byte) {
				in := bodyOf(t, h.nat.last("POST", "/permissions"))
				if in["ownerType"] != "device" || in["ownerId"] != h.dev.String() || in["propertyType"] != "geofence" || in["propertyId"] != h.geo.String() {
					t.Fatalf("link %v", in)
				}
			}},
		{op: "deletePermissions", method: "DELETE", path: "/api/permissions", body: `{"userId":2,"deviceId":10}`, hdr: []string{"Content-Type", "application/json"}, status: 204},
		{op: "postPermissionsBulk", method: "POST", path: "/api/permissions/bulk", body: `[{"userId":2,"deviceId":10},{"userId":2,"deviceId":10}]`,
			hdr: []string{"Content-Type", "application/json"}, status: 204},
		{op: "deletePermissionsBulk", method: "DELETE", path: "/api/permissions/bulk", body: `[{"groupId":20,"geofenceId":40}]`,
			hdr: []string{"Content-Type", "application/json"}, status: 204},
		// ---- positions
		{op: "getPositions", method: "GET", path: "/api/positions?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00.000%2B00:00", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				p := asList(t, b)[0]
				if int64Of(p["id"]) != 7001 || int64Of(p["deviceId"]) != 10 || !near(numOr(p["speed"], 0), 19.4384) {
					t.Fatalf("position %v", p)
				}
				a := mapOf(p["attributes"])
				if numOr(a["distance"], 0) != 12.5 || numOr(a["totalDistance"], 0) != 1000 || p["fixTime"] != "2026-01-02T03:04:05.123+00:00" {
					t.Fatalf("position attrs %v", p)
				}
				if g, _ := p["geofenceIds"].([]any); len(g) != 1 || int64Of(g[0]) != 40 {
					t.Fatalf("geofenceIds %v", p["geofenceIds"])
				}
				c := h.nat.last("GET", "/positions")
				if c.Query["deviceId"][0] != h.dev.String() || c.Query["to"][0] != "2026-01-03T00:00:00Z" {
					t.Fatalf("native query %v", c.Query)
				}
			}},
		{op: "deletePositions", method: "DELETE", path: "/api/positions?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", status: 204},
		{op: "deletePositionsId", method: "DELETE", path: "/api/positions/7001", status: 204, check: func(t *testing.T, h *harness, b []byte) {
			c := h.nat.last("DELETE", "/positions")
			if c.Query["from"][0] != "2026-01-02T03:04:05.123Z" || c.Query["to"][0] != "2026-01-02T03:04:05.123001Z" {
				t.Fatalf("range %v", c.Query)
			}
		}},
		{op: "getPositionsKml", method: "GET", path: "/api/positions/kml?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "<kml/>" || h.nat.last("GET", "/history/export").Query["format"][0] != "kml" {
					t.Fatal(string(b))
				}
			}},
		{op: "getPositionsCsv", method: "GET", path: "/api/positions/csv?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", status: 200},
		{op: "getPositionsGpx", method: "GET", path: "/api/positions/gpx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", status: 200},
		// ---- events
		{op: "getEventsId", method: "GET", path: "/api/events/500", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			e := asObj(t, b)
			if int64Of(e["id"]) != 500 || int64Of(e["deviceId"]) != 10 || int64Of(e["geofenceId"]) != 40 || int64Of(e["maintenanceId"]) != 0 {
				t.Fatalf("%v", e)
			}
		}},
		// ---- commands
		{op: "getCommands", method: "GET", path: "/api/commands", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if c := asList(t, b)[0]; int64Of(c["id"]) != 70 || c["type"] != "custom" || int64Of(c["deviceId"]) != 0 {
				t.Fatalf("%v", c)
			}
		}},
		{op: "postCommands", method: "POST", path: "/api/commands", body: obj{"description": "Ping", "type": "custom", "attributes": obj{"data": "PING"}}, status: 200},
		{op: "getCommandsId", method: "GET", path: "/api/commands/70", status: 200},
		{op: "putCommandsId", method: "PUT", path: "/api/commands/70", body: obj{"id": 70, "description": "Reboot now", "type": "custom"}, status: 200},
		{op: "deleteCommandsId", method: "DELETE", path: "/api/commands/70", status: 204},
		{op: "getCommandsSend", method: "GET", path: "/api/commands/send?deviceId=10", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if c := h.nat.last("GET", "/commands/saved"); c.Query["deviceId"][0] != h.dev.String() {
				t.Fatalf("%v", c.Query)
			}
		}},
		{op: "postCommandsSend", method: "POST", path: "/api/commands/send", body: obj{"deviceId": 10, "type": "custom", "attributes": obj{"data": "STATUS"}}, status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				c := h.nat.last("POST", "/commands/send")
				if bodyOf(t, c)["deviceId"] != h.dev.String() || !strings.HasPrefix(c.Header.Get("Idempotency-Key"), "compat-") {
					t.Fatalf("%+v", c)
				}
			}},
		{op: "getCommandsTypes", method: "GET", path: "/api/commands/types?deviceId=10", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l := asList(t, b); len(l) != 2 || l[1]["type"] != "engineStop" || len(l[0]) != 1 {
				t.Fatalf("%v", l)
			}
		}},
		// ---- orders
		{op: "getOrders", method: "GET", path: "/api/orders", status: 200},
		{op: "postOrders", method: "POST", path: "/api/orders", body: obj{"uniqueId": "ORD-2", "description": "Box", "fromAddress": nil}, status: 200},
		{op: "getOrdersId", method: "GET", path: "/api/orders/90", status: 200},
		{op: "putOrdersId", method: "PUT", path: "/api/orders/90", body: obj{"id": 90, "uniqueId": "ORD-1", "toAddress": "C"}, status: 200},
		{op: "deleteOrdersId", method: "DELETE", path: "/api/orders/90", status: 204},
		// ---- notifications
		{op: "getNotifications", method: "GET", path: "/api/notifications", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if n := asList(t, b)[0]; n["notificators"] != "web,mail" || int64Of(n["id"]) != 80 {
				t.Fatalf("%v", n)
			}
		}},
		{op: "postNotifications", method: "POST", path: "/api/notifications", body: obj{"type": "alarm", "notificators": "web, telegram", "calendarId": 30, "commandId": 70,
			"attributes": obj{"alarms": "sos"}}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			in := bodyOf(t, h.nat.last("POST", "/notifications"))
			if fmt.Sprint(in["channels"]) != "[web telegram]" || in["calendarId"] != h.cal.String() || in["commandId"] != h.cmd.String() {
				t.Fatalf("%v", in)
			}
		}},
		{op: "getNotificationsId", method: "GET", path: "/api/notifications/80", status: 200},
		{op: "putNotificationsId", method: "PUT", path: "/api/notifications/80", body: obj{"id": 80, "type": "geofenceExit", "notificators": "web"}, status: 200},
		{op: "deleteNotificationsId", method: "DELETE", path: "/api/notifications/80", status: 204},
		{op: "getNotificationsTypes", method: "GET", path: "/api/notifications/types", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l := asList(t, b); len(l) != 2 || l[0]["type"] != "geofenceEnter" {
				t.Fatalf("%v", l)
			}
		}},
		{op: "getNotificationsNotificators", method: "GET", path: "/api/notifications/notificators", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if l := asList(t, b); len(l) != 2 || l[1]["type"] != "mail" {
				t.Fatalf("%v", l)
			}
		}},
		{op: "postNotificationsTest", method: "POST", path: "/api/notifications/test", status: 204},
		{op: "postNotificationsTestNotificator", method: "POST", path: "/api/notifications/test/mail", status: 204, check: func(t *testing.T, h *harness, b []byte) {
			if in := bodyOf(t, h.nat.last("POST", "/notifications/test")); in["channel"] != "mail" {
				t.Fatalf("%v", in)
			}
		}},
		// ---- geofences
		{op: "getGeofences", method: "GET", path: "/api/geofences", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			g := asList(t, b)[0]
			if int64Of(g["calendarId"]) != 30 || !near(numOr(mapOf(g["attributes"])["speedLimit"], 0), Knots(10)) || g["description"] != nil {
				t.Fatalf("%v", g)
			}
		}},
		{op: "postGeofences", method: "POST", path: "/api/geofences", body: obj{"name": "Line", "area": "LINESTRING (52.1 13.4, 52.2 13.5)",
			"attributes": obj{"speedLimit": 30, "polylineDistance": 40}}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			in := bodyOf(t, h.nat.last("POST", "/geofences"))
			if !near(numOr(in["speedLimit"], 0), Mps(30)) || numOr(in["width"], 0) != 40 || mapOf(in["attributes"])["speedLimit"] != nil {
				t.Fatalf("%v", in)
			}
		}},
		{op: "getGeofencesId", method: "GET", path: "/api/geofences/40", status: 200},
		{op: "putGeofencesId", method: "PUT", path: "/api/geofences/40", body: obj{"id": 40, "name": "Depot", "area": "CIRCLE (52.1 13.4, 600)", "attributes": obj{}},
			status: 200, check: func(t *testing.T, h *harness, b []byte) {
				if in := bodyOf(t, h.nat.last("PUT", "/geofences/")); in["speedLimit"] != nil {
					t.Fatalf("speed limit not cleared: %v", in)
				}
			}},
		{op: "deleteGeofencesId", method: "DELETE", path: "/api/geofences/40", status: 204},
		// ---- calendars
		{op: "getCalendars", method: "GET", path: "/api/calendars", status: 200, check: func(t *testing.T, h *harness, b []byte) {
			c := asList(t, b)[0]
			raw, _ := base64.StdEncoding.DecodeString(strOf(c["data"]))
			if !strings.HasPrefix(string(raw), "BEGIN:VCALENDAR") {
				t.Fatalf("%v", c)
			}
		}},
		{op: "postCalendars", method: "POST", path: "/api/calendars", body: obj{"name": "Cal", "data": base64.StdEncoding.EncodeToString([]byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR"))},
			status: 200, check: func(t *testing.T, h *harness, b []byte) {
				if in := bodyOf(t, h.nat.last("POST", "/calendars")); !strings.HasPrefix(strOf(in["data"]), "BEGIN:VCALENDAR") {
					t.Fatalf("%v", in)
				}
			}},
		{op: "getCalendarsId", method: "GET", path: "/api/calendars/30", status: 200},
		{op: "putCalendarsId", method: "PUT", path: "/api/calendars/30", body: obj{"id": 30, "name": "Work 2"}, status: 200},
		{op: "deleteCalendarsId", method: "DELETE", path: "/api/calendars/30", status: 204},
		// ---- computed attributes
		{op: "getAttributesComputed", method: "GET", path: "/api/attributes/computed", status: 200},
		{op: "postAttributesComputed", method: "POST", path: "/api/attributes/computed", body: obj{"description": "Fast", "attribute": "fast",
			"expression": "speed > 20", "type": "boolean"}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if in := bodyOf(t, h.nat.last("POST", "/attributes/computed")); in["expression"] != "attributes.speed > 20" {
				t.Fatalf("not converted: %v", in)
			}
		}},
		{op: "postAttributesComputedTest", method: "POST", path: "/api/attributes/computed/test?deviceId=10", body: obj{"expression": "speed > 1", "type": "boolean"},
			status: 200, check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "true\n" {
					t.Fatalf("%q", b)
				}
			}},
		{op: "getAttributesComputedId", method: "GET", path: "/api/attributes/computed/95", status: 200},
		{op: "putAttributesComputedId", method: "PUT", path: "/api/attributes/computed/95", body: obj{"id": 95, "description": "Fast", "attribute": "fast",
			"expression": "speed > 10.0", "type": "boolean"}, status: 200, check: func(t *testing.T, h *harness, b []byte) {
			if in := bodyOf(t, h.nat.last("PUT", "/attributes/computed/")); in["expression"] != "speed > 10.0" {
				t.Fatalf("stored expression must be kept unchanged: %v", in)
			}
		}},
		{op: "deleteAttributesComputedId", method: "DELETE", path: "/api/attributes/computed/95", status: 204},
		// ---- drivers / maintenance
		{op: "getDrivers", method: "GET", path: "/api/drivers", status: 200},
		{op: "postDrivers", method: "POST", path: "/api/drivers", body: obj{"name": "Bob", "uniqueId": "RFID2"}, status: 200},
		{op: "getDriversId", method: "GET", path: "/api/drivers/50", status: 200},
		{op: "putDriversId", method: "PUT", path: "/api/drivers/50", body: obj{"id": 50, "name": "Alice B", "uniqueId": "RFID1"}, status: 200},
		{op: "deleteDriversId", method: "DELETE", path: "/api/drivers/50", status: 204},
		{op: "getMaintenance", method: "GET", path: "/api/maintenance", status: 200},
		{op: "postMaintenance", method: "POST", path: "/api/maintenance", body: obj{"name": "Tyres", "type": "totalDistance", "start": 0, "period": 50000}, status: 200},
		{op: "getMaintenanceId", method: "GET", path: "/api/maintenance/60", status: 200},
		{op: "putMaintenanceId", method: "PUT", path: "/api/maintenance/60", body: obj{"id": 60, "name": "Oil", "type": "totalDistance", "start": 0, "period": 15000}, status: 200},
		{op: "deleteMaintenanceId", method: "DELETE", path: "/api/maintenance/60", status: 204},
		// ---- reports
		{op: "getReportsCombined", method: "GET", path: "/api/reports/combined?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				c := asList(t, b)[0]
				if int64Of(c["deviceId"]) != 10 || len(anySlice(c["positions"])) != 1 || len(anySlice(c["route"])) != 1 {
					t.Fatalf("%v", c)
				}
			}},
		{op: "getReportsRoute", method: "GET", path: "/api/reports/route?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if p := asList(t, b)[0]; !near(numOr(p["speed"], 0), Knots(10)) {
					t.Fatalf("%v", p)
				}
			}},
		{op: "getReportsRouteType", method: "GET", path: "/api/reports/route/xlsx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if string(b) != "PK" {
					t.Fatal(string(b))
				}
			}},
		{op: "getReportsEvents", method: "GET", path: "/api/reports/events?deviceId=10&type=alarm&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if e := asList(t, b)[0]; int64Of(e["id"]) != 500 || e["type"] != "alarm" {
					t.Fatalf("%v", e)
				}
				if c := h.nat.last("GET", "/reports/events"); c.Query["type"][0] != "alarm" {
					t.Fatalf("%v", c.Query)
				}
			}},
		{op: "getReportsEventsType", method: "GET", path: "/api/reports/events/xlsx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200},
		{op: "getReportsGeofences", method: "GET", path: "/api/reports/geofences?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if g := asList(t, b)[0]; int64Of(g["geofenceId"]) != 40 {
					t.Fatalf("%v", g)
				}
			}},
		{op: "getReportsSummary", method: "GET", path: "/api/reports/summary?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				s := asList(t, b)[0]
				if !near(numOr(s["maxSpeed"], 0), Knots(20)) || int64Of(s["engineHours"]) != 3600000 {
					t.Fatalf("%v", s)
				}
			}},
		{op: "getReportsSummaryType", method: "GET", path: "/api/reports/summary/xlsx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200},
		{op: "getReportsTrips", method: "GET", path: "/api/reports/trips?groupId=20&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				tr := asList(t, b)[0]
				if int64Of(tr["duration"]) != 3600000 || !near(numOr(tr["averageSpeed"], 0), Knots(10)) || int64Of(tr["deviceId"]) != 10 {
					t.Fatalf("%v", tr)
				}
				if c := h.nat.last("GET", "/reports/trips"); c.Query["groupId"][0] != h.grp.String() {
					t.Fatalf("%v", c.Query)
				}
			}},
		{op: "getReportsTripsType", method: "GET", path: "/api/reports/trips/xlsx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200},
		{op: "getReportsStops", method: "GET", path: "/api/reports/stops?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				if s := asList(t, b)[0]; int64Of(s["duration"]) != 600000 || int64Of(s["engineHours"]) != 60000 {
					t.Fatalf("%v", s)
				}
			}},
		{op: "getReportsStopsType", method: "GET", path: "/api/reports/stops/xlsx?deviceId=10&from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200},
		// ---- admin
		{op: "getStatistics", method: "GET", path: "/api/statistics?from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				s := asList(t, b)[0]
				if int64Of(s["messagesStored"]) != 42 || s["captureTime"] != "2026-01-02T00:00:00.000+00:00" {
					t.Fatalf("%v", s)
				}
			}},
		{op: "getAudit", method: "GET", path: "/api/audit?from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", status: 200,
			check: func(t *testing.T, h *harness, b []byte) {
				a := asList(t, b)[0]
				if a["actionType"] != "device.create" || int64Of(a["objectId"]) != 10 || int64Of(a["userId"]) != 1 || a["address"] != "10.0.0.1" {
					t.Fatalf("%v", a)
				}
			}},
	}
}
