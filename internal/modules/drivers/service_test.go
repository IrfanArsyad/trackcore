package drivers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
}

func setup(t *testing.T) *env {
	db := pgtest.New(t)
	acc := newFakeAccess()
	devs := newFakeDevices(acc)
	em := &fakeEmitter{}
	e := &env{db: db, acc: acc, devs: devs, em: em, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
	e.s = NewService(Deps{DB: db.DB, Access: acc, Devices: devs, Directory: devs, Events: em})
	return e
}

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

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func TestDriverCRUDAndIdentifiers(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	for name, in := range map[string]DriverInput{
		"missing name":      {UniqueID: Some("D1")},
		"missing uniqueId":  {Name: Some("x")},
		"space in uniqueId": {Name: Some("x"), UniqueID: Some("a b")},
		"dup aliases":       {Name: Some("x"), UniqueID: Some("D1"), Identifiers: Some([]string{"AA", "aa"})},
		"bad alias":         {Name: Some("x"), UniqueID: Some("D1"), Identifiers: Some([]string{"a\tb"})},
	} {
		if _, err := e.s.Create(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	d, err := e.s.Create(ctx, DriverInput{Name: Some("Budi"), UniqueID: Some("DRV-001"), Identifiers: Some([]string{"04A1B2C3", "0000123456"})})
	if err != nil {
		t.Fatal(err)
	}
	if d.LegacyID == 0 || len(d.Identifiers) != 2 {
		t.Fatalf("unexpected driver %+v", d)
	}
	if _, err := e.s.Create(ctx, DriverInput{Name: Some("Dup"), UniqueID: Some("DRV-001")}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("duplicate uniqueId: %v", err)
	}
	// an alias may not be claimed by another driver (case-insensitive)
	if _, err := e.s.Create(ctx, DriverInput{Name: Some("Other"), UniqueID: Some("DRV-002"), Identifiers: Some([]string{"04a1b2c3"})}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("alias collision: %v", err)
	}
	// resolution by uniqueId and alias (DriverReader)
	for _, ident := range []string{"DRV-001", "drv-001", "04a1b2c3", "0000123456"} {
		info, err := e.s.ByUniqueID(context.Background(), e.ta, ident)
		if err != nil || info == nil || info.ID != d.ID {
			t.Fatalf("ByUniqueID(%s): %+v %v", ident, info, err)
		}
	}
	if info, err := e.s.ByUniqueID(context.Background(), e.ta, "nobody"); err != nil || info != nil {
		t.Fatalf("unknown identifier: %+v %v", info, err)
	}
	if info, _ := e.s.ByUniqueID(context.Background(), e.tb, "DRV-001"); info != nil {
		t.Fatal("cross-tenant DriverReader lookup returned a driver")
	}
	up, err := e.s.Update(ctx, d.ID, DriverInput{Identifiers: Some([]string{"FFEE"})})
	if err != nil || len(up.Identifiers) != 1 || up.Identifiers[0] != "ffee" {
		t.Fatalf("update identifiers: %+v %v", up, err)
	}
	if info, _ := e.s.ByUniqueID(context.Background(), e.ta, "04A1B2C3"); info != nil {
		t.Fatal("removed alias still resolves")
	}
	many, err := e.s.GetMany(context.Background(), e.ta, []uuid.UUID{d.ID, uuid.New()})
	if err != nil || len(many) != 1 || many[0].UniqueID != "DRV-001" {
		t.Fatalf("GetMany: %+v %v", many, err)
	}
	items, _, err := e.s.List(ctx, ListFilter{Query: "bud", Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 1 {
		t.Fatalf("search: %d %v", len(items), err)
	}
	if err := e.s.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Get(ctx, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestDriverPermissions(t *testing.T) {
	e := setup(t)
	admin := asAdmin(e.ta)
	d, _ := e.s.Create(admin, DriverInput{Name: Some("A"), UniqueID: Some("A-1")})
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if _, err := e.s.Get(opCtx, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked read: %v", err)
	}
	if _, err := e.s.Update(opCtx, d.ID, DriverInput{Name: Some("x")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked update: %v", err)
	}
	if _, _, err := e.s.History(opCtx, d.ID, time.Unix(0, 0), time.Now(), httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked history: %v", err)
	}
	if items, _, _ := e.s.List(opCtx, ListFilter{Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("unlinked list: %d", len(items))
	}
	ro := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: e.ta, Role: auth.RoleOperator, Readonly: true})
	if _, err := e.s.Create(ro, DriverInput{Name: Some("x"), UniqueID: Some("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly create: %v", err)
	}
	if _, err := e.s.Get(context.Background(), d.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	b := asAdmin(e.tb)
	if _, err := e.s.Get(b, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if err := e.s.Delete(b, d.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	if _, err := e.s.Create(b, DriverInput{Name: Some("B"), UniqueID: Some("A-1")}); err != nil {
		t.Fatalf("uniqueId is per tenant: %v", err)
	}
}

func TestDriverAssignmentLinks(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	root := e.group(t, e.ta, nil)
	child := e.group(t, e.ta, &root)
	dev := e.device(t, e.ta, &child)
	other := e.device(t, e.ta, nil)
	d1, _ := e.s.Create(ctx, DriverInput{Name: Some("Direct"), UniqueID: Some("d1")})
	d2, _ := e.s.Create(ctx, DriverInput{Name: Some("Via root group"), UniqueID: Some("d2")})
	d3, _ := e.s.Create(ctx, DriverInput{Name: Some("Unassigned"), UniqueID: Some("d3")})
	links := e.s.Links()
	devLink := links[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjDriver}]
	grpLink := links[auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjDriver}]
	err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		if err := devLink.Link(context.Background(), tx, e.ta, dev, d1.ID); err != nil {
			return err
		}
		if err := devLink.Link(context.Background(), tx, e.ta, dev, d1.ID); err != nil { // idempotent
			return err
		}
		return grpLink.Link(context.Background(), tx, e.ta, root, d2.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := e.s.List(ctx, ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 2 {
		t.Fatalf("assigned drivers: %d %v", len(items), err)
	}
	for _, it := range items {
		if it.ID == d3.ID {
			t.Fatal("unassigned driver listed")
		}
	}
	if items, _, _ := e.s.List(ctx, ListFilter{DeviceID: &other, Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("other device: %d", len(items))
	}
	// link validation: unknown driver / device of another tenant
	err = e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return devLink.Link(context.Background(), tx, e.ta, dev, uuid.New())
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("link unknown driver: %v", err)
	}
	devB := e.device(t, e.tb, nil)
	err = e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return devLink.Link(context.Background(), tx, e.ta, devB, d1.ID)
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("link cross-tenant device: %v", err)
	}
	var listed []uuid.UUID
	_ = e.db.ReadTx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		listed, err = devLink.List(context.Background(), tx, e.ta, dev)
		return err
	})
	if len(listed) != 1 || listed[0] != d1.ID {
		t.Fatalf("link list: %v", listed)
	}
	var owners, gowners []uuid.UUID
	_ = e.db.ReadTx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		if owners, err = devLink.ListOwners(context.Background(), tx, e.ta, d1.ID); err != nil {
			return err
		}
		gowners, err = grpLink.ListOwners(context.Background(), tx, e.ta, d2.ID)
		return err
	})
	if len(owners) != 1 || owners[0] != dev || len(gowners) != 1 || gowners[0] != root {
		t.Fatalf("ListOwners: %v %v %v", owners, gowners, err)
	}
	_ = e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return devLink.Unlink(context.Background(), tx, e.ta, dev, d1.ID)
	})
	if items, _, _ := e.s.List(ctx, ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}}); len(items) != 1 {
		t.Fatalf("after unlink: %d", len(items))
	}
	// device filter requires device visibility
	op := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator})
	if _, _, err := e.s.List(op, ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device filter: %v", err)
	}
}

