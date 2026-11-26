package geofences

import (
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
)

// Segment-crossing fixtures (upstream GeofenceEventHandler segmentCrossingEnabled
// branch, Traccar v6.17.0 @45ae7321fe56688ca26f2f5b62e6dbb7a4737562).

func crossingHarness(t *testing.T, enabled bool) *harness {
	t.Helper()
	h := newHarness(t)
	h.svc = NewService(Deps{DB: h.db.DB, Access: h.acc, Devices: h.devs, Directory: h.devs.Directory(), Calendars: h.cal,
		Events: h.events, Hysteresis: 20, SegmentCrossing: enabled, MaxRange: 31 * 24 * time.Hour})
	return h
}

// crossOnce feeds two positions (a, b) and returns the result of the second.
func (h *harness) crossOnce(t *testing.T, dev uuid.UUID, idBase int64, at time.Time, a, b [2]float64) Result {
	t.Helper()
	if res := h.process(t, pos(h.ta, dev, idBase, at, a[0], a[1])); len(res.Crossed) != 0 {
		t.Fatalf("first position must not cross: %+v", res)
	}
	return h.process(t, pos(h.ta, dev, idBase+1, at.Add(time.Minute), b[0], b[1]))
}

func TestConsumerSegmentCrossingShapes(t *testing.T) {
	h := crossingHarness(t, true)
	cases := []struct {
		name string
		area string
		a, b [2]float64
	}{
		// polyline along lat 55.75 with 25 m buffer: both ends ~1.1 km away
		{"polyline", "LINESTRING (55.75 37.60, 55.75 37.64)", [2]float64{55.76, 37.62}, [2]float64{55.74, 37.62}},
		// polygon ~220 m tall: both ends outside, segment passes through
		{"polygon", "POLYGON ((55.750 37.618, 55.750 37.622, 55.752 37.622, 55.752 37.618))", [2]float64{55.749, 37.62}, [2]float64{55.753, 37.62}},
		// circle r=100 m: segment through the centre, ends ~630 m away (distanceToLine <= radius)
		{"circle", "CIRCLE (55.75414 37.6204, 100)", [2]float64{cLat, 37.610}, [2]float64{cLat, 37.630}},
	}
	for i, c := range cases {
		dev := h.device(t, h.ta, nil)
		g := h.geofence(t, h.ta, Input{Name: Some(c.name), Area: Some(c.area)})
		h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
		h.events.reset()
		res := h.crossOnce(t, dev, int64(100*(i+1)), t0, c.a, c.b)
		if len(res.Crossed) != 1 || res.Crossed[0] != g.ID || len(res.Entered)+len(res.Exited) != 0 {
			t.Fatalf("%s: %+v", c.name, res)
		}
		evs := h.events.events
		if len(evs) != 1 || evs[0].Type != contracts.EventGeofenceCrossed || *evs[0].GeofenceID != g.ID ||
			evs[0].Key != "geofenceCrossed:"+dev.String()+":"+g.ID.String()+":"+itoa(int64(100*(i+1)+1)) ||
			evs[0].Attributes["previousPositionId"] != int64(100*(i+1)) {
			t.Fatalf("%s events: %+v", c.name, evs)
		}
		// continuing away from the shape (segment b→b+(b-a)/2) produces nothing
		next := [2]float64{c.b[0] + (c.b[0]-c.a[0])/2, c.b[1] + (c.b[1]-c.a[1])/2}
		far := h.process(t, pos(h.ta, dev, int64(100*(i+1)+2), t0.Add(2*time.Minute), next[0], next[1]))
		if len(far.Crossed) != 0 {
			t.Fatalf("%s: far segment crossed: %+v", c.name, far)
		}
	}
	// polyline: a segment within the buffer but not touching the line itself is
	// containment, not a crossing; a segment parallel outside the buffer is nothing.
	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some("LINESTRING (55.75 37.60, 55.75 37.64)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	res := h.crossOnce(t, dev, 900, t0, [2]float64{55.751, 37.61}, [2]float64{55.751, 37.63})
	if len(res.Crossed) != 0 {
		t.Fatalf("parallel segment crossed: %+v", res)
	}
}

func TestConsumerSegmentCrossingInsideEndsAndIdempotency(t *testing.T) {
	h := crossingHarness(t, true)
	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)")})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	stream := []contracts.PositionCreated{
		pos(h.ta, dev, 1, t0, cLat, 37.610),                    // outside west
		pos(h.ta, dev, 2, t0.Add(time.Minute), cLat, cLon),     // inside → enter, not crossed
		pos(h.ta, dev, 3, t0.Add(2*time.Minute), cLat, 37.630), // outside east → exit, not crossed
		pos(h.ta, dev, 4, t0.Add(3*time.Minute), cLat, 37.610), // straight through → crossed
	}
	want := [][]string{{}, {"enter"}, {"exit"}, {"cross"}}
	for i, pc := range stream {
		res := h.process(t, pc)
		var got []string
		if len(res.Entered) > 0 {
			got = append(got, "enter")
		}
		if len(res.Exited) > 0 {
			got = append(got, "exit")
		}
		if len(res.Crossed) > 0 {
			got = append(got, "cross")
		}
		if len(got) != len(want[i]) || (len(got) > 0 && got[0] != want[i][0]) {
			t.Fatalf("step %d: got %v want %v (%+v)", i+1, got, want[i], res)
		}
	}
	types := h.events.types()
	if len(types) != 3 || types[2] != contracts.EventGeofenceCrossed {
		t.Fatalf("events: %v", types)
	}
	// duplicate and full replay emit nothing new
	if res := h.process(t, stream[3]); res.Skipped != "duplicate" || len(res.Crossed) != 0 {
		t.Fatalf("duplicate: %+v", res)
	}
	for _, pc := range stream {
		if res := h.process(t, pc); res.Skipped == "" || len(res.Crossed) != 0 {
			t.Fatalf("replay: %+v", res)
		}
	}
	// late position whose segment would cross is ignored
	if res := h.process(t, pos(h.ta, dev, 0, t0.Add(-time.Minute), cLat, 37.630)); res.Skipped != "late" {
		t.Fatalf("late: %+v", res)
	}
	if n := len(h.events.types()); n != 3 {
		t.Fatalf("after replay: %v", h.events.types())
	}
	// invalid positions never become the segment start
	inv := pos(h.ta, dev, 5, t0.Add(4*time.Minute), cLat, 37.630)
	inv.Position.Valid = false
	h.process(t, inv)
	if res := h.process(t, pos(h.ta, dev, 6, t0.Add(5*time.Minute), cLat+0.01, 37.610)); len(res.Crossed) != 0 {
		t.Fatalf("segment from last valid position (37.610) northwards must not cross: %+v", res)
	}
}

