package trips

// Regression evidence for the upstream 6.17.0 attribution of trips, stops
// and motion events. Cases are ported from Traccar v6.17.0 (Apache-2.0)
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562:
//   - src/test/java/org/traccar/session/state/NewMotionProcessorTest.java
//     (default report.trip.newLogic=true algorithm)
//   - src/test/java/org/traccar/reports/ReportUtilsTest.java (those cases run
//     with a mocked Config, i.e. report.trip.newLogic=false → legacy logic,
//     except testDetectTripsWithNewLogicIgnition). Speeds there are knots;
//     TrackCore reports SI, so expected averages are converted
//     (32.4 kn = 16.667 m/s, 4.86 kn = 2.5 m/s) and raw speeds stay as given.

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

var t2017 = time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC)

// at2017 parses "HH:MM:SS" on 2017-01-01 UTC (upstream test helper dates).
func at2017(hms string) time.Time {
	d, err := time.Parse("15:04:05", hms)
	if err != nil {
		panic(err)
	}
	return t2017.Add(time.Duration(d.Hour())*time.Hour + time.Duration(d.Minute())*time.Minute + time.Duration(d.Second())*time.Second)
}

var upID int64

// upos mirrors NewMotionProcessorTest.position(time, latitude, longitude).
func upos(hms string, lat, lon float64) contracts.Position {
	upID++
	return contracts.Position{ID: upID, DeviceID: testDev, FixTime: at2017(hms), Valid: true, Latitude: lat, Longitude: lon,
		Attributes: map[string]any{}}
}

// lonDelta is DistanceCalculator.getLongitudeDelta.
func lonDelta(meters, lat float64) float64 { return meters / (111320 * math.Cos(lat*math.Pi/180)) }

const noStopGap = time.Duration(math.MaxInt64) // upstream Long.MAX_VALUE

func motionCfg(minDistance float64, minDuration, stopGap time.Duration, useIgnition bool) Config {
	c := defaultCfg()
	c.MinDistance, c.MinDuration, c.StopGap, c.UseIgnition = minDistance, minDuration, stopGap, useIgnition
	return c
}

// motionState builds a NewMotionState (deque, streak, event position).
func motionState(cfg Config, deque []contracts.Position, streak bool, event contracts.Position) *Segmenter {
	g := NewSegmenter(cfg, testDev)
	g.st.Started, g.st.Streak = true, streak
	for _, p := range deque {
		g.st.Deque = append(g.st.Deque, snapOf(p))
	}
	g.st.EvFix, g.st.EvLat, g.st.EvLon = event.FixTime.UTC(), event.Latitude, event.Longitude
	return g
}

func evTypes(evs []motionEvent) []string {
	out := []string{}
	for _, e := range evs {
		if e.Moving {
			out = append(out, contracts.EventDeviceMoving)
		} else {
			out = append(out, contracts.EventDeviceStopped)
		}
	}
	return out
}

func wantEvents(t *testing.T, got []motionEvent, want ...string) {
	t.Helper()
	if g := evTypes(got); !reflect.DeepEqual(g, append([]string{}, want...)) {
		t.Fatalf("events: got %v want %v", g, want)
	}
}

const min5 = 5 * time.Minute

