package geofences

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
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/modules/devices"
	"trackcore/internal/testutil/pgtest"
)

// ---------------------------------------------------------------- fakes

// fakeAccess is an in-memory permission graph (see devices/service_test.go).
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

func (f *fakeAccess) RevokeObject(_ context.Context, _ pgx.Tx, _ uuid.UUID, t auth.ObjectType, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.links {
		ids := m[t][:0]
		for _, x := range m[t] {
			if x != id {
				ids = append(ids, x)
			}
		}
		m[t] = ids
	}
	return nil
}

// fakeCalendars is a contracts.CalendarEvaluator with an active-window map.
type fakeCalendars struct {
	mu      sync.Mutex
	windows map[uuid.UUID][2]time.Time
	err     error
	calls   int
}

func (f *fakeCalendars) Active(_ context.Context, _ uuid.UUID, id *uuid.UUID, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	if id == nil {
		return true, nil
	}
	w, ok := f.windows[*id]
	if !ok {
		return true, nil
	}
	return !at.Before(w[0]) && at.Before(w[1]), nil
}

// recordingEmitter dedupes by Key like the events module.
type recordingEmitter struct {
	mu     sync.Mutex
	events []contracts.NewEvent
	keys   map[string]bool
	err    error
}

func newEmitter() *recordingEmitter { return &recordingEmitter{keys: map[string]bool{}} }

func (r *recordingEmitter) Emit(_ context.Context, tx pgx.Tx, ev contracts.NewEvent) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tx == nil {
		return false, errors.New("emit outside transaction")
	}
	if r.err != nil {
		return false, r.err
	}
	if r.keys[ev.Key] {
		return false, nil
	}
	r.keys[ev.Key] = true
	r.events = append(r.events, ev)
	return true, nil
}

func (r *recordingEmitter) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for _, e := range r.events {
		out = append(out, e.Type)
	}
	return out
}

func (r *recordingEmitter) reset() {
	r.mu.Lock()
	r.events = nil
	r.mu.Unlock()
}

// ---------------------------------------------------------------- harness

type harness struct {
	db     *pgtest.DB
	acc    *fakeAccess
	devs   *devices.Service
	cal    *fakeCalendars
	events *recordingEmitter
	svc    *Service
	ta, tb uuid.UUID
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := pgtest.New(t)
	acc := newFakeAccess()
	devs := devices.NewService(devices.Deps{DB: db.DB, Access: acc})
	h := &harness{db: db, acc: acc, devs: devs, cal: &fakeCalendars{windows: map[uuid.UUID][2]time.Time{}}, events: newEmitter(),
		ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
	h.svc = NewService(Deps{DB: db.DB, Access: acc, Devices: devs, Directory: devs.Directory(), Calendars: h.cal,
		Events: h.events, Hysteresis: 20, MaxRange: 31 * 24 * time.Hour})
	return h
}

func admin(tenant uuid.UUID) context.Context {
	p := pgtest.Admin(tenant)
	p.DeviceLimit = -1
	return auth.WithPrincipal(context.Background(), p)
}

func dsp(s string) devices.Optional[string] { return devices.Optional[string]{Set: true, Value: &s} }

func (h *harness) device(t *testing.T, tenant uuid.UUID, group *uuid.UUID) uuid.UUID {
	t.Helper()
	in := devices.DeviceInput{UniqueID: dsp(uuid.NewString()), Name: dsp("dev")}
	if group != nil {
		in.GroupID = devices.Optional[uuid.UUID]{Set: true, Value: group}
	}
	d, err := h.devs.Create(admin(tenant), in)
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func (h *harness) group(t *testing.T, tenant uuid.UUID, parent *uuid.UUID) uuid.UUID {
	t.Helper()
	in := devices.GroupInput{Name: dsp("g")}
	if parent != nil {
		in.ParentID = devices.Optional[uuid.UUID]{Set: true, Value: parent}
	}
	g, err := h.devs.CreateGroup(admin(tenant), in)
	if err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func (h *harness) geofence(t *testing.T, tenant uuid.UUID, in Input) *Geofence {
	t.Helper()
	if !in.Name.Set {
		in.Name = Some("fence")
	}
	g, err := h.svc.Create(admin(tenant), in)
	if err != nil {
		t.Fatalf("create geofence: %v", err)
	}
	return g
}

func (h *harness) link(t *testing.T, tenant uuid.UUID, owner auth.ObjectType, ownerID, geofence uuid.UUID) {
	t.Helper()
	lh := h.svc.Links()[auth.LinkKey{Owner: owner, Property: auth.ObjGeofence}]
	err := h.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		return lh.Link(context.Background(), tx, tenant, ownerID, geofence)
	})
	if err != nil {
		t.Fatalf("link: %v", err)
	}
}

var t0 = time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)

func pos(tenant, device uuid.UUID, id int64, at time.Time, lat, lon float64) contracts.PositionCreated {
	return contracts.PositionCreated{
		Position: contracts.Position{ID: id, TenantID: tenant, DeviceID: device, FixTime: at, DeviceTime: at, ServerTime: at,
			Valid: true, Latitude: lat, Longitude: lon, Attributes: map[string]any{}},
		Device: contracts.DeviceRef{TenantID: tenant, DeviceID: device},
		Latest: true,
	}
}

