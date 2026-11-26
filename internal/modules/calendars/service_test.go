package calendars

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
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

// fakeAccess is an in-memory permission graph (pattern of devices/service_test.go).
type fakeAccess struct {
	mu      sync.Mutex
	links   map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
	revoked []uuid.UUID
	fail    error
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
	if f.fail != nil {
		return nil, false, f.fail
	}
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}

func (f *fakeAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	ids, all, err := f.Visible(ctx, p, t)
	if err != nil {
		return err
	}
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

func (f *fakeAccess) RevokeObject(_ context.Context, _ pgx.Tx, _ uuid.UUID, _ auth.ObjectType, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, id)
	return nil
}

type harness struct {
	db     *pgtest.DB
	svc    *Service
	acc    *fakeAccess
	ta, tb uuid.UUID
}

func newHarness(t *testing.T) *harness {
	db := pgtest.New(t)
	acc := newFakeAccess()
	return &harness{db: db, acc: acc, svc: NewService(Deps{DB: db.DB, Access: acc}), ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
}

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func as(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }

func sp(s string) Optional[string] { return Optional[string]{Set: true, Value: &s} }

const workHours = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nX-WR-CALNAME:Depot shifts\r\nBEGIN:VEVENT\r\nUID:w\r\nSUMMARY:Working hours\r\n" +
	"DTSTART;TZID=Europe/Berlin:20260105T090000\r\nDTEND;TZID=Europe/Berlin:20260105T170000\r\n" +
	"RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR\r\nEXDATE;TZID=Europe/Berlin:20260601T090000\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestCalendarCRUDAndValidation(t *testing.T) {
	h := newHarness(t)
	ctx := asAdmin(h.ta)

	if _, err := h.svc.Create(ctx, Input{Name: sp("x")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing data: %v", err)
	}
	if _, err := h.svc.Create(ctx, Input{Data: sp(workHours)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing name: %v", err)
	}
	_, err := h.svc.Create(ctx, Input{Name: sp("bad"), Data: sp("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:1\r\nRRULE:FREQ=NOPE\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")})
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != httpx.ErrValidation.Code || len(he.Details.([]httpx.FieldError)) == 0 {
		t.Fatalf("invalid ics: %v", err)
	}
	if _, err := h.svc.Create(ctx, Input{Name: sp(strings.Repeat("n", 201)), Data: sp(workHours)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("long name: %v", err)
	}

	attrs := map[string]any{"color": "orange"}
	c, err := h.svc.Create(ctx, Input{Name: sp("Shifts"), Data: sp(workHours), Attributes: Optional[map[string]any]{Set: true, Value: &attrs}})
	if err != nil {
		t.Fatal(err)
	}
	if c.LegacyID == 0 || c.Attributes["color"] != "orange" || c.Data != workHours {
		t.Fatalf("created: %+v", c)
	}
	got, err := h.svc.Get(ctx, c.ID)
	if err != nil || got.Name != "Shifts" {
		t.Fatalf("get: %+v %v", got, err)
	}
	// TC-14-004: evaluation through the contract
	active, err := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-02 08:00:00Z"))
	if err != nil || !active {
		t.Fatalf("Active Tue 10:00 CEST: %v %v", active, err)
	}
	if active, _ := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-01 08:00:00Z")); active {
		t.Fatal("EXDATE Monday must be inactive")
	}

	// update replaces the schedule and invalidates the cache
	night := strings.Replace(strings.Replace(workHours, "T090000\r\nDTEND", "T220000\r\nDTEND", 1), "T170000", "T230000", 1)
	up, err := h.svc.Update(ctx, c.ID, Input{Name: sp("Night"), Data: sp(night)})
	if err != nil || up.Name != "Night" || !up.UpdatedAt.After(c.UpdatedAt) {
		t.Fatalf("update: %+v %v", up, err)
	}
	if active, _ := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-02 08:00:00Z")); active {
		t.Fatal("stale cached schedule after update")
	}
	if active, _ := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-02 20:30:00Z")); !active {
		t.Fatal("updated schedule not applied")
	}
	if _, err := h.svc.Update(ctx, c.ID, Input{Data: sp("garbage")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("update invalid data: %v", err)
	}
	if _, err := h.svc.Update(ctx, c.ID, Input{Data: Optional[string]{Set: true}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("update null data: %v", err)
	}

	res, err := h.svc.Check(ctx, c.ID, at("2026-06-02 20:30:00Z"))
	if err != nil || !res.Active || len(res.Periods) != 1 || !res.Periods[0].Start.Equal(at("2026-06-02 20:00:00Z")) {
		t.Fatalf("check: %+v %v", res, err)
	}
	if res, _ := h.svc.Check(ctx, c.ID, at("2026-06-02 12:00:00Z")); res.Active || res.Periods == nil {
		t.Fatalf("check inactive: %+v", res)
	}

	items, next, err := h.svc.List(ctx, httpx.Page{Limit: 10})
	if err != nil || len(items) != 1 || next != "" {
		t.Fatalf("list: %d %q %v", len(items), next, err)
	}
	if err := h.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if len(h.acc.revoked) != 1 || h.acc.revoked[0] != c.ID {
		t.Fatalf("RevokeObject not called: %v", h.acc.revoked)
	}
	if _, err := h.svc.Get(ctx, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := h.svc.Delete(ctx, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
	// deleted calendar no longer restricts consumers
	if active, err := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-02 12:00:00Z")); err != nil || !active {
		t.Fatalf("deleted calendar: %v %v", active, err)
	}

	var n int
	_ = h.db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE object_type='calendar' AND object_id=$1`, c.ID.String()).Scan(&n)
	})
	if n != 3 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestCalendarPermissions(t *testing.T) {
	h := newHarness(t)
	admin := asAdmin(h.ta)
	c, err := h.svc.Create(admin, Input{Name: sp("Shifts"), Data: sp(workHours)})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := h.svc.Create(admin, Input{Name: sp("Other"), Data: sp(workHours)})

	op := &auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleOperator}
	h.acc.link(op.UserID, auth.ObjCalendar, c.ID)
	opCtx := as(op)
	if _, err := h.svc.Get(opCtx, c.ID); err != nil {
		t.Fatalf("linked operator read: %v", err)
	}
	if _, err := h.svc.Get(opCtx, other.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked read: %v", err)
	}
	if _, err := h.svc.Check(opCtx, other.ID, time.Time{}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked check: %v", err)
	}
	if _, err := h.svc.Update(opCtx, other.ID, Input{Name: sp("x")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked update: %v", err)
	}
	if err := h.svc.Delete(opCtx, other.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	items, _, _ := h.svc.List(opCtx, httpx.Page{Limit: 10})
	if len(items) != 1 || items[0].ID != c.ID {
		t.Fatalf("operator list: %+v", items)
	}
	// operator-created calendars are linked to the creator
	own, err := h.svc.Create(opCtx, Input{Name: sp("Mine"), Data: sp(workHours)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Update(opCtx, own.ID, Input{Name: sp("Mine 2")}); err != nil {
		t.Fatalf("owner update: %v", err)
	}

	viewer := as(&auth.Principal{UserID: op.UserID, TenantID: h.ta, Role: auth.RoleViewer})
	if _, err := h.svc.Create(viewer, Input{Name: sp("v"), Data: sp(workHours)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := h.svc.Get(viewer, c.ID); err != nil {
		t.Fatalf("viewer read linked: %v", err)
	}
	ro := as(&auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleAdmin, Readonly: true})
	if _, err := h.svc.Update(ro, c.ID, Input{Name: sp("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly update: %v", err)
	}
	if err := h.svc.Delete(ro, c.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly delete: %v", err)
	}
	if _, err := h.svc.Import(ro, "", []byte(workHours)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly import: %v", err)
	}
	if _, err := h.svc.Get(context.Background(), c.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, _, err := h.svc.List(context.Background(), httpx.Page{Limit: 1}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous list: %v", err)
	}

	// cross-tenant: tenant B admin sees nothing and cannot touch A's calendar
	b := asAdmin(h.tb)
	if _, err := h.svc.Get(b, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := h.svc.Update(b, c.ID, Input{Name: sp("pwned")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if err := h.svc.Delete(b, c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	if _, err := h.svc.Check(b, c.ID, time.Time{}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant check: %v", err)
	}
	if items, _, _ := h.svc.List(b, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatalf("tenant B sees %d calendars", len(items))
	}
	// evaluator: another tenant's id behaves as "no calendar" (no leak, no restriction)
	if active, err := h.svc.Active(context.Background(), h.tb, &c.ID, at("2026-06-06 12:00:00Z")); err != nil || !active {
		t.Fatalf("cross-tenant evaluator: %v %v", active, err)
	}
	if active, err := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-06 12:00:00Z")); err != nil || active {
		t.Fatalf("owner tenant Saturday must be inactive: %v %v", active, err)
	}
}

func TestEvaluatorContractAndFailures(t *testing.T) {
	h := newHarness(t)
	ctx := asAdmin(h.ta)
	if ok, err := h.svc.Active(context.Background(), h.ta, nil, time.Now()); !ok || err != nil {
		t.Fatalf("nil calendar: %v %v", ok, err)
	}
	zero := uuid.Nil
	if ok, err := h.svc.Active(context.Background(), h.ta, &zero, time.Now()); !ok || err != nil {
		t.Fatalf("zero calendar: %v %v", ok, err)
	}
	missing := uuid.New()
	if ok, err := h.svc.Active(context.Background(), h.ta, &missing, time.Now()); !ok || err != nil {
		t.Fatalf("missing calendar: %v %v", ok, err)
	}
	c, _ := h.svc.Create(ctx, Input{Name: sp("Shifts"), Data: sp(workHours)})
	if _, found, err := h.svc.Periods(context.Background(), h.ta, c.ID, at("2026-06-02 08:00:00Z")); !found || err != nil {
		t.Fatalf("periods: %v %v", found, err)
	}
	// corrupted stored data (bypassing validation) surfaces as an error, never as "active"
	h.db.Exec(t, `UPDATE calendars SET data='not ical' WHERE id=$1`, c.ID)
	h.svc.cache.remove(cacheKey(h.ta, c.ID))
	if ok, err := h.svc.Active(context.Background(), h.ta, &c.ID, at("2026-06-02 08:00:00Z")); err == nil || ok {
		t.Fatalf("corrupted calendar: %v %v", ok, err)
	}
	if _, err := h.svc.Check(ctx, c.ID, time.Time{}); err == nil {
		t.Fatal("check on corrupted calendar must fail")
	}
	// permission backend failure propagates
	h.acc.fail = errors.New("identity down")
	if _, _, err := h.svc.List(ctx, httpx.Page{Limit: 10}); err == nil || errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("access failure: %v", err)
	}
	h.acc.fail = nil
	// database failure propagates from the evaluator
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	other := uuid.New()
	if _, err := h.svc.Active(cancelled, h.ta, &other, time.Now()); err == nil {
		t.Fatal("cancelled context must fail")
	}
}

func TestImport(t *testing.T) {
	h := newHarness(t)
	ctx := asAdmin(h.ta)
	c, err := h.svc.Import(ctx, "", []byte("\ufeff"+workHours))
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Depot shifts" || strings.HasPrefix(c.Data, "\ufeff") {
		t.Fatalf("import name/bom: %q", c.Name)
	}
	noName := strings.Replace(workHours, "X-WR-CALNAME:Depot shifts\r\n", "", 1)
	if c, _ := h.svc.Import(ctx, "", []byte(noName)); c.Name != "Working hours" {
		t.Fatalf("summary fallback: %q", c.Name)
	}
	if c, _ := h.svc.Import(ctx, "  Custom  ", []byte(noName)); c.Name != "Custom" {
		t.Fatalf("explicit name: %q", c.Name)
	}
	if _, err := h.svc.Import(ctx, "", []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("import without events: %v", err)
	}
	viewer := as(&auth.Principal{UserID: uuid.New(), TenantID: h.ta, Role: auth.RoleViewer})
	if _, err := h.svc.Import(viewer, "", []byte(workHours)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer import: %v", err)
	}
}

func TestLRUBounded(t *testing.T) {
	c := newLRU(2)
	c.put("a", cacheEntry{})
	c.put("b", cacheEntry{})
	c.get("a")
	c.put("c", cacheEntry{})
	if _, ok := c.get("b"); ok || c.len() != 2 {
		t.Fatalf("eviction: len=%d", c.len())
	}
	if _, ok := c.get("a"); !ok {
		t.Fatal("recently used entry evicted")
	}
}