func TestUpstreamNewMotionProcessor(t *testing.T) {
	lat := 0.0
	t.Run("testMotionDetected", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0), upos("00:02:00", lat, 0), upos("00:04:00", lat, 0)}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, false, dq[0])
		cur := upos("00:05:00", lat, lonDelta(600, lat))
		evs := g.updateMotion(cur, snapOf(cur))
		if !g.st.Streak {
			t.Fatal("streak")
		}
		wantEvents(t, evs, contracts.EventDeviceMoving)
	})
	t.Run("testStopDetected", func(t *testing.T) {
		d100 := lonDelta(100, lat)
		dq := []contracts.Position{upos("00:00:00", lat, 0), upos("00:02:00", lat, d100), upos("00:04:00", lat, d100)}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, true, dq[0])
		cur := upos("00:06:00", lat, d100)
		evs := g.updateMotion(cur, snapOf(cur))
		wantEvents(t, evs, contracts.EventDeviceStopped)
		if g.st.Streak {
			t.Fatal("streak must end")
		}
		if !evs[0].At.Fix.Equal(cur.FixTime) {
			t.Fatalf("stop attributed to %v, want current position", evs[0].At.Fix)
		}
	})
	t.Run("testNoStopBeforeDuration", func(t *testing.T) {
		d100 := lonDelta(100, lat)
		dq := []contracts.Position{upos("00:00:00", lat, 0), upos("00:01:00", lat, d100)}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, true, dq[0])
		cur := upos("00:02:00", lat, d100)
		wantEvents(t, g.updateMotion(cur, snapOf(cur)))
		if !g.st.Streak {
			t.Fatal("streak must continue")
		}
	})
	t.Run("testNoEventWhenAlreadyMoving", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0), upos("00:02:00", lat, 0)}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, true, dq[0])
		cur := upos("00:03:00", lat, lonDelta(600, lat))
		wantEvents(t, g.updateMotion(cur, snapOf(cur)))
		if !g.st.Streak {
			t.Fatal("streak")
		}
	})
	t.Run("testMotionWithFastAverageSpeed", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0)}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, false, dq[0])
		cur := upos("00:10:00", lat, lonDelta(1200, lat))
		wantEvents(t, g.updateMotion(cur, snapOf(cur)), contracts.EventDeviceMoving)
		if !g.st.Streak {
			t.Fatal("streak")
		}
	})
	t.Run("testGapSplitsTrip", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0)}
		g := motionState(motionCfg(500, min5, time.Hour, false), dq, true, dq[0])
		cur := upos("02:00:00", lat, lonDelta(13000, lat))
		cur.Distance = 13000
		evs := g.updateMotion(cur, snapOf(cur))
		wantEvents(t, evs, contracts.EventDeviceStopped, contracts.EventDeviceMoving, contracts.EventDeviceStopped)
		if g.st.Streak {
			t.Fatal("streak must end")
		}
		if evs[0].At.ID != dq[0].ID || evs[1].At.ID != dq[0].ID || evs[2].At.ID != cur.ID {
			t.Fatalf("gap events attribution: %+v", evs)
		}
	})
	t.Run("testGapSplitsTripWhileStopped", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0)}
		g := motionState(motionCfg(500, min5, time.Hour, false), dq, false, dq[0])
		cur := upos("02:00:00", lat, lonDelta(13000, lat))
		cur.Distance = 13000
		wantEvents(t, g.updateMotion(cur, snapOf(cur)), contracts.EventDeviceMoving, contracts.EventDeviceStopped)
		if g.st.Streak {
			t.Fatal("streak must be false")
		}
	})
	t.Run("testGapBelowDistanceDoesNotSplitTrip", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0)}
		g := motionState(motionCfg(500, min5, time.Hour, false), dq, true, dq[0])
		cur := upos("02:00:00", lat, lonDelta(100, lat))
		cur.Distance = 100
		wantEvents(t, g.updateMotion(cur, snapOf(cur)), contracts.EventDeviceStopped)
		if g.st.Streak {
			t.Fatal("streak must end")
		}
	})
	t.Run("testTripStartBacktrack", func(t *testing.T) {
		stop := upos("00:00:00", lat, 0)
		departure := upos("00:02:00", lat, 0)
		dq := []contracts.Position{stop, upos("00:01:00", lat, 0), departure,
			upos("00:03:00", lat, lonDelta(120, lat)), upos("00:04:00", lat, lonDelta(300, lat))}
		g := motionState(motionCfg(500, min5, noStopGap, false), dq, false, stop)
		cur := upos("00:05:00", lat, lonDelta(600, lat))
		evs := g.updateMotion(cur, snapOf(cur))
		wantEvents(t, evs, contracts.EventDeviceMoving)
		if !g.st.Streak || !evs[0].At.Fix.Equal(departure.FixTime) || evs[0].At.ID != departure.ID {
			t.Fatalf("trip start must backtrack to the departure: %+v", evs[0].At)
		}
	})
	t.Run("testEventsAreChronological", func(t *testing.T) {
		in := []contracts.Position{
			upos("00:00:00", lat, lonDelta(0, lat)), upos("00:01:00", lat, lonDelta(0, lat)),
			upos("00:02:00", lat, lonDelta(0, lat)), upos("00:03:00", lat, lonDelta(100, lat)),
			upos("00:04:00", lat, lonDelta(220, lat)), upos("00:05:00", lat, lonDelta(0, lat)),
			upos("00:06:00", lat, lonDelta(60, lat)), upos("00:07:00", lat, lonDelta(320, lat))}
		g := NewSegmenter(motionCfg(200, 3*time.Minute, time.Hour, false), testDev)
		var evs []motionEvent
		g.trace = &evs
		for _, p := range in {
			if !g.Push(p) {
				t.Fatalf("position %d rejected", p.ID)
			}
		}
		wantEvents(t, evs, contracts.EventDeviceMoving, contracts.EventDeviceStopped, contracts.EventDeviceMoving)
		if !evs[0].At.Fix.Equal(in[2].FixTime) || !evs[1].At.Fix.Equal(in[6].FixTime) || !evs[2].At.Fix.Equal(in[7].FixTime) {
			t.Fatalf("event times: %v %v %v", evs[0].At.Fix, evs[1].At.Fix, evs[2].At.Fix)
		}
	})
	t.Run("testMotionDetectedWithIgnition", func(t *testing.T) {
		dq := []contracts.Position{upos("00:00:00", lat, 0)}
		g := motionState(motionCfg(500, min5, noStopGap, true), dq, false, dq[0])
		cur := upos("00:01:00", lat, 0)
		cur.Attributes["ignition"] = true
		evs := g.updateMotion(cur, snapOf(cur))
		wantEvents(t, evs, contracts.EventDeviceMoving)
		if !g.st.Streak || !evs[0].At.Fix.Equal(cur.FixTime) {
			t.Fatalf("ignition moving at current position: %+v", evs[0].At)
		}
	})
}

