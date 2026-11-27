package trips

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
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

// fakeReader is an in-memory contracts.PositionReader honouring Range
// semantics: fixTime in [from,to), ordered by (fixTime,id), keyset cursor.
type fakeReader struct {
	mu    sync.Mutex
	data  map[uuid.UUID]map[uuid.UUID][]contracts.Position // tenant → device → positions
	err   error
	calls int
}

func newFakeReader() *fakeReader {
	return &fakeReader{data: map[uuid.UUID]map[uuid.UUID][]contracts.Position{}}
}

func (f *fakeReader) put(tenant uuid.UUID, ps ...contracts.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range ps {
		if f.data[tenant] == nil {
			f.data[tenant] = map[uuid.UUID][]contracts.Position{}
		}
		list := f.data[tenant][p.DeviceID]
		replaced := false
		for i := range list {
			if list[i].ID == p.ID {
				list[i], replaced = p, true
			}
		}
		if !replaced {
			list = append(list, p)
		}
		sort.Slice(list, func(i, j int) bool { return keyOf(list[j]).after(keyOf(list[i])) })
		f.data[tenant][p.DeviceID] = list
	}
}

func (f *fakeReader) setErr(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }

func (f *fakeReader) Range(_ context.Context, tenant, device uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	// Emulate the real reader: bounds travel through pgx into a PostgreSQL
	// timestamptz comparison, which truncates them to microseconds.
	from, to = from.Truncate(time.Microsecond), to.Truncate(time.Microsecond)
	var out []contracts.Position
	for _, p := range f.data[tenant][device] {
		if p.FixTime.Before(from) || !p.FixTime.Before(to) {
			continue
		}
		if after != nil && !keyOf(p).after(key{after.FixTime.UTC(), after.ID}) {
			continue
		}
		out = append(out, p)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeReader) Get(context.Context, uuid.UUID, int64) (contracts.Position, error) {
	return contracts.Position{}, errors.New("not used")
}
func (f *fakeReader) Latest(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.Position, error) {
	return nil, errors.New("not used")
}
func (f *fakeReader) LatestAll(context.Context, uuid.UUID) ([]contracts.Position, error) {
	return nil, errors.New("not used")
}
func (f *fakeReader) Previous(context.Context, uuid.UUID, uuid.UUID, time.Time) (*contracts.Position, error) {
	return nil, errors.New("not used")
}
func (f *fakeReader) UpdateAddress(context.Context, uuid.UUID, int64, time.Time, string) error {
	return errors.New("not used")
}

// fakeDeviceAccess: tenant admins see every device id, others only links.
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

// fakeDirectory resolves tenant membership and effective attributes.
type fakeDirectory struct {
	mu     sync.Mutex
	tenant map[uuid.UUID]uuid.UUID
	attrs  map[uuid.UUID]map[string]any
	err    error
}

func (f *fakeDirectory) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tenant[id]; !ok || t != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return contracts.DeviceInfo{ID: id, TenantID: tenant}, nil
}
func (f *fakeDirectory) EffectiveAttributes(_ context.Context, tenant, id uuid.UUID) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if t, ok := f.tenant[id]; !ok || t != tenant {
		return nil, httpx.NotFound("device")
	}
	return f.attrs[id], nil
}
func (f *fakeDirectory) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errors.New("not used")
}
func (f *fakeDirectory) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) ListAll(context.Context, uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) GroupAncestors(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) DevicesInGroups(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("not used")
}
func (f *fakeDirectory) SetStatus(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errors.New("not used")
}
func (f *fakeDirectory) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errors.New("not used")
}
func (f *fakeDirectory) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errors.New("not used")
}

// ---------------------------------------------------------------- harness

type harness struct {
	db     *pgtest.DB
	svc    *Service
	reader *fakeReader
	access *fakeDeviceAccess
	dir    *fakeDirectory
	bus    *eventbus.Bus
	ta, tb uuid.UUID
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := pgtest.New(t)
	h := &harness{db: db, reader: newFakeReader(), access: &fakeDeviceAccess{links: map[uuid.UUID][]uuid.UUID{}},
		dir: &fakeDirectory{tenant: map[uuid.UUID]uuid.UUID{}, attrs: map[uuid.UUID]map[string]any{}}, bus: eventbus.NewBus()}
	h.ta, h.tb = db.Tenant(t, "A"), db.Tenant(t, "B")
	h.svc = NewService(Deps{DB: db.DB, Devices: h.access, Directory: h.dir, Positions: h.reader, Bus: h.bus,
		Config: config.Default().Trips, MaxRange: 31 * 24 * time.Hour, PageSize: 7})
	return h
}

