package forwarding

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

// ---------------------------------------------------------------- fakes

type fakeAccess struct {
	mu      sync.Mutex
	granted map[uuid.UUID]bool
	revoked map[uuid.UUID]bool
}

func newFakeAccess() *fakeAccess {
	return &fakeAccess{granted: map[uuid.UUID]bool{}, revoked: map[uuid.UUID]bool{}}
}
func (f *fakeAccess) Visible(_ context.Context, p *auth.Principal, _ auth.ObjectType) ([]uuid.UUID, bool, error) {
	return nil, p.IsAdmin(), nil
}
func (f *fakeAccess) CanRead(_ context.Context, p *auth.Principal, _ auth.ObjectType, _ uuid.UUID) error {
	if p.IsAdmin() {
		return nil
	}
	return httpx.ErrNotFound
}
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, _ *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t != auth.ObjForwarder {
		return errors.New("unexpected type")
	}
	f.granted[id] = true
	return nil
}
func (f *fakeAccess) RevokeObject(_ context.Context, _ pgx.Tx, _ uuid.UUID, _ auth.ObjectType, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked[id] = true
	return nil
}

type fakeDevices struct {
	contracts.DeviceDirectory // unimplemented methods panic
	devs                      map[uuid.UUID]contracts.DeviceInfo
	parents                   map[uuid.UUID]uuid.UUID
}