// rpos mirrors ReportUtilsTest.position(id, time, speed, totalDistance).
func rpos(id int64, hms string, speed, total float64) contracts.Position {
	return contracts.Position{ID: id, DeviceID: testDev, FixTime: at2017(hms), Valid: true, Speed: speed, TotalDistance: total,
		Attributes: map[string]any{"motion": speed > 0}}
}

// mockDevice mirrors ReportUtilsTest.mockDevice (legacy keys, seconds).
func mockDevice(minTripDistance float64, minTripDuration, minParking, minNoData int, useIgnition bool) Config {
	c := legacyCfg()
	c.MinimalTripDistance = minTripDistance
	c.MinimalTripDuration = time.Duration(minTripDuration) * time.Second
	c.MinimalParkingDuration = time.Duration(minParking) * time.Second
	c.MinimalNoDataDuration = time.Duration(minNoData) * time.Second
	c.UseIgnition = useIgnition
	return c
}

func simpleData() []contracts.Position {
	return []contracts.Position{rpos(1, "00:00:00", 0, 0), rpos(2, "00:01:00", 0, 0), rpos(3, "00:02:00", 10, 0),
		rpos(4, "00:03:00", 10, 1000), rpos(5, "00:04:00", 10, 2000), rpos(6, "00:05:00", 0, 3000),
		rpos(7, "00:15:00", 0, 3000), rpos(8, "00:25:00", 0, 3000)}
}

func fluctuationData() []contracts.Position {
	return []contracts.Position{rpos(1, "00:00:00", 0, 0), rpos(2, "00:01:00", 0, 0), rpos(3, "00:02:00", 10, 0),
		rpos(4, "00:03:00", 10, 1000), rpos(5, "00:04:00", 10, 2000), rpos(6, "00:05:00", 10, 3000),
		rpos(7, "00:06:00", 10, 4000), rpos(8, "00:07:00", 0, 5000), rpos(9, "00:08:00", 10, 6000),
		rpos(10, "00:09:00", 0, 7000), rpos(11, "00:19:00", 0, 7000), rpos(12, "00:29:00", 0, 7000)}
}

func gapData() []contracts.Position {
	return []contracts.Position{rpos(1, "00:00:00", 7, 100), rpos(2, "00:01:00", 7, 300), rpos(3, "00:02:00", 5, 500),
		rpos(4, "00:03:00", 5, 600), rpos(5, "00:04:00", 3, 700), rpos(6, "00:23:00", 2, 700),
		rpos(7, "00:24:00", 5, 800), rpos(8, "00:25:00", 5, 900)}
}