func (h *harness) process(t *testing.T, pc contracts.PositionCreated) Result {
	t.Helper()
	res, err := h.svc.Process(context.Background(), pc)
	if err != nil {
		t.Fatalf("process %d: %v", pc.Position.ID, err)
	}
	return res
}

func (h *harness) visits(t *testing.T, tenant, device uuid.UUID) []Visit {
	t.Helper()
	vs, err := h.svc.VisitsFor(context.Background(), tenant, VisitFilter{DeviceIDs: []uuid.UUID{device}, From: t0.Add(-24 * time.Hour), To: t0.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

// Moscow fixture from upstream GeofenceCircleTest: centre 55.75414,37.6204 r=100m.
const (
	cLat, cLon = 55.75414, 37.6204
	in70Lat    = 55.75477 // ~70 m north (inside)
	out105Lat  = 55.75508 // ~105 m north (outside, within 20 m hysteresis)
	out140Lat  = 55.75540 // ~140 m north (beyond hysteresis)
)

// ---------------------------------------------------------------- CRUD

func TestCRUDGeometryTypesAndOutput(t *testing.T) {
	h := newHarness(t)
	ctx := admin(h.ta)
	circle := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), SpeedLimit: Some(13.9),
		Description: Some("depot"), Attributes: Some(map[string]any{"dwellSeconds": 60.0, "speedLimit": 99.0})})
	if circle.Type != KindCircle || circle.Area != "CIRCLE (55.75414 37.6204, 100)" || *circle.Radius != 100 || circle.LegacyID == 0 {
		t.Fatalf("circle: %+v", circle)
	}
	if string(circle.Geometry) != `{"type":"Point","coordinates":[37.6204,55.75414]}` {
		t.Fatalf("circle geojson: %s", circle.Geometry)
	}
	if _, dup := circle.Attributes["speedLimit"]; dup || *circle.SpeedLimit != 13.9 {
		t.Fatalf("speedLimit must be a column only: %+v", circle.Attributes)
	}
	poly := h.geofence(t, h.ta, Input{Geometry: raw(`{"type":"Polygon","coordinates":[[[37.61823,55.75474],[37.61888,55.75513],[37.6222,55.7535],[37.62165,55.75315],[37.61823,55.75474]]]}`)})
	if poly.Type != KindPolygon || poly.Area != "POLYGON ((55.75474 37.61823, 55.75513 37.61888, 55.7535 37.6222, 55.75315 37.62165, 55.75474 37.61823))" {
		t.Fatalf("polygon area: %s", poly.Area)
	}
	line := h.geofence(t, h.ta, Input{Area: Some("LINESTRING (56.83777 60.59833, 56.83766 60.5968)")})
	if line.Type != KindPolyline || *line.Width != DefaultPolyline || line.Radius != nil {
		t.Fatalf("polyline: %+v", line)
	}
	corr := h.geofence(t, h.ta, Input{Type: Some(KindCorridor), Width: Some(70.0),
		Geometry: raw(`{"type":"LineString","coordinates":[[60.59833,56.83777],[60.5968,56.83766]]}`)})
	if corr.Type != KindCorridor || *corr.Width != 70 {
		t.Fatalf("corridor: %+v", corr)
	}

	// self-intersecting bow-tie rejected by ST_IsValid
	_, err := h.svc.Create(ctx, Input{Name: Some("bowtie"), Geometry: raw(`{"type":"Polygon","coordinates":[[[0,0],[1,1],[1,0],[0,1],[0,0]]]}`)})
	if !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bowtie: want validation error, got %v", err)
	}
	if _, err := h.svc.Create(ctx, Input{Name: Some("r"), Area: Some("CIRCLE (1 2, 0)")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("radius 0: %v", err)
	}
	if _, err := h.svc.Create(ctx, Input{Name: Some("r"), Area: Some("CIRCLE (95 2, 10)")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("lat 95: %v", err)
	}

	// full geometry replace (map editing): circle → polygon
	up, err := h.svc.Update(ctx, circle.ID, Input{Area: Some("POLYGON ((1 1, 1 2, 2 2))")})
	if err != nil || up.Type != KindPolygon || up.Radius != nil || up.Area != "POLYGON ((1.0 1.0, 1.0 2.0, 2.0 2.0))" ||
		up.Description != "depot" || *up.SpeedLimit != 13.9 {
		t.Fatalf("geometry replace: %+v %v", up, err)
	}
	// partial update leaves geometry alone; null clears speed limit
	up, err = h.svc.Update(ctx, circle.ID, Input{Name: Some("renamed"), SpeedLimit: Optional[float64]{Set: true}})
	if err != nil || up.Name != "renamed" || up.SpeedLimit != nil || up.Type != KindPolygon {
		t.Fatalf("partial update: %+v %v", up, err)
	}
	// width-only update on corridor
	up, err = h.svc.Update(ctx, corr.ID, Input{Width: Some(120.0)})
	if err != nil || *up.Width != 120 || up.Type != KindCorridor {
		t.Fatalf("width update: %+v %v", up, err)
	}
	if _, err := h.svc.Update(ctx, corr.ID, Input{Width: Some(0.1)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad width update: %v", err)
	}
	if _, err := h.svc.Update(ctx, line.ID, Input{Geometry: raw(`{"type":"Polygon","coordinates":[[[0,0],[1,1],[1,0],[0,1],[0,0]]]}`)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid replace: %v", err)
	}

	items, next, err := h.svc.List(ctx, ListFilter{Query: "fence", Page: httpx.Page{Limit: 2}})
	if err != nil || len(items) != 2 || next == "" {
		t.Fatalf("list page: %d %q %v", len(items), next, err)
	}
	if err := h.svc.Delete(ctx, poly.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Get(ctx, poly.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := h.svc.Delete(ctx, poly.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
}

func TestPermissionsAndTenantIsolation(t *testing.T) {
	h := newHarness(t)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 2, 100)")})
	other := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (3 4, 100)")})

	// unauthenticated
	if _, err := h.svc.Get(context.Background(), g.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anon: %v", err)
	}
	// cross-tenant admin
	b := admin(h.tb)
	if _, err := h.svc.Get(b, g.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := h.svc.Update(b, g.ID, Input{Name: Some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if err := h.svc.Delete(b, g.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	if items, _, _ := h.svc.List(b, ListFilter{Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("tenant B sees %d geofences", len(items))
	}
	if infos, _ := h.svc.GetMany(context.Background(), h.tb, []uuid.UUID{g.ID}); len(infos) != 0 {
		t.Fatal("GetMany leaked across tenants")
	}

	// operator linked to one geofence only
	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	h.acc.link(op.UserID, auth.ObjGeofence, g.ID)
	octx := auth.WithPrincipal(context.Background(), op)
	if _, err := h.svc.Get(octx, g.ID); err != nil {
		t.Fatalf("linked get: %v", err)
	}
	if _, err := h.svc.Get(octx, other.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked get: %v", err)
	}
	if _, err := h.svc.Update(octx, other.ID, Input{Name: Some("x")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked update: %v", err)
	}
	items, _, _ := h.svc.List(octx, ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) != 1 || items[0].ID != g.ID {
		t.Fatalf("operator list: %d", len(items))
	}
	created, err := h.svc.Create(octx, Input{Name: Some("mine"), Area: Some("CIRCLE (5 6, 50)")})
	if err != nil {
		t.Fatalf("operator create: %v", err)
	}
	if _, err := h.svc.Get(octx, created.ID); err != nil {
		t.Fatalf("creator not granted: %v", err)
	}
	// calendar reference must be visible to the operator
	cal := uuid.New()
	if _, err := h.svc.Update(octx, created.ID, Input{CalendarID: Some(cal)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invisible calendar: %v", err)
	}
	h.acc.link(op.UserID, auth.ObjCalendar, cal)
	if up, err := h.svc.Update(octx, created.ID, Input{CalendarID: Some(cal)}); err != nil || *up.CalendarID != cal {
		t.Fatalf("visible calendar: %v", err)
	}

	// viewer and read-only accounts cannot write
	for _, p := range []*auth.Principal{
		{UserID: op.UserID, TenantID: h.ta, Role: auth.RoleViewer},
		{UserID: op.UserID, TenantID: h.ta, Role: auth.RoleAdmin, Readonly: true},
	} {
		c := auth.WithPrincipal(context.Background(), p)
		if _, err := h.svc.Create(c, Input{Name: Some("x"), Area: Some("CIRCLE (1 2, 10)")}); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("%s create: %v", p.Role, err)
		}
		if _, err := h.svc.Update(c, g.ID, Input{Name: Some("x")}); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("%s update: %v", p.Role, err)
		}
		if err := h.svc.Delete(c, g.ID); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("%s delete: %v", p.Role, err)
		}
	}
}

// ---------------------------------------------------------------- assignment / reader

func TestLinksNestedGroupsAndContaining(t *testing.T) {
	h := newHarness(t)
	root := h.group(t, h.ta, nil)
	child := h.group(t, h.ta, &root)
	dev := h.device(t, h.ta, &child)
	loose := h.device(t, h.ta, nil)
	direct := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)")})
	viaRoot := h.geofence(t, h.ta, Input{Area: Some("POLYGON ((55.75474 37.61823, 55.75513 37.61888, 55.7535 37.6222, 55.75315 37.62165))")})
	unassigned := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 5000)")})

	h.link(t, h.ta, auth.ObjDevice, dev, direct.ID)
	h.link(t, h.ta, auth.ObjDevice, dev, direct.ID) // idempotent
	h.link(t, h.ta, auth.ObjGroup, root, viaRoot.ID)

	ids, err := h.svc.AssignedTo(context.Background(), h.ta, dev)
	if err != nil || len(ids) != 2 {
		t.Fatalf("assigned via nested group: %v %v", ids, err)
	}
	if ids, _ := h.svc.AssignedTo(context.Background(), h.ta, loose); len(ids) != 0 {
		t.Fatalf("loose device: %v", ids)
	}
	// List handler for both link kinds
	err = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		ls := h.svc.Links()
		d, err := ls[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}].List(context.Background(), tx, h.ta, dev)
		if err != nil || len(d) != 1 || d[0] != direct.ID {
			t.Errorf("device list: %v %v", d, err)
		}
		g, err := ls[auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjGeofence}].List(context.Background(), tx, h.ta, root)
		if err != nil || len(g) != 1 || g[0] != viaRoot.ID {
			t.Errorf("group list: %v %v", g, err)
		}
		// reverse direction: owners of a geofence (UI "assigned to")
		do, err := ls[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}].ListOwners(context.Background(), tx, h.ta, direct.ID)
		if err != nil || len(do) != 1 || do[0] != dev {
			t.Errorf("device owners: %v %v", do, err)
		}
		gro, err := ls[auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjGeofence}].ListOwners(context.Background(), tx, h.ta, viaRoot.ID)
		if err != nil || len(gro) != 1 || gro[0] != root {
			t.Errorf("group owners: %v %v", gro, err)
		}
		none, err := ls[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}].ListOwners(context.Background(), tx, h.ta, unassigned.ID)
		if err != nil || len(none) != 0 {
			t.Errorf("unassigned owners: %v %v", none, err)
		}
		return nil
	})
	if err == nil {
		err = h.db.Tx(context.Background(), database.Tenant(h.tb), func(tx pgx.Tx) error {
			o, err := h.svc.Links()[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}].ListOwners(context.Background(), tx, h.tb, direct.ID)
			if err != nil || len(o) != 0 {
				t.Errorf("cross-tenant owners leaked: %v %v", o, err)
			}
			return nil
		})
	}
	if err != nil {
		t.Fatal(err)
	}

	// upstream containment fixtures (GeofenceCircleTest / GeofencePolygonTest)
	at := t0
	in, err := h.svc.Containing(context.Background(), h.ta, dev, 55.75477, 37.62025, at)
	if err != nil || len(in) != 1 || in[0] != direct.ID {
		t.Fatalf("circle contains: %v %v", in, err)
	}
	in, _ = h.svc.Containing(context.Background(), h.ta, dev, 55.75476, 37.61915, at)
	if len(in) != 1 || in[0] != viaRoot.ID {
		t.Fatalf("polygon contains: %v", in)
	}
	in, _ = h.svc.Containing(context.Background(), h.ta, dev, 55.75545, 37.61921, at)
	if len(in) != 0 {
		t.Fatalf("outside both (unassigned large circle must not count): %v (%s)", in, unassigned.ID)
	}

	// calendar applicability
	cal := uuid.New()
	h.cal.windows[cal] = [2]time.Time{t0, t0.Add(time.Hour)}
	if _, err := h.svc.Update(admin(h.ta), direct.ID, Input{CalendarID: Some(cal)}); err != nil {
		t.Fatal(err)
	}
	if in, _ := h.svc.Containing(context.Background(), h.ta, dev, 55.75477, 37.62025, t0.Add(30*time.Minute)); len(in) != 1 {
		t.Fatalf("calendar active: %v", in)
	}
	if in, _ := h.svc.Containing(context.Background(), h.ta, dev, 55.75477, 37.62025, t0.Add(2*time.Hour)); len(in) != 0 {
		t.Fatalf("calendar inactive: %v", in)
	}
	h.cal.err = errors.New("calendar backend down")
	if _, err := h.svc.Containing(context.Background(), h.ta, dev, 55.75477, 37.62025, t0); err == nil {
		t.Fatal("calendar error swallowed")
	}
	h.cal.err = nil

	// unlink removes assignment; unknown geofence id → not found
	lh := h.svc.Links()[auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjGeofence}]
	err = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		return lh.Unlink(context.Background(), tx, h.ta, root, viaRoot.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if ids, _ := h.svc.AssignedTo(context.Background(), h.ta, dev); len(ids) != 1 {
		t.Fatalf("after unlink: %v", ids)
	}
	err = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		return lh.Link(context.Background(), tx, h.ta, root, uuid.New())
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("link unknown geofence: %v", err)
	}
	// cross-tenant link: tenant B group to tenant A geofence fails the composite FK
	gb := h.group(t, h.tb, nil)
	err = h.db.Tx(context.Background(), database.Tenant(h.tb), func(tx pgx.Tx) error {
		return lh.Link(context.Background(), tx, h.tb, gb, direct.ID)
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant link: %v", err)
	}

	// device-filtered listing honours nested groups and device authorization
	items, _, err := h.svc.List(admin(h.ta), ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 || items[0].ID != direct.ID {
		t.Fatalf("list by device: %d %v", len(items), err)
	}
	if _, _, err := h.svc.List(admin(h.tb), ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device filter: %v", err)
	}
}

func TestGetManySpeedLimit(t *testing.T) {
	h := newHarness(t)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 2, 100)"), SpeedLimit: Some(8.33), Attributes: Some(map[string]any{"color": "red"})})
	n := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 2, 100)")})
	infos, err := h.svc.GetMany(context.Background(), h.ta, []uuid.UUID{g.ID, n.ID, uuid.New()})
	if err != nil || len(infos) != 2 {
		t.Fatalf("get many: %v %v", infos, err)
	}
	byID := map[uuid.UUID]contracts.GeofenceInfo{}
	for _, i := range infos {
		byID[i.ID] = i
	}
	if byID[g.ID].Attributes["speedLimit"] != 8.33 || byID[g.ID].Attributes["color"] != "red" {
		t.Fatalf("speed limit attr: %v", byID[g.ID].Attributes)
	}
	if _, ok := byID[n.ID].Attributes["speedLimit"]; ok {
		t.Fatal("unexpected speedLimit")
	}
	if infos, _ := h.svc.GetMany(context.Background(), h.ta, nil); len(infos) != 0 {
		t.Fatal("empty ids")
	}
}

