package orders

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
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

func has(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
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
	if all || has(ids, id) {
		return nil
	}
	return httpx.ErrNotFound
}
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	if !p.CanWrite() {
		return httpx.ErrForbidden
	}
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *fakeAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

// fakeDevices implements auth.DeviceAccess: admins see their tenant's
// devices, others only linked devices.
type fakeDevices struct {
	acc     *fakeAccess
	tenants map[uuid.UUID]uuid.UUID // device -> tenant
}

func (f *fakeDevices) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if f.tenants[id] != p.TenantID {
		return httpx.NotFound("device")
	}
	if p.IsAdmin() {
		return nil
	}
	return f.acc.CanRead(ctx, p, auth.ObjDevice, id)
}
func (f *fakeDevices) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}
func (f *fakeDevices) VisibleDevices(ctx context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	ids, _, err := f.acc.Visible(ctx, p, auth.ObjDevice)
	return ids, false, err
}

type env struct {
	db     *pgtest.DB
	s      *Service
	acc    *fakeAccess
	devs   *fakeDevices
	ta, tb uuid.UUID
}

func setup(t *testing.T) *env {
	db := pgtest.New(t)
	acc := newFakeAccess()
	devs := &fakeDevices{acc: acc, tenants: map[uuid.UUID]uuid.UUID{}}
	e := &env{db: db, acc: acc, devs: devs, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
	e.s = NewService(Deps{DB: db.DB, Access: acc, Devices: devs})
	return e
}

func (e *env) device(t *testing.T, tenant uuid.UUID, uniq string) uuid.UUID {
	id := uuid.New()
	e.db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name) VALUES ($1,$2,$3,$3)`, tenant, id, uniq)
	e.devs.tenants[id] = tenant
	return id
}

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func TestOrderCRUDAndValidation(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	if _, err := e.s.Create(ctx, OrderInput{Description: Some("x")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing uniqueId: %v", err)
	}
	if _, err := e.s.Create(ctx, OrderInput{UniqueID: Some("o1"), FromLatitude: Some(95.0), FromLongitude: Some(1.0)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("latitude range: %v", err)
	}
	if _, err := e.s.Create(ctx, OrderInput{UniqueID: Some("o1"), FromLatitude: Some(5.0)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("incomplete coordinate pair: %v", err)
	}
	if _, err := e.s.Create(ctx, OrderInput{UniqueID: Some("o1"), Description: Some("bad\x00")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("control char: %v", err)
	}
	o, err := e.s.Create(ctx, OrderInput{UniqueID: Some("ORD-1"), Description: Some("Parcel"), FromAddress: Some("Jl. Sudirman 1"),
		ToAddress: Some("Jl. Thamrin 2"), ToLatitude: Some(-6.19), ToLongitude: Some(106.82),
		Attributes: Some(map[string]any{"priority": "high"})})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusPending || o.LegacyID == 0 || o.ToLatitude == nil || *o.ToLatitude != -6.19 {
		t.Fatalf("unexpected order: %+v", o)
	}
	if _, err := e.s.Create(ctx, OrderInput{UniqueID: Some("ORD-1")}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("duplicate uniqueId: %v", err)
	}
	up, err := e.s.Update(ctx, o.ID, OrderInput{Description: Some("Parcel XL")})
	if err != nil || up.Description != "Parcel XL" || up.FromAddress != "Jl. Sudirman 1" {
		t.Fatalf("update: %+v %v", up, err)
	}
	items, _, err := e.s.List(ctx, ListFilter{Query: "xl", Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 {
		t.Fatalf("search: %d %v", len(items), err)
	}
	if _, _, err := e.s.List(ctx, ListFilter{Status: "bogus", Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad status filter: %v", err)
	}
	if err := e.s.Delete(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Get(ctx, o.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestOrderLifecycleAndHistory(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	dev := e.device(t, e.ta, "dev-1")
	o, err := e.s.Create(ctx, OrderInput{UniqueID: Some("L-1")})
	if err != nil {
		t.Fatal(err)
	}
	// assigned requires a device
	if _, err := e.s.Transition(ctx, o.ID, TransitionInput{Status: StatusAssigned}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("assign without device: %v", err)
	}
	// invalid transition pending → completed
	if _, err := e.s.Transition(ctx, o.ID, TransitionInput{Status: StatusCompleted}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("pending→completed: %v", err)
	}
	if _, err := e.s.Transition(ctx, o.ID, TransitionInput{Status: "teleported"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unknown status: %v", err)
	}
	// setting a device on a pending order assigns it
	o, err = e.s.Update(ctx, o.ID, OrderInput{DeviceID: Some(dev)})
	if err != nil || o.Status != StatusAssigned {
		t.Fatalf("assign by update: %+v %v", o, err)
	}
	if o, err = e.s.Transition(ctx, o.ID, TransitionInput{Status: StatusInProgress, Note: "picked up"}); err != nil || o.Status != StatusInProgress {
		t.Fatalf("start: %+v %v", o, err)
	}
	if _, err := e.s.Update(ctx, o.ID, OrderInput{DeviceID: Optional[uuid.UUID]{Set: true}}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("unassign in progress: %v", err)
	}
	if o, err = e.s.Transition(ctx, o.ID, TransitionInput{Status: StatusCompleted, Note: "delivered"}); err != nil || o.Status != StatusCompleted {
		t.Fatalf("complete: %+v %v", o, err)
	}
	if _, err := e.s.Transition(ctx, o.ID, TransitionInput{Status: StatusCancelled}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("terminal transition: %v", err)
	}
	if _, err := e.s.Update(ctx, o.ID, OrderInput{Description: Some("late edit")}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("terminal update: %v", err)
	}
	hist, _, err := e.s.History(ctx, o.ID, httpx.Page{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, h := range hist {
		s := h.Action
		if h.ToStatus != nil {
			s += ":" + *h.ToStatus
		}
		actions = append(actions, s)
	}
	want := "create:pending,assign:assigned,transition:in_progress,transition:completed"
	if strings.Join(actions, ",") != want {
		t.Fatalf("history %v, want %s", actions, want)
	}
	if hist[3].Note != "delivered" {
		t.Fatalf("note not recorded: %+v", hist[3])
	}
	// unassign via transition back to pending
	o2, _ := e.s.Create(ctx, OrderInput{UniqueID: Some("L-2"), DeviceID: Some(dev)})
	if o2.Status != StatusAssigned {
		t.Fatalf("create with device should assign: %s", o2.Status)
	}
	o2, err = e.s.Transition(ctx, o2.ID, TransitionInput{Status: StatusPending})
	if err != nil || o2.DeviceID != nil || o2.Status != StatusPending {
		t.Fatalf("unassign: %+v %v", o2, err)
	}
	// deleting the device clears the assignment (FK SET NULL)
	o3, _ := e.s.Create(ctx, OrderInput{UniqueID: Some("L-3"), DeviceID: Some(dev)})
	e.db.Exec(t, `DELETE FROM devices WHERE id=$1`, dev)
	o3, _ = e.s.Get(ctx, o3.ID)
	if o3.DeviceID != nil {
		t.Fatalf("device delete should clear assignment")
	}
}

func TestOrderPermissions(t *testing.T) {
	e := setup(t)
	admin := asAdmin(e.ta)
	devA := e.device(t, e.ta, "a-dev")
	devHidden := e.device(t, e.ta, "hidden-dev")
	devB := e.device(t, e.tb, "b-dev")
	o, err := e.s.Create(admin, OrderInput{UniqueID: Some("P-1")})
	if err != nil {
		t.Fatal(err)
	}

	// anonymous
	if _, err := e.s.Get(context.Background(), o.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	// other user in same tenant without link
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if _, err := e.s.Get(opCtx, o.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user read: %v", err)
	}
	if _, err := e.s.Transition(opCtx, o.ID, TransitionInput{Status: StatusCancelled}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user transition: %v", err)
	}
	if err := e.s.Delete(opCtx, o.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user delete: %v", err)
	}
	items, _, _ := e.s.List(opCtx, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 0 {
		t.Fatalf("unlinked user lists %d orders", len(items))
	}
	// owner semantics: operator's own order is visible to them
	mine, err := e.s.Create(opCtx, OrderInput{UniqueID: Some("P-op")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Get(opCtx, mine.ID); err != nil {
		t.Fatalf("owner read: %v", err)
	}
	// device assignment requires device visibility
	e.acc.link(op.UserID, auth.ObjDevice, devA)
	if _, err := e.s.Update(opCtx, mine.ID, OrderInput{DeviceID: Some(devHidden)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("assign invisible device: %v", err)
	}
	if _, err := e.s.Update(opCtx, mine.ID, OrderInput{DeviceID: Some(devA)}); err != nil {
		t.Fatalf("assign visible device: %v", err)
	}
	// readonly / viewer cannot write
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: e.ta, Role: auth.RoleViewer})
	if _, err := e.s.Create(viewer, OrderInput{UniqueID: Some("V-1")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := e.s.Transition(viewer, mine.ID, TransitionInput{Status: StatusCancelled}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer transition: %v", err)
	}
	// cross-tenant: tenant B admin sees nothing of tenant A and cannot assign A's device
	bAdmin := asAdmin(e.tb)
	if _, err := e.s.Get(bAdmin, o.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if _, err := e.s.Update(bAdmin, o.ID, OrderInput{Description: Some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if _, _, err := e.s.History(bAdmin, o.ID, httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant history: %v", err)
	}
	if _, err := e.s.Create(bAdmin, OrderInput{UniqueID: Some("B-1"), DeviceID: Some(devA)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("cross-tenant device assignment: %v", err)
	}
	if _, err := e.s.Create(bAdmin, OrderInput{UniqueID: Some("P-1"), DeviceID: Some(devB)}); err != nil {
		t.Fatalf("uniqueId is unique per tenant only: %v", err)
	}
	if items, _, _ := e.s.List(bAdmin, ListFilter{Page: httpx.Page{Limit: 10}}); len(items) != 1 {
		t.Fatalf("tenant B should list only its own order, got %d", len(items))
	}
}

func TestOrderHTTP(t *testing.T) {
	e := setup(t)
	m := &Module{Service: e.s}
	r := chi.NewRouter()
	var p *auth.Principal
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	m.Routes(r)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/orders", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list: %d", rec.Code)
	}
	p = pgtest.Admin(e.ta)
	if rec := do("POST", "/orders", `{"uniqueId":"H-1","bogus":1}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d %s", rec.Code, rec.Body)
	}
	rec := do("POST", "/orders", `{"uniqueId":"H-1","fromAddress":"A","toAddress":"B"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/orders/not-a-uuid", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
	if rec := do("GET", "/orders?limit=0", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad limit: %d", rec.Code)
	}
	if rec := do("GET", "/orders", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"H-1"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}
