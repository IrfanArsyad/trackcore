package tracking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
)

// ---------------------------------------------------------------- fakes

type fakeAccess struct {
	mu  sync.Mutex
	vis map[uuid.UUID][]uuid.UUID
}

func (f *fakeAccess) set(user uuid.UUID, ids ...uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vis[user] = ids
}
func (f *fakeAccess) VisibleDevices(_ context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID(nil), f.vis[p.UserID]...), false, nil
}
func (f *fakeAccess) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	ids, all, _ := f.VisibleDevices(ctx, p)
	if all {
		return nil
	}
	for _, x := range ids {
		if x == id {
			return nil
		}
	}
	return httpx.ErrNotFound
}
func (f *fakeAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}

type fakeDir struct {
	contracts.DeviceDirectory
	mu   sync.Mutex
	devs map[uuid.UUID]contracts.DeviceInfo
}

func (f *fakeDir) add(tenant uuid.UUID, name string) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.devs[id] = contracts.DeviceInfo{ID: id, TenantID: tenant, Name: name, UniqueID: name, Status: contracts.StatusOnline, Attributes: map[string]any{}}
	return id
}
func (f *fakeDir) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devs[id]
	if !ok || d.TenantID != tenant {
		return d, httpx.NotFound("device")
	}
	return d, nil
}
func (f *fakeDir) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	var out []contracts.DeviceInfo
	for _, id := range ids {
		if d, err := f.Get(ctx, tenant, id); err == nil {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeDir) ListAll(_ context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.DeviceInfo
	for _, d := range f.devs {
		if d.TenantID == tenant {
			out = append(out, d)
		}
	}
	return out, nil
}

type fakePos struct {
	contracts.PositionReader
	mu     sync.Mutex
	latest map[uuid.UUID]contracts.Position
}

func (f *fakePos) Latest(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.Position
	for _, id := range ids {
		if p, ok := f.latest[id]; ok && p.TenantID == tenant {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakePos) LatestAll(_ context.Context, tenant uuid.UUID) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.Position
	for _, p := range f.latest {
		if p.TenantID == tenant {
			out = append(out, p)
		}
	}
	return out, nil
}

type fakeAuth struct {
	auth.Authenticator
	mu   sync.Mutex
	deny map[uuid.UUID]bool
}

func (f *fakeAuth) Revalidate(_ context.Context, p *auth.Principal) (*auth.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deny[p.UserID] {
		return nil, errors.New("disabled")
	}
	cp := *p
	return &cp, nil
}

// ---------------------------------------------------------------- harness

type wsEnv struct {
	s       *Service
	mod     *Module
	bus     *eventbus.Bus
	acc     *fakeAccess
	dir     *fakeDir
	pos     *fakePos
	auth    *fakeAuth
	srv     *httptest.Server
	ta, tb  uuid.UUID
	users   map[string]*auth.Principal
	metrics *metrics.Metrics
}

func newWSEnv(t *testing.T, mutate func(*Deps)) *wsEnv {
	t.Helper()
	e := &wsEnv{bus: eventbus.NewBus(), acc: &fakeAccess{vis: map[uuid.UUID][]uuid.UUID{}},
		dir: &fakeDir{devs: map[uuid.UUID]contracts.DeviceInfo{}}, pos: &fakePos{latest: map[uuid.UUID]contracts.Position{}},
		auth: &fakeAuth{deny: map[uuid.UUID]bool{}}, ta: uuid.New(), tb: uuid.New(), users: map[string]*auth.Principal{},
		metrics: metrics.New()}
	d := Deps{DeviceAccess: e.acc, Devices: e.dir, Positions: e.pos, Bus: e.bus, Auth: e.auth, Metrics: e.metrics,
		MotionSpeedThreshold: 0.5, AllowedOrigins: []string{"https://app.example.com", "*.trusted.example"},
		Tracking: config.TrackingConfig{WSBatchInterval: config.Duration{Duration: 20 * time.Millisecond},
			WSRevalidateEvery: config.Duration{Duration: time.Hour}}}
	if mutate != nil {
		mutate(&d)
	}
	e.mod = New(d)
	e.s = e.mod.Service
	e.users["admin"] = &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleAdmin, SessionID: "s-admin"}
	e.users["op"] = &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator, SessionID: "s-op"}
	e.users["adminB"] = &auth.Principal{UserID: uuid.New(), TenantID: e.tb, Role: auth.RoleAdmin, SessionID: "s-b"}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if p, ok := e.users[req.URL.Query().Get("u")]; ok {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Route("/ws/v1", e.mod.WSRoutes)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

// wsConn reads frames in the background: coder/websocket closes the
// connection when a Read context expires, so tests never time out reads.
type wsConn struct {
	c      *websocket.Conn
	frames chan frame
	done   chan struct{}
	mu     sync.Mutex
	err    error
}

func (w *wsConn) Write(ctx context.Context, typ websocket.MessageType, b []byte) error {
	return w.c.Write(ctx, typ, b)
}

func (e *wsEnv) dial(t *testing.T, user string, h http.Header) *wsConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/ws/v1/tracking?u="+user, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial %s: %v", user, err)
	}
	t.Cleanup(func() { c.CloseNow() })
	w := &wsConn{c: c, frames: make(chan frame, 256), done: make(chan struct{})}
	go func() {
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				w.mu.Lock()
				w.err = err
				w.mu.Unlock()
				close(w.done)
				return
			}
			var f frame
			_ = json.Unmarshal(b, &f)
			f.raw = b
			w.frames <- f
		}
	}()
	return w
}

