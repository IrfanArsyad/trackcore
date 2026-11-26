package trips

import (
	"context"
	"testing"
	"time"

	"trackcore/internal/core/contracts"
)

// diffScenario is the exact position sequence of the TC-29-009 differential
// scenario (tests/compat/diff_test.go): OsmAnd positions one minute apart,
// speeds in knots, compared against a real Traccar 6.17.0 reference whose
// trips report starts the trip at P0 and ends it at the last position P8.
func diffScenario() []contracts.Position {
	track := []struct{ lat, lon, kn float64 }{{48.8600, 2.3600, 5}, {48.8550, 2.3550, 10}, {48.8501, 2.3501, 12},
		{48.8500, 2.3500, 8}, {48.8450, 2.3450, 40}, {48.8400, 2.3400, 45}, {48.8350, 2.3350, 42},
		{48.8300, 2.3300, 0}, {48.8300, 2.3300, 0}}
	start := time.Date(2026, 11, 26, 15, 31, 51, 0, time.UTC)
	var out []contracts.Position
	total := 0.0
	for i, p := range track {
		d := 0.0
		if i > 0 {
			d = distanceM(track[i-1].lat, track[i-1].lon, p.lat, p.lon)
		}
		total += d
		speed := p.kn * 1852.0 / 3600.0
		at := start.Add(time.Duration(i) * time.Minute)
		out = append(out, contracts.Position{ID: int64(100 + i), DeviceID: testDev, FixTime: at, DeviceTime: at, ServerTime: at,
			Valid: true, Latitude: p.lat, Longitude: p.lon, Speed: speed, Distance: d, TotalDistance: total,
			Attributes: map[string]any{"motion": speed > 0.5, "batt": float64(90 - i)}})
	}
	return out
}

func TestDifferentialScenarioTripStart(t *testing.T) {
	ps := diffScenario()
	trips, stops := Segment(ps, defaultCfg())
	if len(trips) != 1 {
		t.Fatalf("trips: %+v", trips)
	}
	tr := trips[0]
	if tr.StartPositionID != ps[0].ID || !tr.StartTime.Equal(ps[0].FixTime) || tr.StartOdometer != 0 ||
		tr.EndPositionID != ps[8].ID || tr.Duration != 480 || !tr.Open {
		t.Fatalf("upstream starts the trip at P0 and ends at P8 (open): %+v", tr)
	}
	if len(stops) != 0 {
		t.Fatalf("stops: %+v", stops)
	}
}

// Regression (TC-29-009 differential): the first position.created of a
// device replays history up to and including that position. The replay bound
// used to be fix+1ns, which PostgreSQL/pgx truncate to fix itself, so P0 was
// dropped and the materialized trip started at P1. The fake reader truncates
// bounds to microseconds like the real one.
func TestConsumerDifferentialScenarioStartsAtFirstPosition(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(diffScenario(), dev)
	h.deliver(t, h.ta, ps...)
	from, to := ps[0].FixTime.Add(-time.Hour), ps[len(ps)-1].FixTime.Add(time.Hour)
	ts, err := h.svc.Trips(context.Background(), h.ta, dev, from, to)
	if err != nil || len(ts) != 1 {
		t.Fatalf("trips: %+v %v", ts, err)
	}
	tr := ts[0]
	if tr.StartPositionID != ps[0].ID || tr.StartOdometer != 0 || tr.Duration != 480 || tr.EndPositionID != ps[8].ID || !tr.Open {
		t.Fatalf("trip must start at P0 like upstream: %+v", tr)
	}
	want, _ := Segment(ps, defaultCfg())
	if len(want) != 1 || want[0].ID != tr.ID || want[0].Distance != tr.Distance || want[0].StartTime != tr.StartTime {
		t.Fatalf("materialized != pure segmentation: got %+v want %+v", tr, want)
	}
}
