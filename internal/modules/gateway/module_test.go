package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/metrics"
	"trackcore/internal/gateway/gatewaytest"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/internal/testutil/pgtest"
)

type tenv struct {
	t   *testing.T
	db  *pgtest.DB
	m   *Module
	ing *gatewaytest.Ingestor
	dev *gatewaytest.Devices
	srv *httptest.Server
	reg *registry.Registry
}

func testDeps(t *testing.T, db *database.DB, cfg config.Config) (Deps, *gatewaytest.Ingestor, *gatewaytest.Devices) {
	reg := registry.New()
	reg.MustRegister(gatewaytest.Line{}, gatewaytest.HTTPLine{})
	ing := gatewaytest.NewIngestor()
	dev := gatewaytest.NewDevices("dev1", "dev2")
	dev.AllowRegister = true
	cfg.Gateway.CaptureMaxBytes = 64
	cfg.Gateway.QuarantineAfter = 2
	cfg.Gateway.UnknownRateLimit = 0
	cfg.Gateway.DrainTimeout = config.Duration{Duration: 2 * time.Second}
	cfg.Server.Port = 1 // never conflicts with ephemeral test ports
	return Deps{DB: db, Config: cfg, Registry: reg, Ingestor: ing, Devices: dev, Metrics: metrics.New(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), AllowEphemeralPorts: true}, ing, dev
}

func newTEnv(t *testing.T, withDB bool, cfgMod func(*config.Config)) *tenv {
	t.Helper()
	var db *pgtest.DB
	var dbh *database.DB
	if withDB {
		db = pgtest.New(t)
		dbh = db.DB
	}
	cfg := config.Default()
	cfg.Protocols = map[string]config.ProtocolConfig{gatewaytest.LineID: {Enabled: true, Host: "127.0.0.1", Port: 0}}
	if cfgMod != nil {
		cfgMod(&cfg)
	}
	d, ing, dev := testDeps(t, dbh, cfg)
	m, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.Stop(ctx)
	})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()
			switch req.Header.Get("X-Test-Role") {
			case "sa":
				p := pgtest.Admin(uuid.New())
				p.ServerAdmin = true
				ctx = auth.WithPrincipal(ctx, p)
			case "admin":
				ctx = auth.WithPrincipal(ctx, pgtest.Admin(uuid.New()))
			}
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	m.Routes(r)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &tenv{t: t, db: db, m: m, ing: ing, dev: dev, srv: srv, reg: d.Registry}
}

func (e *tenv) do(role, method, path string, body any) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		req.Header.Set("X-Test-Role", role)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (e *tenv) lineConn(addr string) (net.Conn, *bufio.Reader) {
	e.t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	return c, bufio.NewReader(c)
}

