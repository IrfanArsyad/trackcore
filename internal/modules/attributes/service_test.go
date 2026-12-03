package attributes

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

// ------------------------------------------------------------ fakes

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
	if all || contains(ids, id) {
		return nil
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

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// fakeDevices implements auth.DeviceAccess on top of fakeAccess device links.
type fakeDevices struct{ acc *fakeAccess }

func (f fakeDevices) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if err := f.acc.CanRead(ctx, p, auth.ObjDevice, id); err != nil {
		return httpx.NotFound("device")
	}
	return nil
}
func (f fakeDevices) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}
func (f fakeDevices) VisibleDevices(ctx context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	return f.acc.Visible(ctx, p, auth.ObjDevice)
}

// fakeDirectory serves device tenancy, group ancestry and attributes.
type fakeDirectory struct {
	contracts.DeviceDirectory
	mu        sync.Mutex
	devices   map[uuid.UUID]uuid.UUID // device → tenant
	ancestors map[uuid.UUID][]uuid.UUID
	attrs     map[uuid.UUID]map[string]any
	calls     int
}

func (f *fakeDirectory) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.devices[id]; !ok || t != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return contracts.DeviceInfo{ID: id, TenantID: tenant}, nil
}
func (f *fakeDirectory) GroupAncestors(_ context.Context, _ uuid.UUID, g uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.ancestors[g], nil
}
func (f *fakeDirectory) EffectiveAttributes(_ context.Context, _ uuid.UUID, id uuid.UUID) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attrs[id], nil
}

// fakePositions is an in-memory contracts.PositionReader.
type fakePositions struct {
	contracts.PositionReader
	latest map[uuid.UUID]contracts.Position
	prev   map[uuid.UUID]*contracts.Position
	err    error
}