func wantTrip(t *testing.T, tr contracts.Trip, start, end string, dur int64, avg, max, dist float64) {
	t.Helper()
	if !tr.StartTime.Equal(at2017(start)) || !tr.EndTime.Equal(at2017(end)) || tr.Duration != dur ||
		math.Abs(tr.AverageSpeed-avg) > 0.01 || math.Abs(tr.MaxSpeed-max) > 0.01 || math.Abs(tr.Distance-dist) > 0.01 {
		t.Fatalf("trip: got %s-%s dur=%d avg=%.3f max=%.2f dist=%.1f, want %s-%s dur=%d avg=%.3f max=%.2f dist=%.1f",
			tr.StartTime.Format("15:04:05"), tr.EndTime.Format("15:04:05"), tr.Duration, tr.AverageSpeed, tr.MaxSpeed, tr.Distance,
			start, end, dur, avg, max, dist)
	}
}

func wantStop(t *testing.T, s contracts.Stop, start, end string, dur int64) {
	t.Helper()
	if !s.StartTime.Equal(at2017(start)) || !s.EndTime.Equal(at2017(end)) || s.Duration != dur {
		t.Fatalf("stop: got %s-%s dur=%d, want %s-%s dur=%d", s.StartTime.Format("15:04:05"), s.EndTime.Format("15:04:05"),
			s.Duration, start, end, dur)
	}
}