type frame struct {
	Type string `json:"type"`
	Seq  uint64 `json:"seq"`
	raw  []byte
}

func readFrame(t *testing.T, w *wsConn, timeout time.Duration) (frame, error) {
	t.Helper()
	select {
	case f := <-w.frames:
		return f, nil
	default:
	}
	select {
	case f := <-w.frames:
		return f, nil
	case <-w.done:
		select {
		case f := <-w.frames:
			return f, nil
		default:
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		return frame{}, w.err
	case <-time.After(timeout):
		return frame{}, context.DeadlineExceeded
	}
}

func mustFrame(t *testing.T, c *wsConn, typ string) frame {
	t.Helper()
	f, err := readFrame(t, c, 3*time.Second)
	if err != nil {
		t.Fatalf("waiting for %s: %v", typ, err)
	}
	if f.Type != typ {
		t.Fatalf("got %s want %s: %s", f.Type, typ, f.raw)
	}
	return f
}

func (e *wsEnv) publish(t *testing.T, topic string, tenant uuid.UUID, data any) {
	t.Helper()
	env, err := eventbus.New(topic, 1, tenant, time.Now(), data)
	if err != nil {
		t.Fatal(err)
	}
	e.bus.Publish(env)
}

func livePos(tenant, dev uuid.UUID, fix time.Time, speed float64) contracts.PositionCreated {
	return contracts.PositionCreated{Latest: true, Position: contracts.Position{ID: fix.UnixNano(), TenantID: tenant, DeviceID: dev, FixTime: fix,
		ServerTime: fix, Latitude: 1, Longitude: 2, Speed: speed, Course: 45, Attributes: map[string]any{"ignition": true, "fuel": 40.0}}}
}

// collect merges delta frames until done reports true or the timeout expires.
func collect(t *testing.T, c *wsConn, done func(DeltaMessage) bool) DeltaMessage {
	t.Helper()
	var all DeltaMessage
	var last uint64
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f, err := readFrame(t, c, time.Until(deadline))
		if err != nil {
			break
		}
		if f.Type != MsgDelta {
			t.Fatalf("unexpected %s", f.raw)
		}
		if f.Seq <= last {
			t.Fatalf("seq not increasing: %d after %d", f.Seq, last)
		}
		last = f.Seq
		var d DeltaMessage
		_ = json.Unmarshal(f.raw, &d)
		all.Seq = d.Seq
		all.Positions = append(all.Positions, d.Positions...)
		all.Devices = append(all.Devices, d.Devices...)
		all.Events = append(all.Events, d.Events...)
		all.Commands = append(all.Commands, d.Commands...)
		all.Notifications = append(all.Notifications, d.Notifications...)
		all.Trips = append(all.Trips, d.Trips...)
		all.RemovedDevices = append(all.RemovedDevices, d.RemovedDevices...)
		if done(all) {
			return all
		}
	}
	t.Fatalf("incomplete deltas: %+v", all)
	return all
}