func (f *fakePositions) Latest(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.Position, error) {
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
func (f *fakePositions) Previous(_ context.Context, _ uuid.UUID, id uuid.UUID, _ time.Time) (*contracts.Position, error) {
	return f.prev[id], nil
}

// ------------------------------------------------------------ harness

type harness struct {
	db     *pgtest.DB
	svc    *Service
	acc    *fakeAccess
	dir    *fakeDirectory
	pos    *fakePositions
	ta, tb uuid.UUID
	logs   *bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := pgtest.New(t)
	h := &harness{db: db, acc: newFakeAccess(), logs: &bytes.Buffer{},
		dir: &fakeDirectory{devices: map[uuid.UUID]uuid.UUID{}, ancestors: map[uuid.UUID][]uuid.UUID{}, attrs: map[uuid.UUID]map[string]any{}},
		pos: &fakePositions{latest: map[uuid.UUID]contracts.Position{}, prev: map[uuid.UUID]*contracts.Position{}}}
	h.ta, h.tb = db.Tenant(t, "A"), db.Tenant(t, "B")
	h.svc = NewService(Deps{DB: db.DB, Access: h.acc, Devices: fakeDevices{h.acc}, Directory: h.dir, Positions: h.pos,
		Log: slog.New(slog.NewTextHandler(&lockedWriter{w: h.logs}, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	return h
}

type lockedWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func (h *harness) group(t *testing.T, tenant uuid.UUID, parent *uuid.UUID) uuid.UUID {
	id := uuid.New()
	h.db.Exec(t, `INSERT INTO device_groups (tenant_id, id, name, parent_id) VALUES ($1,$2,$3,$4)`, tenant, id, "g-"+id.String()[:8], parent)
	return id
}

func (h *harness) device(t *testing.T, tenant uuid.UUID, group *uuid.UUID) uuid.UUID {
	id := uuid.New()
	h.db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name, group_id) VALUES ($1,$2,$3,$4,$5)`, tenant, id, "u-"+id.String(), "dev", group)
	h.dir.mu.Lock()
	h.dir.devices[id] = tenant
	h.dir.mu.Unlock()
	return id
}

func (h *harness) linkTx(t *testing.T, tenant uuid.UUID, key auth.LinkKey, owner, attr uuid.UUID, unlink bool) error {
	lh := h.svc.Links()[key]
	return h.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		if unlink {
			return lh.Unlink(context.Background(), tx, tenant, owner, attr)
		}
		return lh.Link(context.Background(), tx, tenant, owner, attr)
	})
}

func (h *harness) mustLink(t *testing.T, tenant uuid.UUID, owner auth.ObjectType, ownerID, attr uuid.UUID) {
	t.Helper()
	if err := h.linkTx(t, tenant, auth.LinkKey{Owner: owner, Property: auth.ObjAttribute}, ownerID, attr, false); err != nil {
		t.Fatal(err)
	}
}

func admin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func (h *harness) create(t *testing.T, ctx context.Context, key, expr, typ string, prio int) *Attribute {
	t.Helper()
	a, err := h.svc.Create(ctx, AttributeInput{Attribute: key, Expression: expr, Type: typ, Priority: prio})
	if err != nil {
		t.Fatalf("create %s: %v", key, err)
	}
	return a
}

// ------------------------------------------------------------ tests

// TC-12-001: CRUD with compile/type check on save.
func TestCRUDAndValidation(t *testing.T) {
	h := newHarness(t)
	ctx := admin(h.ta)
	a := h.create(t, ctx, "fuelLitres", "attributes.adc1 / 1000.0 * 2.0", TypeNumber, 5)
	if a.LegacyID == 0 || a.Priority != 5 || a.Type != TypeNumber {
		t.Fatalf("created: %+v", a)
	}
	// compile errors carry CEL issue details
	_, err := h.svc.Create(ctx, AttributeInput{Attribute: "x", Expression: "speed >", Type: TypeBoolean})
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != "validation_failed" {
		t.Fatalf("compile error: %v", err)
	}
	if d, ok := he.Details.([]map[string]any); !ok || len(d) == 0 || d[0]["field"] != "expression" || d[0]["line"] != 1 {
		t.Fatalf("details: %#v", he.Details)
	}
	for _, in := range []AttributeInput{
		{Attribute: "", Expression: "1", Type: TypeNumber},
		{Attribute: "1bad", Expression: "1", Type: TypeNumber},
		{Attribute: "x", Expression: "", Type: TypeNumber},
		{Attribute: "x", Expression: "1", Type: "date"},
		{Attribute: "x", Expression: "speed > 1.0", Type: TypeNumber}, // type mismatch
		{Attribute: "speed", Expression: "'fast'", Type: TypeString},  // field requires number
		{Attribute: "x", Expression: strings.Repeat("1.0+", 1100) + "1.0", Type: TypeNumber},
		{Attribute: "x", Expression: "1", Type: TypeNumber, Priority: 2000000},
	} {
		if _, err := h.svc.Create(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("%+v: want validation error, got %v", in, err)
		}
	}
	got, err := h.svc.Get(ctx, a.ID)
	if err != nil || got.Expression != a.Expression {
		t.Fatalf("get: %+v %v", got, err)
	}
	up, err := h.svc.Update(ctx, a.ID, AttributeInput{Attribute: "fuelLitres", Expression: "attributes.adc1 * 0.01", Type: TypeNumber, Description: "calibrated"})
	if err != nil || up.Description != "calibrated" || !up.UpdatedAt.After(a.UpdatedAt) && !up.UpdatedAt.Equal(a.UpdatedAt) {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := h.svc.Update(ctx, a.ID, AttributeInput{Attribute: "fuelLitres", Expression: "nope(", Type: TypeNumber}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("update compile: %v", err)
	}
	if _, err := h.svc.Update(ctx, uuid.New(), AttributeInput{Attribute: "x", Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
	// list + paging + device filter
	b := h.create(t, ctx, "b", "1", TypeNumber, 0)
	items, next, err := h.svc.List(ctx, ListFilter{Page: httpx.Page{Limit: 1}})
	// ordered by priority desc, then key: both have priority 0 now → "b" first
	if err != nil || len(items) != 1 || next == "" || items[0].ID != b.ID {
		t.Fatalf("page: %d %q %v", len(items), next, err)
	}
	dev := h.device(t, h.ta, nil)
	h.mustLink(t, h.ta, auth.ObjDevice, dev, b.ID)
	items, _, err = h.svc.List(ctx, ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 || items[0].ID != b.ID {
		t.Fatalf("device filter: %v %v", items, err)
	}
	g := h.group(t, h.ta, nil)
	h.mustLink(t, h.ta, auth.ObjGroup, g, a.ID)
	items, _, err = h.svc.List(ctx, ListFilter{GroupID: &g, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 || items[0].ID != a.ID {
		t.Fatalf("group filter: %v %v", items, err)
	}
	if err := h.svc.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Get(ctx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := h.svc.Delete(ctx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
	// audit rows were written in the same transactions
	var n int
	_ = h.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action LIKE 'attribute.%'`).Scan(&n)
	})
	if n != 4 { // 2 creates, 1 update, 1 delete
		t.Fatalf("audit rows: %d", n)
	}
}

func TestPermissions(t *testing.T) {
	h := newHarness(t)
	a := h.create(t, admin(h.ta), "x", "1", TypeNumber, 0)
	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	in := AttributeInput{Attribute: "x", Expression: "2", Type: TypeNumber}
	if _, err := h.svc.Get(opCtx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked get: %v", err)
	}
	if _, err := h.svc.Update(opCtx, a.ID, in); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked update: %v", err)
	}
	if err := h.svc.Delete(opCtx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	items, _, _ := h.svc.List(opCtx, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 0 {
		t.Fatalf("unlinked list: %d", len(items))
	}
	h.acc.link(op.UserID, auth.ObjAttribute, a.ID)
	if _, err := h.svc.Update(opCtx, a.ID, in); err != nil {
		t.Fatalf("linked update: %v", err)
	}
	// operator creating gets ownership
	own := h.create(t, opCtx, "own", "1", TypeNumber, 0)
	items, _, _ = h.svc.List(opCtx, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 2 || !(items[0].ID == own.ID || items[1].ID == own.ID) {
		t.Fatalf("linked list: %v", items)
	}
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: h.ta, Role: auth.RoleViewer})
	if _, err := h.svc.Create(viewer, in); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	ro := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: h.ta, Role: auth.RoleOperator, Readonly: true})
	if _, err := h.svc.Update(ro, a.ID, in); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly update: %v", err)
	}
	if err := h.svc.Delete(ro, a.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly delete: %v", err)
	}
	if _, err := h.svc.Get(viewer, a.ID); err != nil {
		t.Fatalf("viewer read: %v", err)
	}
	if _, err := h.svc.Get(context.Background(), a.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := h.svc.ConvertJEXL(context.Background(), "1", ""); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous convert: %v", err)
	}
	// cross-tenant admin
	bctx := admin(h.tb)
	if _, err := h.svc.Get(bctx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := h.svc.Update(bctx, a.ID, in); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if err := h.svc.Delete(bctx, a.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	if items, _, _ := h.svc.List(bctx, ListFilter{Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("cross-tenant list: %d", len(items))
	}
	// device filter on a device of another tenant / not visible
	devA := h.device(t, h.ta, nil)
	if _, _, err := h.svc.List(bctx, ListFilter{DeviceID: &devA, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device filter: %v", err)
	}
	if _, _, err := h.svc.List(opCtx, ListFilter{DeviceID: &devA, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device filter: %v", err)
	}
	// links reject cross-tenant ids via composite FKs
	if err := h.linkTx(t, h.tb, auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjAttribute}, devA, a.ID, false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant link: %v", err)
	}
}

// TC-12-003 / TC-12-005: nested group precedence, priority chaining and enrichment.
func TestPrecedenceAndEnricher(t *testing.T) {
	h := newHarness(t)
	ctx := admin(h.ta)
	root := h.group(t, h.ta, nil)
	mid := h.group(t, h.ta, &root)
	leaf := h.group(t, h.ta, &mid)
	h.dir.ancestors[leaf] = []uuid.UUID{leaf, mid, root}
	dev := h.device(t, h.ta, &leaf)
	h.dir.attrs[dev] = map[string]any{"fuelCapacity": 80.0}

	rootX := h.create(t, ctx, "x", "'root'", TypeString, 0)
	midX := h.create(t, ctx, "x", "'mid'", TypeString, 0)
	devY := h.create(t, ctx, "y", "'device'", TypeString, 0)
	leafY := h.create(t, ctx, "y", "'leaf'", TypeString, 100)
	z := h.create(t, ctx, "z", "attributes.fuel / device.fuelCapacity * 100.0", TypeNumber, 10)
	w := h.create(t, ctx, "w", "attributes.z + 1.0", TypeNumber, 5) // runs after z (chaining)
	qHigh := h.create(t, ctx, "q", "'high'", TypeString, 10)
	qLow := h.create(t, ctx, "q", "'low'", TypeString, 1)
	speed := h.create(t, ctx, "speed", "attributes.obdSpeed / 3.6", TypeNumber, 0)
	rm := h.create(t, ctx, "removeMe", "null", TypeString, 0)
	broken := h.create(t, ctx, "broken", "attributes.missing + 1.0", TypeNumber, 50)
	both := h.create(t, ctx, "both", "'x'", TypeString, 0)

	h.mustLink(t, h.ta, auth.ObjGroup, root, rootX.ID)
	h.mustLink(t, h.ta, auth.ObjGroup, mid, midX.ID)
	h.mustLink(t, h.ta, auth.ObjDevice, dev, devY.ID)
	h.mustLink(t, h.ta, auth.ObjGroup, leaf, leafY.ID)
	for _, a := range []*Attribute{z, w, speed, rm, broken, both} {
		h.mustLink(t, h.ta, auth.ObjDevice, dev, a.ID)
	}
	h.mustLink(t, h.ta, auth.ObjGroup, root, both.ID) // linked twice: resolved once at device level
	h.mustLink(t, h.ta, auth.ObjGroup, leaf, qHigh.ID)
	h.mustLink(t, h.ta, auth.ObjGroup, leaf, qLow.ID)

	g := leaf
	ref := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev, GroupID: &g}
	pos := &contracts.Position{TenantID: h.ta, DeviceID: dev, Speed: 1, Attributes: map[string]any{"fuel": 40.0, "obdSpeed": 36.0, "removeMe": "old"}}
	enr := h.svc.Enricher()
	if enr.Name() != EnricherName || enr.Order() != 200 {
		t.Fatal("enricher identity")
	}
	if err := enr.Enrich(context.Background(), ref, nil, pos); err != nil {
		t.Fatal(err)
	}
	a := pos.Attributes
	if a["x"] != "mid" || a["y"] != "device" || a["z"] != 50.0 || a["w"] != 51.0 || a["q"] != "low" || a["both"] != "x" {
		t.Fatalf("precedence: %v", a)
	}
	if pos.Speed != 10 {
		t.Fatalf("speed field: %v", pos.Speed)
	}
	if _, ok := a["removeMe"]; ok {
		t.Fatal("null result must remove the attribute")
	}
	if _, ok := a["broken"]; ok {
		t.Fatal("failing attribute must be skipped")
	}
	if a["fuel"] != 40.0 || a["obdSpeed"] != 36.0 {
		t.Fatal("raw attributes must be preserved")
	}

	// plan is cached; link changes invalidate
	calls := h.dir.calls
	_ = enr.Enrich(context.Background(), ref, nil, &contracts.Position{Attributes: map[string]any{"fuel": 1.0, "obdSpeed": 0.0}})
	if h.dir.calls != calls {
		t.Fatal("plan not cached")
	}
	if err := h.linkTx(t, h.ta, auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjAttribute}, dev, devY.ID, true); err != nil {
		t.Fatal(err)
	}
	p2 := &contracts.Position{Attributes: map[string]any{"fuel": 40.0, "obdSpeed": 0.0}}
	_ = enr.Enrich(context.Background(), ref, nil, p2)
	if p2.Attributes["y"] != "leaf" {
		t.Fatalf("after unlink y=%v", p2.Attributes["y"])
	}
	// definition change invalidates too
	if _, err := h.svc.Update(ctx, midX.ID, AttributeInput{Attribute: "x", Expression: "'mid2'", Type: TypeString}); err != nil {
		t.Fatal(err)
	}
	p3 := &contracts.Position{Attributes: map[string]any{"fuel": 40.0, "obdSpeed": 0.0}}
	_ = enr.Enrich(context.Background(), ref, nil, p3)
	if p3.Attributes["x"] != "mid2" {
		t.Fatalf("after update x=%v", p3.Attributes["x"])
	}
	// oversized input is skipped without failing the pipeline
	p4 := &contracts.Position{Attributes: map[string]any{"blob": strings.Repeat("x", 70<<10), "fuel": 1.0}}
	if err := enr.Enrich(context.Background(), ref, nil, p4); err != nil || p4.Attributes["x"] != nil {
		t.Fatalf("oversized: %v %v", err, p4.Attributes["x"])
	}
	// device without assignments / other tenant: untouched
	other := h.device(t, h.tb, nil)
	p5 := &contracts.Position{Attributes: map[string]any{"fuel": 1.0}}
	if err := enr.Enrich(context.Background(), contracts.DeviceRef{TenantID: h.tb, DeviceID: other}, nil, p5); err != nil || len(p5.Attributes) != 1 {
		t.Fatalf("unassigned: %v %v", err, p5.Attributes)
	}
	// previous position is exposed as last
	lastAttr := h.create(t, ctx, "delta", "attributes.fuel - last.fuel", TypeNumber, 0)
	h.mustLink(t, h.ta, auth.ObjDevice, dev, lastAttr.ID)
	p6 := &contracts.Position{Attributes: map[string]any{"fuel": 30.0, "obdSpeed": 0.0}}
	_ = enr.Enrich(context.Background(), ref, &contracts.Position{Attributes: map[string]any{"fuel": 35.0}}, p6)
	if p6.Attributes["delta"] != -5.0 {
		t.Fatalf("last: %v", p6.Attributes["delta"])
	}
	// deleting an attribute removes it from plans
	if err := h.svc.Delete(ctx, lastAttr.ID); err != nil {
		t.Fatal(err)
	}
	p7 := &contracts.Position{Attributes: map[string]any{"fuel": 30.0, "obdSpeed": 0.0}}
	_ = enr.Enrich(context.Background(), ref, &contracts.Position{Attributes: map[string]any{"fuel": 35.0}}, p7)
	if _, ok := p7.Attributes["delta"]; ok {
		t.Fatal("deleted attribute still applied")
	}
}

func TestResolvePlan(t *testing.T) {
	mk := func(key string, prio int) *Attribute {
		return &Attribute{ID: uuid.New(), Attribute: key, Priority: prio}
	}
	a1, a2, a3, a4 := mk("k", 1), mk("k", 9), mk("j", 5), mk("k", 3)
	plan := ResolvePlan([]assignment{{a1, 2}, {a2, 3}, {a3, 3}, {a4, 2}, {a1, 1}})
	// k: a1 at level 1 (best of its two links) beats a4 (level 2) and a2 (level 3)
	if len(plan) != 2 || plan[0] != a3 || plan[1] != a1 {
		t.Fatalf("plan: %+v", plan)
	}
	if len(ResolvePlan(nil)) != 0 {
		t.Fatal("empty plan")
	}
}

// TC-12-001: preview endpoint.
func TestPreview(t *testing.T) {
	h := newHarness(t)
	ctx := admin(h.ta)
	dev := h.device(t, h.ta, nil)
	h.dir.attrs[dev] = map[string]any{"speedLimit": 20.0}
	h.pos.latest[dev] = contracts.Position{ID: 7, TenantID: h.ta, DeviceID: dev, Speed: 25, FixTime: time.Now().UTC(), Attributes: map[string]any{"fuel": 12.0}}
	h.pos.prev[dev] = &contracts.Position{Attributes: map[string]any{"fuel": 20.0}}

	res, err := h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "speed > device.speedLimit && last.fuel - attributes.fuel > 5.0", Type: TypeBoolean})
	if err != nil || res.Result != true || res.PositionID != 7 || res.Error != "" || res.CostUsed == 0 {
		t.Fatalf("preview: %+v %v", res, err)
	}
	if h.pos.latest[dev].Attributes["fuel"] != 12.0 || len(h.pos.latest[dev].Attributes) != 1 {
		t.Fatal("preview mutated input")
	}
	// runtime error is reported in the body
	res, err = h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "attributes.nope + 1.0", Type: TypeNumber})
	if err != nil || res.Error == "" || res.Result != nil {
		t.Fatalf("runtime error: %+v %v", res, err)
	}
	res, err = h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "'abc'", Type: TypeNumber})
	if err != nil || !strings.Contains(res.Error, "cannot convert") {
		t.Fatalf("coercion error: %+v %v", res, err)
	}
	// compile error → 422
	if _, err := h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "speed >", Type: TypeBoolean}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("compile: %v", err)
	}
	if _, err := h.svc.Test(ctx, TestInput{Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing device: %v", err)
	}
	// no positions → 422
	empty := h.device(t, h.ta, nil)
	if _, err := h.svc.Test(ctx, TestInput{DeviceID: empty, Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("no positions: %v", err)
	}
	// permissions: unlinked operator, cross tenant, anonymous
	op := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator})
	if _, err := h.svc.Test(op, TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked: %v", err)
	}
	if _, err := h.svc.Test(admin(h.tb), TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross tenant: %v", err)
	}
	if _, err := h.svc.Test(context.Background(), TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	// reader failure propagates; missing reader → unavailable
	h.pos.err = errors.New("boom")
	if _, err := h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber}); err == nil || errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("reader failure: %v", err)
	}
	h.pos.err = nil
	s2 := NewService(Deps{DB: h.db.DB, Access: h.acc, Devices: fakeDevices{h.acc}})
	if _, err := s2.Test(ctx, TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber}); !errors.Is(err, httpx.ErrUnavailable) {
		t.Fatalf("no reader: %v", err)
	}
	// oversized input
	h.pos.latest[dev] = contracts.Position{ID: 8, TenantID: h.ta, DeviceID: dev, Attributes: map[string]any{"blob": strings.Repeat("y", 70<<10)}}
	res, err = h.svc.Test(ctx, TestInput{DeviceID: dev, Expression: "1", Type: TypeNumber})
	if err != nil || res.Error != ErrInputTooLarge.Error() {
		t.Fatalf("oversized: %+v %v", res, err)
	}
}