func (f *fakeDevices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d, ok := f.devs[id]
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, contracts.ErrUnknownDevice
	}
	return d, nil
}
func (f *fakeDevices) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	var out []contracts.DeviceInfo
	for _, id := range dedupe(ids) {
		if d, err := f.Get(ctx, tenant, id); err == nil {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeDevices) GroupAncestors(_ context.Context, _ uuid.UUID, g uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{g}
	for {
		p, ok := f.parents[g]
		if !ok {
			return out, nil
		}
		out = append(out, p)
		g = p
	}
}

type fakePositions struct {
	contracts.PositionReader
	pos map[int64]contracts.Position
}

func (f *fakePositions) Get(_ context.Context, tenant uuid.UUID, id int64) (contracts.Position, error) {
	p, ok := f.pos[id]
	if !ok || p.TenantID != tenant {
		return contracts.Position{}, pgx.ErrNoRows
	}
	return p, nil
}

// ---------------------------------------------------------------- setup

type env struct {
	db      *pgtest.DB
	s       *Service
	acc     *fakeAccess
	devs    *fakeDevices
	ta, tb  uuid.UUID
	devA    uuid.UUID
	groupA  uuid.UUID
	rootA   uuid.UUID
	devB    uuid.UUID
	localOK egress.Policy
}

func setup(t *testing.T, mut ...func(*Deps)) *env {
	t.Helper()
	db := pgtest.New(t)
	e := &env{db: db, acc: newFakeAccess(), ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
	e.devA = insertDevice(t, db, e.ta, "fwd-a-1")
	e.devB = insertDevice(t, db, e.tb, "fwd-b-1")
	e.rootA, e.groupA = uuid.New(), uuid.New()
	g := e.groupA
	e.devs = &fakeDevices{devs: map[uuid.UUID]contracts.DeviceInfo{
		e.devA: {ID: e.devA, LegacyID: 42, TenantID: e.ta, UniqueID: "fwd-a-1", Name: "Truck A", GroupID: &g, Status: contracts.StatusOnline, Attributes: map[string]any{}},
		e.devB: {ID: e.devB, LegacyID: 43, TenantID: e.tb, UniqueID: "fwd-b-1", Name: "Truck B", Status: contracts.StatusOnline, Attributes: map[string]any{}},
	}, parents: map[uuid.UUID]uuid.UUID{e.groupA: e.rootA}}
	e.localOK = egress.Policy{AllowHosts: []string{"127.0.0.1"}, Timeout: 5 * time.Second}
	d := Deps{DB: db.DB, Access: e.acc, Devices: e.devs, Egress: e.localOK, BackoffBase: time.Millisecond,
		BackoffMax: 5 * time.Millisecond, MaxAttempts: 3}
	for _, m := range mut {
		m(&d)
	}
	e.s = NewService(d)
	return e
}

func insertDevice(t *testing.T, db *pgtest.DB, tenant uuid.UUID, uniqueID string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,$2,$2) RETURNING id`,
			tenant, uniqueID).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func asUser(tenant uuid.UUID, role auth.Role) context.Context {
	return auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: role})
}

func jsonInput(url string) Input {
	return Input{Name: some("hook"), Type: some(TypeJSON), Data: some(DataPositions), URL: some(url)}
}

func positionEnv(t *testing.T, key string, tenant, dev uuid.UUID, attrs map[string]any) eventbus.Envelope {
	t.Helper()
	now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	pc := contracts.PositionCreated{Position: contracts.Position{ID: 7, TenantID: tenant, DeviceID: dev, Protocol: "osmand",
		ServerTime: now, DeviceTime: now, FixTime: now, Valid: true, Latitude: -6.3, Longitude: 106.7, Speed: 5, Attributes: attrs},
		Device: contracts.DeviceRef{TenantID: tenant, DeviceID: dev, UniqueID: "u", Name: "n"}, Latest: true}
	ev, err := eventbus.NewKeyed(key, contracts.TopicPositionCreated, 1, tenant, now, pc)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func eventEnv(t *testing.T, key string, tenant, dev uuid.UUID, typ string, posID *int64) eventbus.Envelope {
	t.Helper()
	now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	ev, err := eventbus.NewKeyed(key, contracts.TopicEventCreated, 1, tenant, now,
		contracts.Event{ID: uuid.New(), TenantID: tenant, DeviceID: dev, Type: typ, EventTime: now, PositionID: posID, Attributes: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

type recorder struct {
	mu     sync.Mutex
	reqs   []*http.Request
	bodies [][]byte
	status atomic.Int32
}

func newRecorder(t *testing.T) (*recorder, *httptest.Server) {
	rec := &recorder{}
	rec.status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.reqs = append(rec.reqs, r.Clone(context.Background()))
		rec.bodies = append(rec.bodies, b)
		rec.mu.Unlock()
		w.WriteHeader(int(rec.status.Load()))
	}))
	t.Cleanup(srv.Close)
	return rec, srv
}

func (r *recorder) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.reqs) }

func (e *env) queueRows(t *testing.T, fid uuid.UUID) int {
	t.Helper()
	var n int
	err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM forwarding_queue WHERE forwarder_id=$1`, fid).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// drain runs the worker until the queue is empty or deadline.
func (e *env) drain(t *testing.T, fid uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := e.s.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if e.queueRows(t, fid) == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("queue not drained")
}

// ---------------------------------------------------------------- tests

// TC-23-004/005: CRUD, validation, admin-only, cross-tenant, write-only secrets.
func TestForwarderCRUDPermissionsAndSecrets(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	if _, err := e.s.Create(ctx, Input{Name: some("x"), Type: some("kafka"), Data: some(DataPositions)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid type: %v", err)
	}
	if _, err := e.s.Create(ctx, Input{Name: some("x"), Type: some(TypeJSON), Data: some(DataPositions),
		DeviceIDs: some([]uuid.UUID{e.devB})}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("foreign device filter accepted: %v", err)
	}
	in := jsonInput("http://127.0.0.1:1/hook")
	in.AuthType, in.AuthUsername, in.AuthSecret = some(AuthBasic), some("user"), some("s3cret-password")
	in.SigningSecret = some("signing-secret-0123456789")
	v, err := e.s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if !e.acc.granted[v.ID] || !v.AuthSecretSet || !v.SigningSecretSet {
		t.Fatalf("grant/flags: %+v", v)
	}
	b, _ := json.Marshal(v)
	if bytes.Contains(b, []byte("s3cret-password")) || bytes.Contains(b, []byte("signing-secret")) {
		t.Fatalf("secret leaked: %s", b)
	}
	// update without secrets keeps them; explicit "" clears signing secret
	up, err := e.s.Update(ctx, v.ID, Input{Name: some("renamed"), SigningSecret: some("")})
	if err != nil || up.Name != "renamed" || !up.AuthSecretSet || up.SigningSecretSet {
		t.Fatalf("update: %+v %v", up, err)
	}
	// the explicit clear is audited as such (and never with the secret value)
	var cleared, authCleared bool
	var details string
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT (details->>'signingSecretCleared')::bool, (details->>'authSecretCleared')::bool, details::text
			FROM audit_log WHERE object_id=$1 AND action='forwarder.update'`, v.ID.String()).Scan(&cleared, &authCleared, &details)
	})
	if !cleared || authCleared || strings.Contains(details, "signing-secret") {
		t.Fatalf("clear audit: cleared=%v authCleared=%v %s", cleared, authCleared, details)
	}
	// clearing with JSON null works as well (nothing stored → not "cleared" again)
	var nullIn Input
	if err := json.Unmarshal([]byte(`{"signingSecret":null}`), &nullIn); err != nil || !nullIn.SigningSecret.Set {
		t.Fatalf("null decode: %+v %v", nullIn, err)
	}
	if up, err := e.s.Update(ctx, v.ID, nullIn); err != nil || up.SigningSecretSet {
		t.Fatalf("null clear: %+v %v", up, err)
	}
	if _, err := e.s.Update(ctx, v.ID, Input{URL: some("http://169.254.169.254/latest")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("ssrf update: %v", err)
	}
	items, _, err := e.s.List(ctx, httpx.Page{Limit: 10})
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %d %v", len(items), err)
	}
	// non-admins and other tenants
	for name, c := range map[string]context.Context{"operator": asUser(e.ta, auth.RoleOperator), "manager": asUser(e.ta, auth.RoleManager)} {
		if _, err := e.s.Get(c, v.ID); !errors.Is(err, httpx.ErrForbidden) {
			t.Errorf("%s get: %v", name, err)
		}
		if _, err := e.s.Create(c, jsonInput("https://example.com")); !errors.Is(err, httpx.ErrForbidden) {
			t.Errorf("%s create: %v", name, err)
		}
	}
	if _, err := e.s.Get(context.Background(), v.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	ctxB := asAdmin(e.tb)
	if _, err := e.s.Get(ctxB, v.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := e.s.Update(ctxB, v.ID, Input{Name: some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if _, _, err := e.s.Deliveries(ctxB, v.ID, httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant deliveries: %v", err)
	}
	if _, err := e.s.Test(ctxB, v.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant test: %v", err)
	}
	if err := e.s.Delete(ctxB, v.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	if items, _, _ := e.s.List(ctxB, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatal("tenant B lists A forwarders")
	}
	ro := pgtest.Admin(e.ta)
	ro.Readonly = true
	if err := e.s.Delete(auth.WithPrincipal(context.Background(), ro), v.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly admin delete: %v", err)
	}
	if err := e.s.Delete(ctx, v.ID); err != nil || !e.acc.revoked[v.ID] {
		t.Fatalf("delete: %v", err)
	}
	if _, err := e.s.Get(ctx, v.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	// audit rows were written for create/update/delete
	var n int
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE object_id=$1 AND action LIKE 'forwarder.%'`, v.ID.String()).Scan(&n)
	})
	if n != 4 {
		t.Fatalf("audit rows: %d", n)
	}
}