// ---------------------------------------------------------------- consumer

func TestConsumerEntryExitHysteresisDwell(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), Attributes: Some(map[string]any{"dwellSeconds": 120.0})})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)

	steps := []struct {
		lat  float64
		dt   time.Duration
		want []string
	}{
		{out140Lat, 0, nil},                       // 1 outside
		{in70Lat, time.Minute, []string{"enter"}}, // 2 enter
		{out105Lat, 2 * time.Minute, nil},         // 3 outside area but inside hysteresis → still inside
		{cLat, 3 * time.Minute, []string{"dwell"}},
		{cLat, 4 * time.Minute, nil}, // dwell once per visit
		{out140Lat, 5 * time.Minute, []string{"exit"}},
		{out105Lat, 6 * time.Minute, nil}, // not inside: hysteresis only delays exit, never entry
		{in70Lat, 7 * time.Minute, []string{"enter"}},
	}
	for i, st := range steps {
		res := h.process(t, pos(h.ta, dev, int64(i+1), t0.Add(st.dt), st.lat, cLon))
		var got []string
		if len(res.Entered) > 0 {
			got = append(got, "enter")
		}
		if len(res.Dwelled) > 0 {
			got = append(got, "dwell")
		}
		if len(res.Exited) > 0 {
			got = append(got, "exit")
		}
		if len(got) != len(st.want) || (len(got) > 0 && got[0] != st.want[0]) {
			t.Fatalf("step %d: got %v want %v", i+1, got, st.want)
		}
	}
	types := h.events.types()
	want := []string{contracts.EventGeofenceEnter, contracts.EventGeofenceDwell, contracts.EventGeofenceExit, contracts.EventGeofenceEnter}
	if len(types) != len(want) {
		t.Fatalf("events: %v", types)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Fatalf("events: %v", types)
		}
	}
	ev := h.events.events[2]
	if ev.Key != "geofenceExit:"+dev.String()+":"+g.ID.String()+":6" || *ev.GeofenceID != g.ID || *ev.PositionID != 6 ||
		ev.Attributes["duration"] != int64(240) || ev.Attributes["geofenceName"] != "fence" {
		t.Fatalf("exit event: %+v", ev)
	}
	if h.events.events[1].Key != "geofenceDwell:"+dev.String()+":"+g.ID.String()+":2" {
		t.Fatalf("dwell key: %s", h.events.events[1].Key)
	}
	vs := h.visits(t, h.ta, dev)
	if len(vs) != 2 || vs[0].Open || *vs[0].Duration != 240 || *vs[0].ExitPositionID != 6 || !vs[1].Open || vs[1].GeofenceName != "fence" {
		t.Fatalf("visits: %+v", vs)
	}
}