// ---------------------------------------------------------------- tests

// TC-07-002 / TC-07-007 / TC-07-008: snapshot then filtered, sequenced deltas.
func TestWSSnapshotThenFilteredDeltas(t *testing.T) {
	e := newWSEnv(t, nil)
	d1 := e.dir.add(e.ta, "one")
	d2 := e.dir.add(e.ta, "two")
	d3 := e.dir.add(e.tb, "other-tenant")
	op := e.users["op"]
	e.acc.set(op.UserID, d1)
	now := time.Now().UTC().Truncate(time.Second)
	e.pos.latest[d1] = livePos(e.ta, d1, now.Add(-time.Minute), 0).Position

	c := e.dial(t, "op", nil)
	f := mustFrame(t, c, MsgSnapshot)
	var snap SnapshotMessage
	_ = json.Unmarshal(f.raw, &snap)
	if snap.Seq != 1 || len(snap.Devices) != 1 || snap.Devices[0].ID != d1 || len(snap.Positions) != 1 {
		t.Fatalf("snapshot: %s", f.raw)
	}
	if snap.Devices[0].Motion != MotionIdle || snap.Devices[0].Connection != contracts.StatusOnline || *snap.Devices[0].Course != 45 ||
		snap.Devices[0].Sensors["fuel"] != 40.0 || snap.Devices[0].LastUpdate == nil {
		t.Fatalf("live fields: %+v", snap.Devices[0])
	}

	e.publish(t, contracts.TopicPositionLive, e.ta, livePos(e.ta, d1, now, 10))
	e.publish(t, contracts.TopicPositionLive, e.ta, livePos(e.ta, d2, now, 10))        // not visible
	e.publish(t, contracts.TopicPositionLive, e.tb, livePos(e.tb, d3, now, 10))        // other tenant
	e.publish(t, contracts.TopicPositionLive, e.tb, livePos(e.ta, d1, now.Add(1), 10)) // tenant spoof in payload
	e.publish(t, contracts.TopicEventCreated, e.ta, contracts.Event{ID: uuid.New(), TenantID: e.ta, DeviceID: d1, Type: "alarm"})
	e.publish(t, contracts.TopicEventCreated, e.ta, contracts.Event{ID: uuid.New(), TenantID: e.ta, DeviceID: d2, Type: "alarm"})
	e.publish(t, contracts.TopicCommandUpdated, e.ta, contracts.CommandUpdated{CommandID: uuid.New(), DeviceID: d1, State: "sent"})
	e.publish(t, contracts.TopicNotificationWeb, e.ta, contracts.WebNotification{UserID: op.UserID, DeviceID: d1, Title: "mine"})
	e.publish(t, contracts.TopicNotificationWeb, e.ta, contracts.WebNotification{UserID: uuid.New(), DeviceID: d1, Title: "other user"})
	e.publish(t, contracts.TopicTripsUpdated, e.ta, contracts.TripsUpdated{DeviceID: d1, Version: 2})
	e.publish(t, contracts.TopicTripsUpdated, e.ta, contracts.TripsUpdated{DeviceID: d2, Version: 2})
	e.publish(t, contracts.TopicDeviceStatus, e.ta, contracts.DeviceStatusChanged{DeviceID: d1, Status: contracts.StatusOffline, Previous: "online", At: now})

	got := collect(t, c, func(d DeltaMessage) bool {
		return len(d.Events) >= 1 && len(d.Commands) >= 1 && len(d.Notifications) >= 1 && len(d.Trips) >= 1 && len(d.Positions) >= 1 &&
			len(d.Devices) > 0 && d.Devices[len(d.Devices)-1].Connection == contracts.StatusOffline
	})
	for _, p := range got.Positions {
		if p.DeviceID != d1 {
			t.Fatalf("invisible position leaked: %+v", p)
		}
	}
	if len(got.Events) != 1 || len(got.Notifications) != 1 || got.Notifications[0].Title != "mine" || len(got.Trips) != 1 {
		t.Fatalf("filtering: %+v", got)
	}
	last := got.Devices[len(got.Devices)-1]
	// going offline keeps the last position but no longer reports it as moving
	if last.ID != d1 || last.Motion != MotionUnknown || !last.Stale || last.Speed == nil || *last.Speed == 0 || last.Connection != contracts.StatusOffline {
		t.Fatalf("connection vs motion: %+v", last)
	}
	// no further frames for unrelated traffic
	e.publish(t, contracts.TopicPositionLive, e.ta, livePos(e.ta, d2, now.Add(time.Second), 1))
	if f, err := readFrame(t, c, 150*time.Millisecond); err == nil {
		t.Fatalf("unexpected frame: %s", f.raw)
	}
}

