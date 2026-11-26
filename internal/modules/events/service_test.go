package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

// ---------------------------------------------------------------- fakes

type fakePositions struct {
	mu       sync.Mutex
	previous map[uuid.UUID][]contracts.Position // device → positions (any order)
	latest   map[uuid.UUID]contracts.Position
	err      error
}

func newFakePositions() *fakePositions {
	return &fakePositions{previous: map[uuid.UUID][]contracts.Position{}, latest: map[uuid.UUID]contracts.Position{}}
}

func (f *fakePositions) add(p contracts.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previous[p.DeviceID] = append(f.previous[p.DeviceID], p)
}

func (f *fakePositions) setLatest(p contracts.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latest[p.DeviceID] = p
}

func (f *fakePositions) Previous(_ context.Context, tenant, device uuid.UUID, t time.Time) (*contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var best *contracts.Position
	for _, p := range f.previous[device] {
		if p.TenantID == tenant && p.FixTime.Before(t) && (best == nil || p.FixTime.After(best.FixTime)) {
			pp := p
			best = &pp
		}
	}
	return best, nil
}
func (f *fakePositions) Latest(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []contracts.Position
	for _, id := range ids {
		if p, ok := f.latest[id]; ok && p.TenantID == tenant {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakePositions) Get(context.Context, uuid.UUID, int64) (contracts.Position, error) {
	return contracts.Position{}, errors.New("not used")
}
func (f *fakePositions) LatestAll(context.Context, uuid.UUID) ([]contracts.Position, error) {
	return nil, errors.New("not used")
}
func (f *fakePositions) Range(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time, int, *contracts.Cursor) ([]contracts.Position, error) {
	return nil, errors.New("not used")
}
func (f *fakePositions) UpdateAddress(context.Context, uuid.UUID, int64, time.Time, string) error {
	return errors.New("not used")
}

type statusCall struct {
	Tenant, Device uuid.UUID
	Status         string
}

type fakeDirectory struct {
	mu       sync.Mutex
	devices  map[uuid.UUID]contracts.DeviceInfo
	attrs    map[uuid.UUID]map[string]any
	groups   map[uuid.UUID][]uuid.UUID
	calls    []statusCall
	attrErr  error
	setErr   error
	listErr  error
	getCount int
}

func newFakeDirectory() *fakeDirectory {
	return &fakeDirectory{devices: map[uuid.UUID]contracts.DeviceInfo{}, attrs: map[uuid.UUID]map[string]any{},
		groups: map[uuid.UUID][]uuid.UUID{}}
}

func (f *fakeDirectory) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCount++
	d, ok := f.devices[id]
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return d, nil
}
func (f *fakeDirectory) EffectiveAttributes(_ context.Context, tenant, id uuid.UUID) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attrErr != nil {
		return nil, f.attrErr
	}
	d, ok := f.devices[id]
	if !ok || d.TenantID != tenant {
		return nil, httpx.NotFound("device")
	}
	out := map[string]any{}
	for k, v := range f.attrs[id] {
		out[k] = v
	}
	return out, nil
}
func (f *fakeDirectory) ListAll(_ context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []contracts.DeviceInfo
	for _, d := range f.devices {
		if d.TenantID == tenant {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeDirectory) DevicesInGroups(_ context.Context, tenant uuid.UUID, gids []uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []uuid.UUID
	for _, g := range gids {
		out = append(out, f.groups[g]...)
	}
	return out, nil
}
func (f *fakeDirectory) SetStatus(_ context.Context, tenant, id uuid.UUID, status string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.calls = append(f.calls, statusCall{tenant, id, status})
	d := f.devices[id]
	d.Status = status
	f.devices[id] = d
	return nil
}
func (f *fakeDirectory) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errors.New("not used")
}
func (f *fakeDirectory) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) GroupAncestors(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errors.New("not used")
}
func (f *fakeDirectory) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errors.New("not used")
}

type fakeDeviceAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID][]uuid.UUID
}

func (f *fakeDeviceAccess) link(user, device uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links[user] = append(f.links[user], device)
}
func (f *fakeDeviceAccess) VisibleDevices(_ context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID]...), false, nil
}
func (f *fakeDeviceAccess) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	ids, all, _ := f.VisibleDevices(ctx, p)
	if all {
		return nil
	}
	for _, x := range ids {
		if x == id {
			return nil
		}
	}
	return httpx.NotFound("device")
}
func (f *fakeDeviceAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}

type fakeGeofences struct {
	mu   sync.Mutex
	in   map[uuid.UUID][]contracts.GeofenceInfo // device → containing geofences
	err  error
	hits int
}

func (f *fakeGeofences) Containing(_ context.Context, _, device uuid.UUID, _, _ float64, _ time.Time) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits++
	if f.err != nil {
		return nil, f.err
	}
	var ids []uuid.UUID
	for _, g := range f.in[device] {
		ids = append(ids, g.ID)
	}
	return ids, nil
}
func (f *fakeGeofences) GetMany(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]contracts.GeofenceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.GeofenceInfo
	for _, list := range f.in {
		for _, g := range list {
			for _, id := range ids {
				if g.ID == id {
					out = append(out, g)
				}
			}
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- harness

type harness struct {
	db     *pgtest.DB
	svc    *Service
	pos    *fakePositions
	dir    *fakeDirectory
	access *fakeDeviceAccess
	geo    *fakeGeofences
	ob     *outbox.Outbox
	bus    *eventbus.Bus
	ta, tb uuid.UUID
	now    time.Time
	mu     sync.Mutex
}

func newHarness(t *testing.T) *harness { return newHarnessOpts(t, outbox.Options{}) }

func newHarnessOpts(t *testing.T, opts outbox.Options) *harness {
	t.Helper()
	db := pgtest.New(t)
	h := &harness{db: db, pos: newFakePositions(), dir: newFakeDirectory(),
		access: &fakeDeviceAccess{links: map[uuid.UUID][]uuid.UUID{}}, geo: &fakeGeofences{in: map[uuid.UUID][]contracts.GeofenceInfo{}},
		bus: eventbus.NewBus(), now: t0.Add(24 * time.Hour)}
	h.ta, h.tb = db.Tenant(t, "A"), db.Tenant(t, "B")
	h.ob = outbox.New(db.DB, opts, nil)
	cfg := config.Default()
	cfg.Events.IgnoreDuplicateAlerts = true
	h.svc = NewService(Deps{DB: db.DB, Devices: h.access, Directory: h.dir, Positions: h.pos, Geofences: h.geo,
		Outbox: h.ob, Bus: h.bus, Events: cfg.Events, Trips: cfg.Trips, Tracking: cfg.Tracking,
		Now: func() time.Time { h.mu.Lock(); defer h.mu.Unlock(); return h.now }})
	for _, c := range (&Module{Service: h.svc}).Consumers() {
		if err := h.ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *harness) setNow(t time.Time) { h.mu.Lock(); h.now = t; h.mu.Unlock() }

// device inserts a device row (FK fixture) and registers it in the fake directory.
func (h *harness) device(t *testing.T, tenant uuid.UUID, attrs map[string]any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := h.db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1, $2, 'dev') RETURNING id`,
			tenant, "evt-"+uuid.NewString()[:12]).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.dir.mu.Lock()
	h.dir.devices[id] = contracts.DeviceInfo{ID: id, TenantID: tenant, Status: contracts.StatusUnknown}
	h.dir.attrs[id] = attrs
	h.dir.mu.Unlock()
	return id
}

func (h *harness) envelope(t *testing.T, tenant uuid.UUID, p contracts.Position, group *uuid.UUID) eventbus.Envelope {
	t.Helper()
	p.TenantID = tenant
	e, err := eventbus.NewKeyed(fmt.Sprintf("position:%d", p.ID), contracts.TopicPositionCreated, 1, tenant, p.FixTime,
		contracts.PositionCreated{Position: p, Device: contracts.DeviceRef{TenantID: tenant, DeviceID: p.DeviceID, GroupID: group}, Latest: true})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// deliver hands positions to the consumer (after "committing" them to the reader).
func (h *harness) deliver(t *testing.T, tenant uuid.UUID, ps ...contracts.Position) {
	t.Helper()
	for _, p := range ps {
		p.TenantID = tenant
		h.pos.add(p)
		if err := h.svc.HandlePositionCreated(context.Background(), h.envelope(t, tenant, p, nil)); err != nil {
			t.Fatalf("handle %d: %v", p.ID, err)
		}
	}
}

type row struct {
	Type, Key string
	PosID     *int64
	Attrs     map[string]any
}

func (h *harness) events(t *testing.T, tenant, device uuid.UUID) []row {
	t.Helper()
	var out []row
	err := h.db.ReadTx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT type, dedupe_key, position_id, attributes FROM events
			WHERE tenant_id=$1 AND device_id=$2 ORDER BY legacy_id`, tenant, device)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.Type, &r.Key, &r.PosID, &r.Attrs); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func rowTypes(rs []row) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r.Type)
	}
	return out
}