func TestConsumerDuplicateLateReplay(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	stream := []contracts.PositionCreated{
		pos(h.ta, dev, 10, t0, out140Lat, cLon),
		pos(h.ta, dev, 11, t0.Add(time.Minute), in70Lat, cLon),
		pos(h.ta, dev, 12, t0.Add(2*time.Minute), out140Lat, cLon),
	}
	for _, pc := range stream {
		h.process(t, pc)
	}
	if n := len(h.events.types()); n != 2 {
		t.Fatalf("initial events: %v", h.events.types())
	}
	// duplicate of the newest position
	if res := h.process(t, stream[2]); res.Skipped != "duplicate" {
		t.Fatalf("duplicate: %+v", res)
	}
	// full replay of the stream: nothing changes
	for _, pc := range stream {
		if res := h.process(t, pc); res.Skipped == "" {
			t.Fatalf("replay processed: %+v", res)
		}
	}
	// late position inside the fence older than the cursor never rewinds state
	if res := h.process(t, pos(h.ta, dev, 9, t0.Add(-time.Minute), in70Lat, cLon)); res.Skipped != "late" {
		t.Fatalf("late: %+v", res)
	}
	// same fix time but lower id is also late; higher id at the same time is new
	if res := h.process(t, pos(h.ta, dev, 5, t0.Add(2*time.Minute), in70Lat, cLon)); res.Skipped != "late" {
		t.Fatalf("same-time lower id: %+v", res)
	}
	if res := h.process(t, pos(h.ta, dev, 13, t0.Add(2*time.Minute), in70Lat, cLon)); len(res.Entered) != 1 {
		t.Fatalf("same-time higher id: %+v", res)
	}
	if n := len(h.events.types()); n != 3 {
		t.Fatalf("after replay/late: %v", h.events.types())
	}
	if vs := h.visits(t, h.ta, dev); len(vs) != 2 {
		t.Fatalf("visits after replay: %+v", vs)
	}
	// invalid / outdated positions are ignored
	inv := pos(h.ta, dev, 20, t0.Add(time.Hour), out140Lat, cLon)
	inv.Position.Valid = false
	if res := h.process(t, inv); res.Skipped != "invalid" {
		t.Fatalf("invalid: %+v", res)
	}
	// enqueue the same envelope twice through the real outbox → processed once
	ob := outbox.New(h.db.DB, outbox.Options{}, nil)
	m := &Module{Service: h.svc}
	for _, c := range m.Consumers() {
		if err := ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	h.events.reset()
	next := pos(h.ta, dev, 30, t0.Add(2*time.Hour), out140Lat, cLon)
	env, err := eventbus.NewKeyed("pos:30", contracts.TopicPositionCreated, 1, h.ta, next.Position.FixTime, next)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
			_, err := ob.Enqueue(context.Background(), tx, env, dev.String())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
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
	if types := h.events.types(); len(types) != 1 || types[0] != contracts.EventGeofenceExit {
		t.Fatalf("outbox delivery: %v", types)
	}
}

func TestConsumerCalendarGroupsAndUnassign(t *testing.T) {
	h := newHarness(t)
	root := h.group(t, h.ta, nil)
	child := h.group(t, h.ta, &root)
	dev := h.device(t, h.ta, &child)
	cal := uuid.New()
	h.cal.windows[cal] = [2]time.Time{t0.Add(10 * time.Minute), t0.Add(time.Hour)}
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), CalendarID: Some(cal)})
	h.link(t, h.ta, auth.ObjGroup, root, g.ID)
	ref := func(pc contracts.PositionCreated) contracts.PositionCreated {
		pc.Device.GroupID = &child
		return pc
	}
	// entry while the calendar is inactive: state tracked, no event
	if res := h.process(t, ref(pos(h.ta, dev, 1, t0, in70Lat, cLon))); len(res.Entered) != 1 || res.Emitted != 0 {
		t.Fatalf("inactive entry: %+v", res)
	}
	if len(h.events.types()) != 0 || len(h.visits(t, h.ta, dev)) != 1 {
		t.Fatal("inactive calendar must suppress events but keep visits")
	}
	// exit while active → event
	if res := h.process(t, ref(pos(h.ta, dev, 2, t0.Add(20*time.Minute), out140Lat, cLon))); res.Emitted != 1 {
		t.Fatalf("active exit: %+v", res)
	}
	// enter again then unassign the group link: next position exits
	h.process(t, ref(pos(h.ta, dev, 3, t0.Add(21*time.Minute), in70Lat, cLon)))
	lh := h.svc.Links()[auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjGeofence}]
	if err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		return lh.Unlink(context.Background(), tx, h.ta, root, g.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if res := h.process(t, ref(pos(h.ta, dev, 4, t0.Add(22*time.Minute), in70Lat, cLon))); len(res.Exited) != 1 {
		t.Fatalf("unassigned while inside must exit: %+v", res)
	}
	// floor/ceiling attributes (upstream Geofence#containsPosition)
	g2 := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), Attributes: Some(map[string]any{"floor": 100.0})})
	h.link(t, h.ta, auth.ObjDevice, dev, g2.ID)
	low := ref(pos(h.ta, dev, 5, t0.Add(23*time.Minute), in70Lat, cLon))
	low.Position.Altitude = 50
	if res := h.process(t, low); len(res.Entered) != 0 {
		t.Fatalf("below floor: %+v", res)
	}
	high := ref(pos(h.ta, dev, 6, t0.Add(24*time.Minute), in70Lat, cLon))
	high.Position.Altitude = 150
	if res := h.process(t, high); len(res.Entered) != 1 {
		t.Fatalf("above floor: %+v", res)
	}
}