func TestUpstreamReportUtils(t *testing.T) {
	const kn32 = 3000.0 / 180 // 32.4 kn
	t.Run("testDetectTripsSimple", func(t *testing.T) {
		trips, _ := Segment(simpleData(), mockDevice(500, 300, 180, 900, false))
		wantTrip(t, trips[0], "00:02:00", "00:05:00", 180, kn32, 10, 3000)
	})
	t.Run("testDetectStopsSimple", func(t *testing.T) {
		_, stops := Segment(simpleData(), mockDevice(500, 300, 180, 900, false))
		wantStop(t, stops[0], "00:00:00", "00:02:00", 120)
		wantStop(t, stops[1], "00:05:00", "00:25:00", 1200)
	})
	withIgnition := func() []contracts.Position {
		ps := simpleData()
		ps[5].Attributes["ignition"] = false
		return ps
	}
	t.Run("testDetectTripsSimpleWithIgnition", func(t *testing.T) {
		trips, _ := Segment(withIgnition(), mockDevice(500, 300, 180, 900, true))
		wantTrip(t, trips[0], "00:02:00", "00:05:00", 180, kn32, 10, 3000)
	})
	t.Run("testDetectStopsSimpleWithIgnition", func(t *testing.T) {
		_, stops := Segment(withIgnition(), mockDevice(500, 300, 180, 900, true))
		wantStop(t, stops[0], "00:00:00", "00:02:00", 120)
		wantStop(t, stops[1], "00:05:00", "00:25:00", 1200)
	})
	t.Run("testDetectTripsWithFluctuation", func(t *testing.T) {
		trips, _ := Segment(fluctuationData(), mockDevice(500, 300, 180, 900, false))
		wantTrip(t, trips[0], "00:02:00", "00:09:00", 420, 7000.0/420, 10, 7000)
	})
	t.Run("testDetectStopsWithFluctuation", func(t *testing.T) {
		_, stops := Segment(fluctuationData(), mockDevice(500, 300, 180, 900, false))
		wantStop(t, stops[0], "00:00:00", "00:02:00", 120)
		wantStop(t, stops[1], "00:09:00", "00:29:00", 1200)
	})
	t.Run("testDetectStopsOnly", func(t *testing.T) {
		ps := []contracts.Position{rpos(1, "00:00:00", 0, 0), rpos(2, "00:01:00", 0, 0), rpos(3, "00:02:00", 1, 0),
			rpos(4, "00:03:00", 0, 0), rpos(5, "00:04:00", 1, 0), rpos(6, "00:05:00", 0, 0)}
		_, stops := Segment(ps, mockDevice(500, 300, 200, 900, false))
		wantStop(t, stops[0], "00:00:00", "00:05:00", 300)
	})
	t.Run("testDetectStopsWithTripCut", func(t *testing.T) {
		ps := []contracts.Position{rpos(1, "00:00:00", 0, 0), rpos(2, "00:01:00", 0, 0), rpos(3, "00:02:00", 0, 0),
			rpos(4, "00:03:00", 0, 0), rpos(5, "00:04:00", 1, 0), rpos(6, "00:05:00", 2, 0)}
		_, stops := Segment(ps, mockDevice(500, 300, 200, 900, false))
		wantStop(t, stops[0], "00:00:00", "00:05:00", 300)
	})
	t.Run("testDetectStopsStartedFromTrip", func(t *testing.T) {
		ps := []contracts.Position{rpos(1, "00:00:00", 2, 0), rpos(2, "00:01:00", 1, 0), rpos(3, "00:02:00", 0, 0),
			rpos(4, "00:12:00", 0, 0), rpos(5, "00:22:00", 0, 0), rpos(6, "00:32:00", 0, 0)}
		_, stops := Segment(ps, mockDevice(500, 300, 200, 900, false))
		wantStop(t, stops[0], "00:02:00", "00:32:00", 1800)
	})
	t.Run("testDetectStopsMoving", func(t *testing.T) {
		// upstream mocks getObjects (unused) so its stream is empty; with the
		// data itself the device never stops either.
		ps := []contracts.Position{rpos(1, "00:00:00", 5, 0), rpos(2, "00:01:00", 5, 0), rpos(3, "00:02:00", 3, 0),
			rpos(4, "00:03:00", 5, 0), rpos(5, "00:04:00", 5, 0), rpos(6, "00:05:00", 5, 0)}
		if _, stops := Segment(ps, mockDevice(500, 300, 200, 900, false)); len(stops) != 0 {
			t.Fatalf("stops: %v", stopSpans(stops))
		}
		if _, stops := Segment(nil, mockDevice(500, 300, 200, 900, false)); len(stops) != 0 {
			t.Fatal("empty stream")
		}
	})
	t.Run("testDetectTripByGap", func(t *testing.T) {
		trips, _ := Segment(gapData(), mockDevice(500, 200, 200, 900, false))
		wantTrip(t, trips[0], "00:00:00", "00:04:00", 240, 2.5, 7, 600)
	})
	t.Run("testDetectStopByGap", func(t *testing.T) {
		_, stops := Segment(gapData(), mockDevice(500, 200, 200, 900, false))
		wantStop(t, stops[0], "00:04:00", "00:25:00", 1260)
	})
	t.Run("testDetectTripsWithNewLogicIgnition", func(t *testing.T) {
		ps := []contracts.Position{rpos(1, "00:00:00", 0, 0), rpos(2, "00:01:00", 0, 0), rpos(3, "00:02:00", 0, 0)}
		ps[0].Attributes["ignition"], ps[1].Attributes["ignition"], ps[2].Attributes["ignition"] = true, true, false
		cfg := defaultCfg() // new logic
		cfg.MinimalTripDistance, cfg.MinimalTripDuration, cfg.MinimalParkingDuration = 500, 300*time.Second, 180*time.Second
		cfg.MinimalNoDataDuration, cfg.UseIgnition = 900*time.Second, true
		trips, _ := Segment(ps, cfg)
		if len(trips) == 0 {
			t.Fatal("no trip")
		}
		if !trips[0].StartTime.Equal(at2017("00:00:00")) || !trips[0].EndTime.Equal(at2017("00:02:00")) || trips[0].Duration != 120 {
			t.Fatalf("trip: %+v", trips[0])
		}
	})
	t.Run("testCalculateDistance", func(t *testing.T) {
		g := NewSegmenter(defaultCfg(), testDev)
		a, b := snap{Total: 500}, snap{Total: 700}
		if d := g.build(true, a, b, acc{}, false).Distance; d != 200 {
			t.Fatalf("totalDistance: %v", d)
		}
		a.Odometer, b.Odometer = 50000, 51000
		if d := g.build(true, a, b, acc{}, false).Distance; d != 1000 {
			t.Fatalf("odometer: %v", d)
		}
	})
	t.Run("testCalculateSpentFuel", func(t *testing.T) {
		g := NewSegmenter(defaultCfg(), testDev)
		f := func(v float64) *float64 { return &v }
		if v := g.build(true, snap{}, snap{}, acc{}, false).SpentFuel; v != 0 {
			t.Fatalf("no fuel data: %v", v)
		}
		if v := g.build(true, snap{Fuel: f(0.7)}, snap{Fuel: f(0.5)}, acc{}, false).SpentFuel; math.Abs(v-0.2) > 0.01 {
			t.Fatalf("fuel: %v", v)
		}
		if v := g.build(true, snap{FuelUsed: f(10)}, snap{FuelUsed: f(15)}, acc{}, false).SpentFuel; math.Abs(v-5) > 0.01 {
			t.Fatalf("fuelUsed: %v", v)
		}
		cap100 := defaultCfg()
		cap100.FuelCapacity = 100
		g = NewSegmenter(cap100, testDev)
		if v := g.build(true, snap{FuelLevel: f(80)}, snap{FuelLevel: f(60)}, acc{}, false).SpentFuel; math.Abs(v-20) > 0.01 {
			t.Fatalf("fuelLevel: %v", v)
		}
		// testCalculateSpentFuelExcludesFillingsAndDrains is a documented gap
		// (fuel events are not read by trips).
	})
}