func (h *harness) state(t *testing.T, tenant, device uuid.UUID) *stateRow {
	t.Helper()
	var st *stateRow
	err := h.db.ReadTx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		st, err = h.svc.repo.getState(context.Background(), tx, tenant, device)
		return err
	})
	if database.IsNoRows(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func asPrincipal(p *auth.Principal) context.Context {
	return auth.WithPrincipal(context.Background(), p)
}

func countOutbox(t *testing.T, h *harness, consumer string) int {
	t.Helper()
	var n int
	err := h.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE consumer=$1`, consumer).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func emitTx(h *harness, tenant uuid.UUID, ev contracts.NewEvent) (bool, error) {
	var created bool
	err := h.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		created, err = h.svc.Emit(context.Background(), tx, ev)
		return err
	})
	return created, err
}

// ---------------------------------------------------------------- emitter / dedupe (TC-13-009, TC-13-007)

func TestEmitDedupeOutboxAndLive(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	sub := h.bus.Subscribe(16, contracts.TopicEventCreated)
	defer sub.Close()

	mid := uuid.New()
	pid := int64(42)
	ev := MaintenanceEvent(h.ta, dev, mid, &pid, 3, t0, map[string]any{"type": "totalDistance"})
	created, err := emitTx(h, h.ta, ev)
	if err != nil || !created {
		t.Fatalf("first emit: %v %v", created, err)
	}
	// duplicate (retried producer / replayed outbox delivery)
	if created, err = emitTx(h, h.ta, ev); err != nil || created {
		t.Fatalf("duplicate emit: %v %v", created, err)
	}
	// next period is a different occurrence
	if created, _ = emitTx(h, h.ta, MaintenanceEvent(h.ta, dev, mid, &pid, 4, t0, nil)); !created {
		t.Fatal("next maintenance period must create a new event")
	}
	cmd := uuid.New()
	for i := 0; i < 3; i++ {
		c, err := emitTx(h, h.ta, CommandResultEvent(h.ta, dev, cmd, " OK ", nil, t0))
		if err != nil || c != (i == 0) {
			t.Fatalf("command result #%d: %v %v", i, c, err)
		}
	}
	if c, _ := emitTx(h, h.ta, QueuedCommandSentEvent(h.ta, dev, cmd, t0)); !c {
		t.Fatal("queued command sent")
	}
	rs := h.events(t, h.ta, dev)
	if got := rowTypes(rs); fmt.Sprint(got) != fmt.Sprint([]string{"maintenance", "maintenance", "commandResult", "queuedCommandSent"}) {
		t.Fatalf("rows: %v", got)
	}
	if rs[2].Attrs["result"] != "OK" || rs[0].Attrs["period"] != 3.0 {
		t.Fatalf("attributes: %+v", rs)
	}
	// same key in another tenant is a different event (dedupe is per tenant)
	devB := h.device(t, h.tb, nil)
	if c, _ := emitTx(h, h.tb, CommandResultEvent(h.tb, devB, cmd, "OK", nil, t0)); !c {
		t.Fatal("tenant B event")
	}
	if n := countOutbox(t, h, ConsumerLive); n != 5 {
		t.Fatalf("outbox rows for live consumer: %d", n)
	}
	// live consumer re-publishes only committed events
	if _, err := h.ob.RunOnce(context.Background(), ConsumerLive); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		select {
		case e := <-sub.C:
			var got contracts.Event
			if err := e.Decode(&got); err != nil || got.ID.String() != e.ID {
				t.Fatalf("live envelope: %+v %v", got, err)
			}
			seen[e.ID] = true
		case <-time.After(5 * time.Second):
			t.Fatal("live event not published")
		}
	}
	if !seen[EventID(h.ta, ev.Key).String()] {
		t.Fatal("deterministic event id not used")
	}
	// rolled-back emit leaves no event and no outbox row
	errBoom := errors.New("boom")
	err = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		if _, err := h.svc.Emit(context.Background(), tx, CommandResultEvent(h.ta, dev, uuid.New(), "x", nil, t0)); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) || len(h.events(t, h.ta, dev)) != 4 || countOutbox(t, h, ConsumerLive) != 5 {
		t.Fatal("rollback must discard event and outbox row")
	}
}

func TestEmitValidation(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	good := contracts.NewEvent{TenantID: h.ta, DeviceID: dev, Type: contracts.EventAlarm, Key: "k", EventTime: t0}
	bad := []contracts.NewEvent{
		func() contracts.NewEvent { e := good; e.TenantID = uuid.Nil; return e }(),
		func() contracts.NewEvent { e := good; e.DeviceID = uuid.Nil; return e }(),
		func() contracts.NewEvent { e := good; e.Type = ""; return e }(),
		func() contracts.NewEvent { e := good; e.Type = " alarm"; return e }(),
		func() contracts.NewEvent { e := good; e.Key = ""; return e }(),
		func() contracts.NewEvent { e := good; e.Key = string(make([]byte, 513)); return e }(),
		func() contracts.NewEvent { e := good; e.EventTime = time.Time{}; return e }(),
		func() contracts.NewEvent {
			e := good
			e.Attributes = map[string]any{"big": string(make([]byte, MaxAttributesBytes))}
			return e
		}(),
	}
	for i, e := range bad {
		if _, err := emitTx(h, h.ta, e); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("case %d: want validation error, got %v", i, err)
		}
	}
	// unknown device → database error (FK), never a silent success
	e := good
	e.DeviceID = uuid.New()
	if _, err := emitTx(h, h.ta, e); err == nil || !database.IsForeignKeyViolation(err) {
		t.Fatalf("unknown device: %v", err)
	}
	// device from another tenant cannot be referenced
	devB := h.device(t, h.tb, nil)
	e.DeviceID = devB
	if _, err := emitTx(h, h.ta, e); err == nil {
		t.Fatal("cross-tenant device accepted")
	}
	if c, err := emitTx(h, h.ta, good); err != nil || !c {
		t.Fatalf("valid event: %v", err)
	}
}

// ---------------------------------------------------------------- reader + API (TC-13-009)

func TestReaderAndListPermissions(t *testing.T) {
	h := newHarness(t)
	d1 := h.device(t, h.ta, nil)
	d2 := h.device(t, h.ta, nil)
	dB := h.device(t, h.tb, nil)
	for i := 0; i < 5; i++ {
		at := t0.Add(time.Duration(i) * time.Minute)
		if _, err := emitTx(h, h.ta, contracts.NewEvent{TenantID: h.ta, DeviceID: d1, Type: contracts.EventAlarm, Key: fmt.Sprintf("a%d", i),
			EventTime: at, Attributes: map[string]any{"alarm": "sos"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := emitTx(h, h.ta, contracts.NewEvent{TenantID: h.ta, DeviceID: d2, Type: contracts.EventDeviceOnline, Key: "o", EventTime: t0}); err != nil {
		t.Fatal(err)
	}
	if _, err := emitTx(h, h.tb, contracts.NewEvent{TenantID: h.tb, DeviceID: dB, Type: contracts.EventAlarm, Key: "b", EventTime: t0}); err != nil {
		t.Fatal(err)
	}
	from, to := t0.Add(-time.Hour), t0.Add(time.Hour)

	// contracts.EventReader
	all, err := h.svc.Range(context.Background(), h.ta, nil, nil, from, to, 0, 0)
	if err != nil || len(all) != 6 {
		t.Fatalf("range all: %d %v", len(all), err)
	}
	only, _ := h.svc.Range(context.Background(), h.ta, []uuid.UUID{d1}, []string{contracts.EventAlarm}, from, to, 2, 1)
	if len(only) != 2 || !only[0].EventTime.Equal(t0.Add(time.Minute)) {
		t.Fatalf("range paged: %+v", only)
	}
	if got, _ := h.svc.Range(context.Background(), h.ta, nil, nil, to, from, 10, 0); len(got) != 0 {
		t.Fatal("inverted range must be empty")
	}
	e, err := h.svc.Get(context.Background(), h.ta, all[0].ID)
	if err != nil || e.Attributes["alarm"] != "sos" || e.LegacyID == 0 {
		t.Fatalf("get: %+v %v", e, err)
	}
	if _, err := h.svc.Get(context.Background(), h.tb, all[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant reader get: %v", err)
	}

	admin := asPrincipal(pgtest.Admin(h.ta))
	items, next, err := h.svc.List(admin, ListFilter{From: from, To: to, Page: httpx.Page{Limit: 4}})
	if err != nil || len(items) != 4 || next == "" {
		t.Fatalf("admin list page: %d %q %v", len(items), next, err)
	}
	items, next, _ = h.svc.List(admin, ListFilter{From: from, To: to, Page: httpx.Page{Limit: 4, Offset: 4}})
	if len(items) != 2 || next != "" {
		t.Fatalf("second page: %d %q", len(items), next)
	}
	items, _, _ = h.svc.List(admin, ListFilter{DeviceIDs: []uuid.UUID{d2}, From: from, To: to, Page: httpx.Page{Limit: 10}})
	if len(items) != 1 || items[0].Type != contracts.EventDeviceOnline {
		t.Fatalf("device filter: %+v", items)
	}
	items, _, _ = h.svc.List(admin, ListFilter{Types: []string{contracts.EventDeviceOnline}, From: from, To: to, Page: httpx.Page{Limit: 10}})
	if len(items) != 1 {
		t.Fatalf("type filter: %d", len(items))
	}

	// operator linked to d2 only
	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	h.access.link(op.UserID, d2)
	opCtx := asPrincipal(op)
	items, _, err = h.svc.List(opCtx, ListFilter{From: from, To: to, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 || items[0].DeviceID != d2 {
		t.Fatalf("operator visible events: %+v %v", items, err)
	}
	if _, _, err := h.svc.List(opCtx, ListFilter{DeviceIDs: []uuid.UUID{d1}, From: from, To: to, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("operator unlinked device: %v", err)
	}
	if _, err := h.svc.GetVisible(opCtx, all[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("operator unlinked event: %v", err)
	}
	none := asPrincipal(&auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer})
	if items, _, err := h.svc.List(none, ListFilter{From: from, To: to, Page: httpx.Page{Limit: 10}}); err != nil || len(items) != 0 {
		t.Fatalf("user without devices: %d %v", len(items), err)
	}
	// cross-tenant: tenant B admin cannot read tenant A events or devices
	adminB := asPrincipal(pgtest.Admin(h.tb))
	if _, err := h.svc.GetVisible(adminB, all[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, _, err := h.svc.List(adminB, ListFilter{DeviceIDs: []uuid.UUID{d1}, From: from, To: to, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device filter: %v", err)
	}
	items, _, _ = h.svc.List(adminB, ListFilter{From: from, To: to, Page: httpx.Page{Limit: 10}})
	if len(items) != 1 || items[0].DeviceID != dB {
		t.Fatalf("tenant B sees: %+v", items)
	}
	// unauthenticated and invalid ranges
	if _, _, err := h.svc.List(context.Background(), ListFilter{From: from, To: to}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := h.svc.GetVisible(context.Background(), all[0].ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous get: %v", err)
	}
	if _, _, err := h.svc.List(admin, ListFilter{From: to, To: from}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("inverted: %v", err)
	}
	if _, _, err := h.svc.List(admin, ListFilter{From: from, To: from.Add(400 * 24 * time.Hour)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range too large: %v", err)
	}
	if _, err := ValidTypes([]string{"alarm,bogus"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unknown type: %v", err)
	}
	if ts, err := ValidTypes([]string{"alarm", "allEvents"}); err != nil || ts != nil {
		t.Fatalf("allEvents: %v %v", ts, err)
	}
}

// ---------------------------------------------------------------- position consumer

// fixtureDrive is a deterministic drive: parked with ignition off, ignition
// on, drive above the speed limit, alarms, fuel drop, driver login, message,
// stop and ignition off.
func fixtureDrive(dev uuid.UUID) []contracts.Position {
	type step struct {
		min   int
		speed float64
		attrs map[string]any
	}
	steps := []step{
		{0, 0, map[string]any{"ignition": false, "fuel": 60.0}},
		{1, 0, map[string]any{"ignition": true, "fuel": 60.0}},
		{2, 15, map[string]any{"ignition": true, "fuel": 60.0, "driverUniqueId": "DRV1"}},
		{3, 35, map[string]any{"ignition": true, "fuel": 59.0, "driverUniqueId": "DRV1", "alarm": "sos"}},
		{4, 36, map[string]any{"ignition": true, "fuel": 58.0, "driverUniqueId": "DRV1", "alarm": "sos,hardBraking"}},
		{5, 15, map[string]any{"ignition": true, "fuel": 50.0, "driverUniqueId": "DRV1", "message": "hello base"}},
		{6, 0, map[string]any{"ignition": true, "fuel": 50.0, "driverUniqueId": "DRV1"}},
		{12, 0, map[string]any{"ignition": true, "fuel": 50.0, "driverUniqueId": "DRV1"}},
		{13, 0, map[string]any{"ignition": false, "fuel": 50.0, "driverUniqueId": "DRV1"}},
	}
	var out []contracts.Position
	total := 0.0
	for i, s := range steps {
		total += s.speed * 60
		// the device only moves while driving (longitude follows the odometer)
		out = append(out, contracts.Position{ID: int64(100 + i), DeviceID: dev, FixTime: t0.Add(time.Duration(s.min) * time.Minute),
			ServerTime: t0.Add(time.Duration(s.min) * time.Minute), Valid: true, Latitude: 52.5,
			Longitude: 13.4 + total/(metresPerDegree*math.Cos(52.5*math.Pi/180)),
			Speed:     s.speed, TotalDistance: total, Attributes: s.attrs})
	}
	return out
}

// expectedDrive is the default (upstream report.trip.newLogic=true,
// NewMotionProcessor: minDistance 200 m, minDuration 180 s) event sequence.
var expectedDrive = []string{
	contracts.EventIgnitionOn,      // 101
	contracts.EventDeviceMoving,    // 102 is 900 m from the event position → moving, walked back to 101 (departure)
	contracts.EventDriverChanged,   // 102
	contracts.EventAlarm,           // 103 sos (stateless detectors run first)
	contracts.EventAlarm,           // 104 hardBraking (sos duplicate suppressed)
	contracts.EventDeviceOverspeed, // 104 (limit 30, 60s ≥ minimal duration 15s)
	contracts.EventTextMessage,     // 105
	contracts.EventDeviceFuelDrop,  // 105 58 → 50
	contracts.EventDeviceStopped,   // 108: whole deque (106, 107) within 200 m and 108-106 ≥ 180 s
	contracts.EventIgnitionOff,     // 108
}

// expectedDriveLegacy is the old MotionProcessor sequence (report.trip.newLogic=false).
var expectedDriveLegacy = []string{
	contracts.EventIgnitionOn,      // 101
	contracts.EventDriverChanged,   // 102
	contracts.EventAlarm,           // 103 sos (stateless detectors run first)
	contracts.EventDeviceMoving,    // 103 confirms motion started at 102
	contracts.EventAlarm,           // 104 hardBraking (sos duplicate suppressed)
	contracts.EventDeviceOverspeed, // 104 (limit 30, 60s ≥ minimal duration 15s)
	contracts.EventTextMessage,     // 105
	contracts.EventDeviceFuelDrop,  // 105 58 → 50
	contracts.EventDeviceStopped,   // 107 confirms stop started at 106
	contracts.EventIgnitionOff,     // 108
}

func TestPositionConsumerDriveFixture(t *testing.T) {
	t.Run("newLogic", func(t *testing.T) { runDriveFixture(t, false, expectedDrive, 101, 108) })
	t.Run("legacyLogic", func(t *testing.T) { runDriveFixture(t, true, expectedDriveLegacy, 102, 106) })
}

func runDriveFixture(t *testing.T, legacy bool, want []string, movingPos, stoppedPos int64) {
	h := newHarness(t)
	h.svc.d.LegacyMotionLogic = legacy
	// the overspeed expectation relies on a 15 s minimal duration (default is 0, upstream)
	dev := h.device(t, h.ta, map[string]any{"speedLimit": 30.0, "event.overspeed.minimalDuration": 15.0})
	ps := fixtureDrive(dev)
	h.deliver(t, h.ta, ps...)
	rs := h.events(t, h.ta, dev)
	if fmt.Sprint(rowTypes(rs)) != fmt.Sprint(want) {
		t.Fatalf("events:\n got %v\nwant %v", rowTypes(rs), want)
	}
	expectedDrive := want
	byType := map[string]row{}
	for _, r := range rs {
		byType[r.Type+fmt.Sprint(r.Attrs["alarm"])] = r
	}
	if r := byType["deviceMoving<nil>"]; *r.PosID != movingPos {
		t.Fatalf("moving attribution: %+v, want position %d", r, movingPos)
	}
	if r := byType["deviceStopped<nil>"]; *r.PosID != stoppedPos {
		t.Fatalf("stopped attribution: %+v, want position %d", r, stoppedPos)
	}
	if r := byType["deviceOverspeed<nil>"]; r.Attrs["speedLimit"] != 30.0 || r.Attrs["speed"] != 36.0 {
		t.Fatalf("overspeed attributes: %+v", r)
	}
	if _, ok := byType["alarmhardBraking"]; !ok {
		t.Fatal("hardBraking alarm missing")
	}
	st := h.state(t, h.ta, dev)
	if st == nil || *st.LastPosID != 108 || st.State.Last == nil || *st.State.Last.Ignition {
		t.Fatalf("state: %+v", st)
	}

	// replaying the whole stream (outbox redelivery after crash) creates nothing new
	h.deliver(t, h.ta, ps...)
	if n := len(h.events(t, h.ta, dev)); n != len(expectedDrive) {
		t.Fatalf("replay created events: %d", n)
	}
	if st2 := h.state(t, h.ta, dev); *st2.LastPosID != 108 || stateJSON(t, st2) != stateJSON(t, st) {
		t.Fatalf("replay rewound state: %+v", st2)
	}
	// event.created enqueued once per event for the live consumer
	if n := countOutbox(t, h, ConsumerLive); n != len(expectedDrive) {
		t.Fatalf("outbox rows: %d", n)
	}
}

func TestPositionConsumerDuplicateAndLate(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	ps := fixtureDrive(dev)
	h.deliver(t, h.ta, ps[:6]...)
	before := h.events(t, h.ta, dev)

	// duplicate envelope of the newest position: idempotent
	h.deliver(t, h.ta, ps[5])
	if len(h.events(t, h.ta, dev)) != len(before) {
		t.Fatal("duplicate created events")
	}

	// late position (fix before the last processed one) with an alarm and an
	// ignition flip: the alarm is recorded (late=true), stateful detectors are skipped
	late := contracts.Position{ID: 999, DeviceID: dev, FixTime: t0.Add(150 * time.Second), ServerTime: t0.Add(time.Hour),
		Latitude: 52.5, Longitude: 13.4, Speed: 0, Attributes: map[string]any{"ignition": false, "alarm": "tow,sos", "fuel": 0.0}}
	stBefore := h.state(t, h.ta, dev)
	h.deliver(t, h.ta, late)
	after := h.events(t, h.ta, dev)
	added := after[len(before):]
	// previous position by fix time (ps[2] at 2min) had no alarm → both reported
	if fmt.Sprint(rowTypes(added)) != fmt.Sprint([]string{"alarm", "alarm"}) || added[0].Attrs["late"] != true {
		t.Fatalf("late events: %+v", added)
	}
	stAfter := h.state(t, h.ta, dev)
	if *stAfter.LastPosID != *stBefore.LastPosID || !stAfter.LastFix.Equal(*stBefore.LastFix) ||
		stateJSON(t, stAfter) != stateJSON(t, stBefore) {
		t.Fatal("late position rewound live state")
	}
	if !stAfter.LastSeenAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("late position still counts as activity: %v", stAfter.LastSeenAt)
	}
	// replayed late position: no duplicates
	h.deliver(t, h.ta, late)
	if len(h.events(t, h.ta, dev)) != len(after) {
		t.Fatal("replayed late position duplicated events")
	}
	// continuing the in-order stream yields the same events as an uninterrupted run
	h.deliver(t, h.ta, ps[6:]...)
	got := rowTypes(h.events(t, h.ta, dev))
	h2 := newHarness(t)
	dev2 := h2.device(t, h2.ta, nil)
	h2.deliver(t, h2.ta, fixtureDrive(dev2)...)
	want := rowTypes(h2.events(t, h2.ta, dev2))
	want = append(want[:len(before)], append([]string{"alarm", "alarm"}, want[len(before):]...)...)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("stream with late position:\n got %v\nwant %v", got, want)
	}
}

func TestPositionConsumerFailurePaths(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	ctx := context.Background()
	var perm outbox.PermanentError

	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, h.ta, t0, []byte(`{"position":"x"}`))
	if err := h.svc.HandlePositionCreated(ctx, bad); !errors.As(err, &perm) {
		t.Fatalf("undecodable: %v", err)
	}
	p := contracts.Position{ID: 1, DeviceID: dev, FixTime: t0, Attributes: map[string]any{}}
	env := h.envelope(t, h.ta, p, nil)
	env.TenantID = h.tb.String()
	if err := h.svc.HandlePositionCreated(ctx, env); !errors.As(err, &perm) {
		t.Fatalf("tenant mismatch: %v", err)
	}
	noFix, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, h.ta, t0,
		[]byte(fmt.Sprintf(`{"position":{"id":2,"deviceId":%q,"attributes":{}},"device":{"deviceId":%q},"latest":true}`, dev, dev)))
	if err := h.svc.HandlePositionCreated(ctx, noFix); !errors.As(err, &perm) {
		t.Fatalf("missing fix time: %v", err)
	}
	// directory failure is retryable and writes nothing
	h.dir.mu.Lock()
	h.dir.attrErr = errors.New("directory down")
	h.dir.mu.Unlock()
	if err := h.svc.HandlePositionCreated(ctx, h.envelope(t, h.ta, p, nil)); err == nil || errors.As(err, &perm) {
		t.Fatalf("directory failure must be retryable: %v", err)
	}
	if h.state(t, h.ta, dev) != nil {
		t.Fatal("state written despite failure")
	}
	h.dir.mu.Lock()
	h.dir.attrErr = nil
	h.dir.mu.Unlock()
	// late alarm with ignoreDuplicates needs the previous position: reader failure retries
	h.deliver(t, h.ta, contracts.Position{ID: 10, DeviceID: dev, FixTime: t0.Add(time.Hour), Attributes: map[string]any{}})
	h.pos.mu.Lock()
	h.pos.err = errors.New("reader down")
	h.pos.mu.Unlock()
	lateAlarm := contracts.Position{ID: 11, DeviceID: dev, FixTime: t0, Attributes: map[string]any{"alarm": "sos"}}
	if err := h.svc.HandlePositionCreated(ctx, h.envelope(t, h.ta, lateAlarm, nil)); err == nil {
		t.Fatal("reader failure must be returned")
	}
	if len(h.events(t, h.ta, dev)) != 0 {
		t.Fatal("events written despite failure (transaction must roll back)")
	}
	h.pos.mu.Lock()
	h.pos.err = nil
	h.pos.mu.Unlock()
	// deleted device: acknowledged and skipped
	gone := uuid.New()
	h.dir.mu.Lock()
	h.dir.devices[gone] = contracts.DeviceInfo{ID: gone, TenantID: h.ta}
	h.dir.mu.Unlock()
	if err := h.svc.HandlePositionCreated(ctx, h.envelope(t, h.ta, contracts.Position{ID: 12, DeviceID: gone, FixTime: t0}, nil)); err != nil {
		t.Fatalf("deleted device (FK): %v", err)
	}
	if err := h.svc.HandlePositionCreated(ctx, h.envelope(t, h.ta, contracts.Position{ID: 13, DeviceID: uuid.New(), FixTime: t0}, nil)); err != nil {
		t.Fatalf("unknown device: %v", err)
	}
}

// TC-13-003: geofence speed limit overrides the device limit; lookup
// failures degrade to the device limit.
func TestOverspeedGeofenceLimit(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, map[string]any{"speedLimit": 30.0, "event.overspeed.minimalDuration": 0})
	g := uuid.New()
	h.geo.in[dev] = []contracts.GeofenceInfo{{ID: g, Name: "school", Attributes: map[string]any{"speedLimit": 8.0}}}
	h.deliver(t, h.ta, contracts.Position{ID: 1, DeviceID: dev, FixTime: t0, Speed: 12, Attributes: map[string]any{}})
	rs := h.events(t, h.ta, dev)
	if len(rs) != 1 || rs[0].Type != contracts.EventDeviceOverspeed || rs[0].Attrs["speedLimit"] != 8.0 || rs[0].Attrs["geofenceId"] != g.String() {
		t.Fatalf("geofence overspeed: %+v", rs)
	}
	var gid *uuid.UUID
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT geofence_id FROM events WHERE tenant_id=$1 AND device_id=$2`, h.ta, dev).Scan(&gid)
	})
	if gid == nil || *gid != g {
		t.Fatalf("geofence_id column: %v", gid)
	}
	// position-reported speedLimit overrides the device attribute
	dev2 := h.device(t, h.ta, map[string]any{"speedLimit": 30.0, "event.overspeed.minimalDuration": 0})
	h.deliver(t, h.ta, contracts.Position{ID: 5, DeviceID: dev2, FixTime: t0, Speed: 25, Attributes: map[string]any{"speedLimit": 20.0}})
	if rs := h.events(t, h.ta, dev2); len(rs) != 1 || rs[0].Attrs["speedLimit"] != 20.0 {
		t.Fatalf("position speed limit: %+v", rs)
	}
	// geofence reader failure: device limit applies (no event at 25 < 30)
	h.geo.mu.Lock()
	h.geo.err = errors.New("geofences down")
	h.geo.mu.Unlock()
	dev3 := h.device(t, h.ta, map[string]any{"speedLimit": 30.0, "event.overspeed.minimalDuration": 0})
	h.deliver(t, h.ta, contracts.Position{ID: 6, DeviceID: dev3, FixTime: t0, Speed: 25, Attributes: map[string]any{}},
		contracts.Position{ID: 7, DeviceID: dev3, FixTime: t0.Add(time.Second), Speed: 31, Attributes: map[string]any{}})
	if rs := h.events(t, h.ta, dev3); len(rs) != 1 || rs[0].Attrs["speedLimit"] != 30.0 {
		t.Fatalf("degraded limit: %+v", rs)
	}
	// no limit anywhere: no overspeed
	dev4 := h.device(t, h.ta, nil)
	h.deliver(t, h.ta, contracts.Position{ID: 8, DeviceID: dev4, FixTime: t0, Speed: 90, Attributes: map[string]any{}})
	if rs := h.events(t, h.ta, dev4); len(rs) != 0 {
		t.Fatalf("no limit: %+v", rs)
	}
}