// TC-07-002: coalescing and device lifecycle in the per-client queue.
func TestClientQueueCoalescesAndTracksLifecycle(t *testing.T) {
	e := newWSEnv(t, nil)
	d1 := e.dir.add(e.ta, "one")
	admin := e.users["admin"]
	c := &wsClient{s: e.s, p: admin, all: true, devices: map[uuid.UUID]*TrackedDevice{}, unknown: map[uuid.UUID]bool{}, queue: newPending()}
	td := e.s.tracked(e.dir.devs[d1], nil, false)
	c.devices[d1] = &td
	now := time.Now().UTC()
	env := func(topic string, tenant uuid.UUID, v any) eventbus.Envelope {
		x, _ := eventbus.New(topic, 1, tenant, now, v)
		return x
	}
	ctx := context.Background()
	_ = c.handle(ctx, env(contracts.TopicPositionLive, e.ta, livePos(e.ta, d1, now, 5)))
	_ = c.handle(ctx, env(contracts.TopicPositionLive, e.ta, livePos(e.ta, d1, now.Add(-time.Second), 0))) // older: ignored
	if p := c.queue.positions[d1]; !p.FixTime.Equal(now) || len(c.queue.positions) != 1 {
		t.Fatalf("coalescing: %+v", c.queue.positions)
	}
	// admins see devices created after the snapshot (tenant scoped lookup)
	d2 := e.dir.add(e.ta, "new")
	_ = c.handle(ctx, env(contracts.TopicDeviceChanged, e.ta, contracts.DeviceChanged{DeviceID: d2, Op: "create"}))
	if _, ok := c.queue.devices[d2]; !ok {
		t.Fatal("created device not streamed")
	}
	dB := e.dir.add(e.tb, "b")
	_ = c.handle(ctx, env(contracts.TopicPositionLive, e.ta, livePos(e.ta, dB, now, 1)))
	if _, ok := c.queue.positions[dB]; ok {
		t.Fatal("device of another tenant admitted")
	}
	_ = c.handle(ctx, env(contracts.TopicDeviceChanged, e.ta, contracts.DeviceChanged{DeviceID: d1, Op: "delete"}))
	if _, ok := c.devices[d1]; ok || len(c.queue.removed) != 1 || len(c.queue.positions) != 0 {
		t.Fatalf("delete: %+v", c.queue)
	}
	// motion status derivation
	for _, tc := range []struct {
		p    *contracts.Position
		want string
	}{
		{nil, MotionUnknown},
		{&contracts.Position{Speed: 3}, MotionMoving},
		{&contracts.Position{Speed: 0, Attributes: map[string]any{"motion": true}}, MotionMoving},
		{&contracts.Position{Speed: 0.2, Attributes: map[string]any{"ignition": true}}, MotionIdle},
		{&contracts.Position{Speed: 0, Attributes: map[string]any{"ignition": false}}, MotionStopped},
	} {
		if got := MotionStatus(tc.p, 0.5); got != tc.want {
			t.Fatalf("motion %+v: %s want %s", tc.p, got, tc.want)
		}
	}
}