// TC-23-001/002/004: JSON position forwarding with basic auth + HMAC signing.
func TestJSONPositionDeliverySignedBasicAuth(t *testing.T) {
	e := setup(t)
	rec, srv := newRecorder(t)
	in := jsonInput(srv.URL + "/positions")
	in.AuthType, in.AuthUsername, in.AuthSecret = some(AuthBasic), some("alice"), some("pw:with:colon")
	in.SigningSecret = some("0123456789abcdef0123")
	v, err := e.s.Create(asAdmin(e.ta), in)
	if err != nil {
		t.Fatal(err)
	}
	envl := positionEnv(t, "p1", e.ta, e.devA, map[string]any{"ignition": true})
	if err := e.s.HandlePosition(context.Background(), envl); err != nil {
		t.Fatal(err)
	}
	// idempotent replay (outbox is at-least-once)
	if err := e.s.HandlePosition(context.Background(), envl); err != nil {
		t.Fatal(err)
	}
	if n := e.queueRows(t, v.ID); n != 1 {
		t.Fatalf("queue rows after replay: %d", n)
	}
	// other tenant's position never reaches tenant A's forwarder
	if err := e.s.HandlePosition(context.Background(), positionEnv(t, "pB", e.tb, e.devB, nil)); err != nil {
		t.Fatal(err)
	}
	e.drain(t, v.ID)
	if rec.count() != 1 {
		t.Fatalf("requests: %d", rec.count())
	}
	r, body := rec.reqs[0], rec.bodies[0]
	if r.Method != http.MethodPost || r.URL.Path != "/positions" || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("request: %s %s %s", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
	}
	if u, p, ok := r.BasicAuth(); !ok || u != "alice" || p != "pw:with:colon" {
		t.Fatalf("basic auth: %v %s %s", ok, u, p)
	}
	if r.Header.Get(HeaderEventID) != envl.ID {
		t.Fatalf("event id header: %s", r.Header.Get(HeaderEventID))
	}
	if !Verify("0123456789abcdef0123", r.Header.Get(HeaderSignature), body, time.Now(), time.Minute) {
		t.Fatalf("signature invalid: %s", r.Header.Get(HeaderSignature))
	}
	var pd PositionData
	if err := json.Unmarshal(body, &pd); err != nil || pd.Device.Name != "Truck A" || pd.Position.Latitude != -6.3 || pd.Position.Attributes["ignition"] != true {
		t.Fatalf("payload: %+v %v", pd, err)
	}
	got, _ := e.s.Get(asAdmin(e.ta), v.ID)
	if got.Delivered != 1 || got.QueueDepth != 0 || got.LastSuccessAt == nil {
		t.Fatalf("counters: %+v", got.Forwarder)
	}
	ds, _, err := e.s.Deliveries(asAdmin(e.ta), v.ID, httpx.Page{Limit: 10})
	if err != nil || len(ds) != 1 || ds[0].Status != StatusSuccess || ds[0].HTTPStatus == nil || *ds[0].HTTPStatus != 200 {
		t.Fatalf("deliveries: %+v %v", ds, err)
	}
}