// TC-13-008: proximityEnter/proximityExit (upstream names) end to end,
// duplicate / replay / late safe.
func TestProximityEvents(t *testing.T) {
	h := newHarness(t)
	a := h.device(t, h.ta, map[string]any{"proximityDistance": 100.0, "report.trip.minDistance": 1e9}) // motion detection isolated
	b := h.device(t, h.ta, nil)
	c := h.device(t, h.ta, nil)
	other := h.device(t, h.tb, nil) // other tenant: never a linked device
	h.pos.setLatest(contracts.Position{ID: 500, TenantID: h.ta, DeviceID: b, FixTime: t0, Latitude: 52.5, Longitude: 13.4})
	h.pos.setLatest(contracts.Position{ID: 501, TenantID: h.ta, DeviceID: c, FixTime: t0, Latitude: 53.5, Longitude: 13.4})
	h.pos.setLatest(contracts.Position{ID: 502, TenantID: h.tb, DeviceID: other, FixTime: t0, Latitude: 52.5, Longitude: 13.4})
	mk := func(id int64, min int, lat float64) contracts.Position {
		return contracts.Position{ID: id, DeviceID: a, FixTime: t0.Add(time.Duration(min) * time.Minute), Latitude: lat, Longitude: 13.4,
			Attributes: map[string]any{}}
	}
	far, near, stillNear, away := mk(1, 0, 52.51), mk(2, 1, 52.5003), mk(3, 2, 52.5004), mk(4, 3, 52.51)
	h.deliver(t, h.ta, far, near, stillNear)
	h.deliver(t, h.ta, near) // duplicate
	h.deliver(t, h.ta, away)
	h.deliver(t, h.ta, far, near, stillNear, away) // replay of the whole stream
	late := mk(5, -10, 52.5001)                    // late position next to b: must not produce proximity events
	h.deliver(t, h.ta, late)
	rs := h.events(t, h.ta, a)
	if fmt.Sprint(rowTypes(rs)) != fmt.Sprint([]string{contracts.EventProximityEnter, contracts.EventProximityExit}) {
		t.Fatalf("proximity events: %+v", rs)
	}
	if rs[0].Attrs["linkedDeviceId"] != b.String() || *rs[0].PosID != 2 || *rs[1].PosID != 4 || rs[1].Attrs["linkedDeviceId"] != b.String() {
		t.Fatalf("proximity attributes: %+v", rs)
	}
	if d, _ := rs[0].Attrs["distance"].(float64); d < 30 || d > 40 {
		t.Fatalf("distance: %v", rs[0].Attrs["distance"])
	}
	if rs[0].Key != fmt.Sprintf("proximityEnter:%s:2:%s", a, b) {
		t.Fatalf("key: %s", rs[0].Key)
	}
	// grouped device: only devices of its group are linked
	g := uuid.New()
	d := h.device(t, h.ta, map[string]any{"proximityEnterDistance": 50.0, "proximityExitDistance": 80.0, "report.trip.minDistance": 1e9})
	h.dir.mu.Lock()
	h.dir.groups[g] = []uuid.UUID{d, c}
	h.dir.mu.Unlock()
	for i, lat := range []float64{52.6, 52.5} {
		p := contracts.Position{ID: int64(20 + i), TenantID: h.ta, DeviceID: d, FixTime: t0.Add(time.Duration(i) * time.Minute),
			Latitude: lat, Longitude: 13.4, Attributes: map[string]any{}}
		h.pos.add(p)
		if err := h.svc.HandlePositionCreated(context.Background(), h.envelope(t, h.ta, p, &g)); err != nil {
			t.Fatal(err)
		}
	}
	if rs := h.events(t, h.ta, d); len(rs) != 0 {
		t.Fatalf("group-scoped proximity must ignore b: %+v", rs)
	}
	// explicit proximityDevices overrides the group/tenant set (other tenant's id is ignored)
	e := h.device(t, h.ta, map[string]any{"proximityEnterDistance": 50.0, "proximityDevices": []any{c.String(), other.String()}, "report.trip.minDistance": 1e9})
	h.deliver(t, h.ta,
		contracts.Position{ID: 30, DeviceID: e, FixTime: t0, Latitude: 52.6, Longitude: 13.4, Attributes: map[string]any{}},
		contracts.Position{ID: 31, DeviceID: e, FixTime: t0.Add(time.Minute), Latitude: 52.5, Longitude: 13.4, Attributes: map[string]any{}},
		contracts.Position{ID: 32, DeviceID: e, FixTime: t0.Add(2 * time.Minute), Latitude: 53.5001, Longitude: 13.4, Attributes: map[string]any{}})
	rs = h.events(t, h.ta, e)
	if len(rs) != 1 || rs[0].Type != contracts.EventProximityEnter || rs[0].Attrs["linkedDeviceId"] != c.String() || *rs[0].PosID != 32 {
		t.Fatalf("proximityDevices: %+v", rs)
	}
	// linked-device lookup failure is retryable
	h.dir.mu.Lock()
	h.dir.listErr = errors.New("list down")
	h.dir.mu.Unlock()
	p6 := contracts.Position{ID: 6, TenantID: h.ta, DeviceID: a, FixTime: t0.Add(4 * time.Minute), Latitude: 52.5, Longitude: 13.4, Attributes: map[string]any{}}
	if err := h.svc.HandlePositionCreated(context.Background(), h.envelope(t, h.ta, p6, nil)); err == nil {
		t.Fatal("linked device lookup failure must be returned")
	}
}

