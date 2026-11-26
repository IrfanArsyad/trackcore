package geofences

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
)

// enrich runs the containment enricher on a fresh position at (lat, lon, alt).
func (h *harness) enrich(t *testing.T, ctx context.Context, ref contracts.DeviceRef, lat, lon, alt float64) *contracts.Position {
	t.Helper()
	p := &contracts.Position{TenantID: ref.TenantID, DeviceID: ref.DeviceID, FixTime: t0, Valid: true,
		Latitude: lat, Longitude: lon, Altitude: alt, Attributes: map[string]any{}}
	if err := h.svc.Enricher().Enrich(ctx, ref, nil, p); err != nil {
		t.Fatalf("enrich must never fail ingestion: %v", err)
	}
	return p
}

func (h *harness) unlink(t *testing.T, tenant uuid.UUID, owner auth.ObjectType, ownerID, geofence uuid.UUID) {
	t.Helper()
	lh := h.svc.Links()[auth.LinkKey{Owner: owner, Property: auth.ObjGeofence}]
	if err := h.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		return lh.Unlink(context.Background(), tx, tenant, ownerID, geofence)
	}); err != nil {
		t.Fatalf("unlink: %v", err)
	}
}

func sortedIDs(ids ...uuid.UUID) []uuid.UUID {
	out := append([]uuid.UUID{}, ids...)
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func wantIDs(t *testing.T, what string, got []uuid.UUID, want ...uuid.UUID) {
	t.Helper()
	if len(want) == 0 {
		if got != nil {
			t.Fatalf("%s: want nil geofenceIds, got %v", what, got)
		}
		return
	}
	if fmt.Sprint(got) != fmt.Sprint(sortedIDs(want...)) {
		t.Fatalf("%s: got %v want %v", what, got, sortedIDs(want...))
	}
}

// Upstream GeofenceHandler / GeofenceUtil#getCurrentGeofences: geofenceIds =
// geofences linked to the device (directly or via the group chain) whose
// geometry contains the point; Geofence#containsPosition floor/ceiling; NOT
// calendar-aware; exact containment (no hysteresis).
func TestContainmentEnricher(t *testing.T) {
	h := newHarness(t)
	root := h.group(t, h.ta, nil)
	child := h.group(t, h.ta, &root)
	dev := h.device(t, h.ta, &child)
	ref := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev, GroupID: &child}

	// calendar inactive at t0: upstream still lists the geofence in geofenceIds
	cal := uuid.New()
	h.cal.windows[cal] = [2]time.Time{t0.Add(time.Hour), t0.Add(2 * time.Hour)}
	direct := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), CalendarID: Some(cal)})
	viaRoot := h.geofence(t, h.ta, Input{Area: Some("POLYGON ((55.75474 37.61823, 55.75513 37.61888, 55.7535 37.6222, 55.75315 37.62165))")})
	unassigned := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 5000)")})
	h.link(t, h.ta, auth.ObjDevice, dev, direct.ID)
	h.link(t, h.ta, auth.ObjGroup, root, viaRoot.ID)

	// upstream GeofenceCircleTest / GeofencePolygonTest points
	wantIDs(t, "circle via direct link", h.enrich(t, context.Background(), ref, 55.75477, 37.62025, 0).GeofenceIDs, direct.ID)
	wantIDs(t, "polygon via root group", h.enrich(t, context.Background(), ref, 55.75476, 37.61915, 0).GeofenceIDs, viaRoot.ID)
	wantIDs(t, "outside everything", h.enrich(t, context.Background(), ref, 55.80, 37.70, 0).GeofenceIDs)
	if h.cal.calls != 0 {
		t.Fatalf("enricher must not consult calendars (upstream GeofenceUtil): %d calls", h.cal.calls)
	}

	// no hysteresis: 150 m from a 100 m circle is outside even though the
	// consumer's 20 m exit hysteresis would not matter here either way
	wantIDs(t, "just outside circle", h.enrich(t, context.Background(), ref, 55.75414+150.0/111320, 37.6204, 0).GeofenceIDs)

	// loose device without assignments: nil, no geofence query
	loose := h.device(t, h.ta, nil)
	wantIDs(t, "unassigned device", h.enrich(t, context.Background(), contracts.DeviceRef{TenantID: h.ta, DeviceID: loose}, 55.75414, 37.6204, 0).GeofenceIDs)

	// link after the set was cached → visible immediately (invalidation)
	h.link(t, h.ta, auth.ObjDevice, dev, unassigned.ID)
	wantIDs(t, "after link", h.enrich(t, context.Background(), ref, 55.75477, 37.62025, 0).GeofenceIDs, direct.ID, unassigned.ID)
	h.unlink(t, h.ta, auth.ObjDevice, dev, unassigned.ID)
	wantIDs(t, "after unlink", h.enrich(t, context.Background(), ref, 55.75477, 37.62025, 0).GeofenceIDs, direct.ID)
	h.unlink(t, h.ta, auth.ObjGroup, root, viaRoot.ID)
	wantIDs(t, "after group unlink", h.enrich(t, context.Background(), ref, 55.75476, 37.61915, 0).GeofenceIDs)

	// geometry update is evaluated live (cached sets hold ids only)
	if _, err := h.svc.Update(admin(h.ta), direct.ID, Input{Area: Some("CIRCLE (10 10, 100)")}); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "after geometry move", h.enrich(t, context.Background(), ref, 55.75477, 37.62025, 0).GeofenceIDs)
	wantIDs(t, "at new geometry", h.enrich(t, context.Background(), ref, 10, 10, 0).GeofenceIDs, direct.ID)

	// delete drops it
	if err := h.svc.Delete(admin(h.ta), direct.ID); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "after delete", h.enrich(t, context.Background(), ref, 10, 10, 0).GeofenceIDs)

	// device moved to another group (DeviceRef.GroupID) → cache miss, new chain
	other := h.group(t, h.ta, nil)
	g2 := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (20 20, 100)")})
	h.link(t, h.ta, auth.ObjGroup, other, g2.ID)
	wantIDs(t, "old group", h.enrich(t, context.Background(), ref, 20, 20, 0).GeofenceIDs)
	moved := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev, GroupID: &other}
	wantIDs(t, "moved to other group", h.enrich(t, context.Background(), moved, 20, 20, 0).GeofenceIDs, g2.ID)
}