// device inserts a device row (fixture for the FK) and registers it.
func (h *harness) device(t *testing.T, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := h.db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1, $2, 'dev') RETURNING id`,
			tenant, "trips-"+uuid.NewString()[:12]).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.dir.mu.Lock()
	h.dir.tenant[id] = tenant
	h.dir.mu.Unlock()
	return id
}

func envFor(t *testing.T, tenant uuid.UUID, p contracts.Position) eventbus.Envelope {
	t.Helper()
	p.TenantID = tenant
	e, err := eventbus.NewKeyed(fmt.Sprintf("position:%d", p.ID), contracts.TopicPositionCreated, 1, tenant, p.FixTime,
		contracts.PositionCreated{Position: p, Device: contracts.DeviceRef{TenantID: tenant, DeviceID: p.DeviceID}, Latest: true})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// deliver commits the position to the reader then handles its event.
func (h *harness) deliver(t *testing.T, tenant uuid.UUID, ps ...contracts.Position) {
	t.Helper()
	for _, p := range ps {
		p.TenantID = tenant
		h.reader.put(tenant, p)
		if err := h.svc.HandlePositionCreated(context.Background(), envFor(t, tenant, p)); err != nil {
			t.Fatalf("handle %d: %v", p.ID, err)
		}
	}
}

func (h *harness) version(t *testing.T, tenant, device uuid.UUID) int {
	t.Helper()
	var v int
	err := h.db.ReadTx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT version FROM trip_state WHERE tenant_id=$1 AND device_id=$2`, tenant, device).Scan(&v)
	})
	if database.IsNoRows(err) {
		return -1
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

var all0, all1 = t0.Add(-24 * time.Hour), t0.Add(24 * time.Hour)

// materialized returns the TripReader output normalized for comparison.
func (h *harness) materialized(t *testing.T, tenant, device uuid.UUID) string {
	t.Helper()
	ts, err := h.svc.Trips(context.Background(), tenant, device, all0, all1)
	if err != nil {
		t.Fatal(err)
	}
	ss, err := h.svc.Stops(context.Background(), tenant, device, all0, all1)
	if err != nil {
		t.Fatal(err)
	}
	return normalize(t, ts, ss)
}

func normalize(t *testing.T, ts []contracts.Trip, ss []contracts.Stop) string {
	t.Helper()
	for i := range ts {
		ts[i].Version, ts[i].DriverName = 0, ""
	}
	for i := range ss {
		ss[i].Version = 0
	}
	b, err := json.Marshal(map[string]any{"trips": ts, "stops": ss})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func expected(t *testing.T, ps []contracts.Position, cfg Config) string {
	t.Helper()
	ts, ss := Segment(ps, cfg)
	return normalize(t, ts, ss)
}

func withDevice(ps []contracts.Position, dev uuid.UUID) []contracts.Position {
	out := make([]contracts.Position, len(ps))
	for i, p := range ps {
		p.DeviceID = dev
		out[i] = p
	}
	return out
}

func asPrincipal(p *auth.Principal) context.Context {
	return auth.WithPrincipal(context.Background(), p)
}

// ---------------------------------------------------------------- consumer tests

// TC-09-001/006: in-order stream materializes exactly the pure output, and
// trips.updated is published after commit when rows change.
func TestConsumerInOrderMatchesPureSegmentation(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	sub := h.bus.Subscribe(256, contracts.TopicTripsUpdated)
	defer sub.Close()
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatalf("materialized != pure segmentation\n got %s\nwant %s", got, want)
	}
	v := h.version(t, h.ta, dev)
	if v != 4 { // four segments closed one by one in order
		t.Fatalf("version = %d, want 4", v)
	}
	if n := len(sub.C); n != 4 {
		t.Fatalf("trips.updated published %d times, want 4", n)
	}
	e := <-sub.C
	var tu contracts.TripsUpdated
	if err := e.Decode(&tu); err != nil || tu.DeviceID != dev || tu.Version != 1 || e.TenantID != h.ta.String() {
		t.Fatalf("trips.updated payload: %+v %v", tu, err)
	}
	// rows carry their version; the open stop carries the state version
	ts, _ := h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	if ts[0].Version != 2 || ts[1].Version != 4 {
		t.Fatalf("row versions: %d %d", ts[0].Version, ts[1].Version)
	}
	for _, tr := range ts {
		if tr.Open {
			t.Fatalf("closed materialized trip flagged open: %+v", tr)
		}
	}
	ss, _ := h.svc.Stops(context.Background(), h.ta, dev, all0, all1)
	if len(ss) == 0 || !ss[len(ss)-1].Open {
		t.Fatalf("ongoing stop must be flagged open: %+v", ss)
	}
	for _, st := range ss[:len(ss)-1] {
		if st.Open {
			t.Fatalf("closed stop flagged open: %+v", st)
		}
	}
}

// Duplicate and replayed envelopes are idempotent (no version bump, no publish).
func TestConsumerDuplicateAndReplayIdempotent(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	want, v := h.materialized(t, h.ta, dev), h.version(t, h.ta, dev)
	sub := h.bus.Subscribe(256, contracts.TopicTripsUpdated)
	defer sub.Close()
	h.deliver(t, h.ta, ps[len(ps)-1])  // duplicate newest
	h.deliver(t, h.ta, ps[40], ps[12]) // replayed older positions
	h.deliver(t, h.ta, ps...)          // full stream replay
	if got := h.materialized(t, h.ta, dev); got != want {
		t.Fatalf("replay changed output\n got %s\nwant %s", got, want)
	}
	if nv := h.version(t, h.ta, dev); nv != v {
		t.Fatalf("replay bumped version %d → %d", v, nv)
	}
	if len(sub.C) != 0 {
		t.Fatalf("replay published %d trips.updated", len(sub.C))
	}
}

// TC-09-006: a late position recomputes the window and bumps the version.
func TestConsumerLatePositionRecomputes(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	var late contracts.Position
	var early []contracts.Position
	for _, p := range ps {
		if mins(p.FixTime) == 50 { // speed peak inside trip 2
			late = p
			continue
		}
		early = append(early, p)
	}
	h.deliver(t, h.ta, early...)
	v1 := h.version(t, h.ta, dev)
	ts, _ := h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	if ts[1].MaxSpeed != 8 {
		t.Fatalf("before late data max speed = %v", ts[1].MaxSpeed)
	}
	sub := h.bus.Subscribe(16, contracts.TopicTripsUpdated)
	defer sub.Close()
	h.deliver(t, h.ta, late)
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatalf("late recompute != pure output\n got %s\nwant %s", got, want)
	}
	if v2 := h.version(t, h.ta, dev); v2 != v1+1 {
		t.Fatalf("late data version %d → %d, want +1", v1, v2)
	}
	ts, _ = h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	if ts[1].MaxSpeed != 25 || ts[1].Version != v1+1 {
		t.Fatalf("late trip: %+v", ts[1])
	}
	if len(sub.C) != 1 {
		t.Fatalf("late recompute published %d events", len(sub.C))
	}
	// a late position that changes segmentation: a long stop inside trip 1
	h2 := newHarness(t)
	dev2 := h2.device(t, h2.ta)
	b := newBuilder(dev2)
	b.span(0, 11, 10, 600, nil).span(11, 20, 0, 0, nil).span(20, 31, 10, 600, nil).span(31, 40, 0, 0, nil)
	full := b.ps
	var missing []contracts.Position
	var first []contracts.Position
	for _, p := range full {
		if m := mins(p.FixTime); m >= 15 && m < 20 {
			missing = append(missing, p)
		} else {
			first = append(first, p)
		}
	}
	h2.deliver(t, h2.ta, first...)
	before := h2.materialized(t, h2.ta, dev2)
	if before != expected(t, first, defaultCfg()) {
		t.Fatal("partial stream mismatch")
	}
	for i := len(missing) - 1; i >= 0; i-- { // arrive late and in reverse order
		h2.deliver(t, h2.ta, missing[i])
	}
	if got, want := h2.materialized(t, h2.ta, dev2), expected(t, full, defaultCfg()); got != want || got == before {
		t.Fatalf("late stop not materialized\n got %s\nwant %s", got, want)
	}
}