// TC-23-002/004: URL template forwarding with bearer and static header auth.
func TestURLForwardingAndHeaderAuth(t *testing.T) {
	e := setup(t)
	rec, srv := newRecorder(t)
	in := Input{Name: some("osmand-relay"), Type: some(TypeURL), Data: some(DataPositions),
		URL:      some(srv.URL + "/?id={uniqueId}&lat={latitude}&lon={longitude}&dev={deviceId}&name={name}"),
		AuthType: some(AuthBearer), AuthSecret: some("tok-123")}
	v1, err := e.s.Create(asAdmin(e.ta), in)
	if err != nil {
		t.Fatal(err)
	}
	in2 := jsonInput(srv.URL + "/h")
	in2.AuthType, in2.AuthSecret = some(AuthHeader), some("X-Api-Key: k1\nContent-Type: application/vnd.custom+json")
	v2, err := e.s.Create(asAdmin(e.ta), in2)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.HandlePosition(context.Background(), positionEnv(t, "u1", e.ta, e.devA, nil)); err != nil {
		t.Fatal(err)
	}
	e.drain(t, v1.ID)
	e.drain(t, v2.ID)
	if rec.count() != 2 {
		t.Fatalf("requests: %d", rec.count())
	}
	var sawURL, sawHeader bool
	for _, r := range rec.reqs {
		switch r.Method {
		case http.MethodGet:
			sawURL = true
			q := r.URL.Query()
			if q.Get("id") != "fwd-a-1" || q.Get("lat") != "-6.3" || q.Get("lon") != "106.7" || q.Get("dev") != "42" || q.Get("name") != "Truck A" {
				t.Fatalf("url query: %v", q)
			}
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				t.Fatalf("bearer: %s", r.Header.Get("Authorization"))
			}
		case http.MethodPost:
			sawHeader = true
			if r.Header.Get("X-Api-Key") != "k1" || r.Header.Get("Content-Type") != "application/vnd.custom+json" {
				t.Fatalf("static headers: %v", r.Header)
			}
		}
	}
	if !sawURL || !sawHeader {
		t.Fatal("missing request kinds")
	}
}