// Geofence#containsPosition: floor/ceiling (0 = unset) bound the altitude.
func TestContainmentEnricherFloorCeiling(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	ref := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev}
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 1, 100)"), Attributes: Some(map[string]any{"floor": 100.0, "ceiling": 200.0})})
	open := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 1, 100)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	h.link(t, h.ta, auth.ObjDevice, dev, open.ID)
	wantIDs(t, "below floor", h.enrich(t, context.Background(), ref, 1, 1, 50).GeofenceIDs, open.ID)
	wantIDs(t, "within band", h.enrich(t, context.Background(), ref, 1, 1, 150).GeofenceIDs, g.ID, open.ID)
	wantIDs(t, "on floor", h.enrich(t, context.Background(), ref, 1, 1, 100).GeofenceIDs, g.ID, open.ID)
	wantIDs(t, "above ceiling", h.enrich(t, context.Background(), ref, 1, 1, 250).GeofenceIDs, open.ID)
}

// Failures never fail ingestion and leave the position untouched; another
// tenant's geofences are never reported.
func TestContainmentEnricherFailuresAndTenancy(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	ref := contracts.DeviceRef{TenantID: h.ta, DeviceID: dev}
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 1, 100)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)

	sentinel := []uuid.UUID{uuid.New()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.svc.invalidateAssignments()
	p := &contracts.Position{TenantID: h.ta, DeviceID: dev, Latitude: 1, Longitude: 1, GeofenceIDs: sentinel}
	if err := h.svc.Enricher().Enrich(ctx, ref, nil, p); err != nil {
		t.Fatalf("cancelled context must not fail ingestion: %v", err)
	}
	if fmt.Sprint(p.GeofenceIDs) != fmt.Sprint(sentinel) {
		t.Fatalf("failed lookup must leave position unchanged: %v", p.GeofenceIDs)
	}
	// nil position / empty ref are ignored
	if err := h.svc.Enricher().Enrich(context.Background(), ref, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Enricher().Enrich(context.Background(), contracts.DeviceRef{}, nil, p); err != nil {
		t.Fatal(err)
	}

	// tenant B geofence covering the same point, and a forged ref claiming
	// tenant B for tenant A's device: nothing from either tenant leaks
	gb := h.geofence(t, h.tb, Input{Area: Some("CIRCLE (1 1, 100)")})
	devB := h.device(t, h.tb, nil)
	h.link(t, h.tb, auth.ObjDevice, devB, gb.ID)
	wantIDs(t, "tenant A device", h.enrich(t, context.Background(), ref, 1, 1, 0).GeofenceIDs, g.ID)
	wantIDs(t, "forged tenant", h.enrich(t, context.Background(), contracts.DeviceRef{TenantID: h.tb, DeviceID: dev}, 1, 1, 0).GeofenceIDs)
	wantIDs(t, "tenant B device", h.enrich(t, context.Background(), contracts.DeviceRef{TenantID: h.tb, DeviceID: devB}, 1, 1, 0).GeofenceIDs, gb.ID)
}

// Enrichers run in parallel ingest workers: concurrent Enrich calls across
// devices, interleaved with invalidations, are race-free and correct.
func TestContainmentEnricherParallel(t *testing.T) {
	h := newHarness(t)
	grp := h.group(t, h.ta, nil)
	shared := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 1, 100)")})
	h.link(t, h.ta, auth.ObjGroup, grp, shared.ID)
	type devCase struct {
		ref  contracts.DeviceRef
		want []uuid.UUID
	}
	var cases []devCase
	for i := 0; i < 8; i++ {
		d := h.device(t, h.ta, &grp)
		own := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (1 1, 50)")})
		h.link(t, h.ta, auth.ObjDevice, d, own.ID)
		g := grp
		cases = append(cases, devCase{contracts.DeviceRef{TenantID: h.ta, DeviceID: d, GroupID: &g}, sortedIDs(shared.ID, own.ID)})
	}
	var wg sync.WaitGroup
	errs := make(chan string, 256)
	for _, c := range cases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				p := &contracts.Position{TenantID: c.ref.TenantID, DeviceID: c.ref.DeviceID, Latitude: 1, Longitude: 1}
				if err := h.svc.Enricher().Enrich(context.Background(), c.ref, nil, p); err != nil {
					errs <- err.Error()
					return
				}
				if fmt.Sprint(p.GeofenceIDs) != fmt.Sprint(c.want) {
					errs <- fmt.Sprintf("device %s: got %v want %v", c.ref.DeviceID, p.GeofenceIDs, c.want)
					return
				}
				// callers may freely mutate their slice without corrupting the cache
				if len(p.GeofenceIDs) > 0 {
					p.GeofenceIDs[0] = uuid.Nil
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			h.svc.InvalidateGroups()
			h.svc.invalidateAssignments()
		}
	}()
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

func TestModuleExposesContainmentEnricher(t *testing.T) {
	m := New(Deps{})
	es := m.Enrichers()
	if len(es) != 1 || es[0].Name() != EnricherName || es[0].Order() != 350 {
		t.Fatalf("enrichers: %+v", es)
	}
}
