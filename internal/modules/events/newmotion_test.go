package events

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"trackcore/internal/core/contracts"
)

// Ported from Traccar v6.17.0 (Apache-2.0)
// src/test/java/org/traccar/session/state/NewMotionProcessorTest.java
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562. Each upstream case is
// reproduced with the same inputs and assertions; the upstream
// Long.MAX_VALUE stop gap is noGap.

const noGap = time.Duration(math.MaxInt64)

var nmID int64

func nmPos(ts string, lat, lon float64) contracts.Position {
	tm, err := time.Parse("2006-01-02 15:04:05", ts)
	if err != nil {
		panic(err)
	}
	nmID++
	return contracts.Position{ID: nmID, TenantID: tenX, DeviceID: devX, FixTime: tm, ServerTime: tm,
		Latitude: lat, Longitude: lon, Attributes: map[string]any{}}
}

func nmState(deque []contracts.Position, streak bool, event contracts.Position) *newMotionState {
	st := &newMotionState{Streak: streak}
	for _, p := range deque {
		st.Positions = append(st.Positions, snapOf(p))
	}
	st.setEvent(snapOf(event))
	return st
}

func nmCfg(minDistance float64, minDuration, stopGap time.Duration, ignition bool) newMotionConfig {
	return newMotionConfig{MinDistance: minDistance, MinDuration: minDuration, StopGap: stopGap, UseIgnition: ignition}
}