func TestEnricherRFIDMapping(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	if _, err := e.s.Create(ctx, DriverInput{Name: Some("Sari"), UniqueID: Some("SARI"), Identifiers: Some([]string{"ABCDEF01", "123456"})}); err != nil {
		t.Fatal(err)
	}
	en := e.s.Enricher()
	if en.Order() != 300 || en.Name() != "drivers" {
		t.Fatalf("enricher identity: %s %d", en.Name(), en.Order())
	}
	ref := contracts.DeviceRef{TenantID: e.ta, DeviceID: uuid.New()}
	cases := []struct {
		attrs map[string]any
		want  any
	}{
		{map[string]any{"rfid": "abcdef01"}, "SARI"},
		{map[string]any{"iButton": 123456.0}, "SARI"},        // numeric, normalized
		{map[string]any{"card": "unknown-77"}, "unknown-77"}, // unknown kept verbatim
		{map[string]any{"driverUniqueId": " SARI "}, "SARI"},
		{map[string]any{"rfid": "has space"}, nil}, // invalid ignored
		{map[string]any{"ignition": true}, nil},
	}
	for i, c := range cases {
		pos := &contracts.Position{Attributes: c.attrs}
		if err := en.Enrich(context.Background(), ref, nil, pos); err != nil {
			t.Fatal(err)
		}
		if got := pos.Attributes[KeyDriverUniqueID]; got != c.want && !(c.want == nil && got == nil) {
			t.Fatalf("case %d: driverUniqueId=%v want %v", i, got, c.want)
		}
	}
	// other tenants never resolve this tenant's identifiers
	pos := &contracts.Position{Attributes: map[string]any{"rfid": "ABCDEF01"}}
	_ = en.Enrich(context.Background(), contracts.DeviceRef{TenantID: e.tb}, nil, pos)
	if pos.Attributes[KeyDriverUniqueID] != "ABCDEF01" {
		t.Fatalf("cross-tenant mapping: %v", pos.Attributes[KeyDriverUniqueID])
	}
}