// TC-23-001: event forwarding with type filter and embedded position.
func TestEventForwardingFilters(t *testing.T) {
	e := setup(t)
	pid := int64(99)
	e.s.d.Positions = &fakePositions{pos: map[int64]contracts.Position{pid: {ID: pid, TenantID: e.ta, DeviceID: e.devA, Latitude: 1, Longitude: 2}}}
	rec, srv := newRecorder(t)
	in := Input{Name: some("alarms"), Type: some(TypeJSON), Data: some(DataEvents), URL: some(srv.URL + "/events"),
		EventTypes: some([]string{contracts.EventAlarm})}
	v, err := e.s.Create(asAdmin(e.ta), in)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.HandleEvent(context.Background(), eventEnv(t, "e1", e.ta, e.devA, contracts.EventDeviceMoving, nil)); err != nil {
		t.Fatal(err)
	}
	if n := e.queueRows(t, v.ID); n != 0 {
		t.Fatalf("filtered type enqueued: %d", n)
	}
	if err := e.s.HandleEvent(context.Background(), eventEnv(t, "e2", e.ta, e.devA, contracts.EventAlarm, &pid)); err != nil {
		t.Fatal(err)
	}
	e.drain(t, v.ID)
	if rec.count() != 1 {
		t.Fatalf("requests: %d", rec.count())
	}
	var ed EventData
	if err := json.Unmarshal(rec.bodies[0], &ed); err != nil || ed.Event.Type != contracts.EventAlarm || ed.Position == nil || ed.Position.ID != pid || ed.Device.Name != "Truck A" {
		t.Fatalf("event payload: %+v %v", ed, err)
	}
	// malformed envelope is a permanent (dead-letter) error
	bad := eventEnv(t, "e3", e.ta, e.devA, contracts.EventAlarm, nil)
	bad.TenantID = ""
	if err := e.s.HandleEvent(context.Background(), bad); err == nil {
		t.Fatal("envelope without tenant accepted")
	}
}

// TC-23-001: device and nested group filters.
func TestDeviceAndGroupFilters(t *testing.T) {
	e := setup(t)
	other := insertDevice(t, e.db, e.ta, "fwd-a-2")
	e.devs.devs[other] = contracts.DeviceInfo{ID: other, TenantID: e.ta, UniqueID: "fwd-a-2", Name: "Other", Attributes: map[string]any{}}
	_, srv := newRecorder(t)
	byGroup := jsonInput(srv.URL)
	byGroup.GroupIDs = some([]uuid.UUID{e.rootA}) // ancestor of devA's group
	g, err := e.s.Create(asAdmin(e.ta), byGroup)
	if err != nil {
		t.Fatal(err)
	}
	byDev := jsonInput(srv.URL)
	byDev.DeviceIDs = some([]uuid.UUID{other})
	d, err := e.s.Create(asAdmin(e.ta), byDev)
	if err != nil {
		t.Fatal(err)
	}
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "f1", e.ta, e.devA, nil))
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "f2", e.ta, other, nil))
	if e.queueRows(t, g.ID) != 1 || e.queueRows(t, d.ID) != 1 {
		t.Fatalf("filters: group=%d device=%d", e.queueRows(t, g.ID), e.queueRows(t, d.ID))
	}
}