// New logic on the shared day fixture: trip starts are attributed to the
// last position before departure (backtrack), trip ends and stop starts to
// the position where the device stayed within minDistance for minDuration.
func TestNewLogicFixtureDay(t *testing.T) {
	b := fixtureDay(testDev)
	trips, stops := Segment(b.ps, defaultCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{9, 33}, {44, 73}})
	wantSpans(t, "stops", stopSpans(stops), []span{{0, 9}, {33, 44}, {73, 89}})
	if trips[0].MaxSpeed != 10 || trips[1].MaxSpeed != 25 {
		t.Fatalf("event maxSpeed: %v %v", trips[0].MaxSpeed, trips[1].MaxSpeed)
	}
	if trips[0].Distance != 12000 || trips[0].Duration != 24*60 {
		t.Fatalf("trip 1 aggregates: %+v", trips[0])
	}
	// ignition on 10..41: engine 9 of 11 min in the second stop → idle;
	// the last stop (engine off from 70) is parking
	if stops[1].EngineHours != 9*60 || !stops[1].Idle || stops[2].Idle {
		t.Fatalf("stops: %+v / %+v", stops[1], stops[2])
	}
	if trips[1].DriverUniqueID != "D1" {
		t.Fatalf("driver from the start position: %q", trips[1].DriverUniqueID)
	}
	if trips[1].Open || !stops[2].Open || trips[0].Open {
		t.Fatal("open flags")
	}
	if trips[0].StartAddress != nil {
		t.Fatalf("trip 1 starts before the addressed position: %+v", trips[0].StartAddress)
	}
}

// Ported attribution difference: the same input under both logics.
func TestNewVersusLegacyAttribution(t *testing.T) {
	b := fixtureDay(testDev)
	lt, _ := Segment(b.ps, legacyCfg())
	nt, _ := Segment(b.ps, defaultCfg())
	if mins(lt[0].StartTime) != 10 || mins(nt[0].StartTime) != 9 {
		t.Fatalf("legacy starts at the first moving position, new logic backtracks: %d vs %d",
			mins(lt[0].StartTime), mins(nt[0].StartTime))
	}
	if mins(lt[0].EndTime) != 30 || mins(nt[0].EndTime) != 33 {
		t.Fatalf("legacy ends at the stop flip, new logic at stop detection: %d vs %d", mins(lt[0].EndTime), mins(nt[0].EndTime))
	}
}

// Same-fix positions replace the deque tail (CacheManager.appendPosition)
// and the deque stays bounded by the minDuration window plus one position.
func TestNewLogicDequeBounded(t *testing.T) {
	b := newBuilder(testDev)
	b.span(0, 120, 0, 0, nil)
	g := NewSegmenter(defaultCfg(), testDev)
	for _, p := range b.ps {
		g.Push(p)
	}
	if n := len(g.State().Deque); n != 4 { // minutes 116..119 with a 3 min window
		t.Fatalf("deque size %d", n)
	}
	dup := b.ps[len(b.ps)-1]
	dup.ID += 1000 // same fix time, later id
	g.Push(dup)
	dq := g.State().Deque
	if len(dq) != 4 || dq[len(dq)-1].ID != dup.ID {
		t.Fatalf("same fix must replace the tail: %+v", dq)
	}
}