func TestNewMotionUpstreamMotionDetected(t *testing.T) {
	d600 := longitudeDelta(600, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0), nmPos("2017-01-01 00:02:00", 0, 0), nmPos("2017-01-01 00:04:00", 0, 0)}
	st := nmState(dq, false, dq[0])
	evs := processNewMotion(st, nmPos("2017-01-01 00:05:00", 0, d600), nmCfg(500, 5*time.Minute, noGap, false))
	if !st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceMoving {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamStopDetected(t *testing.T) {
	d100 := longitudeDelta(100, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0), nmPos("2017-01-01 00:02:00", 0, d100), nmPos("2017-01-01 00:04:00", 0, d100)}
	st := nmState(dq, true, dq[0])
	cur := nmPos("2017-01-01 00:06:00", 0, d100)
	evs := processNewMotion(st, cur, nmCfg(500, 5*time.Minute, noGap, false))
	if st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceStopped {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
	// the stop is attributed to the current position (upstream addEvent(position))
	if *evs[0].PositionID != cur.ID || !evs[0].EventTime.Equal(cur.FixTime) {
		t.Fatalf("stop attribution: %+v", evs[0])
	}
}

func TestNewMotionUpstreamNoStopBeforeDuration(t *testing.T) {
	d100 := longitudeDelta(100, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0), nmPos("2017-01-01 00:01:00", 0, d100)}
	st := nmState(dq, true, dq[0])
	evs := processNewMotion(st, nmPos("2017-01-01 00:02:00", 0, d100), nmCfg(500, 5*time.Minute, noGap, false))
	if len(evs) != 0 || !st.Streak {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamNoEventWhenAlreadyMoving(t *testing.T) {
	d600 := longitudeDelta(600, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0), nmPos("2017-01-01 00:02:00", 0, 0)}
	st := nmState(dq, true, dq[0])
	evs := processNewMotion(st, nmPos("2017-01-01 00:03:00", 0, d600), nmCfg(500, 5*time.Minute, noGap, false))
	if len(evs) != 0 || !st.Streak {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamMotionWithFastAverageSpeed(t *testing.T) {
	d1200 := longitudeDelta(1200, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0)}
	st := nmState(dq, false, dq[0])
	evs := processNewMotion(st, nmPos("2017-01-01 00:10:00", 0, d1200), nmCfg(500, 5*time.Minute, noGap, false))
	if !st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceMoving {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamGapSplitsTrip(t *testing.T) {
	d13000 := longitudeDelta(13000, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0)}
	st := nmState(dq, true, dq[0])
	cur := nmPos("2017-01-01 02:00:00", 0, d13000)
	cur.Attributes["distance"] = 13000.0
	evs := processNewMotion(st, cur, nmCfg(500, 5*time.Minute, time.Hour, false))
	want := []string{contracts.EventDeviceStopped, contracts.EventDeviceMoving, contracts.EventDeviceStopped}
	if st.Streak || len(evs) != 3 || types(evs)[0] != want[0] || types(evs)[1] != want[1] || types(evs)[2] != want[2] {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
	// stopped+moving at the last position before the gap, stopped at the current one
	if *evs[0].PositionID != dq[0].ID || *evs[1].PositionID != dq[0].ID || *evs[2].PositionID != cur.ID {
		t.Fatalf("gap attribution: %v %v %v", *evs[0].PositionID, *evs[1].PositionID, *evs[2].PositionID)
	}
	if evs[0].Key == evs[1].Key {
		t.Fatal("stopped and moving at the same position need distinct dedupe keys")
	}
}

func TestNewMotionUpstreamGapSplitsTripWhileStopped(t *testing.T) {
	d13000 := longitudeDelta(13000, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0)}
	st := nmState(dq, false, dq[0])
	cur := nmPos("2017-01-01 02:00:00", 0, d13000)
	cur.Distance = 13000 // the Position.Distance field is upstream KEY_DISTANCE
	evs := processNewMotion(st, cur, nmCfg(500, 5*time.Minute, time.Hour, false))
	if st.Streak || len(evs) != 2 || evs[0].Type != contracts.EventDeviceMoving || evs[1].Type != contracts.EventDeviceStopped {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamGapBelowDistanceDoesNotSplitTrip(t *testing.T) {
	d100 := longitudeDelta(100, 0)
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0)}
	st := nmState(dq, true, dq[0])
	cur := nmPos("2017-01-01 02:00:00", 0, d100)
	cur.Distance = 100
	evs := processNewMotion(st, cur, nmCfg(500, 5*time.Minute, time.Hour, false))
	if st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceStopped {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
}

func TestNewMotionUpstreamTripStartBacktrack(t *testing.T) {
	stop := nmPos("2017-01-01 00:00:00", 0, 0)
	departure := nmPos("2017-01-01 00:02:00", 0, 0)
	dq := []contracts.Position{stop, nmPos("2017-01-01 00:01:00", 0, 0), departure,
		nmPos("2017-01-01 00:03:00", 0, longitudeDelta(120, 0)), nmPos("2017-01-01 00:04:00", 0, longitudeDelta(300, 0))}
	st := nmState(dq, false, stop)
	evs := processNewMotion(st, nmPos("2017-01-01 00:05:00", 0, longitudeDelta(600, 0)), nmCfg(500, 5*time.Minute, noGap, false))
	if !st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceMoving {
		t.Fatalf("streak=%v events=%v", st.Streak, types(evs))
	}
	if !evs[0].EventTime.Equal(departure.FixTime) || *evs[0].PositionID != departure.ID {
		t.Fatalf("trip start must backtrack to the departure: %+v", evs[0])
	}
	// the event position moves to the start (upstream addEvent → setEventPosition)
	if !st.EventTime.Equal(departure.FixTime) {
		t.Fatalf("event position: %v", st.EventTime)
	}
}

func TestNewMotionUpstreamEventsAreChronological(t *testing.T) {
	lon := func(m float64) float64 { return longitudeDelta(m, 0) }
	input := []contracts.Position{
		nmPos("2017-01-01 00:00:00", 0, lon(0)),
		nmPos("2017-01-01 00:01:00", 0, lon(0)),
		nmPos("2017-01-01 00:02:00", 0, lon(0)),
		nmPos("2017-01-01 00:03:00", 0, lon(100)),
		nmPos("2017-01-01 00:04:00", 0, lon(220)),
		nmPos("2017-01-01 00:05:00", 0, lon(0)),
		nmPos("2017-01-01 00:06:00", 0, lon(60)),
		nmPos("2017-01-01 00:07:00", 0, lon(320)),
	}
	st := &newMotionState{}
	st.setEvent(snapOf(input[0]))
	c := nmCfg(200, 3*time.Minute, time.Hour, false)
	var evs []contracts.NewEvent
	for _, p := range input {
		// updateNewMotion = processor + upstream deque append/prune (same loop as the upstream test)
		evs = append(evs, updateNewMotion(st, p, c)...)
	}
	if len(evs) != 3 {
		t.Fatalf("events: %v", types(evs))
	}
	checks := []struct {
		typ string
		at  int
	}{{contracts.EventDeviceMoving, 2}, {contracts.EventDeviceStopped, 6}, {contracts.EventDeviceMoving, 7}}
	for i, ch := range checks {
		if evs[i].Type != ch.typ || !evs[i].EventTime.Equal(input[ch.at].FixTime) || *evs[i].PositionID != input[ch.at].ID {
			t.Fatalf("event %d: %s at %v, want %s at %v", i, evs[i].Type, evs[i].EventTime, ch.typ, input[ch.at].FixTime)
		}
	}
}

func TestNewMotionUpstreamMotionDetectedWithIgnition(t *testing.T) {
	dq := []contracts.Position{nmPos("2017-01-01 00:00:00", 0, 0)}
	st := nmState(dq, false, dq[0])
	cur := nmPos("2017-01-01 00:01:00", 0, 0)
	cur.Attributes["ignition"] = true
	evs := processNewMotion(st, cur, nmCfg(500, 5*time.Minute, noGap, true))
	if !st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceMoving || !evs[0].EventTime.Equal(cur.FixTime) {
		t.Fatalf("streak=%v events=%+v", st.Streak, evs)
	}
	// unchanged ignition: no event; ignition off: stopped at that position
	again := nmPos("2017-01-01 00:02:00", 0, 0)
	again.Attributes["ignition"] = true
	if evs := processNewMotion(st, again, nmCfg(500, 5*time.Minute, noGap, true)); len(evs) != 0 {
		t.Fatalf("unchanged ignition: %v", types(evs))
	}
	off := nmPos("2017-01-01 00:03:00", 0, 0)
	off.Attributes["ignition"] = false
	evs = processNewMotion(st, off, nmCfg(500, 5*time.Minute, noGap, true))
	if st.Streak || len(evs) != 1 || evs[0].Type != contracts.EventDeviceStopped || *evs[0].PositionID != off.ID {
		t.Fatalf("ignition off: %+v", evs)
	}
}

// MotionEventHandler.handleNewLogic: without a stored event position the
// current position becomes it; an empty deque yields nothing (first position).
func TestNewMotionFirstPositionAndDequeMaintenance(t *testing.T) {
	st := &newMotionState{}
	c := nmCfg(200, 3*time.Minute, time.Hour, false)
	first := nmPos("2017-01-01 00:00:00", 0, 0)
	if evs := updateNewMotion(st, first, c); len(evs) != 0 || st.EventTime == nil || !st.EventTime.Equal(first.FixTime) {
		t.Fatalf("first position: %v %+v", types(evs), st)
	}
	if len(st.Positions) != 1 || st.Positions[0].ID != first.ID {
		t.Fatalf("deque after first: %+v", st.Positions)
	}
	// older fix rejected (CacheManager.appendPosition)
	older := nmPos("2016-12-31 23:59:00", 0, 0)
	appendMotionPosition(st, older, c.MinDuration)
	if len(st.Positions) != 1 {
		t.Fatalf("older fix appended: %+v", st.Positions)
	}
	// equal fix with older server time rejected, newer server time replaces
	same := first
	same.ID, same.ServerTime = 900, first.ServerTime.Add(-time.Second)
	appendMotionPosition(st, same, c.MinDuration)
	if st.Positions[0].ID != first.ID {
		t.Fatal("equal fix with older server time must be rejected")
	}
	same.ServerTime = first.ServerTime.Add(time.Second)
	appendMotionPosition(st, same, c.MinDuration)
	if len(st.Positions) != 1 || st.Positions[0].ID != 900 {
		t.Fatalf("equal fix replaces the last position: %+v", st.Positions)
	}
	// pruning keeps the newest position that is >= minDuration older than the last
	for _, ts := range []string{"2017-01-01 00:01:00", "2017-01-01 00:02:00", "2017-01-01 00:03:00", "2017-01-01 00:04:30"} {
		appendMotionPosition(st, nmPos(ts, 0, 0), c.MinDuration)
	}
	if got := st.Positions[0].Fix.Format("15:04:05"); got != "00:01:00" || len(st.Positions) != 4 {
		t.Fatalf("pruned deque starts at %s (len %d), want 00:01:00 (len 4)", got, len(st.Positions))
	}
	// the deque is bounded
	big := &newMotionState{}
	base := nmPos("2017-01-01 00:00:00", 0, 0)
	for i := 0; i < maxMotionPositions+50; i++ {
		p := base
		p.ID, p.FixTime = int64(i+1), base.FixTime.Add(time.Duration(i)*time.Millisecond)
		appendMotionPosition(big, p, time.Hour)
	}
	if len(big.Positions) != maxMotionPositions {
		t.Fatalf("deque not bounded: %d", len(big.Positions))
	}
	// state survives the JSON round trip of event_device_state
	b, _ := json.Marshal(deviceState{NewMotion: *st})
	var back deviceState
	if err := json.Unmarshal(b, &back); err != nil || len(back.NewMotion.Positions) != 4 || !back.NewMotion.EventTime.Equal(*st.EventTime) {
		t.Fatalf("round trip: %v %+v", err, back.NewMotion)
	}
}

// Default settings come from the upstream keys report.trip.minDistance /
// minDuration / stopGap / useIgnition, overridable per device.
func TestNewMotionSettings(t *testing.T) {
	s := &Service{}
	c := s.settingsFor(nil).newMotion
	if c.MinDistance != 200 || c.MinDuration != 180*time.Second || c.StopGap != time.Hour || c.UseIgnition {
		t.Fatalf("defaults: %+v", c)
	}
	c = s.settingsFor(map[string]any{"report.trip.minDistance": 50.0, "report.trip.minDuration": 60.0,
		"report.trip.stopGap": 600.0, "report.trip.useIgnition": true}).newMotion
	if c.MinDistance != 50 || c.MinDuration != time.Minute || c.StopGap != 10*time.Minute || !c.UseIgnition {
		t.Fatalf("overrides: %+v", c)
	}
}

// events.overspeedMinDuration defaults to 0 (upstream): the event fires at
// the first position above the threshold, once per episode
// (OverspeedProcessor.checkEvent resets overspeedTime after the event).
func TestOverspeedZeroMinimalDuration(t *testing.T) {
	var st overspeedState
	cfg := overspeedConfig{Multiplier: 1}
	if ev := updateOverspeed(&st, pos(1, 0, 25, nil), 20, cfg, nil); ev == nil || *ev.PositionID != 1 {
		t.Fatalf("first overspeed position must emit immediately: %+v", ev)
	}
	if ev := updateOverspeed(&st, pos(2, 10*time.Second, 26, nil), 20, cfg, nil); ev != nil {
		t.Fatal("one event per episode")
	}
	if ev := updateOverspeed(&st, pos(3, 20*time.Second, 19, nil), 20, cfg, nil); ev != nil || st.Active {
		t.Fatal("episode ends at or below the threshold")
	}
	if ev := updateOverspeed(&st, pos(4, 30*time.Second, 21, nil), 20, cfg, nil); ev == nil {
		t.Fatal("new episode emits again")
	}
	if s := (&Service{}).settingsFor(nil); s.overspeed.MinDuration != 0 {
		t.Fatalf("zero config duration: %v", s.overspeed.MinDuration)
	}
}
