package positions

import (
	"context"
	"errors"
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
	"trackcore/internal/modules/devices"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

// fakeAccess is an in-memory permission graph (pattern from devices tests).
type fakeAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func newFakeAccess() *fakeAccess {
	return &fakeAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}}
}

func (f *fakeAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}

func (f *fakeAccess) Visible(_ context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}
func (f *fakeAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	ids, all, _ := f.Visible(ctx, p, t)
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
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *fakeAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

// failingDirectory wraps a real directory and can fail MarkUpdate (crash
// injection inside the ingest transaction, after positions were inserted).
type failingDirectory struct {
	contracts.DeviceDirectory
	mu   sync.Mutex
	fail bool
}

var errInjected = errors.New("injected failure")

func (f *failingDirectory) MarkUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, proto string, at time.Time) error {
	f.mu.Lock()
	fail := f.fail
	f.mu.Unlock()
	if fail {
		return errInjected
	}
	return f.DeviceDirectory.MarkUpdate(ctx, tx, tenant, id, proto, at)
}

type env struct {
	db     *pgtest.DB
	dev    *devices.Service
	dir    *failingDirectory
	acc    *fakeAccess
	svc    *Service
	ob     *outbox.Outbox
	bus    *eventbus.Bus
	ta, tb uuid.UUID
	now    time.Time
}

var fixedNow = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func newEnv(t *testing.T, mutate func(*Deps)) *env {
	t.Helper()
	db := pgtest.New(t)
	acc := newFakeAccess()
	dev := devices.NewService(devices.Deps{DB: db.DB, Access: acc})
	ob := outbox.New(db.DB, outbox.Options{}, nil)
	if err := ob.Register(outbox.Consumer{Name: "test.positions", Topics: []string{contracts.TopicPositionCreated},
		Handler: func(context.Context, eventbus.Envelope) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	e := &env{db: db, dev: dev, dir: &failingDirectory{DeviceDirectory: dev.Directory()}, acc: acc, ob: ob,
		bus: eventbus.NewBus(), ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"), now: fixedNow}
	d := Deps{DB: db.DB, Devices: e.dir, DeviceAccess: dev, Outbox: ob, Bus: e.bus,
		Tracking: config.TrackingConfig{InvalidFixPolicy: "store", IgnitionHours: true, MaxPageSize: 1000,
			MaxQueryRange: config.Duration{Duration: 7 * 24 * time.Hour}},
		Filter:               config.FilterConfig{Enable: true, Zero: true},
		MotionSpeedThreshold: 0.5,
		Now:                  func() time.Time { return e.now },
	}
	if mutate != nil {
		mutate(&d)
	}
	e.svc = NewService(d)
	return e
}

func admin(tenant uuid.UUID) context.Context {
	p := pgtest.Admin(tenant)
	p.DeviceLimit = -1
	return auth.WithPrincipal(context.Background(), p)
}

func (e *env) device(t *testing.T, tenant uuid.UUID, uniqueID string) uuid.UUID {
	t.Helper()
	u, n := uniqueID, uniqueID
	d, err := e.dev.Create(admin(tenant), devices.DeviceInput{UniqueID: devices.Optional[string]{Set: true, Value: &u},
		Name: devices.Optional[string]{Set: true, Value: &n}})
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func (e *env) ingest(t *testing.T, uid string, ps ...protocol.Position) contracts.IngestResult {
	t.Helper()
	res, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{Protocol: "test", UniqueID: uid,
		ReceivedAt: e.now, Result: &protocol.Result{Positions: ps}})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	return res
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) stored(t *testing.T, device uuid.UUID) int {
	return e.count(t, `SELECT count(*) FROM positions WHERE device_id=$1`, device)
}

func (e *env) outboxRows(t *testing.T) int {
	return e.count(t, `SELECT count(*) FROM outbox WHERE topic='position.created'`)
}

func (e *env) latest(t *testing.T, tenant, device uuid.UUID) *contracts.Position {
	t.Helper()
	ps, err := e.svc.Latest(context.Background(), tenant, []uuid.UUID{device})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) == 0 {
		return nil
	}
	return &ps[0]
}

func fix(at time.Time, lat, lon, speed float64, attrs map[string]any) protocol.Position {
	return protocol.Position{FixTime: at, DeviceTime: at, Valid: true, Latitude: lat, Longitude: lon, Speed: speed, Attributes: attrs}
}
