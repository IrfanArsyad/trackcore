package reports

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Regression: engine hours were 0 when the first position of the window had
// no `hours` attribute (frontend found /trips/summary non-zero for the same
// window).
func TestSummaryEngineHoursSkipsPositionsWithoutAccumulator(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(1*time.Hour), -6.3, 106.7, 0, nil) // no hours
	e.pos.add(a, t0.Add(2*time.Hour), -6.3, 106.7, 10, map[string]any{"hours": 3_600_000.0})
	e.pos.add(a, t0.Add(3*time.Hour), -6.3, 106.7, 10, map[string]any{"hours": 9_000_000.0})
	e.pos.add(a, t0.Add(4*time.Hour), -6.3, 106.7, 0, nil) // no hours
	in := FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, From: t0.Format(time.RFC3339), To: t0.Add(5 * time.Hour).Format(time.RFC3339)}
	items := mustRun(t, e, asP(admin(e.ta)), KindSummary, in).Items.([]SummaryItem)
	if len(items) != 1 {
		t.Fatalf("items %+v", items)
	}
	if it := items[0]; it.StartHours != 3600 || it.EndHours != 9000 || it.EngineHours != 5400 {
		t.Fatalf("engine hours from accumulator: %+v", it)
	}
}

func TestSummaryEngineHoursFallsBackToTrips(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(1*time.Hour), -6.3, 106.7, 0, nil)
	e.pos.add(a, t0.Add(3*time.Hour), -6.3, 106.7, 12, nil)
	e.trips.trips = []contracts.Trip{{ID: uuid.New(), DeviceID: a.ID, StartTime: t0.Add(time.Hour), EndTime: t0.Add(2 * time.Hour), EngineHours: 3000}}
	e.trips.stops = []contracts.Stop{{ID: uuid.New(), DeviceID: a.ID, StartTime: t0.Add(2 * time.Hour), EndTime: t0.Add(150 * time.Minute), EngineHours: 600}}
	in := FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, From: t0.Format(time.RFC3339), To: t0.Add(5 * time.Hour).Format(time.RFC3339)}
	items := mustRun(t, e, asP(admin(e.ta)), KindSummary, in).Items.([]SummaryItem)
	if len(items) != 1 || items[0].EngineHours != 3600 || items[0].StartHours != 0 {
		t.Fatalf("trips fallback (same as /trips/summary): %+v", items)
	}
}