// Arbitrary arrival order (with duplicates) converges to the pure output.
func TestConsumerRandomArrivalConverges(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	for seed := uint64(1); seed <= 3; seed++ {
		in := append([]contracts.Position{}, ps...)
		in = append(in, ps[7], ps[33], ps[60])
		r := rand.New(rand.NewPCG(seed, 99))
		r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
		d := h.device(t, h.ta)
		h.deliver(t, h.ta, withDevice(in, d)...)
		if got, want := h.materialized(t, h.ta, d), expected(t, withDevice(ps, d), defaultCfg()); got != want {
			t.Fatalf("seed %d: random arrival diverged\n got %s\nwant %s", seed, got, want)
		}
	}
	_ = dev
}

// The first event of a device replays existing history (module enabled late).
func TestConsumerFirstEventReplaysHistory(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.reader.put(h.ta, ps[:80]...)
	h.deliver(t, h.ta, ps[80])
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps[:81], defaultCfg()); got != want {
		t.Fatalf("history replay mismatch\n got %s\nwant %s", got, want)
	}
	h.deliver(t, h.ta, ps[81:]...)
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatal("continuation after history replay mismatch")
	}
}

func TestConsumerFailurePaths(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	ctx := context.Background()

	// reader failure → retryable error, nothing persisted
	h.reader.put(h.ta, ps[0])
	h.reader.setErr(errors.New("database unavailable"))
	err := h.svc.HandlePositionCreated(ctx, envFor(t, h.ta, ps[0]))
	var perm outbox.PermanentError
	if err == nil || errors.As(err, &perm) {
		t.Fatalf("reader failure must be retryable, got %v", err)
	}
	if v := h.version(t, h.ta, dev); v != -1 {
		t.Fatalf("failed handling persisted state (version %d)", v)
	}
	h.reader.setErr(nil)
	h.deliver(t, h.ta, ps...)
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatal("retry after failure did not converge")
	}

	// directory failure → retryable
	h.dir.mu.Lock()
	h.dir.err = errors.New("directory down")
	h.dir.mu.Unlock()
	if err := h.svc.HandlePositionCreated(ctx, envFor(t, h.ta, ps[3])); err == nil || errors.As(err, &perm) {
		t.Fatalf("directory failure must be retryable: %v", err)
	}
	h.dir.mu.Lock()
	h.dir.err = nil
	h.dir.mu.Unlock()

	// malformed payloads → permanent
	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, h.ta, t0, json.RawMessage(`{"position":"x"}`))
	if err := h.svc.HandlePositionCreated(ctx, bad); !errors.As(err, &perm) {
		t.Fatalf("undecodable payload: %v", err)
	}
	empty, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, h.ta, t0, json.RawMessage(`{"position":{}}`))
	if err := h.svc.HandlePositionCreated(ctx, empty); !errors.As(err, &perm) {
		t.Fatalf("empty position: %v", err)
	}
	mismatch := ps[0]
	mismatch.TenantID = h.tb
	e, _ := eventbus.NewKeyed("x", contracts.TopicPositionCreated, 1, h.ta, t0, contracts.PositionCreated{Position: mismatch})
	if err := h.svc.HandlePositionCreated(ctx, e); !errors.As(err, &perm) {
		t.Fatalf("tenant mismatch: %v", err)
	}

	// unknown/deleted device → acknowledged without output
	ghost := ps[0]
	ghost.DeviceID = uuid.New()
	h.dir.mu.Lock()
	h.dir.tenant[ghost.DeviceID] = h.ta // directory still knows it, FK does not
	h.dir.mu.Unlock()
	if err := h.svc.HandlePositionCreated(ctx, envFor(t, h.ta, ghost)); err != nil {
		t.Fatalf("deleted device must be skipped: %v", err)
	}
	if err := h.svc.HandlePositionCreated(ctx, envFor(t, h.tb, withDevice(ps[:1], uuid.New())[0])); err != nil {
		t.Fatalf("unknown device must be skipped: %v", err)
	}
}