func counterValue(t *testing.T, m interface{ Write(*dto.Metric) error }) float64 {
	var out dto.Metric
	if err := m.Write(&out); err != nil {
		t.Fatal(err)
	}
	if out.Counter != nil {
		return out.Counter.GetValue()
	}
	return out.Gauge.GetValue()
}

// Bounded queue: overflow → resync-required, deltas suspended until resync.
func TestWSOverflowResync(t *testing.T) {
	e := newWSEnv(t, func(d *Deps) {
		d.MaxQueue = 3
		d.Tracking.WSBatchInterval = config.Duration{Duration: time.Hour}
	})
	d1 := e.dir.add(e.ta, "one")
	c := e.dial(t, "admin", nil)
	mustFrame(t, c, MsgSnapshot)
	if counterValue(t, e.metrics.WSClients) != 1 {
		t.Fatal("client gauge")
	}
	for i := 0; i < 5; i++ {
		e.publish(t, contracts.TopicEventCreated, e.ta, contracts.Event{ID: uuid.New(), DeviceID: d1, Type: "alarm"})
	}
	f := mustFrame(t, c, MsgResyncRequired)
	if f.Seq != 2 {
		t.Fatalf("seq %d", f.Seq)
	}
	if counterValue(t, e.metrics.WSDropped) < 4 {
		t.Fatal("dropped not counted")
	}
	for i := 0; i < 5; i++ {
		e.publish(t, contracts.TopicEventCreated, e.ta, contracts.Event{ID: uuid.New(), DeviceID: d1, Type: "alarm"})
	}
	if f, err := readFrame(t, c, 150*time.Millisecond); err == nil {
		t.Fatalf("frame while awaiting resync: %s", f.raw)
	}
	if err := c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"resync"}`)); err != nil {
		t.Fatal(err)
	}
	f = mustFrame(t, c, MsgSnapshot)
	if f.Seq != 3 {
		t.Fatalf("resync seq %d", f.Seq)
	}
	_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"ping"}`))
	if f := mustFrame(t, c, MsgPong); f.Seq != 4 {
		t.Fatalf("pong seq %d", f.Seq)
	}
}