func TestConsumerSegmentCrossingConfigCalendarAltitude(t *testing.T) {
	h := crossingHarness(t, false) // upstream default: disabled
	line := "LINESTRING (55.75 37.60, 55.75 37.64)"
	a, b := [2]float64{55.76, 37.62}, [2]float64{55.74, 37.62}

	dev := h.device(t, h.ta, nil)
	g := h.geofence(t, h.ta, Input{Area: Some(line)})
	h.link(t, h.ta, auth.ObjDevice, dev, g.ID)
	if res := h.crossOnce(t, dev, 10, t0, a, b); len(res.Crossed) != 0 || len(h.events.types()) != 0 {
		t.Fatalf("disabled by default: %+v", res)
	}

	// per-geofence opt-in
	dev2 := h.device(t, h.ta, nil)
	g2 := h.geofence(t, h.ta, Input{Area: Some(line), Attributes: Some(map[string]any{"segmentCrossing": true})})
	h.link(t, h.ta, auth.ObjDevice, dev2, g2.ID)
	if res := h.crossOnce(t, dev2, 20, t0, a, b); len(res.Crossed) != 1 || res.Crossed[0] != g2.ID {
		t.Fatalf("attribute opt-in: %+v", res)
	}

	// calendar inactive → no event
	cal := uuid.New()
	h.cal.windows[cal] = [2]time.Time{t0.Add(time.Hour), t0.Add(2 * time.Hour)}
	dev3 := h.device(t, h.ta, nil)
	g3 := h.geofence(t, h.ta, Input{Area: Some(line), CalendarID: Some(cal), Attributes: Some(map[string]any{"segmentCrossing": true})})
	h.link(t, h.ta, auth.ObjDevice, dev3, g3.ID)
	h.events.reset()
	if res := h.crossOnce(t, dev3, 30, t0, a, b); len(res.Crossed) != 0 || len(h.events.types()) != 0 {
		t.Fatalf("inactive calendar: %+v", res)
	}
	// active calendar window → event
	if res := h.process(t, pos(h.ta, dev3, 32, t0.Add(90*time.Minute), a[0], a[1])); len(res.Crossed) != 1 {
		t.Fatalf("active calendar: %+v", res)
	}

	// floor: both ends below floor → no crossing (upstream Geofence#containsSegment)
	dev4 := h.device(t, h.ta, nil)
	g4 := h.geofence(t, h.ta, Input{Area: Some(line), Attributes: Some(map[string]any{"segmentCrossing": true, "floor": 100.0})})
	h.link(t, h.ta, auth.ObjDevice, dev4, g4.ID)
	p1 := pos(h.ta, dev4, 40, t0, a[0], a[1])
	p1.Position.Altitude = 10
	p2 := pos(h.ta, dev4, 41, t0.Add(time.Minute), b[0], b[1])
	p2.Position.Altitude = 20
	h.process(t, p1)
	if res := h.process(t, p2); len(res.Crossed) != 0 {
		t.Fatalf("below floor: %+v", res)
	}
	p3 := pos(h.ta, dev4, 42, t0.Add(2*time.Minute), a[0], a[1])
	p3.Position.Altitude = 150
	if res := h.process(t, p3); len(res.Crossed) != 1 {
		t.Fatalf("one end above floor: %+v", res)
	}

	// unassigned geofences never cross
	dev5 := h.device(t, h.ta, nil)
	if res := h.crossOnce(t, dev5, 50, t0, a, b); len(res.Crossed) != 0 {
		t.Fatalf("unassigned: %+v", res)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