// TC-09-002: per-device configuration overrides from effective attributes.
func TestConsumerDeviceOverrides(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	h.dir.mu.Lock()
	attrs := map[string]any{AttrMinDuration: 120.0}
	h.dir.attrs[dev] = attrs
	h.dir.mu.Unlock()
	b := newBuilder(dev)
	b.span(0, 11, 10, 600, nil).span(11, 14, 0, 0, nil).span(14, 31, 10, 600, nil).span(31, 41, 0, 0, nil)
	h.deliver(t, h.ta, b.ps...)
	ts, _ := h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	// default minDuration (180 s) bridges the 3-minute halt; 120 s splits it
	if def, _ := Segment(b.ps, defaultCfg()); len(def) != 1 {
		t.Fatalf("default config: %v", tripSpans(def))
	}
	want, _ := Segment(b.ps, defaultCfg().WithAttributes(attrs))
	if len(ts) != 2 || !reflect.DeepEqual(tripSpans(ts), tripSpans(want)) || mins(ts[0].EndTime) != 13 {
		t.Fatalf("trips with device override: %v want %v", tripSpans(ts), tripSpans(want))
	}
}

// New logic late data resumes from a persisted checkpoint (not a full
// replay): only segments from the checkpoint anchor on are recomputed, and
// the result equals the pure segmentation of the completed stream.
func TestConsumerLateDataUsesCheckpoint(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	var late contracts.Position
	var rest []contracts.Position
	for _, p := range ps {
		if mins(p.FixTime) == 60 {
			late = p
			continue
		}
		rest = append(rest, p)
	}
	h.deliver(t, h.ta, rest...)
	late.TenantID = h.ta
	late.Speed = 40 // a new peak inside trip 2
	h.reader.put(h.ta, late)
	res, err := h.svc.Apply(context.Background(), h.ta, late)
	if err != nil {
		t.Fatal(err)
	}
	// latest checkpoint before minute 60 is the moving detection at minute 45
	// (closing the stop 33-44): its anchor is the trip start at minute 44.
	if !res.Changed || mins(res.From) != 44 {
		t.Fatalf("late data must resume from the checkpoint anchor (minute 44): %+v", res)
	}
	full := append(append([]contracts.Position{}, rest...), late)
	if got, want := h.materialized(t, h.ta, dev), expected(t, full, defaultCfg()); got != want {
		t.Fatalf("checkpoint recompute != pure segmentation\n got %s\nwant %s", got, want)
	}
	ts, _ := h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	if ts[1].MaxSpeed != 40 || ts[0].Version == ts[1].Version {
		t.Fatalf("only the recomputed suffix is rewritten: %+v", ts)
	}
}