func (e *tenv) lineAddr() string {
	a, ok := e.m.Gateway().Addr(gatewaytest.LineID, protocol.TCP)
	if !ok {
		e.t.Fatal("line not listening")
	}
	return a.String()
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

var adminRoutes = []struct{ method, path string }{
	{"GET", "/admin/protocols"}, {"GET", "/admin/protocols/line"}, {"PUT", "/admin/protocols/line"},
	{"GET", "/admin/connections"}, {"GET", "/admin/packets"}, {"POST", "/admin/packets/replay"},
	{"GET", "/admin/unknown-devices"}, {"POST", "/admin/unknown-devices/x/register"}, {"DELETE", "/admin/unknown-devices/x"},
}

// Every admin gateway route is server-admin only.
func TestAdminRoutesRequireServerAdmin(t *testing.T) {
	e := newTEnv(t, false, nil)
	for _, rt := range adminRoutes {
		var body any
		if rt.method != "GET" && rt.method != "DELETE" {
			body = map[string]any{}
		}
		if s, _ := e.do("", rt.method, rt.path, body); s != 401 {
			t.Errorf("%s %s unauthenticated: %d", rt.method, rt.path, s)
		}
		if s, _ := e.do("admin", rt.method, rt.path, body); s != 403 {
			t.Errorf("%s %s tenant admin: %d", rt.method, rt.path, s)
		}
	}
}

func TestManifestAndReady(t *testing.T) {
	cfg := config.Default()
	d, _, _ := testDeps(t, nil, cfg)
	d.DeferListeners = true
	m, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	mf := m.Manifest()
	if mf.ID != "gateway" || len(mf.Dependencies) != 1 || mf.Dependencies[0] != "platform" || len(mf.OwnedTables) != 3 {
		t.Fatalf("manifest %+v", mf)
	}
	if err := m.Start(context.Background()); err != nil || m.Ready() == nil {
		t.Fatal("deferred listeners must not be ready after Start")
	}
	if err := m.StartListeners(context.Background()); err != nil || m.Ready() != nil {
		t.Fatalf("start listeners: %v", err)
	}
	if err := m.StartListeners(context.Background()); err != nil {
		t.Fatal("idempotent start")
	}
	if m.Router() == nil || len(m.Jobs()) != 1 {
		t.Fatal("router/jobs")
	}
	_ = m.Stop(context.Background())
	// a second module on the same metrics registry must not panic
	if _, err := New(d); err != nil {
		t.Fatal(err)
	}
	// conflicting config fails startup clearly
	bad := config.Default()
	bad.Protocols = map[string]config.ProtocolConfig{gatewaytest.LineID: {Enabled: true, Port: 7001}, gatewaytest.HTTPLineID: {Enabled: true, Port: 7001}}
	d2, _, _ := testDeps(t, nil, bad)
	m2, _ := New(d2)
	if err := m2.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "port conflict") || m2.Ready() == nil {
		t.Fatalf("conflict: %v", err)
	}
	// registerUnknown without tenant is a configuration error
	cfg3 := config.Default()
	cfg3.Tracking.RegisterUnknown = true
	d3, _, _ := testDeps(t, nil, cfg3)
	if _, err := New(d3); err == nil {
		t.Fatal("expected config error")
	}
}

// TC-26-002 (no DB): list/filter protocols; candidates cannot be enabled.
func TestListProtocolsAndValidation(t *testing.T) {
	e := newTEnv(t, false, nil)
	s, b := e.do("sa", "GET", "/admin/protocols", nil)
	var list struct {
		Items []ProtocolView `json:"items"`
	}
	_ = json.Unmarshal(b, &list)
	if s != 200 || len(list.Items) != 270 {
		t.Fatalf("list %d %d", s, len(list.Items))
	}
	s, b = e.do("sa", "GET", "/admin/protocols?status=implemented", nil)
	_ = json.Unmarshal(b, &list)
	if s != 200 || len(list.Items) != 2 {
		t.Fatalf("implemented %d %d", s, len(list.Items))
	}
	var line ProtocolView
	for _, it := range list.Items {
		if it.ID == gatewaytest.LineID {
			line = it
		}
	}
	if !line.Config.Enabled || line.Config.Source != "config" || !line.Runtime.Running || len(line.Runtime.Listeners) != 2 {
		t.Fatalf("line view %+v", line)
	}
	s, b = e.do("sa", "GET", "/admin/protocols?enabled=true", nil)
	_ = json.Unmarshal(b, &list)
	if len(list.Items) != 1 {
		t.Fatalf("enabled filter %d", len(list.Items))
	}
	if s, _ := e.do("sa", "GET", "/admin/protocols?status=bogus", nil); s != 422 {
		t.Fatalf("bad status filter %d", s)
	}
	if s, _ := e.do("sa", "GET", "/admin/protocols?enabled=maybe", nil); s != 422 {
		t.Fatalf("bad enabled filter %d", s)
	}
	if s, _ := e.do("sa", "GET", "/admin/protocols/nope", nil); s != 404 {
		t.Fatalf("unknown protocol %d", s)
	}
	if s, b := e.do("sa", "GET", "/admin/protocols/gt06", nil); s != 200 || !strings.Contains(string(b), `"status":"candidate"`) {
		t.Fatalf("candidate view %d %s", s, b)
	}
	cases := []struct {
		id   string
		body map[string]any
		want int
	}{
		{"gt06", map[string]any{"enabled": true, "port": 5023}, 422},
		{gatewaytest.LineID, map[string]any{"port": 70000}, 422},
		{gatewaytest.LineID, map[string]any{"transports": []string{"http"}}, 422},
		{gatewaytest.LineID, map[string]any{"bogus": 1}, 422},
		{"nope", map[string]any{"enabled": true}, 404},
	}
	for _, c := range cases {
		if s, b := e.do("sa", "PUT", "/admin/protocols/"+c.id, c.body); s != c.want {
			t.Errorf("PUT %s %v: %d %s", c.id, c.body, s, b)
		}
	}
	// in-memory override (no DB) restarts the listener on a new port
	port := freePort(t)
	if s, b := e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.LineID, map[string]any{"port": port, "transports": []string{"tcp"}}); s != 200 {
		t.Fatalf("update %d %s", s, b)
	}
	if e.lineAddr() != fmt.Sprintf("127.0.0.1:%d", port) {
		t.Fatalf("listener %s", e.lineAddr())
	}
}

