package devices

import (
	"context"
	"errors"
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

// fakeAccess is an in-memory permission graph for service tests.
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

func sp(s string) Optional[string] { return Optional[string]{Set: true, Value: &s} }

func setup(t *testing.T) (*Service, *fakeAccess, uuid.UUID, uuid.UUID) {
	db := pgtest.New(t)
	acc := newFakeAccess()
	s := NewService(Deps{DB: db.DB, Access: acc})
	return s, acc, db.Tenant(t, "A"), db.Tenant(t, "B")
}

func asAdmin(tenant uuid.UUID) context.Context {
	p := pgtest.Admin(tenant)
	p.DeviceLimit = -1
	return auth.WithPrincipal(context.Background(), p)
}

func TestDeviceCRUDAndValidation(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)

	if _, err := s.Create(ctx, DeviceInput{Name: sp("x")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing uniqueId: want validation error, got %v", err)
	}
	if _, err := s.Create(ctx, DeviceInput{UniqueID: sp("has space"), Name: sp("x")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("whitespace uniqueId: want validation error, got %v", err)
	}
	d, err := s.Create(ctx, DeviceInput{UniqueID: sp("123456789012345"), Name: sp("Truck 1"), Category: sp("truck")})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != contracts.StatusUnknown || d.LegacyID == 0 {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if _, err := s.Create(ctx, DeviceInput{UniqueID: sp("123456789012345"), Name: sp("dup")}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("duplicate: want conflict, got %v", err)
	}
	up, err := s.Update(ctx, d.ID, DeviceInput{Name: sp("Truck One"), Attributes: Optional[map[string]any]{Set: true, Value: &map[string]any{"speedLimit": 25.0}}})
	if err != nil || up.Name != "Truck One" || up.Attributes["speedLimit"] != 25.0 || up.Category != "truck" {
		t.Fatalf("update: %+v %v", up, err)
	}
	items, _, err := s.List(ctx, ListFilter{Query: "one", Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 {
		t.Fatalf("search: %d %v", len(items), err)
	}
	if err := s.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: want not found, got %v", err)
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	s, _, ta, tb := setup(t)
	d, err := s.Create(asAdmin(ta), DeviceInput{UniqueID: sp("tenantA-1"), Name: sp("A")})
	if err != nil {
		t.Fatal(err)
	}
	ctxB := asAdmin(tb)
	if _, err := s.Get(ctxB, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("tenant B read A device: want not found, got %v", err)
	}
	if _, err := s.Update(ctxB, d.ID, DeviceInput{Name: sp("pwned")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("tenant B update A device: want not found, got %v", err)
	}
	if err := s.Delete(ctxB, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("tenant B delete A device: want not found, got %v", err)
	}
	items, _, _ := s.List(ctxB, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 0 {
		t.Fatalf("tenant B sees %d devices", len(items))
	}
	// identifier uniqueness is global (gateway mapping) but reveals no data
	if _, err := s.Create(ctxB, DeviceInput{UniqueID: sp("tenantA-1"), Name: sp("B")}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("global uniqueness: want conflict, got %v", err)
	}
}

func TestPermissionsAndQuota(t *testing.T) {
	s, acc, ta, _ := setup(t)
	admin := asAdmin(ta)
	g, err := s.CreateGroup(admin, GroupInput{Name: sp("Fleet")})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.CreateGroup(admin, GroupInput{Name: sp("Sub"), ParentID: Optional[uuid.UUID]{Set: true, Value: &g.ID}})
	if err != nil {
		t.Fatal(err)
	}
	inSub, _ := s.Create(admin, DeviceInput{UniqueID: sp("in-sub"), Name: sp("In sub"), GroupID: Optional[uuid.UUID]{Set: true, Value: &sub.ID}})
	other, _ := s.Create(admin, DeviceInput{UniqueID: sp("other"), Name: sp("Other")})

	op := &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleOperator, DeviceLimit: 2}
	acc.link(op.UserID, auth.ObjGroup, g.ID) // nested group link grants sub-group devices
	ctx := auth.WithPrincipal(context.Background(), op)
	if _, err := s.Get(ctx, inSub.ID); err != nil {
		t.Fatalf("operator should see device in nested group: %v", err)
	}
	if _, err := s.Get(ctx, other.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("operator must not see unlinked device: %v", err)
	}
	// quota: visible = 1, limit 2 → one more allowed, then exceeded
	if _, err := s.Create(ctx, DeviceInput{UniqueID: sp("op-1"), Name: sp("op1")}); err != nil {
		t.Fatalf("create within quota: %v", err)
	}
	if _, err := s.Create(ctx, DeviceInput{UniqueID: sp("op-2"), Name: sp("op2")}); !errors.Is(err, httpx.ErrQuotaExceeded) {
		t.Fatalf("quota: want exceeded, got %v", err)
	}
	ro := &auth.Principal{UserID: op.UserID, TenantID: ta, Role: auth.RoleOperator, Readonly: true, DeviceLimit: -1}
	if _, err := s.Update(auth.WithPrincipal(context.Background(), ro), inSub.ID, DeviceInput{Name: sp("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly update: want forbidden, got %v", err)
	}
	dro := &auth.Principal{UserID: op.UserID, TenantID: ta, Role: auth.RoleOperator, DeviceReadonly: true, DeviceLimit: -1}
	if _, err := s.Update(auth.WithPrincipal(context.Background(), dro), inSub.ID, DeviceInput{Name: sp("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("device-readonly update: want forbidden, got %v", err)
	}
	if _, err := s.Get(context.Background(), inSub.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: want unauthenticated, got %v", err)
	}
}

func TestGroupCycleAndInheritance(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	root, _ := s.CreateGroup(ctx, GroupInput{Name: sp("root"), Attributes: Optional[map[string]any]{Set: true, Value: &map[string]any{"a": "root", "b": "root"}}})
	child, _ := s.CreateGroup(ctx, GroupInput{Name: sp("child"), ParentID: Optional[uuid.UUID]{Set: true, Value: &root.ID},
		Attributes: Optional[map[string]any]{Set: true, Value: &map[string]any{"b": "child", "c": "child"}}})
	if _, err := s.UpdateGroup(ctx, root.ID, GroupInput{ParentID: Optional[uuid.UUID]{Set: true, Value: &child.ID}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("cycle: want validation error, got %v", err)
	}
	if _, err := s.UpdateGroup(ctx, root.ID, GroupInput{ParentID: Optional[uuid.UUID]{Set: true, Value: &root.ID}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("self parent: want validation error, got %v", err)
	}
	d, _ := s.Create(ctx, DeviceInput{UniqueID: sp("inh"), Name: sp("inh"), GroupID: Optional[uuid.UUID]{Set: true, Value: &child.ID},
		Attributes: Optional[map[string]any]{Set: true, Value: &map[string]any{"c": "device"}}})
	attrs, err := s.EffectiveAttributes(context.Background(), ta, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if attrs["a"] != "root" || attrs["b"] != "child" || attrs["c"] != "device" {
		t.Fatalf("precedence wrong: %v", attrs)
	}
	// deleting the middle group re-parents the device to root
	if err := s.DeleteGroup(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	d2, _ := s.Get(ctx, d.ID)
	if d2.GroupID == nil || *d2.GroupID != root.ID {
		t.Fatalf("device not re-parented: %v", d2.GroupID)
	}
}

func TestDirectoryResolveAndStatus(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	yes := true
	d, _ := s.Create(ctx, DeviceInput{UniqueID: sp("resolve-me"), Name: sp("r")})
	ref, err := s.ResolveUniqueID(context.Background(), "resolve-me")
	if err != nil || ref.DeviceID != d.ID || ref.TenantID != ta {
		t.Fatalf("resolve: %+v %v", ref, err)
	}
	if _, err := s.ResolveUniqueID(context.Background(), "nope"); !errors.Is(err, contracts.ErrUnknownDevice) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := s.Update(ctx, d.ID, DeviceInput{Disabled: Optional[bool]{Set: true, Value: &yes}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveUniqueID(context.Background(), "resolve-me"); !errors.Is(err, contracts.ErrDeviceDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	if err := s.SetStatus(context.Background(), ta, d.ID, contracts.StatusOnline, s.d.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, d.ID)
	if got.Status != contracts.StatusOnline {
		t.Fatalf("status: %s", got.Status)
	}
	if err := s.SetStatus(context.Background(), ta, d.ID, "bogus", s.d.Now()); err == nil {
		t.Fatal("invalid status accepted")
	}
}

func TestOfflineNeverOverridesNewerTraffic(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	d, _ := s.Create(ctx, DeviceInput{UniqueID: sp("race-1"), Name: sp("r")})
	now := s.d.Now()
	_ = s.SetStatus(context.Background(), ta, d.ID, contracts.StatusOnline, now)
	// traffic recorded after the offline job's scan time
	err := s.d.DB.Tx(context.Background(), database.Tenant(ta), func(tx pgx.Tx) error {
		return s.MarkUpdate(context.Background(), tx, ta, d.ID, "gt06", now.Add(time.Minute))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(context.Background(), ta, d.ID, contracts.StatusOffline, now); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, d.ID)
	if got.Status != contracts.StatusOnline {
		t.Fatalf("stale offline overrode newer traffic: %s", got.Status)
	}
	if err := s.SetStatus(context.Background(), ta, d.ID, contracts.StatusOffline, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, d.ID)
	if got.Status != contracts.StatusOffline {
		t.Fatalf("offline after silence not applied: %s", got.Status)
	}
}

func TestImportDryRunAndDiagnostics(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	csvData := "uniqueId,name,disabled,attributes\nimp-1,One,false,\"{\"\"x\"\":1}\"\nimp-2,,false,\nbad id,Bad,false,\nimp-3,Three,notabool,\n"
	rep, err := s.Import(ctx, strings.NewReader(csvData), true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Created != 1 || rep.Errors != 3 {
		t.Fatalf("dry run report: %+v", rep)
	}
	items, _, _ := s.List(ctx, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 0 {
		t.Fatal("dry run wrote data")
	}
	rep, err = s.Import(ctx, strings.NewReader(csvData), false)
	if err != nil || rep.Created != 1 {
		t.Fatalf("import: %+v %v", rep, err)
	}
	rep, _ = s.Import(ctx, strings.NewReader("uniqueId,name\nimp-1,Renamed\n"), false)
	if rep.Updated != 1 {
		t.Fatalf("upsert: %+v", rep)
	}
}