// Deps.LegacyMotionLogic selects the old MotionProcessor (upstream
// report.trip.newLogic=false) for the consumer too.
func TestConsumerLegacyMotionLogic(t *testing.T) {
	h := newHarness(t)
	h.svc.d.LegacyMotionLogic = true
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, legacyCfg()); got != want {
		t.Fatalf("legacy materialized != legacy segmentation\n got %s\nwant %s", got, want)
	}
	ts, _ := h.svc.Trips(context.Background(), h.ta, dev, all0, all1)
	wantSpans(t, "legacy trips", tripSpans(ts), []span{{10, 30}, {45, 70}})
}

// Cross-tenant isolation of the TripReader and the consumer.
func TestTripReaderTenantIsolationAndRange(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	ts, err := h.svc.Trips(context.Background(), h.tb, dev, all0, all1)
	if err != nil || len(ts) != 0 {
		t.Fatalf("tenant B sees tenant A trips: %d %v", len(ts), err)
	}
	// range overlap: [20m, 50m) overlaps trip1 (9-33) and trip2 (44-73)
	ts, _ = h.svc.Trips(context.Background(), h.ta, dev, t0.Add(20*time.Minute), t0.Add(50*time.Minute))
	wantSpans(t, "overlap", tripSpans(ts), []span{{9, 33}, {44, 73}})
	ss, _ := h.svc.Stops(context.Background(), h.ta, dev, t0.Add(75*time.Minute), t0.Add(80*time.Minute))
	wantSpans(t, "open stop", stopSpans(ss), []span{{73, 89}})
	ts, _ = h.svc.Trips(context.Background(), h.ta, dev, t0.Add(34*time.Minute), t0.Add(43*time.Minute))
	if len(ts) != 0 {
		t.Fatalf("no trip in a stop window: %v", tripSpans(ts))
	}
}