func posEnvelope(t *testing.T, tenant, device uuid.UUID, id int64, fix time.Time, attrs map[string]any) eventbus.Envelope {
	pc := contracts.PositionCreated{Position: contracts.Position{ID: id, TenantID: tenant, DeviceID: device, FixTime: fix,
		Attributes: attrs}, Device: contracts.DeviceRef{TenantID: tenant, DeviceID: device}, Latest: true}
	env, err := eventbus.New(contracts.TopicPositionCreated, 1, tenant, fix, pc)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestAssociationHistoryAndEvents(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	dev := e.device(t, e.ta, nil)
	d, _ := e.s.Create(ctx, DriverInput{Name: Some("Andi"), UniqueID: Some("ANDI"), Identifiers: Some([]string{"RF1"})})
	t0 := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	steps := []struct {
		id    int64
		at    time.Time
		attrs map[string]any
	}{
		{1, t0, map[string]any{"driverUniqueId": "ANDI"}},
		{2, t0.Add(time.Minute), map[string]any{"driverUniqueId": "ANDI"}},      // unchanged
		{3, t0.Add(2 * time.Minute), map[string]any{}},                          // no driver info: association continues
		{4, t0.Add(time.Hour), map[string]any{"driverUniqueId": "STRANGER"}},    // change to unknown driver
		{5, t0.Add(30 * time.Minute), map[string]any{"driverUniqueId": "ANDI"}}, // late position ignored
		{6, t0.Add(2 * time.Hour), map[string]any{"rfid": "rf1"}},               // raw key without enricher
	}
	for _, st := range steps {
		if err := e.s.handlePosition(context.Background(), posEnvelope(t, e.ta, dev, st.id, st.at, st.attrs)); err != nil {
			t.Fatalf("position %d: %v", st.id, err)
		}
	}
	// replay of position 4 is a no-op
	if err := e.s.handlePosition(context.Background(), posEnvelope(t, e.ta, dev, 6, t0.Add(2*time.Hour), steps[5].attrs)); err != nil {
		t.Fatal(err)
	}
	evs := e.em.list()
	if len(evs) != 3 {
		t.Fatalf("driverChanged events: %d %+v", len(evs), evs)
	}
	if evs[0].Type != contracts.EventDriverChanged || evs[0].Attributes[KeyDriverUniqueID] != "ANDI" || evs[0].Attributes["driverId"] != d.ID.String() {
		t.Fatalf("first event: %+v", evs[0])
	}
	if evs[1].Attributes["previousDriverUniqueId"] != "ANDI" || evs[1].Attributes[KeyDriverUniqueID] != "STRANGER" {
		t.Fatalf("second event: %+v", evs[1])
	}
	if evs[2].Attributes[KeyDriverUniqueID] != "ANDI" || *evs[2].PositionID != 6 {
		t.Fatalf("third event: %+v", evs[2])
	}
	hist, _, err := e.s.History(ctx, d.ID, t0.Add(-time.Hour), t0.Add(24*time.Hour), httpx.Page{Limit: 10})
	if err != nil || len(hist) != 2 {
		t.Fatalf("driver history: %+v %v", hist, err)
	}
	if hist[0].To == nil || !hist[0].To.Equal(t0.Add(time.Hour)) || hist[1].To != nil {
		t.Fatalf("association bounds: %+v", hist)
	}
	// range filter excludes non-overlapping associations
	if h, _, _ := e.s.History(ctx, d.ID, t0.Add(70*time.Minute), t0.Add(90*time.Minute), httpx.Page{Limit: 10}); len(h) != 0 {
		t.Fatalf("range filter: %+v", h)
	}
	all, err := e.s.DeviceAssociations(context.Background(), e.ta, dev, t0.Add(-time.Hour), t0.Add(24*time.Hour), 100)
	if err != nil || len(all) != 3 || all[1].DriverUniqueID != "STRANGER" || all[1].DriverID != nil {
		t.Fatalf("device associations: %+v %v", all, err)
	}
	// history only lists devices visible to the caller
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjDriver, d.ID)
	if h, _, _ := e.s.History(auth.WithPrincipal(context.Background(), op), d.ID, t0.Add(-time.Hour), t0.Add(24*time.Hour), httpx.Page{Limit: 10}); len(h) != 0 {
		t.Fatalf("history leaks invisible devices: %+v", h)
	}
	// emitter failure rolls back the association and requests a retry
	e.em.fail = errors.New("events down")
	if err := e.s.handlePosition(context.Background(), posEnvelope(t, e.ta, dev, 7, t0.Add(3*time.Hour), map[string]any{"driverUniqueId": "X"})); err == nil {
		t.Fatal("expected retryable error")
	}
	all, _ = e.s.DeviceAssociations(context.Background(), e.ta, dev, t0.Add(-time.Hour), t0.Add(24*time.Hour), 100)
	if len(all) != 3 {
		t.Fatalf("failed emit must not persist association: %d", len(all))
	}
	// undecodable payload is permanent
	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicPositionCreated, 1, e.ta, t0, []byte(`{"position":"x"}`))
	var perm outbox.PermanentError
	if err := e.s.handlePosition(context.Background(), bad); !errors.As(err, &perm) {
		t.Fatalf("bad payload: %v", err)
	}
}