func TestConsumerFailurePaths(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	h.process(t, pos(h.ta, dev, 1, t0, out140Lat, cLon))

	// emitter failure rolls back the whole transaction (state + cursor)
	h.events.err = errors.New("events store down")
	enter := pos(h.ta, dev, 2, t0.Add(time.Minute), in70Lat, cLon)
	if _, err := h.svc.Process(context.Background(), enter); err == nil {
		t.Fatal("emit error swallowed")
	}
	if vs := h.visits(t, h.ta, dev); len(vs) != 0 {
		t.Fatalf("visit committed despite failure: %+v", vs)
	}
	h.events.err = nil
	if res := h.process(t, enter); len(res.Entered) != 1 || res.Emitted != 1 {
		t.Fatalf("retry after failure: %+v", res)
	}

	// calendar failure is retryable
	cal := uuid.New()
	if _, err := h.svc.Update(admin(h.ta), g.ID, Input{CalendarID: Some(cal)}); err != nil {
		t.Fatal(err)
	}
	h.cal.err = errors.New("calendar down")
	if _, err := h.svc.Process(context.Background(), pos(h.ta, dev, 3, t0.Add(2*time.Minute), out140Lat, cLon)); err == nil {
		t.Fatal("calendar error swallowed")
	}
	h.cal.err = nil

	// envelope validation → permanent
	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, h.ta, t0, []byte(`{"position":"x"}`))
	var perm outbox.PermanentError
	if err := h.svc.HandlePositionCreated(context.Background(), bad); !errors.As(err, &perm) {
		t.Fatalf("bad payload: %v", err)
	}
	mismatch, _ := eventbus.New(contracts.TopicPositionCreated, 1, h.tb, t0, pos(h.ta, dev, 4, t0, cLat, cLon))
	if err := h.svc.HandlePositionCreated(context.Background(), mismatch); !errors.As(err, &perm) {
		t.Fatalf("tenant mismatch: %v", err)
	}
	// position for a deleted/unknown device is acknowledged (FK) without retry
	ghost, _ := eventbus.New(contracts.TopicPositionCreated, 1, h.ta, t0, pos(h.ta, uuid.New(), 5, t0, cLat, cLon))
	if err := h.svc.HandlePositionCreated(context.Background(), ghost); err != nil {
		t.Fatalf("unknown device: %v", err)
	}
	// deleting the geofence cascades state and visits
	if err := h.svc.Delete(admin(h.ta), g.ID); err != nil {
		t.Fatal(err)
	}
	if vs := h.visits(t, h.ta, dev); len(vs) != 0 {
		t.Fatalf("visits not cascaded: %d", len(vs))
	}
}