// ---------------------------------------------------------------- API tests

// TC-09-007: queries, summaries, authorization and validation.
func TestQueriesPermissionsAndValidation(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	other := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	from, to := t0, t0.Add(2*time.Hour)

	admin := asPrincipal(pgtest.Admin(h.ta))
	ts, err := h.svc.ListTrips(admin, []uuid.UUID{dev, dev}, from, to)
	if err != nil || len(ts) != 2 {
		t.Fatalf("admin trips: %d %v", len(ts), err)
	}
	ss, err := h.svc.ListStops(admin, []uuid.UUID{dev, other}, from, to)
	if err != nil || len(ss) != 3 {
		t.Fatalf("admin stops: %d %v", len(ss), err)
	}
	sum, err := h.svc.Summaries(admin, []uuid.UUID{dev}, from, to)
	if err != nil || len(sum) != 1 {
		t.Fatal(err)
	}
	wt, ws := Segment(ps, defaultCfg())
	want := summarize(dev, from, to, wt, ws)
	got := sum[0]
	got.Version = 0
	if got != want || got.Trips != 2 || got.Stops != 3 || got.Distance != wt[0].Distance+wt[1].Distance {
		t.Fatalf("summary\n got %+v\nwant %+v", got, want)
	}
	if got.IdleDuration != ws[1].EngineHours || got.MaxSpeed != 25 || got.DrivingDuration != wt[0].Duration+wt[1].Duration {
		t.Fatalf("summary details: %+v", got)
	}

	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	if _, err := h.svc.ListTrips(asPrincipal(op), []uuid.UUID{dev}, from, to); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked operator: want 404, got %v", err)
	}
	h.access.link(op.UserID, dev)
	if ts, err := h.svc.ListTrips(asPrincipal(op), []uuid.UUID{dev}, from, to); err != nil || len(ts) != 2 {
		t.Fatalf("linked operator: %d %v", len(ts), err)
	}
	if _, err := h.svc.ListStops(asPrincipal(op), []uuid.UUID{dev, other}, from, to); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("partially visible device set: want 404, got %v", err)
	}
	adminB := asPrincipal(pgtest.Admin(h.tb))
	if _, err := h.svc.ListTrips(adminB, []uuid.UUID{dev}, from, to); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant admin: want 404, got %v", err)
	}
	if _, err := h.svc.Summaries(adminB, []uuid.UUID{dev}, from, to); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant summary: want 404, got %v", err)
	}
	if _, err := h.svc.ListTrips(context.Background(), []uuid.UUID{dev}, from, to); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	for name, call := range map[string]func() error{
		"no device": func() error { _, err := h.svc.ListTrips(admin, nil, from, to); return err },
		"inverted":  func() error { _, err := h.svc.ListTrips(admin, []uuid.UUID{dev}, to, from); return err },
		"too long": func() error {
			_, err := h.svc.ListStops(admin, []uuid.UUID{dev}, from, from.Add(40*24*time.Hour))
			return err
		},
		"zero range":    func() error { _, err := h.svc.Summaries(admin, []uuid.UUID{dev}, time.Time{}, to); return err },
		"too many devs": func() error { _, err := h.svc.ListTrips(admin, make([]uuid.UUID, 0), from, to); return err },
	} {
		if err := call(); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	many := make([]uuid.UUID, maxDevicesPerQuery+1)
	for i := range many {
		many[i] = uuid.New()
	}
	if _, err := h.svc.ListTrips(admin, many, from, to); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("too many devices: %v", err)
	}
}

type fakeDrivers struct{}

func (fakeDrivers) ByUniqueID(_ context.Context, _ uuid.UUID, u string) (*contracts.DriverInfo, error) {
	if u == "D1" {
		return &contracts.DriverInfo{Name: "Alice", UniqueID: u}, nil
	}
	return nil, nil
}
func (fakeDrivers) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DriverInfo, error) {
	return nil, nil
}

func TestTripDriverNames(t *testing.T) {
	h := newHarness(t)
	h.svc.d.Drivers = fakeDrivers{}
	dev := h.device(t, h.ta)
	h.deliver(t, h.ta, withDevice(fixtureDay(dev).ps, dev)...)
	ts, err := h.svc.ListTrips(asPrincipal(pgtest.Admin(h.ta)), []uuid.UUID{dev}, t0, t0.Add(2*time.Hour))
	if err != nil || ts[1].DriverName != "Alice" || ts[0].DriverName != "" {
		t.Fatalf("driver names: %+v %v", ts, err)
	}
}

