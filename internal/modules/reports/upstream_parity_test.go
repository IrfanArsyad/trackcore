package reports

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Mirrors upstream GeofenceReportProvider.getObjects (Traccar v6.17.0):
// enter replaces an open enter, an exit always removes the open enter and
// only closes a visit when exit >= enter, open visits and orphan exits are
// dropped, rows are sorted by startTime with ties in device order, and the
// item carries the BaseReportItem fields (all 0).
func TestGeofenceReportUpstreamSemantics(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	b := e.devs.add(e.ta, "Bravo", nil)
	g1, g2, other := uuid.New(), uuid.New(), uuid.New()
	e.geo.names[g1], e.geo.names[g2], e.geo.names[other] = "Depot", "Port", "Other"
	ev := func(dev contracts.DeviceInfo, typ string, m int, g uuid.UUID) {
		e.evs.add(dev, typ, t0.Add(time.Duration(m)*time.Minute), func(x *contracts.Event) { x.GeofenceID = &g })
	}
	// Alpha / g1: enter 10, enter 15 (replaces), exit 20 -> visit 15..20
	ev(a, contracts.EventGeofenceEnter, 10, g1)
	ev(a, contracts.EventGeofenceEnter, 15, g1)
	ev(a, contracts.EventGeofenceExit, 20, g1)
	// Alpha / g2: enter 30, exit 40 -> visit 30..40; enter 50 never closed
	ev(a, contracts.EventGeofenceEnter, 30, g2)
	ev(a, contracts.EventGeofenceExit, 40, g2)
	ev(a, contracts.EventGeofenceEnter, 50, g2)
	// Bravo / g1: enter 30 (tie with Alpha's g2 start), exit 35
	ev(b, contracts.EventGeofenceEnter, 30, g1)
	ev(b, contracts.EventGeofenceExit, 35, g1)
	// Bravo / g2: orphan exit 5 -> nothing
	ev(b, contracts.EventGeofenceExit, 5, g2)
	// not in the filter
	ev(a, contracts.EventGeofenceEnter, 1, other)
	ev(a, contracts.EventGeofenceExit, 2, other)

	in := rng(a.ID, b.ID)
	in.GeofenceIDs = []uuid.UUID{g1, g2}
	items := mustRun(t, e, asP(admin(e.ta)), KindGeofences, in).Items.([]GeofenceItem)
	type row struct {
		dev        uuid.UUID
		geo        uuid.UUID
		start, end int
	}
	want := []row{{a.ID, g1, 15, 20}, {a.ID, g2, 30, 40}, {b.ID, g1, 30, 35}}
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for i, w := range want {
		it := items[i]
		if it.DeviceID != w.dev || it.GeofenceID != w.geo || !it.StartTime.Equal(t0.Add(time.Duration(w.start)*time.Minute)) ||
			!it.EndTime.Equal(t0.Add(time.Duration(w.end)*time.Minute)) {
			t.Fatalf("row %d: %+v, want %+v", i, it, w)
		}
	}
	b2, _ := json.Marshal(items[0])
	var m map[string]any
	_ = json.Unmarshal(b2, &m)
	for _, k := range []string{"deviceId", "deviceName", "geofenceId", "startTime", "endTime", "distance", "averageSpeed",
		"maxSpeed", "spentFuel", "startOdometer", "endOdometer"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("upstream field %s missing: %s", k, b2)
		}
	}
}

// Upstream boundary: an exit at the same time as the enter closes the visit
// (exit >= enter), giving a zero-length row.
func TestGeofenceReportZeroLengthVisit(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	g := uuid.New()
	e.geo.names[g] = "Depot"
	enter := t0.Add(10 * time.Minute)
	e.evs.add(a, contracts.EventGeofenceEnter, enter, func(x *contracts.Event) { x.GeofenceID = &g })
	e.evs.add(a, contracts.EventGeofenceExit, enter, func(x *contracts.Event) { x.GeofenceID = &g })
	in := rng(a.ID)
	in.GeofenceIDs = []uuid.UUID{g}
	items := mustRun(t, e, asP(admin(e.ta)), KindGeofences, in).Items.([]GeofenceItem)
	if len(items) != 1 || items[0].Duration != 0 {
		t.Fatalf("exit == enter yields a zero-length visit upstream: %+v", items)
	}
}

// Upstream SummaryReportProvider: averageSpeed = distance / engine hours
// only when hours are reported; otherwise 0 (no mean-speed fallback), even
// when the trips fallback supplies engine hours.
func TestSummaryAverageSpeedUpstream(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	p1 := e.pos.add(a, t0.Add(time.Hour), -6.3, 106.7, 15, nil)
	p2 := e.pos.add(a, t0.Add(2*time.Hour), -6.3, 106.7, 20, nil)
	_, _ = p1, p2
	e.pos.mu.Lock()
	e.pos.pos[1].TotalDistance = 4000
	e.pos.mu.Unlock()
	e.trips.trips = []contracts.Trip{{ID: uuid.New(), DeviceID: a.ID, StartTime: t0.Add(time.Hour), EngineHours: 1800}}
	in := FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, From: t0.Format(time.RFC3339), To: t0.Add(3 * time.Hour).Format(time.RFC3339)}
	it := mustRun(t, e, asP(admin(e.ta)), KindSummary, in).Items.([]SummaryItem)[0]
	if it.AverageSpeed != 0 || it.MaxSpeed != 20 || it.Distance != 4000 || it.EngineHours != 1800 {
		t.Fatalf("no accumulator: %+v", it)
	}
	e.pos.mu.Lock()
	e.pos.pos[0].Attributes = map[string]any{"hours": 0.0}
	e.pos.pos[1].Attributes = map[string]any{"hours": 2_000_000.0}
	e.pos.mu.Unlock()
	it = mustRun(t, e, asP(admin(e.ta)), KindSummary, in).Items.([]SummaryItem)[0]
	if it.EngineHours != 2000 || it.AverageSpeed != 2.0 {
		t.Fatalf("accumulator: %+v", it)
	}
}