// TC-26-002 with persistence: override + audit committed only when the
// listener binds; conflicts and bind errors roll back; overrides survive
// restarts.
func TestUpdateProtocolPersisted(t *testing.T) {
	e := newTEnv(t, true, nil)
	port := freePort(t)
	s, b := e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.HTTPLineID, map[string]any{"enabled": true, "port": port})
	if s != 200 {
		t.Fatalf("enable hline %d %s", s, b)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?id=dev1&lat=1&lon=2", port))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("hline listener: %v", err)
	}
	resp.Body.Close()
	var overrides, audits int
	ctx := context.Background()
	_ = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM gateway_protocol_overrides WHERE protocol='hline' AND port=$1 AND enabled`, port).Scan(&overrides)
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='gateway.protocol.update' AND object_id='hline'`).Scan(&audits)
	})
	if overrides != 1 || audits != 1 {
		t.Fatalf("override %d audit %d", overrides, audits)
	}
	// conflict with the running hline port -> 409 with details, nothing persisted
	s, b = e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.LineID, map[string]any{"port": port})
	if s != 409 || !strings.Contains(string(b), "port conflict") {
		t.Fatalf("conflict %d %s", s, b)
	}
	// bind failure (port held by another process) -> 409, rolled back
	busy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer busy.Close()
	bport := busy.Addr().(*net.TCPAddr).Port
	s, b = e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.LineID, map[string]any{"port": bport, "transports": []string{"tcp"}})
	if s != 409 || !strings.Contains(string(b), "cannot bind") {
		t.Fatalf("bind failure %d %s", s, b)
	}
	_ = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM gateway_protocol_overrides WHERE protocol='line'`).Scan(&overrides)
	})
	if overrides != 0 {
		t.Fatal("failed update persisted")
	}
	if _, ok := e.m.Gateway().Addr(gatewaytest.LineID, protocol.TCP); !ok {
		t.Fatal("previous line listener not restored")
	}
	// disable -> stopped
	if s, _ := e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.HTTPLineID, map[string]any{"enabled": false}); s != 200 {
		t.Fatal("disable")
	}
	if _, ok := e.m.Gateway().Addr(gatewaytest.HTTPLineID, protocol.HTTP); ok {
		t.Fatal("disabled listener still running")
	}
	// re-enable and check a fresh module loads the persisted override
	port2 := freePort(t)
	if s, _ := e.do("sa", "PUT", "/admin/protocols/"+gatewaytest.HTTPLineID, map[string]any{"enabled": true, "port": port2}); s != 200 {
		t.Fatal("re-enable")
	}
	_ = e.m.Stop(ctx)
	cfg := config.Default()
	d, _, _ := testDeps(t, e.db.DB, cfg)
	m2, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Stop(ctx)
	if err := m2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if a, ok := m2.Gateway().Addr(gatewaytest.HTTPLineID, protocol.HTTP); !ok || a.(*net.TCPAddr).Port != port2 {
		t.Fatalf("override not applied at startup: %v %v", a, ok)
	}
}

// TC-26-003: connection statistics and packet inspector (persisted capture).
func TestConnectionsAndPackets(t *testing.T) {
	e := newTEnv(t, true, nil)
	c, rd := e.lineConn(e.lineAddr())
	_, _ = c.Write([]byte("LOGIN,dev1\nPOS,1,2,1\n"))
	if l, _ := rd.ReadString('\n'); l != "OK\n" {
		t.Fatalf("login %q", l)
	}
	_, _ = rd.ReadString('\n')
	s, b := e.do("sa", "GET", "/admin/connections?protocol=line", nil)
	var cv ConnectionsView
	_ = json.Unmarshal(b, &cv)
	if s != 200 || len(cv.Sessions) != 1 || cv.Sessions[0].UniqueID != "dev1" || cv.Stats.Sessions != 1 ||
		cv.Stats.Counters[gatewaytest.LineID].Positions != 1 {
		t.Fatalf("connections %d %s", s, b)
	}
	if s, _ := e.do("sa", "GET", "/admin/connections?deviceId=bad", nil); s != 422 {
		t.Fatal("deviceId validation")
	}
	var list struct {
		Items      []PacketView `json:"items"`
		NextCursor string       `json:"nextCursor"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, b = e.do("sa", "GET", "/admin/packets?protocol=line&limit=10", nil)
		_ = json.Unmarshal(b, &list)
		if len(list.Items) >= 4 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(list.Items) < 4 || list.Items[0].ID == 0 {
		t.Fatalf("persisted packets %s", b)
	}
	foundLogin := false
	for _, p := range list.Items {
		if p.Hex == "4c4f47494e2c646576310a" && p.Direction == "in" {
			foundLogin = true
		}
	}
	if !foundLogin {
		t.Fatalf("login packet missing: %s", b)
	}
	_, b = e.do("sa", "GET", "/admin/packets?protocol=line&limit=2", nil)
	_ = json.Unmarshal(b, &list)
	if len(list.Items) != 2 || list.NextCursor == "" {
		t.Fatalf("pagination %s", b)
	}
	_, b = e.do("sa", "GET", "/admin/packets?protocol=line&limit=2&cursor="+list.NextCursor, nil)
	var page2 struct{ Items []PacketView }
	_ = json.Unmarshal(b, &page2)
	if len(page2.Items) == 0 || page2.Items[0].ID >= list.Items[1].ID {
		t.Fatalf("cursor page %s", b)
	}
	if s, b := e.do("sa", "GET", "/admin/packets?source=memory&uniqueId=dev1", nil); s != 200 || !strings.Contains(string(b), "4f4b0a") {
		t.Fatalf("memory source %d %s", s, b)
	}
	for _, q := range []string{"limit=0", "cursor=x", "source=disk"} {
		if s, _ := e.do("sa", "GET", "/admin/packets?"+q, nil); s != 422 {
			t.Errorf("%s: %d", q, s)
		}
	}
}