// TC-09-006: administrator recalculation.
func TestRecalculate(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps...)
	v := h.version(t, h.ta, dev)
	in := RecalculateInput{DeviceID: dev, From: t0.Add(40 * time.Minute), To: t0.Add(2 * time.Hour)}
	admin := asPrincipal(pgtest.Admin(h.ta))

	res, err := h.svc.Recalculate(admin, in)
	if err != nil || res.Changed || res.Version != v || res.Trips != 2 || res.Stops != 2 {
		t.Fatalf("no-op recalculation: %+v %v", res, err)
	}
	// positions corrected in storage without events (e.g. import/edit)
	fixed := make([]contracts.Position, 0, len(ps))
	for _, p := range ps {
		if m := mins(p.FixTime); m >= 55 && m < 60 {
			p.Speed = 33
		}
		fixed = append(fixed, p)
	}
	h.reader.put(h.ta, fixed...)
	sub := h.bus.Subscribe(4, contracts.TopicTripsUpdated)
	defer sub.Close()
	res, err = h.svc.Recalculate(admin, in)
	if err != nil || !res.Changed || res.Version != v+1 {
		t.Fatalf("recalculation: %+v %v", res, err)
	}
	if got, want := h.materialized(t, h.ta, dev), expected(t, fixed, defaultCfg()); got != want {
		t.Fatal("recalculated output differs from pure segmentation")
	}
	if len(sub.C) != 1 {
		t.Fatal("recalculation did not publish trips.updated")
	}
	var n int
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='trips.recalculate'`, h.ta).Scan(&n)
	})
	if n != 2 {
		t.Fatalf("audit rows: %d", n)
	}

	// never-processed device: full replay
	fresh := h.device(t, h.ta)
	h.reader.put(h.ta, withDevice(ps, fresh)...)
	res, err = h.svc.Recalculate(admin, RecalculateInput{DeviceID: fresh, From: t0, To: t0.Add(time.Hour)})
	if err != nil || !res.Changed || res.Trips != 2 {
		t.Fatalf("fresh device recalculation: %+v %v", res, err)
	}

	viewer := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer}
	operator := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	roAdmin := pgtest.Admin(h.ta)
	roAdmin.Readonly = true
	for name, p := range map[string]*auth.Principal{"viewer": viewer, "operator": operator, "readonly admin": roAdmin} {
		if _, err := h.svc.Recalculate(asPrincipal(p), in); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("%s: want forbidden, got %v", name, err)
		}
	}
	if _, err := h.svc.Recalculate(context.Background(), in); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := h.svc.Recalculate(asPrincipal(pgtest.Admin(h.tb)), in); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant: want 404, got %v", err)
	}
	for name, bad := range map[string]RecalculateInput{
		"no device": {From: in.From, To: in.To},
		"inverted":  {DeviceID: dev, From: in.To, To: in.From},
		"too long":  {DeviceID: dev, From: in.From, To: in.From.Add(60 * 24 * time.Hour)},
		"no times":  {DeviceID: dev},
	} {
		if _, err := h.svc.Recalculate(admin, bad); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	h.reader.setErr(errors.New("boom"))
	if _, err := h.svc.Recalculate(admin, in); err == nil {
		t.Fatal("reader failure must fail the recalculation")
	}
	h.reader.setErr(nil)
	if nv := h.version(t, h.ta, dev); nv != v+1 {
		t.Fatalf("failed recalculation changed version: %d", nv)
	}
}

// Module wiring: manifest and consumer registration.
func TestModuleManifestAndConsumers(t *testing.T) {
	h := newHarness(t)
	m := &Module{Service: h.svc}
	man := m.Manifest()
	if man.ID != "trips" || man.Required || len(man.Dependencies) != 1 || man.Dependencies[0] != "positions" {
		t.Fatalf("manifest: %+v", man)
	}
	cs := m.Consumers()
	if len(cs) != 1 || cs[0].Name != ConsumerName || cs[0].Topics[0] != contracts.TopicPositionCreated {
		t.Fatalf("consumers: %+v", cs)
	}
	ob := outbox.New(h.db.DB, outbox.Options{}, nil)
	if err := ob.Register(cs[0]); err != nil {
		t.Fatal(err)
	}
	// end-to-end through the durable outbox
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.reader.put(h.ta, ps...)
	err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		for _, p := range ps {
			if _, err := ob.Enqueue(context.Background(), tx, envFor(t, h.ta, p), p.DeviceID.String()); err != nil {
				return err
			}
			// duplicate enqueue is ignored by the outbox
			if _, err := ob.Enqueue(context.Background(), tx, envFor(t, h.ta, p), p.DeviceID.String()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for {
		n, err := ob.RunOnce(context.Background(), ConsumerName)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatal("outbox-driven materialization mismatch")
	}
}

// TC-09-006: recalculation honours the requested range end. Trips after
// `to` are kept as materialized once the replay rejoins the stored output
// (new logic), while everything inside the range is recomputed exactly.
func TestRecalculateHonoursRangeEnd(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	fb := fixtureDay(dev)
	ps := withDevice(fb.ps, dev)
	h.deliver(t, h.ta, ps...)
	v := h.version(t, h.ta, dev)
	admin := asPrincipal(pgtest.Admin(h.ta))

	// storage corrected without events: inside the range (minute 20, first
	// trip) and after it (minute 50, second trip)
	inRange := make([]contracts.Position, 0, len(ps))
	both := make([]contracts.Position, 0, len(ps))
	for _, p := range ps {
		switch mins(p.FixTime) {
		case 20:
			p.Speed = 15
			inRange = append(inRange, p)
		case 50:
			inRange = append(inRange, p)
			p.Speed = 33
		default:
			inRange = append(inRange, p)
		}
		both = append(both, p)
	}
	h.reader.put(h.ta, both...)

	in := RecalculateInput{DeviceID: dev, From: t0, To: t0.Add(35 * time.Minute)}
	res, err := h.svc.Recalculate(admin, in)
	if err != nil || !res.Changed || res.Version != v+1 {
		t.Fatalf("range recalculation: %+v %v", res, err)
	}
	if !res.To.After(in.To) || !res.To.Before(t0.Add(50*time.Minute)) {
		t.Fatalf("replay should end right after the range (rejoin before minute 50), ended at %s", res.To)
	}
	ts, err := h.svc.ListTrips(admin, []uuid.UUID{dev}, t0, t0.Add(2*time.Hour))
	if err != nil || len(ts) != 2 {
		t.Fatalf("trips: %+v %v", ts, err)
	}
	if ts[0].MaxSpeed != 15 || ts[1].MaxSpeed != 25 {
		t.Fatalf("in-range trip must be recomputed (15), later trip kept (25): %v / %v", ts[0].MaxSpeed, ts[1].MaxSpeed)
	}
	// exact: identical to a full segmentation of the data with only the in-range correction
	if got, want := h.materialized(t, h.ta, dev), expected(t, inRange, defaultCfg()); got != want {
		t.Fatal("range recalculation differs from the exact in-range recomputation")
	}
	if nv := h.version(t, h.ta, dev); nv != v+1 {
		t.Fatalf("version: %d", nv)
	}
	// repeating it is a no-op
	if res, err = h.svc.Recalculate(admin, in); err != nil || res.Changed {
		t.Fatalf("repeated range recalculation: %+v %v", res, err)
	}
	// a range through the newest position applies the later correction too
	res, err = h.svc.Recalculate(admin, RecalculateInput{DeviceID: dev, From: t0, To: t0.Add(3 * time.Hour)})
	if err != nil || !res.Changed {
		t.Fatalf("full recalculation: %+v %v", res, err)
	}
	if got, want := h.materialized(t, h.ta, dev), expected(t, both, defaultCfg()); got != want {
		t.Fatal("full recalculation differs from pure segmentation")
	}
	// the incremental consumer continues from the kept state
	fb.ps = nil
	next := withDevice(fb.span(91, 100, 9, 400, nil).ps, dev)
	h.deliver(t, h.ta, next...)
	if got, want := h.materialized(t, h.ta, dev), expected(t, append(append([]contracts.Position{}, both...), next...), defaultCfg()); got != want {
		t.Fatal("consumer after range recalculation diverged")
	}
}
