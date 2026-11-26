package maintenance

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

type env struct {
	db     *pgtest.DB
	s      *Service
	acc    *fakeAccess
	devs   *fakeDevices
	em     *fakeEmitter
	ta, tb uuid.UUID
	mu     sync.Mutex
	now    time.Time
}

func setup(t *testing.T) *env {
	db := pgtest.New(t)
	acc := newFakeAccess()
	devs := newFakeDevices(acc)
	e := &env{db: db, acc: acc, devs: devs, em: &fakeEmitter{}, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"), now: time.Now().UTC()}
	e.s = NewService(Deps{DB: db.DB, Access: acc, Devices: devs, Directory: devs, Events: e.em,
		Now: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }})
	return e
}

func (e *env) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }

func (e *env) device(t *testing.T, tenant uuid.UUID, group *uuid.UUID) uuid.UUID {
	id := uuid.New()
	e.db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name, group_id) VALUES ($1,$2,$3,$3,$4)`, tenant, id, id.String(), group)
	e.devs.mu.Lock()
	e.devs.tenant[id] = tenant
	if group != nil {
		e.devs.group[id] = *group
	}
	e.devs.mu.Unlock()
	return id
}

func (e *env) group(t *testing.T, tenant uuid.UUID, parent *uuid.UUID) uuid.UUID {
	id := uuid.New()
	e.db.Exec(t, `INSERT INTO device_groups (tenant_id, id, name, parent_id) VALUES ($1,$2,'g',$3)`, tenant, id, parent)
	if parent != nil {
		e.devs.mu.Lock()
		e.devs.parent[id] = *parent
		e.devs.mu.Unlock()
	}
	return id
}

func (e *env) link(t *testing.T, owner auth.ObjectType, tenant, ownerID, mid uuid.UUID) {
	h := e.s.Links()[auth.LinkKey{Owner: owner, Property: auth.ObjMaintenance}]
	if err := e.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		return h.Link(context.Background(), tx, tenant, ownerID, mid)
	}); err != nil {
		t.Fatal(err)
	}
}

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func TestCrossingMatchesUpstream(t *testing.T) {
	cases := []struct {
		old, new, start, period float64
		ok                      bool
		k                       int64
	}{
		{9000, 10500, 10000, 5000, true, 0},   // first threshold
		{10500, 14000, 10000, 5000, false, 0}, // same interval
		{14000, 15100, 10000, 5000, true, 1},  // second threshold
		{15100, 26000, 10000, 5000, true, 3},  // skipped intervals fire once (highest)
		{0, 10500, 10000, 5000, false, 0},     // old 0 = no data
		{9000, 0, 10000, 5000, false, 0},      // new 0 = no data
		{9000, 9999, 10000, 5000, false, 0},   // below start
		{9000, 10000, 10000, 5000, true, 0},   // exactly at start
		{9000, 10500, 10000, 0, true, 0},      // one-shot extension
		{10500, 20000, 10000, 0, false, 0},    // one-shot already passed
	}
	for i, c := range cases {
		k, _, ok := crossing(c.old, c.new, c.start, c.period)
		if ok != c.ok || (ok && k != c.k) {
			t.Fatalf("case %d %+v: got k=%d ok=%v", i, c, k, ok)
		}
	}
	last, next := schedule(12000, 10000, 5000)
	if *last != 10000 || *next != 15000 {
		t.Fatalf("schedule: %v %v", *last, *next)
	}
	if last, next := schedule(5000, 10000, 5000); last != nil || *next != 10000 {
		t.Fatalf("schedule before start: %v %v", last, *next)
	}
}

func TestMaintenanceCRUDPermissions(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	for name, in := range map[string]MaintenanceInput{
		"missing name": {Type: Some("totalDistance")},
		"missing type": {Name: Some("x")},
		"bad type":     {Name: Some("x"), Type: Some("drop table")},
		"neg period":   {Name: Some("x"), Type: Some("hours"), Period: Some(-1.0)},
	} {
		if _, err := e.s.Create(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	m, err := e.s.Create(ctx, MaintenanceInput{Name: Some("Oil change"), Type: Some("totalDistance"), Start: Some(10000.0), Period: Some(5000.0)})
	if err != nil || m.LegacyID == 0 {
		t.Fatalf("create: %+v %v", m, err)
	}
	up, err := e.s.Update(ctx, m.ID, MaintenanceInput{Name: Some("Oil & filter")})
	if err != nil || up.Name != "Oil & filter" || up.Period != 5000 {
		t.Fatalf("update: %+v %v", up, err)
	}
	items, _, _ := e.s.List(ctx, nil, httpx.Page{Limit: 10})
	if len(items) != 1 {
		t.Fatalf("list: %d", len(items))
	}
	infos, err := e.s.GetMany(context.Background(), e.ta, []uuid.UUID{m.ID})
	if err != nil || len(infos) != 1 || infos[0].Start != 10000 {
		t.Fatalf("GetMany: %+v %v", infos, err)
	}

	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if _, err := e.s.Get(opCtx, m.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked read: %v", err)
	}
	if err := e.s.Delete(opCtx, m.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: e.ta, Role: auth.RoleViewer})
	if _, err := e.s.Create(viewer, MaintenanceInput{Name: Some("x"), Type: Some("hours")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := e.s.Get(context.Background(), m.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	b := asAdmin(e.tb)
	if _, err := e.s.Get(b, m.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if _, err := e.s.Update(b, m.ID, MaintenanceInput{Name: Some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if infos, _ := e.s.GetMany(context.Background(), e.tb, []uuid.UUID{m.ID}); len(infos) != 0 {
		t.Fatal("cross-tenant GetMany")
	}
	if err := e.s.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
}

func posEnv(t *testing.T, tenant, device uuid.UUID, id int64, fix time.Time, total float64, attrs map[string]any) eventbus.Envelope {
	pc := contracts.PositionCreated{Position: contracts.Position{ID: id, TenantID: tenant, DeviceID: device, FixTime: fix,
		TotalDistance: total, Attributes: attrs}, Device: contracts.DeviceRef{TenantID: tenant, DeviceID: device}, Latest: true}
	env, err := eventbus.New(contracts.TopicPositionCreated, 1, tenant, fix, pc)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestThresholdEventsFromPositions(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	root := e.group(t, e.ta, nil)
	child := e.group(t, e.ta, &root)
	dev := e.device(t, e.ta, &child)
	unassigned := e.device(t, e.ta, nil)
	oil, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Oil"), Type: Some("totalDistance"), Start: Some(10000.0), Period: Some(5000.0)})
	eng, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Engine"), Type: Some("hours"), Start: Some(3600000.0), Period: Some(3600000.0)})
	coolant, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Coolant"), Type: Some("obdOdometer"), Start: Some(500.0), Period: Some(1000.0)})
	e.link(t, auth.ObjDevice, e.ta, dev, oil.ID)
	e.link(t, auth.ObjGroup, e.ta, root, eng.ID) // via group ancestry
	e.link(t, auth.ObjDevice, e.ta, dev, coolant.ID)

	infos, err := e.s.ForDevice(context.Background(), e.ta, dev)
	if err != nil || len(infos) != 3 {
		t.Fatalf("ForDevice: %+v %v", infos, err)
	}
	if infos, _ := e.s.ForDevice(context.Background(), e.ta, unassigned); len(infos) != 0 {
		t.Fatalf("unassigned ForDevice: %d", len(infos))
	}
	t0 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	feed := []struct {
		total float64
		attrs map[string]any
	}{
		{9000, map[string]any{"hours": 3000000.0, "obdOdometer": "400"}},  // seed state
		{10500, map[string]any{"hours": 3700000.0, "obdOdometer": "450"}}, // oil k=0, engine k=0
		{14000, map[string]any{"hours": 3800000.0}},                       // nothing
		{15100, map[string]any{"obdOdometer": 1600.0}},                    // oil k=1, coolant k=1 (400→1600)
		{26000, map[string]any{}},                                         // oil k=3
	}
	for i, f := range feed {
		if err := e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, int64(i+1), t0.Add(time.Duration(i)*time.Hour), f.total, f.attrs)); err != nil {
			t.Fatalf("position %d: %v", i, err)
		}
	}
	// replay and late positions produce no duplicates
	_ = e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 5, t0.Add(4*time.Hour), 26000, nil))
	_ = e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 99, t0.Add(-time.Hour), 99999, nil))
	evs := e.em.list()
	got := map[string]bool{}
	for _, ev := range evs {
		if ev.Type != contracts.EventMaintenance || ev.MaintenanceID == nil || ev.PositionID == nil {
			t.Fatalf("bad event %+v", ev)
		}
		got[ev.Key] = true
	}
	want := []string{eventKey(oil.ID, dev, 0), eventKey(eng.ID, dev, 0), eventKey(oil.ID, dev, 1), eventKey(coolant.ID, dev, 1), eventKey(oil.ID, dev, 3)}
	if len(evs) != len(want) {
		t.Fatalf("events: %d %+v", len(evs), evs)
	}
	for _, k := range want {
		if !got[k] {
			t.Fatalf("missing event %s in %+v", k, evs)
		}
	}
	for _, ev := range evs {
		if ev.Key == eventKey(oil.ID, dev, 0) && (ev.Attributes["threshold"] != 10000.0 || ev.Attributes["totalDistance"] != 10500.0 || *ev.MaintenanceID != oil.ID) {
			t.Fatalf("event attributes: %+v", ev.Attributes)
		}
	}
	// emitter failure: retryable, state not advanced
	e.em.fail = errors.New("down")
	if err := e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 6, t0.Add(5*time.Hour), 31000, nil)); err == nil {
		t.Fatal("expected error")
	}
	e.em.fail = nil
	if err := e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 6, t0.Add(5*time.Hour), 31000, nil)); err != nil {
		t.Fatal(err)
	}
	if !e.em.keys[eventKey(oil.ID, dev, 4)] {
		t.Fatal("retry after failure must emit the event")
	}
	// schedule change resets tracking (no stale crossing against the old state)
	if _, err := e.s.Update(ctx, oil.ID, MaintenanceInput{Start: Some(50000.0)}); err != nil {
		t.Fatal(err)
	}
	before := len(e.em.list())
	_ = e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 7, t0.Add(6*time.Hour), 60000, nil))
	if len(e.em.list()) != before {
		t.Fatal("reset state should seed, not fire")
	}
}

func TestDateSchedule(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	g := e.group(t, e.ta, nil)
	dev := e.device(t, e.ta, &g)
	e.now = time.Now().UTC()
	start := float64(e.now.Add(time.Hour).Unix())
	m, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Inspection"), Type: Some("date"), Start: Some(start), Period: Some(86400.0)})
	e.link(t, auth.ObjGroup, e.ta, g, m.ID)
	// unrelated position-driven consumer ignores date items
	if err := e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 1, e.now, 100, nil)); err != nil {
		t.Fatal(err)
	}
	if n, err := e.s.RunDateSchedules(context.Background()); err != nil || n != 0 {
		t.Fatalf("before start: %d %v", n, err)
	}
	e.advance(2 * time.Hour)
	if n, err := e.s.RunDateSchedules(context.Background()); err != nil || n != 1 {
		t.Fatalf("after start: %d %v", n, err)
	}
	if n, _ := e.s.RunDateSchedules(context.Background()); n != 0 {
		t.Fatalf("repeat run: %d", n)
	}
	e.advance(24 * time.Hour)
	if n, _ := e.s.RunDateSchedules(context.Background()); n != 1 {
		t.Fatalf("next period: %d", n)
	}
	evs := e.em.list()
	if len(evs) != 2 || evs[0].Key != eventKey(m.ID, dev, 0) || evs[1].Key != eventKey(m.ID, dev, 1) || evs[0].PositionID != nil {
		t.Fatalf("date events: %+v", evs)
	}
	st, err := e.s.Status(ctx, dev)
	if err != nil || len(st) != 1 || !st[0].Overdue {
		t.Fatalf("date status: %+v %v", st, err)
	}
	if job := e.s.Job(); job.Name != JobName || job.Every != time.Minute {
		t.Fatalf("job: %+v", job)
	}
}

func TestCompletionStatusAndHistory(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	dev := e.device(t, e.ta, nil)
	other := e.device(t, e.ta, nil)
	m, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Oil"), Type: Some("totalDistance"), Start: Some(10000.0), Period: Some(5000.0)})
	e.link(t, auth.ObjDevice, e.ta, dev, m.ID)
	st, err := e.s.Status(ctx, dev)
	if err != nil || len(st) != 1 || st[0].CurrentValue != nil || *st[0].NextDue != 10000 {
		t.Fatalf("status without data: %+v %v", st, err)
	}
	t0 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	_ = e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 1, t0, 9000, nil))
	_ = e.s.handlePosition(context.Background(), posEnv(t, e.ta, dev, 2, t0.Add(time.Hour), 12000, nil))
	st, _ = e.s.Status(ctx, dev)
	if !st[0].Overdue || *st[0].NextDue != 10000 || *st[0].Remaining != -2000 || *st[0].CurrentValue != 12000 {
		t.Fatalf("overdue status: %+v", st[0])
	}
	if _, err := e.s.Complete(ctx, m.ID, CompleteInput{DeviceID: other}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("complete on unassigned device: %v", err)
	}
	if _, err := e.s.Complete(ctx, m.ID, CompleteInput{}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("complete without device: %v", err)
	}
	c, err := e.s.Complete(ctx, m.ID, CompleteInput{DeviceID: dev, Notes: "Shell Helix 5W-30"})
	if err != nil || c.Value == nil || *c.Value != 12000 {
		t.Fatalf("complete: %+v %v", c, err)
	}
	st, _ = e.s.Status(ctx, dev)
	if st[0].Overdue || *st[0].NextDue != 15000 || *st[0].Remaining != 3000 || st[0].LastCompletion == nil {
		t.Fatalf("status after completion: %+v", st[0])
	}
	// explicit odometer reading
	c2, _ := e.s.Complete(ctx, m.ID, CompleteInput{DeviceID: dev, Odometer: fp(12500)})
	if *c2.Value != 12500 {
		t.Fatalf("odometer completion: %v", *c2.Value)
	}
	hist, _, err := e.s.History(ctx, m.ID, &dev, httpx.Page{Limit: 10})
	if err != nil || len(hist) != 2 {
		t.Fatalf("history: %d %v", len(hist), err)
	}
	// permissions: device visibility and maintenance visibility
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if _, err := e.s.Status(opCtx, dev); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("status for invisible device: %v", err)
	}
	e.acc.link(op.UserID, auth.ObjDevice, dev)
	if st, err := e.s.Status(opCtx, dev); err != nil || len(st) != 0 {
		t.Fatalf("status hides invisible maintenance: %+v %v", st, err)
	}
	e.acc.link(op.UserID, auth.ObjMaintenance, m.ID)
	if st, _ := e.s.Status(opCtx, dev); len(st) != 1 {
		t.Fatalf("linked status: %d", len(st))
	}
	if h, _, _ := e.s.History(opCtx, m.ID, nil, httpx.Page{Limit: 10}); len(h) != 2 {
		t.Fatalf("linked history: %d", len(h))
	}
	b := asAdmin(e.tb)
	if _, err := e.s.Complete(b, m.ID, CompleteInput{DeviceID: dev}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant complete: %v", err)
	}
	if _, err := e.s.Status(b, dev); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant status: %v", err)
	}
}

func fp(v float64) *float64 { return &v }

func TestLinksValidation(t *testing.T) {
	e := setup(t)
	m, _ := e.s.Create(asAdmin(e.ta), MaintenanceInput{Name: Some("x"), Type: Some("hours")})
	devB := e.device(t, e.tb, nil)
	h := e.s.Links()[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjMaintenance}]
	err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return h.Link(context.Background(), tx, e.ta, devB, m.ID)
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device link: %v", err)
	}
	err = e.db.Tx(context.Background(), database.Tenant(e.tb), func(tx pgx.Tx) error {
		return h.Link(context.Background(), tx, e.tb, devB, m.ID)
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant maintenance link: %v", err)
	}
	devA := e.device(t, e.ta, nil)
	e.link(t, auth.ObjDevice, e.ta, devA, m.ID)
	var owners []uuid.UUID
	_ = e.db.ReadTx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		owners, err = h.ListOwners(context.Background(), tx, e.ta, m.ID)
		return err
	})
	if len(owners) != 1 || owners[0] != devA {
		t.Fatalf("ListOwners: %v %v", owners, err)
	}
}

func TestMaintenanceHTTPAndOutbox(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, nil)
	r := chi.NewRouter()
	p := pgtest.Admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	mod := &Module{Service: e.s}
	mod.Routes(r)
	if len(mod.Consumers()) != 1 || len(mod.Jobs()) != 1 || len(mod.Links()) != 2 {
		t.Fatal("capabilities")
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/maintenance/status", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status without device: %d", rec.Code)
	}
	if rec := do("GET", "/maintenance/status?deviceId="+dev.String(), ""); rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	rec := do("POST", "/maintenance", `{"name":"Tyres","type":"totalDistance","start":1000,"period":1000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	ob := outbox.New(e.db.DB, outbox.Options{}, nil)
	if err := ob.Register(e.s.Consumer()); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		_, err := ob.Enqueue(context.Background(), tx, posEnv(t, e.ta, dev, 1, time.Now(), 500, nil), dev.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := ob.RunOnce(context.Background(), ConsumerName); err != nil || n != 1 {
		t.Fatalf("outbox run: %d %v", n, err)
	}
}

// latestPositions is a minimal contracts.PositionReader returning fixed latest positions.
type latestPositions map[uuid.UUID]contracts.Position

func (l latestPositions) Get(context.Context, uuid.UUID, int64) (contracts.Position, error) {
	return contracts.Position{}, errUnused
}
func (l latestPositions) Latest(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.Position, error) {
	var out []contracts.Position
	for _, id := range ids {
		if p, ok := l[id]; ok && p.TenantID == tenant {
			out = append(out, p)
		}
	}
	return out, nil
}
func (l latestPositions) LatestAll(context.Context, uuid.UUID) ([]contracts.Position, error) {
	return nil, errUnused
}
func (l latestPositions) Range(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time, int, *contracts.Cursor) ([]contracts.Position, error) {
	return nil, errUnused
}
func (l latestPositions) Previous(context.Context, uuid.UUID, uuid.UUID, time.Time) (*contracts.Position, error) {
	return nil, errUnused
}
func (l latestPositions) UpdateAddress(context.Context, uuid.UUID, int64, time.Time, string) error {
	return errUnused
}

// Regression: status for a device with positions but no tracking state yet
// must use the latest position instead of reporting nextDue = start / null value.
func TestStatusSeedsFromLatestPosition(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	dev := e.device(t, e.ta, nil)
	m, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Oil"), Type: Some("totalDistance"), Start: Some(10000.0), Period: Some(5000.0)})
	h, _ := e.s.Create(ctx, MaintenanceInput{Name: Some("Engine"), Type: Some("hours"), Start: Some(1000.0), Period: Some(1000.0)})
	e.link(t, auth.ObjDevice, e.ta, dev, m.ID)
	e.link(t, auth.ObjDevice, e.ta, dev, h.ID)
	d := e.s.d
	d.Positions = latestPositions{dev: {TenantID: e.ta, DeviceID: dev, TotalDistance: 23000, Attributes: map[string]any{"hours": 2500.0}}}
	s := NewService(d)
	st, err := s.Status(ctx, dev)
	if err != nil || len(st) != 2 {
		t.Fatalf("status: %+v %v", st, err)
	}
	for _, x := range st {
		if x.CurrentValue == nil || x.NextDue == nil || *x.NextDue == 0 {
			t.Fatalf("not seeded: %+v", x)
		}
		switch x.MaintenanceID {
		case m.ID:
			if *x.CurrentValue != 23000 || *x.LastDue != 20000 || !x.Overdue || *x.NextDue != 20000 {
				t.Fatalf("oil: %+v", x)
			}
		case h.ID:
			if *x.CurrentValue != 2500 || *x.LastDue != 2000 {
				t.Fatalf("hours: %+v", x)
			}
		}
	}
	// without a position reader the previous behaviour (no data) remains
	if st, _ := e.s.Status(ctx, dev); st[0].CurrentValue != nil {
		t.Fatalf("no reader: %+v", st[0])
	}
}