func TestVisitsAuthorization(t *testing.T) {
	h := newHarness(t)
	d1 := h.device(t, h.ta, nil)
	d2 := h.device(t, h.ta, nil)
	g1 := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)")})
	g2 := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 300)")})
	for _, d := range []uuid.UUID{d1, d2} {
		h.link(t, h.ta, auth.ObjDevice, d, g1.ID)
		h.link(t, h.ta, auth.ObjDevice, d, g2.ID)
		h.process(t, pos(h.ta, d, 1, t0, in70Lat, cLon))
		h.process(t, pos(h.ta, d, 2, t0.Add(time.Minute), out140Lat, cLon))
	}
	page := httpx.Page{Limit: 100}
	from, to := t0.Add(-time.Hour), t0.Add(time.Hour)
	all, _, err := h.svc.Visits(admin(h.ta), VisitFilter{From: from, To: to}, page)
	if err != nil || len(all) != 4 {
		t.Fatalf("admin visits: %d %v", len(all), err)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].GeofenceID.String() < all[j].GeofenceID.String() })
	for _, v := range all {
		if v.GeofenceID == g1.ID && (v.Open || *v.Duration != 60) {
			t.Fatalf("closed visit: %+v", v)
		}
		if v.GeofenceID == g2.ID && !v.Open {
			t.Fatalf("g2 still inside (140m < 300m): %+v", v)
		}
	}
	vs, _, err := h.svc.Visits(admin(h.ta), VisitFilter{From: from, To: to, DeviceIDs: []uuid.UUID{d1}, GeofenceIDs: []uuid.UUID{g1.ID}}, page)
	if err != nil || len(vs) != 1 || vs[0].DeviceID != d1 {
		t.Fatalf("filtered: %+v %v", vs, err)
	}
	// range outside the visits
	if vs, _, _ := h.svc.Visits(admin(h.ta), VisitFilter{From: t0.Add(2 * time.Hour), To: t0.Add(3 * time.Hour), GeofenceIDs: []uuid.UUID{g1.ID}}, page); len(vs) != 0 {
		t.Fatalf("out of range: %d", len(vs))
	}
	// paging
	p1, next, _ := h.svc.Visits(admin(h.ta), VisitFilter{From: from, To: to}, httpx.Page{Limit: 3})
	if len(p1) != 3 || next == "" {
		t.Fatalf("paging: %d %q", len(p1), next)
	}

	// operator sees only linked devices and geofences
	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	h.acc.link(op.UserID, auth.ObjDevice, d1)
	h.acc.link(op.UserID, auth.ObjGeofence, g2.ID)
	octx := auth.WithPrincipal(context.Background(), op)
	vs, _, err = h.svc.Visits(octx, VisitFilter{From: from, To: to}, page)
	if err != nil || len(vs) != 1 || vs[0].DeviceID != d1 || vs[0].GeofenceID != g2.ID {
		t.Fatalf("operator visits: %+v %v", vs, err)
	}
	if _, _, err := h.svc.Visits(octx, VisitFilter{From: from, To: to, DeviceIDs: []uuid.UUID{d2}}, page); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked device: %v", err)
	}
	if _, _, err := h.svc.Visits(octx, VisitFilter{From: from, To: to, GeofenceIDs: []uuid.UUID{g1.ID}}, page); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked geofence: %v", err)
	}
	// cross tenant and validation
	if _, _, err := h.svc.Visits(admin(h.tb), VisitFilter{From: from, To: to, DeviceIDs: []uuid.UUID{d1}}, page); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device: %v", err)
	}
	if vs, _, err := h.svc.Visits(admin(h.tb), VisitFilter{From: from, To: to}, page); err != nil || len(vs) != 0 {
		t.Fatalf("cross-tenant listing: %d %v", len(vs), err)
	}
	if _, _, err := h.svc.Visits(admin(h.ta), VisitFilter{From: to, To: from}, page); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("inverted range: %v", err)
	}
	if _, _, err := h.svc.Visits(admin(h.ta), VisitFilter{From: from, To: from.Add(40 * 24 * time.Hour)}, page); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range too long: %v", err)
	}
	if _, _, err := h.svc.Visits(context.Background(), VisitFilter{From: from, To: to}, page); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anon: %v", err)
	}
}