// TC-23-003: bounded queue drops the oldest items and counts them.
func TestBoundedQueueDropOldest(t *testing.T) {
	e := setup(t)
	in := jsonInput("http://127.0.0.1:1/never")
	in.MaxQueue = some(3)
	v, err := e.s.Create(asAdmin(e.ta), in)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := e.s.HandlePosition(context.Background(), positionEnv(t, fmt.Sprintf("q%d", i), e.ta, e.devA, nil)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := e.s.Get(asAdmin(e.ta), v.ID)
	if got.QueueDepth != 3 || got.Dropped != 2 || e.queueRows(t, v.ID) != 3 {
		t.Fatalf("depth=%d dropped=%d rows=%d", got.QueueDepth, got.Dropped, e.queueRows(t, v.ID))
	}
	// survivors are the newest three
	var keys []uuid.UUID
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		rows, _ := tx.Query(context.Background(), `SELECT event_id FROM forwarding_queue WHERE forwarder_id=$1 ORDER BY id`, v.ID)
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			_ = rows.Scan(&id)
			keys = append(keys, id)
		}
		return nil
	})
	for i, k := range keys {
		if k != eventbus.KeyID(fmt.Sprintf("q%d", i+2)) {
			t.Fatalf("survivor %d is %s", i, k)
		}
	}
}

// TC-23-003: retry with backoff then success; dead after max attempts.
func TestRetryThenSuccessAndDeadLetter(t *testing.T) {
	e := setup(t)
	rec, srv := newRecorder(t)
	rec.status.Store(503)
	v, err := e.s.Create(asAdmin(e.ta), jsonInput(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "r1", e.ta, e.devA, nil))
	if _, err := e.s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.queueRows(t, v.ID) != 1 {
		t.Fatal("failed item not retained for retry")
	}
	rec.status.Store(200)
	e.drain(t, v.ID)
	got, _ := e.s.Get(asAdmin(e.ta), v.ID)
	if got.Delivered != 1 || got.Failed != 1 || got.Dead != 0 || got.LastError == nil {
		t.Fatalf("counters: %+v", got.Forwarder)
	}
	ds, _, _ := e.s.Deliveries(asAdmin(e.ta), v.ID, httpx.Page{Limit: 10})
	if len(ds) != 2 || ds[0].Status != StatusSuccess || ds[0].Attempt != 2 || ds[1].Status != StatusFailure || ds[1].Attempt != 1 {
		t.Fatalf("log: %+v", ds)
	}
	// dead after MaxAttempts (3) of transient failures
	rec.status.Store(500)
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "r2", e.ta, e.devA, nil))
	e.drain(t, v.ID)
	got, _ = e.s.Get(asAdmin(e.ta), v.ID)
	if got.Dead != 1 || got.QueueDepth != 0 {
		t.Fatalf("dead: %+v", got.Forwarder)
	}
	// 4xx is permanent: dead on first attempt
	rec.status.Store(401)
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "r3", e.ta, e.devA, nil))
	if _, err := e.s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ = e.s.Get(asAdmin(e.ta), v.ID)
	if got.Dead != 2 || e.queueRows(t, v.ID) != 0 {
		t.Fatalf("4xx permanent: %+v", got.Forwarder)
	}
}