// TC-26-004: isolated replay never persists or touches live sessions.
func TestReplayRoute(t *testing.T) {
	e := newTEnv(t, true, nil)
	s, b := e.do("sa", "POST", "/admin/packets/replay", map[string]any{"protocol": "line", "hex": "4c4f47494e2c6465763139390a504f532c312c322c330a"})
	if s != 200 || !strings.Contains(string(b), `"identify":"dev199"`) || !strings.Contains(string(b), `"latitude":1`) {
		t.Fatalf("replay %d %s", s, b)
	}
	if e.ing.Calls() != 0 || e.m.Gateway().Stats().Sessions != 0 {
		t.Fatal("replay persisted or opened a session")
	}
	for _, c := range []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"protocol": "line", "hex": "zz"}, 422},
		{map[string]any{"protocol": "line"}, 422},
		{map[string]any{"hex": "00"}, 422},
		{map[string]any{"protocol": "nope", "hex": "00"}, 404},
		{map[string]any{"protocol": "gt06", "hex": "7878"}, 422},
		{map[string]any{"protocol": "hline", "http": map[string]any{"url": "/?id=a&lat=1&lon=2"}}, 200},
	} {
		if s, b := e.do("sa", "POST", "/admin/packets/replay", c.body); s != c.want {
			t.Errorf("%v: %d %s", c.body, s, b)
		}
	}
	var audits int
	ctx := context.Background()
	_ = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='gateway.packet.replay'`).Scan(&audits)
	})
	if audits != 2 {
		t.Fatalf("replay audits %d", audits)
	}
}

// TC-26-004 / TC-03-008: unknown devices are recorded with counts and
// quarantine; admins register (devices module) or discard them.
func TestUnknownDevices(t *testing.T) {
	e := newTEnv(t, true, nil)
	for i := 0; i < 3; i++ {
		c, rd := e.lineConn(e.lineAddr())
		_, _ = c.Write([]byte("LOGIN,ghost\n"))
		if _, err := rd.ReadString('\n'); err == nil {
			t.Fatal("unknown device acknowledged")
		}
	}
	s, b := e.do("sa", "GET", "/admin/unknown-devices", nil)
	var list struct{ Items []UnknownDevice }
	_ = json.Unmarshal(b, &list)
	if s != 200 || len(list.Items) != 1 || list.Items[0].UniqueID != "ghost" || list.Items[0].Count != 2 || !list.Items[0].Quarantined {
		// third attempt is quarantined before persistence (count stays at quarantineAfter)
		t.Fatalf("unknown list %d %s", s, b)
	}
	tenant := e.db.Tenant(t, "T")
	if s, _ := e.do("sa", "POST", "/admin/unknown-devices/ghost/register", map[string]any{}); s != 422 {
		t.Fatalf("missing tenant %d", s)
	}
	if s, _ := e.do("sa", "POST", "/admin/unknown-devices/nobody/register", map[string]any{"tenantId": tenant}); s != 404 {
		t.Fatalf("register missing %d", s)
	}
	s, b = e.do("sa", "POST", "/admin/unknown-devices/ghost/register", map[string]any{"tenantId": tenant, "name": "Ghost truck"})
	if s != 201 || !strings.Contains(string(b), `"uniqueId":"ghost"`) {
		t.Fatalf("register %d %s", s, b)
	}
	if r := e.dev.Registered(); len(r) != 1 || r[0] != "ghost" {
		t.Fatalf("devices module not called: %v", r)
	}
	if n := e.dev.RegisteredName("ghost"); n != "Ghost truck" {
		t.Fatalf("name not passed to the devices module (it becomes the device name): %q", n)
	}
	_, b = e.do("sa", "GET", "/admin/unknown-devices", nil)
	_ = json.Unmarshal(b, &list)
	if len(list.Items) != 0 {
		t.Fatal("registered device still listed")
	}
	// quarantine lifted: the device can now log in
	c, rd := e.lineConn(e.lineAddr())
	_, _ = c.Write([]byte("LOGIN,ghost\n"))
	if l, err := rd.ReadString('\n'); err != nil || l != "OK\n" {
		t.Fatalf("registered device login %q %v", l, err)
	}
	// delete
	c2, rd2 := e.lineConn(e.lineAddr())
	_, _ = c2.Write([]byte("LOGIN,spook\n"))
	_, _ = rd2.ReadString('\n')
	if s, _ := e.do("sa", "DELETE", "/admin/unknown-devices/spook", nil); s != 204 {
		t.Fatalf("delete %d", s)
	}
	if s, _ := e.do("sa", "DELETE", "/admin/unknown-devices/spook", nil); s != 404 {
		t.Fatalf("delete twice %d", s)
	}
	var audits int
	ctx := context.Background()
	_ = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('gateway.unknown.register','gateway.unknown.delete')`).Scan(&audits)
	})
	if audits != 2 {
		t.Fatalf("audits %d", audits)
	}
	if s, _ := e.do("sa", "GET", "/admin/unknown-devices?limit=0", nil); s != 422 {
		t.Fatal("page validation")
	}
}