func TestConsumerThroughOutbox(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, nil)
	ob := outbox.New(e.db.DB, outbox.Options{}, nil)
	if err := ob.Register(e.s.Consumer()); err != nil {
		t.Fatal(err)
	}
	env := posEnvelope(t, e.ta, dev, 42, time.Now().UTC(), map[string]any{"driverUniqueId": "Z9"})
	err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		_, err := ob.Enqueue(context.Background(), tx, env, dev.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ob.RunOnce(context.Background(), ConsumerName); err != nil || n != 1 {
		t.Fatalf("run once: %d %v", n, err)
	}
	if evs := e.em.list(); len(evs) != 1 || evs[0].Key != "driverChanged:"+dev.String()+":42" {
		t.Fatalf("events: %+v", evs)
	}
}

func TestDriverHTTP(t *testing.T) {
	e := setup(t)
	r := chi.NewRouter()
	p := pgtest.Admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m := &Module{Service: e.s}
	m.Routes(r)
	if len(m.Consumers()) != 1 || len(m.Links()) != 2 || len(m.Enrichers()) != 1 {
		t.Fatal("module capabilities missing")
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	rec := do("POST", "/drivers", `{"name":"H","uniqueId":"H1","identifiers":["RF-9"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := strings.Split(strings.Split(rec.Body.String(), `"id":"`)[1], `"`)[0]
	if rec := do("GET", "/drivers/"+id+"/history", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("history without range: %d", rec.Code)
	}
	if rec := do("GET", "/drivers/"+id+"/history?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z", ""); rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/drivers/"+id+"/history?from=2020-01-01T00:00:00Z&to=2026-02-01T00:00:00Z", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("history range limit: %d", rec.Code)
	}
}