// TC-23-005: the default egress policy blocks internal destinations at
// delivery time for HTTP and raw TCP/UDP (dial-time IP check).
func TestDefaultPolicyBlocksInternalDestinations(t *testing.T) {
	e := setup(t)
	strict := NewService(Deps{DB: e.db.DB, Egress: egress.Policy{Timeout: time.Second}})
	for _, f := range []*Forwarder{
		{Type: TypeJSON, URL: "http://127.0.0.1:9/x", TimeoutMs: 1000},
		{Type: TypeJSON, URL: "http://169.254.169.254/latest/meta-data", TimeoutMs: 1000},
		{Type: TypeURL, URL: "http://10.0.0.5/?id={uniqueId}", TimeoutMs: 1000},
		{Type: TypeTCP, Address: "127.0.0.1:9", TimeoutMs: 1000},
		{Type: TypeUDP, Address: "10.1.1.1:9", TimeoutMs: 1000},
		{Type: TypeTCP, Address: "localhost:9", TimeoutMs: 1000},
	} {
		payload, _ := json.Marshal(PositionData{})
		if f.Type == TypeTCP || f.Type == TypeUDP {
			payload, _ = json.Marshal(RawData{Hex: "00"})
		}
		out := strict.deliver(context.Background(), f, uuid.New(), KindPosition, payload)
		if out.err == nil || !errors.Is(out.err, egress.ErrBlocked) || !out.permanent {
			t.Errorf("%s %s%s: want blocked permanent, got %v (perm=%v)", f.Type, f.URL, f.Address, out.err, out.permanent)
		}
	}
	// dial-time check: a hostname resolving to loopback is rejected by the dialer
	dial := egress.Policy{}.Dialer()
	if _, err := dial(context.Background(), "tcp", "localhost:9"); err == nil || !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("dialer allowed loopback hostname: %v", err)
	}
	if _, err := dial(context.Background(), "udp", "127.0.0.1:9"); !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("udp dialer allowed loopback: %v", err)
	}
	// and redirects to internal hosts are refused by the guarded client
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
	}))
	defer redirect.Close()
	out := e.s.deliver(context.Background(), &Forwarder{Type: TypeJSON, URL: redirect.URL, TimeoutMs: 2000}, uuid.New(), KindPosition, []byte(`{}`))
	if out.err == nil || !errors.Is(out.err, egress.ErrBlocked) {
		t.Fatalf("redirect to metadata: %v", out.err)
	}
}

