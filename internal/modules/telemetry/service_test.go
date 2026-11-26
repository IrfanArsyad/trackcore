package telemetry

import (
	"context"
	"errors"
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
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

// ---------------------------------------------------------------- fakes

// fakeReader is an in-memory contracts.PositionReader honouring Range
// semantics: fixTime in [from,to), ordered by (fixTime,id), keyset cursor.
type fakeReader struct {
	mu    sync.Mutex
	data  map[uuid.UUID]map[uuid.UUID][]contracts.Position
	err   error
	calls int
}

func newFakeReader() *fakeReader {
	return &fakeReader{data: map[uuid.UUID]map[uuid.UUID][]contracts.Position{}}
}

func (f *fakeReader) put(tenant, device uuid.UUID, ps ...contracts.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data[tenant] == nil {
		f.data[tenant] = map[uuid.UUID][]contracts.Position{}
	}
	for _, p := range ps {
		p.TenantID, p.DeviceID = tenant, device
		f.data[tenant][device] = append(f.data[tenant][device], p)
	}
	l := f.data[tenant][device]
	sort.Slice(l, func(i, j int) bool {
		if !l[i].FixTime.Equal(l[j].FixTime) {
			return l[i].FixTime.Before(l[j].FixTime)
		}
		return l[i].ID < l[j].ID
	})
}

func (f *fakeReader) Range(_ context.Context, tenant, device uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if limit <= 0 {
		return nil, errors.New("fakeReader: unbounded Range call")
	}
	var out []contracts.Position
	for _, p := range f.data[tenant][device] {
		if p.FixTime.Before(from) || !p.FixTime.Before(to) {
			continue
		}
		if after != nil && (p.FixTime.Before(after.FixTime) || (p.FixTime.Equal(after.FixTime) && p.ID <= after.ID)) {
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

// fakeDeviceAccess: tenant admins see every id; others only linked devices.
// CanWriteDevice honours DeviceReadonly like the devices module.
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
	if err := f.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if !p.CanWriteDevices() {
		return httpx.Forbidden("device modification not permitted for this account")
	}
	return nil
}

// fakeDirectory knows which tenant owns each device.
type fakeDirectory struct {
	mu     sync.Mutex
	tenant map[uuid.UUID]uuid.UUID
}

func (f *fakeDirectory) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tenant[id]; !ok || t != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return contracts.DeviceInfo{ID: id, TenantID: tenant}, nil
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
func (f *fakeDirectory) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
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
	ta, tb uuid.UUID
	now    time.Time
	nowMu  sync.Mutex
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := pgtest.New(t)
	h := &harness{db: db, reader: newFakeReader(), access: &fakeDeviceAccess{links: map[uuid.UUID][]uuid.UUID{}},
		dir: &fakeDirectory{tenant: map[uuid.UUID]uuid.UUID{}}, now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	h.ta, h.tb = db.Tenant(t, "A"), db.Tenant(t, "B")
	tr := config.Default().Tracking
	tr.MaxQueryRange = config.Duration{Duration: 7 * 24 * time.Hour}
	h.svc = NewService(Deps{DB: db.DB, Devices: h.access, Directory: h.dir, Positions: h.reader, Tracking: tr,
		PageSize: 3, Now: h.clock})
	return h
}

func (h *harness) clock() time.Time { h.nowMu.Lock(); defer h.nowMu.Unlock(); return h.now }
func (h *harness) advance(d time.Duration) {
	h.nowMu.Lock()
	h.now = h.now.Add(d)
	h.nowMu.Unlock()
}

func (h *harness) device(t *testing.T, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := h.db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1, $2, 'dev') RETURNING id`,
			tenant, "tel-"+uuid.NewString()[:12]).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.dir.mu.Lock()
	h.dir.tenant[id] = tenant
	h.dir.mu.Unlock()
	return id
}

func ctxOf(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }

func admin(tenant uuid.UUID) context.Context { return ctxOf(pgtest.Admin(tenant)) }

func user(tenant uuid.UUID, role auth.Role) *auth.Principal {
	return &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: role, Method: auth.MethodSession}
}

func tankInput(dev uuid.UUID) CalibrationInput {
	return CalibrationInput{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable,
		Points: []Point{{0, 0}, {2, 40}, {4, 100}}, Unit: "l", Description: "tank 100 l"}
}

// ---------------------------------------------------------------- calibrations

// TC-11-006: CRUD, validation, conflicts and audit.
func TestCalibrationCRUD(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ctx := admin(h.ta)

	c, err := h.svc.CreateCalibration(ctx, tankInput(dev))
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == uuid.Nil || c.Method != MethodTable || len(c.Points) != 3 || !c.Enabled || !c.Clamp {
		t.Fatalf("created: %+v", c)
	}
	if _, err := h.svc.CreateCalibration(ctx, tankInput(dev)); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("duplicate target: want conflict, got %v", err)
	}
	bad := tankInput(dev)
	bad.Points = []Point{{3, 1}, {1, 2}}
	if _, err := h.svc.CreateCalibration(ctx, bad); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unsorted: want validation, got %v", err)
	}
	unknown := tankInput(uuid.New())
	if _, err := h.svc.CreateCalibration(ctx, unknown); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown device: want not found, got %v", err)
	}
	got, err := h.svc.GetCalibration(ctx, c.ID)
	if err != nil || got.TargetKey != "fuel" {
		t.Fatalf("get: %+v %v", got, err)
	}
	upd := CalibrationInput{SourceKey: "adc1", TargetKey: "fuelLitres", Method: MethodLinear, Factor: fp(25), Offset: fp(-1)}
	u, err := h.svc.UpdateCalibration(ctx, c.ID, upd)
	if err != nil || u.Method != MethodLinear || u.Factor != 25 || u.Offset != -1 || len(u.Points) != 0 || u.DeviceID != dev {
		t.Fatalf("update: %+v %v", u, err)
	}
	other := h.device(t, h.ta)
	upd.DeviceID = other
	if _, err := h.svc.UpdateCalibration(ctx, c.ID, upd); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("device change: want validation, got %v", err)
	}
	if _, err := h.svc.CreateCalibration(ctx, tankInput(other)); err != nil {
		t.Fatal(err)
	}
	all, next, err := h.svc.ListCalibrations(ctx, nil, httpx.Page{Limit: 1})
	if err != nil || len(all) != 1 || next == "" {
		t.Fatalf("paged list: %d %q %v", len(all), next, err)
	}
	mine, _, err := h.svc.ListCalibrations(ctx, &dev, httpx.Page{Limit: 10})
	if err != nil || len(mine) != 1 || mine[0].ID != c.ID {
		t.Fatalf("device list: %+v %v", mine, err)
	}
	if err := h.svc.DeleteCalibration(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.GetCalibration(ctx, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := h.svc.DeleteCalibration(ctx, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
	var audits int
	_ = h.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action LIKE 'telemetry.calibration.%'`).Scan(&audits)
	})
	if audits != 4 {
		t.Fatalf("audit rows: %d", audits)
	}
}