func TestModuleManifest(t *testing.T) {
	m := New(Deps{})
	mf := m.Manifest()
	if mf.ID != "geofences" || mf.Required || len(mf.Dependencies) != 2 || len(mf.OwnedTables) != 6 {
		t.Fatalf("manifest: %+v", mf)
	}
	if cs := m.Consumers(); len(cs) != 2 || cs[0].Name != ConsumerName || cs[0].Topics[0] != contracts.TopicPositionCreated ||
		cs[1].Name != ConsumerCalendarDeleted || cs[1].Topics[0] != contracts.TopicCalendarDeleted {
		t.Fatalf("consumers: %+v", cs)
	}
	ls := m.Links()
	if len(ls) != 2 {
		t.Fatalf("links: %d", len(ls))
	}
	reg := auth.NewLinks()
	for k, v := range ls {
		reg.Register(k, v)
	}
	if m.Reader() == nil {
		t.Fatal("reader")
	}
}

// Upstream containment fixtures (GeofencePolylineTest / GeofencePolygonTest,
// Traccar v6.17.0 @45ae7321) evaluated on PostGIS geography.
func TestUpstreamContainmentFixtures(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name  string
		in    Input
		point [2]float64
		want  bool
	}{
		{"polyline 35m", Input{Area: Some("LINESTRING (56.83777 60.59833, 56.83766 60.5968)"), Width: Some(35.0)}, [2]float64{56.83801, 60.59748}, true},
		{"corridor 70m", Input{Area: Some("LINESTRING (56.83777 60.59833, 56.83766 60.5968)"), Type: Some(KindCorridor), Width: Some(70.0)}, [2]float64{56.83801, 60.59748}, true},
		{"polyline 15m", Input{Area: Some("LINESTRING (56.83777 60.59833, 56.83766 60.5968)"), Width: Some(15.0)}, [2]float64{56.83801, 60.59748}, false},
		{"3 intervals in", Input{Area: Some("LINESTRING (56.836 60.6126, 56.8393 60.6114, 56.83887 60.60811, 56.83782 60.5988)"), Width: Some(15.0)}, [2]float64{56.83847, 60.60458}, true},
		{"3 intervals out a", Input{Area: Some("LINESTRING (56.836 60.6126, 56.8393 60.6114, 56.83887 60.60811, 56.83782 60.5988)"), Width: Some(15.0)}, [2]float64{56.83764, 60.59725}, false},
		{"3 intervals out b", Input{Area: Some("LINESTRING (56.836 60.6126, 56.8393 60.6114, 56.83887 60.60811, 56.83782 60.5988)"), Width: Some(15.0)}, [2]float64{56.83861, 60.60822}, false},
		{"line near 180 in", Input{Area: Some("LINESTRING (66.9494 179.838, 66.9508 -179.8496)"), Width: Some(25.0)}, [2]float64{66.95, 180.0}, true},
		{"line near 180 out", Input{Area: Some("LINESTRING (66.9494 179.838, 66.9508 -179.8496)"), Width: Some(25.0)}, [2]float64{66.96, 180.0}, false},
		{"line near 180 out east", Input{Area: Some("LINESTRING (66.9494 179.838, 66.9508 -179.8496)"), Width: Some(25.0)}, [2]float64{66.9509, -179.83}, false},
		// upstream uses -180.0014; equivalent 179.9986 since longitudes are validated to [-180,180]
		{"polygon 180 in", Input{Area: Some("POLYGON ((66.9494 179.838, 66.9508 -179.8496, 66.8406 179.9986))")}, [2]float64{66.9015, 179.991}, true},
		{"polygon 180 out", Input{Area: Some("POLYGON ((66.9494 179.838, 66.9508 -179.8496, 66.8406 179.9986))")}, [2]float64{66.8368, -179.8792}, false},
		{"polygon 0 in west", Input{Area: Some("POLYGON ((51.1966 -0.6207, 51.1897 0.4147, 50.9377 0.5136, 50.8675 -0.6082))")}, [2]float64{51.0466, -0.0165}, true},
		{"polygon 0 in east", Input{Area: Some("POLYGON ((51.1966 -0.6207, 51.1897 0.4147, 50.9377 0.5136, 50.8675 -0.6082))")}, [2]float64{51.0466, 0.018}, true},
		{"polygon 0 out", Input{Area: Some("POLYGON ((51.1966 -0.6207, 51.1897 0.4147, 50.9377 0.5136, 50.8675 -0.6082))")}, [2]float64{50.9477, 0.5836}, false},
	}
	for _, c := range cases {
		dev := h.device(t, h.ta, nil)
		g := h.geofence(t, h.ta, c.in)
		h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
		ids, err := h.svc.Containing(context.Background(), h.ta, dev, c.point[0], c.point[1], t0)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := len(ids) == 1; got != c.want {
			t.Fatalf("%s: contains=%v want %v", c.name, got, c.want)
		}
	}
}