// Revalidation on permissions.changed / user.changed / periodic, session revocation.
func TestWSRevalidationAndRevocation(t *testing.T) {
	e := newWSEnv(t, nil)
	d1 := e.dir.add(e.ta, "one")
	d2 := e.dir.add(e.ta, "two")
	op := e.users["op"]
	e.acc.set(op.UserID, d1)
	c := e.dial(t, "op", nil)
	mustFrame(t, c, MsgSnapshot)

	// unrelated permission change: nothing
	e.publish(t, contracts.TopicPermissionsChanged, e.ta, contracts.PermissionsChanged{UserIDs: []uuid.UUID{uuid.New()}})
	if f, err := readFrame(t, c, 150*time.Millisecond); err == nil {
		t.Fatalf("unexpected: %s", f.raw)
	}
	e.acc.set(op.UserID, d1, d2)
	e.publish(t, contracts.TopicPermissionsChanged, e.ta, contracts.PermissionsChanged{UserIDs: []uuid.UUID{op.UserID}})
	f := mustFrame(t, c, MsgSnapshot)
	var snap SnapshotMessage
	_ = json.Unmarshal(f.raw, &snap)
	if len(snap.Devices) != 2 {
		t.Fatalf("visible set not recomputed: %d", len(snap.Devices))
	}
	// revoking another session / user keeps the stream
	e.publish(t, contracts.TopicSessionRevoked, e.ta, contracts.SessionRevoked{UserID: op.UserID, SessionID: "other-session"})
	e.publish(t, contracts.TopicSessionRevoked, e.ta, contracts.SessionRevoked{UserID: uuid.New()})
	if f, err := readFrame(t, c, 150*time.Millisecond); err == nil {
		t.Fatalf("unexpected: %s", f.raw)
	}
	e.publish(t, contracts.TopicSessionRevoked, e.ta, contracts.SessionRevoked{UserID: op.UserID, SessionID: "s-op"})
	_, err := readFrame(t, c, 3*time.Second)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("session revoked: %v", err)
	}

	// user.changed → Revalidate fails → closed
	c2 := e.dial(t, "admin", nil)
	mustFrame(t, c2, MsgSnapshot)
	e.auth.mu.Lock()
	e.auth.deny[e.users["admin"].UserID] = true
	e.auth.mu.Unlock()
	e.publish(t, contracts.TopicUserChanged, e.ta, contracts.UserChanged{UserID: e.users["admin"].UserID, Op: "update"})
	if _, err := readFrame(t, c2, 3*time.Second); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("user changed: %v", err)
	}
}

func TestWSPeriodicRevalidation(t *testing.T) {
	e := newWSEnv(t, func(d *Deps) { d.Tracking.WSRevalidateEvery = config.Duration{Duration: 50 * time.Millisecond} })
	d1 := e.dir.add(e.ta, "one")
	d2 := e.dir.add(e.ta, "two")
	op := e.users["op"]
	e.acc.set(op.UserID, d1)
	c := e.dial(t, "op", nil)
	mustFrame(t, c, MsgSnapshot)
	// permission change without an event is detected by periodic revalidation
	e.acc.set(op.UserID, d2)
	f := mustFrame(t, c, MsgSnapshot)
	var snap SnapshotMessage
	_ = json.Unmarshal(f.raw, &snap)
	if len(snap.Devices) != 1 || snap.Devices[0].ID != d2 {
		t.Fatalf("periodic: %s", f.raw)
	}
	e.auth.mu.Lock()
	e.auth.deny[op.UserID] = true
	e.auth.mu.Unlock()
	if _, err := readFrame(t, c, 3*time.Second); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("periodic revalidation: %v", err)
	}
}

func TestWSOriginAuthAndShutdown(t *testing.T) {
	e := newWSEnv(t, nil)
	u := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/ws/v1/tracking"
	dial := func(user, origin string) (int, error) {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, resp, err := websocket.Dial(ctx, u+"?u="+user, &websocket.DialOptions{HTTPHeader: h})
		if c != nil {
			c.CloseNow()
		}
		if resp != nil {
			return resp.StatusCode, err
		}
		return 0, err
	}
	if code, _ := dial("nobody", ""); code != 401 {
		t.Fatalf("unauthenticated: %d", code)
	}
	if code, _ := dial("op", "https://evil.example"); code != 403 {
		t.Fatalf("foreign origin: %d", code)
	}
	for _, o := range []string{"", e.srv.URL, "https://app.example.com", "https://x.trusted.example"} {
		if code, err := dial("op", o); code != http.StatusSwitchingProtocols {
			t.Fatalf("origin %q: %d %v", o, code, err)
		}
	}
	c := e.dial(t, "admin", nil)
	mustFrame(t, c, MsgSnapshot)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := e.mod.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(t, c, 3*time.Second); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("shutdown close: %v", err)
	}
	if code, _ := dial("admin", ""); code != 503 {
		t.Fatalf("after shutdown: %d", code)
	}
}