// Permissions: unlinked user → 404, cross tenant → 404, viewer/readonly/deviceReadonly → 403, anonymous → 401.
func TestCalibrationPermissions(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	c, err := h.svc.CreateCalibration(admin(h.ta), tankInput(dev))
	if err != nil {
		t.Fatal(err)
	}
	op := user(h.ta, auth.RoleOperator)
	ctxOp := ctxOf(op)
	if _, err := h.svc.GetCalibration(ctxOp, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked get: %v", err)
	}
	if _, _, err := h.svc.ListCalibrations(ctxOp, &dev, httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked device list: %v", err)
	}
	if items, _, err := h.svc.ListCalibrations(ctxOp, nil, httpx.Page{Limit: 10}); err != nil || len(items) != 0 {
		t.Fatalf("unlinked full list: %d %v", len(items), err)
	}
	if err := h.svc.DeleteCalibration(ctxOp, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	h.access.link(op.UserID, dev)
	if items, _, err := h.svc.ListCalibrations(ctxOp, nil, httpx.Page{Limit: 10}); err != nil || len(items) != 1 {
		t.Fatalf("linked list: %d %v", len(items), err)
	}
	in := tankInput(dev)
	in.TargetKey = "fuel2l"
	if _, err := h.svc.CreateCalibration(ctxOp, in); err != nil {
		t.Fatalf("linked operator create: %v", err)
	}

	// cross tenant: tenant B admin cannot see or touch tenant A data
	ctxB := admin(h.tb)
	if _, err := h.svc.GetCalibration(ctxB, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := h.svc.UpdateCalibration(ctxB, c.ID, tankInput(dev)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if _, err := h.svc.CreateCalibration(ctxB, tankInput(dev)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant create: %v", err)
	}
	if _, _, err := h.svc.ListCalibrations(ctxB, &dev, httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant list: %v", err)
	}
	if items, _, _ := h.svc.ListCalibrations(ctxB, nil, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatalf("tenant B sees %d calibrations", len(items))
	}

	viewer := user(h.ta, auth.RoleViewer)
	h.access.link(viewer.UserID, dev)
	if _, err := h.svc.CreateCalibration(ctxOf(viewer), tankInput(dev)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := h.svc.GetCalibration(ctxOf(viewer), c.ID); err != nil {
		t.Fatalf("viewer read: %v", err)
	}
	ro := pgtest.Admin(h.ta)
	ro.Readonly = true
	if err := h.svc.DeleteCalibration(ctxOf(ro), c.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly delete: %v", err)
	}
	dro := pgtest.Admin(h.ta)
	dro.DeviceReadonly = true
	if _, err := h.svc.UpdateCalibration(ctxOf(dro), c.ID, tankInput(dev)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("device-readonly update: %v", err)
	}
	if _, err := h.svc.GetCalibration(context.Background(), c.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := h.svc.SensorRegistry(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous registry: %v", err)
	}
}

// TC-11-006: the enricher writes calibrated values, keeps raw data, honours
// cache invalidation and never fails ingestion.
func TestEnricherAppliesCalibrations(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ctx := admin(h.ta)
	enr := h.svc.Enricher()
	if enr.Name() != EnricherName || enr.Order() != 100 {
		t.Fatal("enricher identity")
	}
	ref := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev}
	p := contracts.Position{Attributes: map[string]any{"adc1": 3.0}}
	if err := enr.Enrich(context.Background(), ref, nil, &p); err != nil || len(p.Attributes) != 1 {
		t.Fatalf("no calibrations: %v %v", p.Attributes, err)
	}
	c, err := h.svc.CreateCalibration(ctx, tankInput(dev))
	if err != nil {
		t.Fatal(err)
	}
	p = contracts.Position{Attributes: map[string]any{"adc1": 3.0, "temp1": 5.0}}
	if err := enr.Enrich(context.Background(), ref, nil, &p); err != nil {
		t.Fatal(err)
	}
	if p.Attributes["fuel"] != 70.0 || p.Attributes["adc1"] != 3.0 {
		t.Fatalf("calibrated: %v", p.Attributes)
	}
	// disabling through the API invalidates the cache immediately
	off := false
	in := tankInput(dev)
	in.Enabled = &off
	if _, err := h.svc.UpdateCalibration(ctx, c.ID, in); err != nil {
		t.Fatal(err)
	}
	p = contracts.Position{Attributes: map[string]any{"adc1": 3.0}}
	_ = enr.Enrich(context.Background(), ref, nil, &p)
	if _, ok := p.Attributes["fuel"]; ok {
		t.Fatal("disabled calibration still applied")
	}
	// positions without attributes or for other tenants are untouched
	p = contracts.Position{}
	if err := enr.Enrich(context.Background(), contracts.DeviceRef{TenantID: h.tb, DeviceID: dev}, nil, &p); err != nil || len(p.Attributes) != 0 {
		t.Fatalf("other tenant: %v %v", p.Attributes, err)
	}
	if err := enr.Enrich(context.Background(), contracts.DeviceRef{}, nil, &p); err != nil {
		t.Fatal(err)
	}
	// a corrupted table (manual DB edit) is skipped, ingestion continues
	in.Enabled = nil
	if _, err := h.svc.UpdateCalibration(ctx, c.ID, in); err != nil {
		t.Fatal(err)
	}
	h.db.Exec(t, `UPDATE telemetry_calibrations SET points='[[1]]' WHERE id=$1`, c.ID)
	h.advance(time.Minute) // expire cache
	p = contracts.Position{Attributes: map[string]any{"adc1": 3.0}}
	if err := enr.Enrich(context.Background(), ref, nil, &p); err != nil || p.Attributes["fuel"] != nil {
		t.Fatalf("corrupted calibration: %v %v", p.Attributes, err)
	}
	// database failure: logged, position passes through unchanged
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.advance(time.Minute)
	p = contracts.Position{Attributes: map[string]any{"adc1": 3.0}}
	if err := enr.Enrich(cctx, ref, nil, &p); err != nil || len(p.Attributes) != 1 {
		t.Fatalf("db failure must not fail ingestion: %v %v", p.Attributes, err)
	}
}

// ---------------------------------------------------------------- series

var t0 = time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

// TC-11-007: paged reads, buckets with explicit nulls, authorization, limits, reader failure.
func TestSeriesQueries(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	var ps []contracts.Position
	for i := 0; i < 10; i++ { // minutes 0..9, but minutes 4 and 5 have no data
		if i == 4 || i == 5 {
			continue
		}
		ps = append(ps, contracts.Position{ID: int64(i + 1), FixTime: t0.Add(time.Duration(i) * time.Minute),
			Speed: 10, Attributes: map[string]any{"fuel": float64(100 - i), "ignition": i%2 == 0}})
	}
	// a position for the same device id in tenant B must never leak
	h.reader.put(h.tb, dev, contracts.Position{ID: 99, FixTime: t0, Attributes: map[string]any{"fuel": 5000.0}})
	h.reader.put(h.ta, dev, ps...)
	ctx := admin(h.ta)
	q := SeriesQuery{DeviceID: dev, Keys: []string{"fuel", "ignition"}, From: t0, To: t0.Add(10 * time.Minute), Bucket: 2 * time.Minute}
	res, err := h.svc.SeriesFor(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Positions != 8 || res.Truncated || *res.Bucket != 120 || len(res.Series) != 2 {
		t.Fatalf("result: %+v", res)
	}
	fuel := res.Series[0].Points
	if len(fuel) != 5 || fuel[0].Value != 99.5 || fuel[2].Value != nil || fuel[2].Count != 0 || fuel[4].Value != 91.5 {
		t.Fatalf("fuel buckets: %+v", fuel)
	}
	if res.Series[0].Unit != "l" || res.Series[1].ValueType != TypeBoolean {
		t.Fatalf("series metadata: %+v", res.Series)
	}
	// raw mode
	q.Bucket = 0
	raw, err := h.svc.SeriesFor(ctx, q)
	if err != nil || len(raw.Series[0].Points) != 8 || raw.Bucket != nil {
		t.Fatalf("raw: %+v %v", raw, err)
	}
	// truncation cap
	h.svc.d.MaxPositions = 5
	tr, err := h.svc.SeriesFor(ctx, q)
	if err != nil || !tr.Truncated || tr.Positions != 5 {
		t.Fatalf("truncated: %+v %v", tr, err)
	}
	h.svc.d.MaxPositions = 8
	ex, err := h.svc.SeriesFor(ctx, q)
	if err != nil || ex.Truncated || ex.Positions != 8 {
		t.Fatalf("exact cap must not be truncated: %+v %v", ex, err)
	}
	h.svc.d.MaxPositions = MaxSeriesPositions

	// authorization
	op := user(h.ta, auth.RoleOperator)
	if _, err := h.svc.SeriesFor(ctxOf(op), q); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked: %v", err)
	}
	h.access.link(op.UserID, dev)
	if _, err := h.svc.SeriesFor(ctxOf(op), q); err != nil {
		t.Fatalf("linked: %v", err)
	}
	if _, err := h.svc.SeriesFor(admin(h.tb), q); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant: %v", err)
	}
	if _, err := h.svc.SeriesFor(context.Background(), q); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	// range limit (7 days configured)
	long := q
	long.To = t0.Add(8 * 24 * time.Hour)
	if _, err := h.svc.SeriesFor(ctx, long); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range: %v", err)
	}
	// reader failure surfaces as error (500), not partial data
	h.reader.mu.Lock()
	h.reader.err = errors.New("positions unavailable")
	h.reader.mu.Unlock()
	if _, err := h.svc.SeriesFor(ctx, q); err == nil || errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("reader failure: %v", err)
	}
	h.reader.mu.Lock()
	h.reader.err = nil
	h.reader.mu.Unlock()
	// no reader configured
	s2 := NewService(Deps{DB: h.db.DB, Devices: h.access, Directory: h.dir})
	if _, err := s2.SeriesFor(ctx, q); !errors.Is(err, httpx.ErrUnavailable) {
		t.Fatalf("no reader: %v", err)
	}
}