func TestLinkHandlers(t *testing.T) {
	h := newHarness(t)
	a := h.create(t, admin(h.ta), "x", "1", TypeNumber, 0)
	dev := h.device(t, h.ta, nil)
	g := h.group(t, h.ta, nil)
	links := h.svc.Links()
	if len(links) != 2 {
		t.Fatalf("links: %d", len(links))
	}
	dk := auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjAttribute}
	gk := auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjAttribute}
	// idempotent link
	h.mustLink(t, h.ta, auth.ObjDevice, dev, a.ID)
	h.mustLink(t, h.ta, auth.ObjDevice, dev, a.ID)
	h.mustLink(t, h.ta, auth.ObjGroup, g, a.ID)
	var dl, gl []uuid.UUID
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		dl, _ = links[dk].List(context.Background(), tx, h.ta, dev)
		gl, _ = links[gk].List(context.Background(), tx, h.ta, g)
		return nil
	})
	if len(dl) != 1 || dl[0] != a.ID || len(gl) != 1 {
		t.Fatalf("list: %v %v", dl, gl)
	}
	// reverse direction: which devices/groups carry this attribute (ListOwners)
	var do, gro, other []uuid.UUID
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		do, _ = links[dk].ListOwners(context.Background(), tx, h.ta, a.ID)
		gro, _ = links[gk].ListOwners(context.Background(), tx, h.ta, a.ID)
		other, _ = links[dk].ListOwners(context.Background(), tx, h.ta, uuid.New())
		return nil
	})
	if len(do) != 1 || do[0] != dev || len(gro) != 1 || gro[0] != g || len(other) != 0 {
		t.Fatalf("list owners: devices=%v groups=%v unknown=%v", do, gro, other)
	}
	// cross-tenant: tenant B sees no owners of tenant A's attribute
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.tb), func(tx pgx.Tx) error {
		other, _ = links[dk].ListOwners(context.Background(), tx, h.tb, a.ID)
		return nil
	})
	if len(other) != 0 {
		t.Fatalf("cross-tenant owners leaked: %v", other)
	}
	// unknown attribute / device → not found
	if err := h.linkTx(t, h.ta, dk, dev, uuid.New(), false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown attribute: %v", err)
	}
	if err := h.linkTx(t, h.ta, gk, uuid.New(), a.ID, false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown group: %v", err)
	}
	if err := h.linkTx(t, h.ta, gk, g, a.ID, true); err != nil {
		t.Fatal(err)
	}
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		gl, _ = links[gk].List(context.Background(), tx, h.ta, g)
		return nil
	})
	if len(gl) != 0 {
		t.Fatalf("unlink: %v", gl)
	}
	// deleting the attribute cascades its links
	if err := h.svc.Delete(admin(h.ta), a.ID); err != nil {
		t.Fatal(err)
	}
	_ = h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		dl, _ = links[dk].List(context.Background(), tx, h.ta, dev)
		return nil
	})
	if len(dl) != 0 {
		t.Fatalf("cascade: %v", dl)
	}
}