// TC-13-008: unaccompaniedMotion (upstream ProximityEventHandler).
func TestUnaccompaniedMotionEvents(t *testing.T) {
	h := newHarness(t)
	b := h.device(t, h.ta, nil)
	u := h.device(t, h.ta, map[string]any{"unaccompaniedDistance": 100.0, "proximityDevices": b.String(), "report.trip.minDistance": 1e9})
	h.pos.setLatest(contracts.Position{ID: 500, TenantID: h.ta, DeviceID: b, FixTime: t0, Latitude: 52.5, Longitude: 13.4})
	mk := func(id int64, min int, lat float64, moving bool) contracts.Position {
		return contracts.Position{ID: id, DeviceID: u, FixTime: t0.Add(time.Duration(min) * time.Minute), Latitude: lat, Longitude: 13.4,
			Attributes: map[string]any{"motion": moving}}
	}
	stream := []contracts.Position{
		mk(1, 0, 52.6, true),     // no last position: nothing
		mk(2, 1, 52.6, false),    // stopped
		mk(3, 2, 52.6, true),     // starts moving far from b -> unaccompaniedMotion
		mk(4, 3, 52.6, true),     // keeps moving: nothing
		mk(5, 4, 52.5001, false), // stopped next to b
		mk(6, 5, 52.5001, true),  // starts moving accompanied: nothing
	}
	h.deliver(t, h.ta, stream...)
	h.deliver(t, h.ta, stream[2])             // duplicate
	h.deliver(t, h.ta, stream...)             // replay
	h.deliver(t, h.ta, mk(7, -5, 52.6, true)) // late: stateful detector skipped
	rs := h.events(t, h.ta, u)
	if len(rs) != 1 || rs[0].Type != contracts.EventUnaccompaniedMotion || *rs[0].PosID != 3 ||
		rs[0].Key != fmt.Sprintf("unaccompaniedMotion:%s:3", u) {
		t.Fatalf("unaccompanied: %+v", rs)
	}
	// motion derived from speed when the attribute is absent
	v := h.device(t, h.ta, map[string]any{"unaccompaniedDistance": 100.0, "proximityDevices": b.String(), "report.trip.minDistance": 1e9})
	h.deliver(t, h.ta,
		contracts.Position{ID: 40, DeviceID: v, FixTime: t0, Latitude: 52.6, Longitude: 13.4, Speed: 0, Attributes: map[string]any{}},
		contracts.Position{ID: 41, DeviceID: v, FixTime: t0.Add(time.Minute), Latitude: 52.6, Longitude: 13.4, Speed: 10, Attributes: map[string]any{}})
	if rs := h.events(t, h.ta, v); len(rs) != 1 || rs[0].Type != contracts.EventUnaccompaniedMotion {
		t.Fatalf("speed-derived motion: %+v", rs)
	}
	// no linked device has a position: upstream emits nothing
	w := h.device(t, h.ta, map[string]any{"unaccompaniedDistance": 100.0, "proximityDevices": uuid.New().String(), "report.trip.minDistance": 1e9})
	h.deliver(t, h.ta,
		contracts.Position{ID: 50, DeviceID: w, FixTime: t0, Speed: 0, Attributes: map[string]any{}},
		contracts.Position{ID: 51, DeviceID: w, FixTime: t0.Add(time.Minute), Speed: 10, Attributes: map[string]any{}})
	if rs := h.events(t, h.ta, w); len(rs) != 0 {
		t.Fatalf("no linked devices: %+v", rs)
	}
}