// Without persistence the unknown list comes from the quarantine tracker.
func TestUnknownDevicesInMemory(t *testing.T) {
	e := newTEnv(t, false, nil)
	c, rd := e.lineConn(e.lineAddr())
	_, _ = c.Write([]byte("LOGIN,ghost\n"))
	_, _ = rd.ReadString('\n')
	_, b := e.do("sa", "GET", "/admin/unknown-devices", nil)
	if !strings.Contains(string(b), `"uniqueId":"ghost"`) {
		t.Fatalf("in-memory unknown %s", b)
	}
	// exact identifier filter (device form IMEI check)
	if _, b := e.do("sa", "GET", "/admin/unknown-devices?uniqueId=ghost", nil); !strings.Contains(string(b), `"uniqueId":"ghost"`) {
		t.Fatalf("filtered unknown %s", b)
	}
	if _, b := e.do("sa", "GET", "/admin/unknown-devices?uniqueId=gho", nil); strings.Contains(string(b), `"uniqueId":"ghost"`) {
		t.Fatalf("prefix must not match %s", b)
	}
	if s, _ := e.do("sa", "DELETE", "/admin/unknown-devices/ghost", nil); s != 204 {
		t.Fatal("delete")
	}
	if s, _ := e.do("sa", "DELETE", "/admin/unknown-devices/ghost", nil); s != 404 {
		t.Fatal("delete twice")
	}
}