// Streaming with a JSON round trip of the state equals the pure function,
// and shuffled/duplicated input is deterministic (new logic).
func TestNewLogicStateRoundTripAndDeterminism(t *testing.T) {
	b := fixtureDay(testDev)
	want := segmentAll(b.ps, defaultCfg())
	var st State
	var got []segment
	for _, p := range b.ps {
		g := Restore(defaultCfg(), testDev, st)
		if !g.Push(p) {
			t.Fatalf("position %d rejected", p.ID)
		}
		got = append(got, g.Drain()...)
		raw, err := json.Marshal(g.State())
		if err != nil {
			t.Fatal(err)
		}
		st = State{}
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
	}
	if o := Restore(defaultCfg(), testDev, st).Open(); o != nil {
		got = append(got, *o)
	}
	if len(got) != len(want) {
		t.Fatalf("segments: got %d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].fingerprint() != want[i].fingerprint() {
			t.Fatalf("segment %d differs:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
	in := append([]contracts.Position{}, b.ps...)
	in = append(in, b.ps[3], b.ps[40], b.ps[len(b.ps)-1])
	r := rand.New(rand.NewPCG(9, 3))
	r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
	wt, ws := Segment(b.ps, defaultCfg())
	gt, gs := Segment(in, defaultCfg())
	if !reflect.DeepEqual(gt, wt) || !reflect.DeepEqual(gs, ws) {
		t.Fatal("new logic output depends on input order/duplicates")
	}
}

// Restoring any closed segment's checkpoint and replaying the stream
// reproduces exactly the segments starting at the checkpoint anchor (the
// late-data recompute contract of Service.planRebuildNew).
func TestNewLogicCheckpointResume(t *testing.T) {
	b := fixtureDay(testDev)
	// add a gap split so multi-event checkpoints are covered
	b.span(100, 110, 10, 600, nil).at(200, 10, 20000, nil).span(201, 215, 10, 600, nil).span(215, 230, 0, 0, nil)
	all := segmentAll(b.ps, defaultCfg())
	n := 0
	for _, seg := range all {
		if seg.Open {
			continue
		}
		if seg.Ckpt == nil || seg.Ckpt.anchor() == nil {
			t.Fatalf("closed segment without checkpoint: %+v", seg)
		}
		g := Restore(defaultCfg(), testDev, seg.Ckpt.clone())
		for _, p := range b.ps {
			g.Push(p) // positions up to the checkpoint are rejected
		}
		got := g.Drain()
		if o := g.Open(); o != nil {
			got = append(got, *o)
		}
		anchor := seg.Ckpt.anchor().Fix
		var want []segment
		for _, w := range all {
			if !w.Start.Fix.Before(anchor) {
				want = append(want, w)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("resume after %s %v: got %d segments want %d", seg.Kind, seg.End.Fix, len(got), len(want))
		}
		for i := range want {
			if got[i].fingerprint() != want[i].fingerprint() {
				t.Fatalf("resume after %s %v: segment %d differs", seg.Kind, seg.End.Fix, i)
			}
		}
		n++
	}
	if n < 6 {
		t.Fatalf("only %d checkpoints exercised", n)
	}
	// the gap produced a zero-length stop at the last position before it
	found := false
	for _, s := range all {
		if s.Kind == kindStop && s.Duration == 0 && !s.Open {
			found = true
		}
	}
	if !found {
		t.Fatal("stop-gap split must yield upstream's zero-length stop at the gap start")
	}
	_ = uuid.Nil
}

func TestNewLogicConfigOverrides(t *testing.T) {
	cfg := defaultCfg()
	if cfg.Legacy || cfg.MinDistance != 200 || cfg.MinDuration != 180*time.Second || cfg.StopGap != time.Hour {
		t.Fatalf("upstream defaults: %+v", cfg)
	}
	cfg = cfg.WithAttributes(map[string]any{AttrMinDistance: "350", AttrMinDuration: 60, AttrStopGap: 600.0})
	if cfg.MinDistance != 350 || cfg.MinDuration != time.Minute || cfg.StopGap != 10*time.Minute {
		t.Fatalf("overrides: %+v", cfg)
	}
	bad := cfg
	bad.MinDuration = 0
	if bad.Validate() == nil {
		t.Fatal("zero minDuration accepted for the new logic")
	}
	bad.Legacy = true
	if bad.Validate() != nil {
		t.Fatal("minDuration is irrelevant for the legacy logic")
	}
}