// TC-13-008: custom alarms from computed boolean attributes.
func TestCustomAlarms(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, map[string]any{"customAlarms": "coldChainBreach, panicButton"})
	mk := func(id int64, min int, attrs map[string]any) contracts.Position {
		return contracts.Position{ID: id, DeviceID: dev, FixTime: t0.Add(time.Duration(min) * time.Minute), Attributes: attrs}
	}
	h.deliver(t, h.ta,
		mk(1, 0, map[string]any{"coldChainBreach": false}),
		mk(2, 1, map[string]any{"coldChainBreach": true}),
		mk(3, 2, map[string]any{"coldChainBreach": true, "panicButton": true, "unlisted": true}),
		mk(4, 3, map[string]any{"coldChainBreach": false}),
		mk(5, 4, map[string]any{"coldChainBreach": true}),
	)
	h.deliver(t, h.ta, mk(3, 2, map[string]any{"coldChainBreach": true, "panicButton": true})) // replay
	rs := h.events(t, h.ta, dev)
	var got []string
	for _, r := range rs {
		got = append(got, fmt.Sprintf("%s@%d", r.Attrs["alarm"], *r.PosID))
	}
	if fmt.Sprint(got) != fmt.Sprint([]string{"coldChainBreach@2", "panicButton@3", "coldChainBreach@5"}) {
		t.Fatalf("custom alarms: %v", got)
	}
}