// TC-23-001/002: raw TCP and UDP forwarding of the hex "raw" attribute.
func TestRawTCPAndUDPForwarding(t *testing.T) {
	e := setup(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tcpGot := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b, _ := io.ReadAll(c)
		tcpGot <- b
	}()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	udpGot := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 2048)
		_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, _, err := pc.ReadFrom(buf)
		if err == nil {
			udpGot <- buf[:n]
		}
	}()
	tcpF, err := e.s.Create(asAdmin(e.ta), Input{Name: some("raw-tcp"), Type: some(TypeTCP), Data: some(DataRaw), Address: some(ln.Addr().String())})
	if err != nil {
		t.Fatal(err)
	}
	udpF, err := e.s.Create(asAdmin(e.ta), Input{Name: some("raw-udp"), Type: some(TypeUDP), Data: some(DataRaw), Address: some(pc.LocalAddr().String())})
	if err != nil {
		t.Fatal(err)
	}
	frame := []byte{0x78, 0x78, 0x0d, 0x01, 0x03, 0x55}
	// position without raw attribute is skipped and counted
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "noraw", e.ta, e.devA, nil))
	_ = e.s.HandlePosition(context.Background(), positionEnv(t, "raw1", e.ta, e.devA, map[string]any{"raw": hex.EncodeToString(frame)}))
	e.drain(t, tcpF.ID)
	e.drain(t, udpF.ID)
	select {
	case b := <-tcpGot:
		if !bytes.Equal(b, frame) {
			t.Fatalf("tcp got %x", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no tcp data")
	}
	select {
	case b := <-udpGot:
		if !bytes.Equal(b, frame) {
			t.Fatalf("udp got %x", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no udp data")
	}
	got, _ := e.s.Get(asAdmin(e.ta), tcpF.ID)
	if got.Skipped != 1 || got.Delivered != 1 {
		t.Fatalf("raw counters: %+v", got.Forwarder)
	}
}

// TC-23-005: delivery log pagination and the synchronous test endpoint (HTTP level).
func TestHandlerTestEndpointAndDeliveryPagination(t *testing.T) {
	e := setup(t)
	rec, srv := newRecorder(t)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var p *auth.Principal
			switch req.Header.Get("X-Test-As") {
			case "admin":
				p = pgtest.Admin(e.ta)
			case "other":
				p = pgtest.Admin(e.tb)
			case "operator":
				p = &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
			}
			if p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	(&Module{Service: e.s}).Routes(r)
	do := func(as, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-Test-As", as)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	w := do("admin", http.MethodPost, "/forwarders", `{"name":"h","type":"json","data":"events","url":"`+srv.URL+`","signingSecret":"abcdefghijklmnop","bogus":1}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}
	w = do("admin", http.MethodPost, "/forwarders", `{"name":"h","type":"json","data":"events","url":"`+srv.URL+`","signingSecret":"abcdefghijklmnop"}`)
	if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), "abcdefghijklmnop") {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var v struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	for i := 0; i < 3; i++ {
		w = do("admin", http.MethodPost, "/forwarders/"+v.ID.String()+"/test", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
			t.Fatalf("test: %d %s", w.Code, w.Body)
		}
	}
	if rec.count() != 3 || rec.reqs[0].Header.Get(HeaderSignature) == "" {
		t.Fatalf("test deliveries: %d", rec.count())
	}
	var ed EventData
	if err := json.Unmarshal(rec.bodies[0], &ed); err != nil || ed.Event.Type != "test" {
		t.Fatalf("synthetic payload: %s", rec.bodies[0])
	}
	w = do("admin", http.MethodGet, "/forwarders/"+v.ID.String()+"/deliveries?limit=2", "")
	var page struct {
		Items      []Delivery `json:"items"`
		NextCursor string     `json:"nextCursor"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if w.Code != 200 || len(page.Items) != 2 || page.NextCursor == "" || !page.Items[0].Test {
		t.Fatalf("page1: %d %s", w.Code, w.Body)
	}
	w = do("admin", http.MethodGet, "/forwarders/"+v.ID.String()+"/deliveries?limit=2&cursor="+page.NextCursor, "")
	page.NextCursor = ""
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("page2: %s", w.Body)
	}
	// failing destination reports the error without failing the request
	rec.status.Store(500)
	w = do("admin", http.MethodPost, "/forwarders/"+v.ID.String()+"/test", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":false`) || !strings.Contains(w.Body.String(), `"httpStatus":500`) {
		t.Fatalf("failing test: %s", w.Body)
	}
	for _, c := range []struct {
		as, method, path string
		code             int
	}{
		{"other", http.MethodGet, "/forwarders/" + v.ID.String(), 404},
		{"other", http.MethodPost, "/forwarders/" + v.ID.String() + "/test", 404},
		{"operator", http.MethodGet, "/forwarders", 403},
		{"", http.MethodGet, "/forwarders", 401},
		{"admin", http.MethodGet, "/forwarders/not-a-uuid", 404},
		{"admin", http.MethodDelete, "/forwarders/" + v.ID.String(), 204},
	} {
		if w := do(c.as, c.method, c.path, ""); w.Code != c.code {
			t.Errorf("%s %s %s: %d want %d", c.as, c.method, c.path, w.Code, c.code)
		}
	}
}

// TC-23-005: delivery-log retention purge.
func TestPurgeDeliveries(t *testing.T) {
	e := setup(t)
	v, err := e.s.Create(asAdmin(e.ta), jsonInput("https://example.com/x"))
	if err != nil {
		t.Fatal(err)
	}
	e.db.Exec(t, `INSERT INTO forwarding_deliveries (tenant_id, forwarder_id, kind, status, created_at) VALUES
		($1,$2,'position','success', now() - interval '30 days'), ($1,$2,'position','success', now())`, e.ta, v.ID)
	n, err := e.s.PurgeDeliveries(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if jobs := (&Module{Service: e.s}).Jobs(); len(jobs) != 1 || jobs[0].Run(context.Background()) != nil {
		t.Fatal("job")
	}
}

// Module contract.
func TestManifestAndConsumers(t *testing.T) {
	m := &Module{Service: setup(t).s}
	mf := m.Manifest()
	if mf.ID != "forwarding" || mf.Required || len(mf.Dependencies) != 2 {
		t.Fatalf("%+v", mf)
	}
	cs := m.Consumers()
	if len(cs) != 2 || cs[0].Topics[0] != contracts.TopicPositionCreated || cs[1].Topics[0] != contracts.TopicEventCreated {
		t.Fatalf("%+v", cs)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