// TC-03-010: retention purges old captures and stale unknown devices.
func TestRetentionJob(t *testing.T) {
	e := newTEnv(t, true, func(c *config.Config) { c.Gateway.CaptureRetention = config.Duration{Duration: time.Hour} })
	e.db.Exec(t, `INSERT INTO packet_captures (captured_at, protocol, direction, length, payload) VALUES
		(now() - interval '2 hours', 'line', 'in', 1, '\x00'), (now(), 'line', 'in', 1, '\x01')`)
	e.db.Exec(t, `INSERT INTO unknown_devices (unique_id, protocol, last_seen) VALUES
		('old', 'line', now() - interval '60 days'), ('new', 'line', now()),
		('jailed', 'line', now() - interval '60 days')`)
	e.db.Exec(t, `UPDATE unknown_devices SET quarantined_until = now() + interval '1 hour' WHERE unique_id='jailed'`)
	if err := e.m.Jobs()[0].Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	var caps, unk int
	ctx := context.Background()
	_ = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM packet_captures`).Scan(&caps)
		return tx.QueryRow(ctx, `SELECT count(*) FROM unknown_devices`).Scan(&unk)
	})
	if caps != 1 || unk != 2 {
		t.Fatalf("after purge: captures %d unknown %d", caps, unk)
	}
}

// Migration constraints reject invalid rows.
func TestMigrationConstraints(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO gateway_protocol_overrides (protocol, enabled, port) VALUES ('Bad Id', true, 1)`,
		`INSERT INTO gateway_protocol_overrides (protocol, enabled, port) VALUES ('x', true, 0)`,
		`INSERT INTO gateway_protocol_overrides (protocol, enabled, port, transports) VALUES ('x', true, 1, '{sctp}')`,
		`INSERT INTO packet_captures (protocol, direction, length, payload) VALUES ('x', 'sideways', 1, '\x00')`,
		`INSERT INTO unknown_devices (unique_id, protocol) VALUES ('', 'x')`,
	} {
		err := db.Tx(ctx, database.System(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
		if err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
}