// ---------------------------------------------------------------- status consumer + jobs (TC-13-001)

func statusEnv(t *testing.T, tenant, dev uuid.UUID, status, prev string, at time.Time) eventbus.Envelope {
	t.Helper()
	e, err := eventbus.New(contracts.TopicDeviceStatus, 1, tenant, at,
		contracts.DeviceStatusChanged{DeviceID: dev, Status: status, Previous: prev, At: at})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// events.statusEnable (upstream event.status.enable) defaults to false: no
// status events, but the status and last-seen state are still tracked.
func TestDeviceStatusEventsDisabledByDefault(t *testing.T) {
	h := newHarness(t)
	if h.svc.d.Events.StatusEnable {
		t.Fatal("events.statusEnable must default to false (upstream)")
	}
	dev := h.device(t, h.ta, nil)
	ctx := context.Background()
	seq := []eventbus.Envelope{
		statusEnv(t, h.ta, dev, contracts.StatusOnline, contracts.StatusUnknown, t0),
		statusEnv(t, h.ta, dev, contracts.StatusOffline, contracts.StatusOnline, t0.Add(time.Hour)),
		statusEnv(t, h.ta, dev, contracts.StatusOnline, contracts.StatusOffline, t0.Add(2*time.Hour)),
	}
	for round := 0; round < 2; round++ { // second round = replay
		for _, e := range seq {
			if err := h.svc.HandleDeviceStatus(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	if rs := h.events(t, h.ta, dev); len(rs) != 0 {
		t.Fatalf("status events emitted while disabled: %+v", rs)
	}
	st := h.state(t, h.ta, dev)
	if st.LastStatus != contracts.StatusOnline || !st.LastSeenAt.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("status state not tracked: %+v", st)
	}
	// enabling only affects later changes; an unchanged status (previous ==
	// status) never produces an event (upstream: !status.equals(oldStatus))
	h.svc.d.Events.StatusEnable = true
	if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, dev, contracts.StatusOnline, contracts.StatusOnline, t0.Add(3*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if rs := h.events(t, h.ta, dev); len(rs) != 0 {
		t.Fatalf("unchanged status produced an event: %+v", rs)
	}
	if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, dev, contracts.StatusUnknown, contracts.StatusOnline, t0.Add(4*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got := rowTypes(h.events(t, h.ta, dev)); fmt.Sprint(got) != fmt.Sprint([]string{contracts.EventDeviceUnknown}) {
		t.Fatalf("after enabling: %v", got)
	}
}

func TestDeviceStatusEvents(t *testing.T) {
	h := newHarness(t)
	h.svc.d.Events.StatusEnable = true
	dev := h.device(t, h.ta, nil)
	ctx := context.Background()
	seq := []eventbus.Envelope{
		statusEnv(t, h.ta, dev, contracts.StatusOnline, contracts.StatusUnknown, t0),
		statusEnv(t, h.ta, dev, contracts.StatusOffline, contracts.StatusOnline, t0.Add(time.Hour)),
		statusEnv(t, h.ta, dev, contracts.StatusUnknown, contracts.StatusOffline, t0.Add(2*time.Hour)),
		statusEnv(t, h.ta, dev, contracts.StatusOnline, contracts.StatusUnknown, t0.Add(3*time.Hour)),
	}
	for _, e := range seq {
		if err := h.svc.HandleDeviceStatus(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	// replay with fresh envelope ids (producer retry): deduped by key
	for _, e := range seq {
		var sc contracts.DeviceStatusChanged
		_ = e.Decode(&sc)
		if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, dev, sc.Status, sc.Previous, sc.At)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{contracts.EventDeviceOnline, contracts.EventDeviceOffline, contracts.EventDeviceUnknown, contracts.EventDeviceOnline}
	rs := h.events(t, h.ta, dev)
	if fmt.Sprint(rowTypes(rs)) != fmt.Sprint(want) || rs[1].Attrs["previous"] != "online" {
		t.Fatalf("status events: %+v", rs)
	}
	st := h.state(t, h.ta, dev)
	if st.LastStatus != contracts.StatusOnline || !st.LastSeenAt.Equal(t0.Add(3*time.Hour)) {
		t.Fatalf("status state: %+v", st)
	}
	var perm outbox.PermanentError
	if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, dev, "bogus", "", t0)); !errors.As(err, &perm) {
		t.Fatalf("invalid status: %v", err)
	}
	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicDeviceStatus, 1, h.ta, t0, []byte(`{"deviceId":1}`))
	if err := h.svc.HandleDeviceStatus(ctx, bad); !errors.As(err, &perm) {
		t.Fatalf("undecodable: %v", err)
	}
	if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, uuid.New(), contracts.StatusOnline, "", t0)); err != nil {
		t.Fatalf("unknown device must be skipped: %v", err)
	}
}

func TestOfflineTimeoutJob(t *testing.T) {
	h := newHarness(t)
	h.svc.d.Events.StatusEnable = true
	ctx := context.Background()
	stale := h.device(t, h.ta, nil)
	fresh := h.device(t, h.ta, nil)
	resynced := h.device(t, h.tb, nil)
	for _, d := range []uuid.UUID{stale, fresh, resynced} {
		tenant := h.ta
		if d == resynced {
			tenant = h.tb
		}
		if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, tenant, d, contracts.StatusOnline, contracts.StatusUnknown, t0)); err != nil {
			t.Fatal(err)
		}
	}
	h.deliver(t, h.ta, contracts.Position{ID: 1, DeviceID: fresh, FixTime: t0.Add(9 * time.Minute), ServerTime: t0.Add(9 * time.Minute), Attributes: map[string]any{}})
	lu := t0.Add(9 * time.Minute)
	h.dir.mu.Lock()
	for _, d := range []uuid.UUID{stale, fresh} {
		info := h.dir.devices[d]
		info.Status = contracts.StatusOnline
		info.LastUpdate = &lu
		h.dir.devices[d] = info
	}
	info := h.dir.devices[stale]
	old := t0
	info.LastUpdate = &old
	h.dir.devices[stale] = info
	rinfo := h.dir.devices[resynced]
	rinfo.Status = contracts.StatusOnline
	newer := t0.Add(15 * time.Minute) // device module saw newer traffic than this module
	rinfo.LastUpdate = &newer
	h.dir.devices[resynced] = rinfo
	h.dir.mu.Unlock()

	n, err := h.svc.RunOfflineCheck(ctx, t0.Add(12*time.Minute)) // timeout 10 min
	if err != nil || n != 1 {
		t.Fatalf("offline check: %d %v", n, err)
	}
	h.dir.mu.Lock()
	calls := append([]statusCall{}, h.dir.calls...)
	h.dir.mu.Unlock()
	if len(calls) != 1 || calls[0].Device != stale || calls[0].Status != contracts.StatusOffline {
		t.Fatalf("SetStatus calls: %+v", calls)
	}
	if st := h.state(t, h.tb, resynced); !st.LastSeenAt.Equal(newer) {
		t.Fatalf("last seen resynchronised from directory: %v", st.LastSeenAt)
	}
	// devices module reports offline via device.status → offline event; the job stays idempotent
	if err := h.svc.HandleDeviceStatus(ctx, statusEnv(t, h.ta, stale, contracts.StatusOffline, contracts.StatusOnline, t0.Add(12*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.svc.RunOfflineCheck(ctx, t0.Add(13*time.Minute)); n != 0 {
		t.Fatalf("second run marked %d devices", n)
	}
	if got := rowTypes(h.events(t, h.ta, stale)); fmt.Sprint(got) != fmt.Sprint([]string{"deviceOnline", "deviceOffline"}) {
		t.Fatalf("stale device events: %v", got)
	}
	// SetStatus failure is reported
	h.dir.mu.Lock()
	h.dir.setErr = errors.New("devices down")
	h.dir.mu.Unlock()
	if _, err := h.svc.RunOfflineCheck(ctx, t0.Add(time.Hour)); err == nil {
		t.Fatal("SetStatus failure must be reported")
	}
	// disabled timeout
	svc := NewService(Deps{DB: h.db.DB, Directory: h.dir, Devices: h.access})
	if n, err := svc.RunOfflineCheck(ctx, t0.Add(time.Hour)); n != 0 || err != nil {
		t.Fatalf("disabled: %d %v", n, err)
	}
}

func TestInactiveJob(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	dev := h.device(t, h.ta, nil)
	short := h.device(t, h.ta, map[string]any{"deviceInactivityStart": float64(time.Hour.Milliseconds())})
	h.deliver(t, h.ta, contracts.Position{ID: 1, DeviceID: dev, FixTime: t0, ServerTime: t0, Attributes: map[string]any{}})
	h.deliver(t, h.ta, contracts.Position{ID: 2, DeviceID: short, FixTime: t0, ServerTime: t0, Attributes: map[string]any{}})

	if n, err := h.svc.RunInactiveCheck(ctx, t0.Add(6*24*time.Hour)); err != nil || n != 0 {
		t.Fatalf("before default timeout (7d): %d %v (device overrides only apply past the default cutoff)", n, err)
	}
	n, err := h.svc.RunInactiveCheck(ctx, t0.Add(8*24*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("inactive: %d %v", n, err)
	}
	if n, _ := h.svc.RunInactiveCheck(ctx, t0.Add(9*24*time.Hour)); n != 0 {
		t.Fatal("deviceInactive must be emitted once per inactivity period")
	}
	rs := h.events(t, h.ta, dev)
	if len(rs) != 1 || rs[0].Type != contracts.EventDeviceInactive || rs[0].Key != fmt.Sprintf("inactive:%s:%d", dev, t0.Unix()) {
		t.Fatalf("inactive event: %+v", rs)
	}
	if rs := h.events(t, h.ta, short); len(rs) != 1 || rs[0].Attrs["inactivityStart"] != float64(time.Hour.Milliseconds()) {
		t.Fatalf("override: %+v", rs)
	}
	// new activity, then inactivity again → a second event for the new period
	later := t0.Add(10 * 24 * time.Hour)
	h.deliver(t, h.ta, contracts.Position{ID: 3, DeviceID: dev, FixTime: later, ServerTime: later, Attributes: map[string]any{}})
	if n, _ := h.svc.RunInactiveCheck(ctx, later.Add(8*24*time.Hour)); n < 1 {
		t.Fatal("new inactivity period must emit again")
	}
	if rs := h.events(t, h.ta, dev); len(rs) != 2 {
		t.Fatalf("events after second period: %d", len(rs))
	}
	// directory knows of newer traffic → no event
	dev2 := h.device(t, h.ta, nil)
	h.deliver(t, h.ta, contracts.Position{ID: 4, DeviceID: dev2, FixTime: t0, ServerTime: t0, Attributes: map[string]any{}})
	recent := t0.Add(20 * 24 * time.Hour)
	h.dir.mu.Lock()
	i := h.dir.devices[dev2]
	i.LastUpdate = &recent
	h.dir.devices[dev2] = i
	h.dir.mu.Unlock()
	if _, err := h.svc.RunInactiveCheck(ctx, t0.Add(21*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rs := h.events(t, h.ta, dev2); len(rs) != 0 {
		t.Fatalf("recently active device: %+v", rs)
	}
}

// End-to-end through the real outbox: position.created → events.positions →
// event.created → events.live → bus; duplicate enqueue is ignored.
func TestModuleEndToEndOutbox(t *testing.T) {
	h := newHarness(t)
	m := &Module{Service: h.svc}
	mf := m.Manifest()
	if mf.ID != "events" || mf.Required || fmt.Sprint(mf.Dependencies) != "[positions trips geofences telemetry]" {
		t.Fatalf("manifest: %+v", mf)
	}
	names := []string{}
	for _, c := range m.Consumers() {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	if fmt.Sprint(names) != "[events.device-status events.live events.positions]" {
		t.Fatalf("consumers: %v", names)
	}
	if js := m.Jobs(); len(js) != 2 || js[0].Name != JobOfflineTimeout || js[1].Name != JobInactive {
		t.Fatalf("jobs: %+v", js)
	}
	if m.Emitter() == nil || m.Reader() == nil {
		t.Fatal("contracts not exposed")
	}
	dev := h.device(t, h.ta, nil)
	sub := h.bus.Subscribe(8, contracts.TopicEventCreated)
	defer sub.Close()
	p := contracts.Position{ID: 77, TenantID: h.ta, DeviceID: dev, FixTime: t0, Attributes: map[string]any{"alarm": "sos"}}
	env := h.envelope(t, h.ta, p, nil)
	for i := 0; i < 2; i++ { // duplicate enqueue
		if err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
			_, err := h.ob.Enqueue(context.Background(), tx, env, dev.String())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := h.ob.RunOnce(context.Background(), ConsumerPositions); err != nil || n != 1 {
		t.Fatalf("positions consumer: %d %v", n, err)
	}
	if n, err := h.ob.RunOnce(context.Background(), ConsumerLive); err != nil || n != 1 {
		t.Fatalf("live consumer: %d %v", n, err)
	}
	select {
	case e := <-sub.C:
		var ev contracts.Event
		if err := e.Decode(&ev); err != nil || ev.Type != contracts.EventAlarm || ev.Attributes["alarm"] != "sos" {
			t.Fatalf("live event: %+v %v", ev, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no live event")
	}
}

func stateJSON(t *testing.T, s *stateRow) string {
	t.Helper()
	b, err := json.Marshal(s.State)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
