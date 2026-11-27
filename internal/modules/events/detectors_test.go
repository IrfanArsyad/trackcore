package events

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

// Overspeed multiplier / preferLowest / hysteresis come from events.* config
// as server defaults; device effective attributes override (upstream
// AttributeUtil.lookup precedence). Zero/negative multipliers fall back to 1.
func TestOverspeedSettingsConfigDefaultsAndOverrides(t *testing.T) {
	s := &Service{d: Deps{Events: config.EventsConfig{OverspeedThresholdMultiplier: 1.2, OverspeedPreferLowest: true, OverspeedHysteresis: 0}}}
	c := s.settingsFor(map[string]any{})
	if c.overspeed.Multiplier != 1.2 || !c.preferLowest || c.overspeed.Hysteresis != 0 {
		t.Fatalf("config defaults not applied: %+v preferLowest=%v", c.overspeed, c.preferLowest)
	}
	c = s.settingsFor(map[string]any{"event.overspeed.thresholdMultiplier": 1.5, "event.overspeed.preferLowest": false,
		"event.overspeed.hysteresis": 2.0})
	if c.overspeed.Multiplier != 1.5 || c.preferLowest || c.overspeed.Hysteresis != 2 {
		t.Fatalf("device attributes must override config: %+v preferLowest=%v", c.overspeed, c.preferLowest)
	}
	s = &Service{d: Deps{Events: config.EventsConfig{OverspeedThresholdMultiplier: 0}}}
	if c = s.settingsFor(nil); c.overspeed.Multiplier != 1 || c.preferLowest {
		t.Fatalf("unset multiplier must default to 1: %+v", c.overspeed)
	}
}

var (
	t0     = time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	devX   = uuid.MustParse("00000000-0000-0000-0000-0000000000aa")
	tenX   = uuid.MustParse("00000000-0000-0000-0000-0000000000bb")
	boolT  = true
	boolF  = false
	fuel50 = 50.0
)

func pos(id int64, at time.Duration, speed float64, attrs map[string]any) contracts.Position {
	if attrs == nil {
		attrs = map[string]any{}
	}
	return contracts.Position{ID: id, TenantID: tenX, DeviceID: devX, FixTime: t0.Add(at), ServerTime: t0.Add(at),
		Valid: true, Latitude: 52.5, Longitude: 13.4, Speed: speed, Attributes: attrs}
}

func types(evs []contracts.NewEvent) []string {
	out := []string{}
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return out
}

func TestSplitAlarms(t *testing.T) {
	got := splitAlarms(" sos,powerCut,,sos , lowBattery,")
	if !reflect.DeepEqual(got, []string{"sos", "powerCut", "lowBattery"}) {
		t.Fatalf("splitAlarms: %v", got)
	}
	long := make([]byte, 65)
	for i := range long {
		long[i] = 'a'
	}
	if got := splitAlarms(string(long)); len(got) != 0 {
		t.Fatalf("oversized token accepted: %v", got)
	}
}

// TC-13-004 / 005 / 006: every upstream alarm subtype becomes one alarm event.
func TestDetectAlarmsAllSubtypes(t *testing.T) {
	subs := []string{"sos", "powerCut", "lowBattery", "tampering", "hardBraking", "hardAcceleration", "hardCornering",
		"tow", "vibration", "jamming", "fuelLeak", "accident"}
	all := ""
	for i, s := range subs {
		if i > 0 {
			all += ","
		}
		all += s
	}
	p := pos(7, 0, 0, map[string]any{"alarm": all})
	evs := detectAlarms(p, "", false)
	if len(evs) != len(subs) {
		t.Fatalf("want %d alarm events, got %d", len(subs), len(evs))
	}
	keys := map[string]bool{}
	for i, e := range evs {
		if e.Type != contracts.EventAlarm || e.Attributes["alarm"] != subs[i] || *e.PositionID != 7 || !e.EventTime.Equal(p.FixTime) {
			t.Fatalf("event %d: %+v", i, e)
		}
		want := fmt.Sprintf("alarm:%s:7:%s", devX, subs[i])
		if e.Key != want {
			t.Fatalf("key %q want %q", e.Key, want)
		}
		keys[e.Key] = true
	}
	if len(keys) != len(subs) {
		t.Fatal("keys not unique")
	}
	// deterministic: replaying the same position yields identical events
	if !reflect.DeepEqual(evs, detectAlarms(p, "", false)) {
		t.Fatal("alarm detection not deterministic")
	}
}

func TestDetectAlarmsIgnoreDuplicates(t *testing.T) {
	p := pos(8, 0, 0, map[string]any{"alarm": "sos,tow"})
	if got := types(detectAlarms(p, "sos", true)); len(got) != 1 {
		t.Fatalf("ignoreDuplicates should drop sos: %v", got)
	}
	if got := detectAlarms(p, "sos", false); len(got) != 2 {
		t.Fatalf("without ignoreDuplicates both alarms expected: %d", len(got))
	}
	if got := detectAlarms(pos(9, 0, 0, map[string]any{"alarm": 5.0}), "", false); got != nil {
		t.Fatalf("non-string alarm must be ignored: %v", got)
	}
	if got := detectAlarms(pos(9, 0, 0, nil), "", false); got != nil {
		t.Fatalf("no alarm: %v", got)
	}
}

// TC-13-005: harsh acceleration/braking from speed deltas.
func TestDetectBehavior(t *testing.T) {
	prev := &snapshot{ID: 1, FixTime: t0, Speed: 10}
	acc := detectBehavior(pos(2, 2*time.Second, 20, nil), prev, 3, 3)
	if len(acc) != 1 || acc[0].Attributes["alarm"] != "hardAcceleration" || acc[0].Attributes["acceleration"] != 5.0 {
		t.Fatalf("acceleration: %+v", acc)
	}
	brk := detectBehavior(pos(2, 2*time.Second, 2, nil), prev, 3, 3)
	if len(brk) != 1 || brk[0].Attributes["alarm"] != "hardBraking" {
		t.Fatalf("braking: %+v", brk)
	}
	if got := detectBehavior(pos(2, 2*time.Second, 12, nil), prev, 3, 3); got != nil {
		t.Fatalf("below threshold: %+v", got)
	}
	if got := detectBehavior(pos(2, 0, 30, nil), prev, 3, 3); got != nil {
		t.Fatalf("same fix time must be ignored: %+v", got)
	}
	if got := detectBehavior(pos(2, time.Second, 30, nil), prev, 0, 0); got != nil {
		t.Fatalf("disabled thresholds: %+v", got)
	}
	if got := detectBehavior(pos(2, time.Second, 30, nil), nil, 3, 3); got != nil {
		t.Fatalf("no previous: %+v", got)
	}
}

func TestDetectTextDriverIgnitionFuel(t *testing.T) {
	if ev := detectText(pos(3, 0, 0, map[string]any{"message": "hello"})); len(ev) != 1 || ev[0].Attributes["message"] != "hello" {
		t.Fatalf("text: %+v", ev)
	}
	if ev := detectText(pos(3, 0, 0, map[string]any{"message": "  "})); ev != nil {
		t.Fatalf("blank text: %+v", ev)
	}
	// driver (TC-13-007)
	d1 := "D1"
	if ev := detectDriver(pos(4, 0, 0, map[string]any{"driverUniqueId": "D1"}), nil); len(ev) != 1 {
		t.Fatal("first driver identification should emit driverChanged")
	}
	if ev := detectDriver(pos(4, 0, 0, map[string]any{"driverUniqueId": "D1"}), &snapshot{Driver: &d1}); ev != nil {
		t.Fatal("same driver must not emit")
	}
	if ev := detectDriver(pos(4, 0, 0, map[string]any{"driverUniqueId": "D2"}), &snapshot{Driver: &d1}); len(ev) != 1 || ev[0].Attributes["driverUniqueId"] != "D2" {
		t.Fatalf("driver change: %+v", ev)
	}
	// ignition (TC-13-002)
	on := detectIgnition(pos(5, 0, 0, map[string]any{"ignition": true}), &snapshot{Ignition: &boolF})
	off := detectIgnition(pos(5, 0, 0, map[string]any{"ignition": "false"}), &snapshot{Ignition: &boolT})
	if !reflect.DeepEqual(types(on), []string{contracts.EventIgnitionOn}) || !reflect.DeepEqual(types(off), []string{contracts.EventIgnitionOff}) {
		t.Fatalf("ignition: %v %v", types(on), types(off))
	}
	if detectIgnition(pos(5, 0, 0, map[string]any{"ignition": true}), &snapshot{}) != nil ||
		detectIgnition(pos(5, 0, 0, map[string]any{"ignition": true}), nil) != nil ||
		detectIgnition(pos(5, 0, 0, map[string]any{"ignition": true}), &snapshot{Ignition: &boolT}) != nil {
		t.Fatal("ignition without transition must not emit")
	}
	// fuel (TC-13-006)
	drop := detectFuel(pos(6, 0, 0, map[string]any{"fuel": 40.0}), &snapshot{Fuel: &fuel50}, 5, 5)
	inc := detectFuel(pos(6, 0, 0, map[string]any{"fuel": "60"}), &snapshot{Fuel: &fuel50}, 5, 5)
	if !reflect.DeepEqual(types(drop), []string{contracts.EventDeviceFuelDrop}) || drop[0].Attributes["before"] != 50.0 || drop[0].Attributes["after"] != 40.0 {
		t.Fatalf("fuel drop: %+v", drop)
	}
	if !reflect.DeepEqual(types(inc), []string{contracts.EventDeviceFuelIncrease}) {
		t.Fatalf("fuel increase: %+v", inc)
	}
	if detectFuel(pos(6, 0, 0, map[string]any{"fuel": 47.0}), &snapshot{Fuel: &fuel50}, 5, 5) != nil {
		t.Fatal("below threshold")
	}
	if detectFuel(pos(6, 0, 0, map[string]any{"fuel": 10.0}), &snapshot{Fuel: &fuel50}, 0, 0) != nil {
		t.Fatal("zero thresholds disable fuel events")
	}
	if detectFuel(pos(6, 0, 0, map[string]any{"fuel": 10.0}), nil, 5, 5) != nil {
		t.Fatal("no previous fuel")
	}
}

// TC-13-008: custom alarms on false→true transitions of listed keys.
func TestDetectCustom(t *testing.T) {
	keys := []string{"door", "panic"}
	p := pos(9, 0, 0, map[string]any{"door": true, "panic": 1.0, "other": true})
	evs := detectCustom(p, &snapshot{Custom: map[string]bool{"door": true}}, keys)
	if len(evs) != 1 || evs[0].Attributes["alarm"] != "panic" || evs[0].Type != contracts.EventCustom {
		t.Fatalf("custom: %+v", evs)
	}
	if evs := detectCustom(p, nil, keys); len(evs) != 2 {
		t.Fatalf("first position: %d", len(evs))
	}
	if evs := detectCustom(pos(9, 0, 0, map[string]any{"door": false}), nil, keys); evs != nil {
		t.Fatalf("false value: %+v", evs)
	}
	snap := snapshotOf(p, keys)
	if !snap.Custom["door"] || !snap.Custom["panic"] || snap.Custom["other"] {
		t.Fatalf("snapshot custom flags: %v", snap.Custom)
	}
}

func motionCfg() motionConfig {
	return motionConfig{MinTripDuration: 5 * time.Minute, MinTripDistance: 500, MinParkingDuration: 5 * time.Minute,
		MinNoDataDuration: time.Hour, SpeedThreshold: 0.5}
}

// runMotion feeds positions through updateMotion like the consumer does.
func runMotion(ps []contracts.Position, c motionConfig) []contracts.NewEvent {
	var st motionState
	var last *snapshot
	var out []contracts.NewEvent
	for _, p := range ps {
		if ev := updateMotion(&st, last, p, c); ev != nil {
			out = append(out, *ev)
		}
		last = snapshotOf(p, nil)
	}
	return out
}

// TC-13-002: moving/stopped with minimal duration/distance and no-data gap.
func TestMotionTransitions(t *testing.T) {
	var ps []contracts.Position
	total := 0.0
	for i := 0; i < 25; i++ {
		speed := 0.0
		if i >= 3 && i < 13 {
			speed = 10
			total += 600
		}
		p := pos(int64(i+1), time.Duration(i)*time.Minute, speed, nil)
		p.TotalDistance = total
		ps = append(ps, p)
	}
	evs := runMotion(ps, motionCfg())
	if !reflect.DeepEqual(types(evs), []string{contracts.EventDeviceMoving, contracts.EventDeviceStopped}) {
		t.Fatalf("motion events: %v", types(evs))
	}
	if *evs[0].PositionID != 4 || !evs[0].EventTime.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("moving attributed to motion start: %+v", evs[0])
	}
	if *evs[1].PositionID != 14 || !evs[1].EventTime.Equal(t0.Add(13*time.Minute)) {
		t.Fatalf("stopped attributed to stop start: %+v", evs[1])
	}
	if evs[0].Key != fmt.Sprintf("deviceMoving:%s:4", devX) {
		t.Fatalf("moving key: %s", evs[0].Key)
	}
	// short stop (< minimal parking) does not split the trip
	short := append([]contracts.Position{}, ps[:8]...)
	for i := 8; i < 10; i++ {
		p := pos(int64(i+1), time.Duration(i)*time.Minute, 0, nil)
		p.TotalDistance = total
		short = append(short, p)
	}
	for i := 10; i < 14; i++ {
		total += 600
		p := pos(int64(i+1), time.Duration(i)*time.Minute, 10, nil)
		p.TotalDistance = total
		short = append(short, p)
	}
	if got := types(runMotion(short, motionCfg())); !reflect.DeepEqual(got, []string{contracts.EventDeviceMoving}) {
		t.Fatalf("short stop: %v", got)
	}
	// short movement below minimal duration and distance stays a stop
	var jitter []contracts.Position
	for i := 0; i < 10; i++ {
		speed := 0.0
		if i == 3 || i == 4 {
			speed = 2
		}
		p := pos(int64(i+1), time.Duration(i)*time.Minute, speed, nil)
		p.TotalDistance = float64(i) * 10
		jitter = append(jitter, p)
	}
	if got := runMotion(jitter, motionCfg()); got != nil {
		t.Fatalf("jitter must not create motion: %v", types(got))
	}
}

func TestMotionNoDataGapAndIgnition(t *testing.T) {
	c := motionCfg()
	ps := []contracts.Position{pos(1, 0, 10, nil), pos(2, time.Minute, 10, nil), pos(3, 2*time.Minute, 10, nil)}
	ps[1].TotalDistance, ps[2].TotalDistance = 600, 1200
	gap := pos(4, 4*time.Hour, 10, nil)
	gap.TotalDistance = 1300
	evs := runMotion(append(ps, gap), c)
	if !reflect.DeepEqual(types(evs), []string{contracts.EventDeviceMoving, contracts.EventDeviceStopped}) {
		t.Fatalf("gap: %v", types(evs))
	}
	if *evs[1].PositionID != 3 || evs[1].Attributes["reason"] != "noData" {
		t.Fatalf("no-data stop at last position: %+v", evs[1])
	}
	c.MinNoDataDuration = 0
	if got := types(runMotion(append(ps, gap), c)); !reflect.DeepEqual(got, []string{contracts.EventDeviceMoving}) {
		t.Fatalf("zero no-data duration disables the gap check: %v", got)
	}
	// ignition-based motion: ignition off confirms the stop immediately
	c = motionCfg()
	c.UseIgnition = true
	ig := []contracts.Position{
		pos(1, 0, 0, map[string]any{"ignition": false}),
		pos(2, time.Minute, 0, map[string]any{"ignition": true}),
		pos(3, 7*time.Minute, 0, map[string]any{"ignition": true}),
		pos(4, 8*time.Minute, 0, map[string]any{"ignition": false}),
		pos(5, 9*time.Minute, 0, map[string]any{"ignition": false}),
	}
	evs = runMotion(ig, c)
	if !reflect.DeepEqual(types(evs), []string{contracts.EventDeviceMoving, contracts.EventDeviceStopped}) || *evs[1].PositionID != 4 {
		t.Fatalf("ignition motion: %v %+v", types(evs), evs)
	}
	// motion attribute wins over speed
	if !motionValue(pos(1, 0, 0, map[string]any{"motion": true}), motionCfg()) || motionValue(pos(1, 0, 50, map[string]any{"motion": false}), motionCfg()) {
		t.Fatal("motion attribute must take precedence over speed")
	}
}

// TC-13-003: overspeed minimal duration and hysteresis (TrackCore mode).
func TestOverspeedDurationAndHysteresis(t *testing.T) {
	var st overspeedState
	cfg := overspeedConfig{Multiplier: 1, Hysteresis: 2, MinDuration: 15 * time.Second}
	step := func(at time.Duration, speed float64) *contracts.NewEvent {
		return updateOverspeed(&st, pos(int64(at/time.Second)+1, at, speed, nil), 20, cfg, nil)
	}
	if step(0, 21) != nil || !st.Active {
		t.Fatal("episode should start without event")
	}
	if step(10*time.Second, 21) != nil {
		t.Fatal("below minimal duration")
	}
	if step(20*time.Second, 19) != nil || !st.Active {
		t.Fatal("hysteresis keeps the episode active at 19 (limit 20, hysteresis 2)")
	}
	ev := step(30*time.Second, 21)
	if ev == nil || ev.Attributes["speedLimit"] != 20.0 || ev.Attributes["speed"] != 21.0 {
		t.Fatalf("overspeed event expected: %+v", ev)
	}
	if step(40*time.Second, 25) != nil {
		t.Fatal("one event per episode")
	}
	if step(50*time.Second, 18) != nil || st.Active {
		t.Fatal("episode ends at limit - hysteresis")
	}
	if step(60*time.Second, 21) != nil || step(80*time.Second, 22) == nil {
		t.Fatal("new episode emits again after minimal duration")
	}
	// zero minimal duration emits immediately; zero limit resets
	st = overspeedState{}
	g := uuid.New()
	ev = updateOverspeed(&st, pos(1, 0, 30, nil), 20, overspeedConfig{Multiplier: 1}, &g)
	if ev == nil || ev.GeofenceID == nil || *ev.GeofenceID != g || ev.Attributes["geofenceId"] != g.String() {
		t.Fatalf("immediate overspeed with geofence: %+v", ev)
	}
	if updateOverspeed(&st, pos(2, time.Second, 30, nil), 0, overspeedConfig{Multiplier: 1}, nil) != nil || st.Active {
		t.Fatal("zero limit must reset")
	}
}

// TC-13-003: upstream-exact mode (hysteresis 0) with
// event.overspeed.thresholdMultiplier; fixture mirrors
// org.traccar.session.state.OverspeedProcessorTest @45ae7321 semantics.
func TestOverspeedUpstreamMultiplierParity(t *testing.T) {
	var st overspeedState
	cfg := overspeedConfig{Multiplier: 1.1, MinDuration: 15 * time.Second}
	step := func(at time.Duration, speed float64) *contracts.NewEvent {
		return updateOverspeed(&st, pos(int64(at/time.Second)+1, at, speed, nil), 20, cfg, nil)
	}
	// threshold = 22: 21.9 is not overspeed with multiplier 1.1
	if step(0, 21.9) != nil || st.Active {
		t.Fatal("below limit*multiplier must not start an episode")
	}
	if step(10*time.Second, 22.5) != nil || !st.Active {
		t.Fatal("episode starts above limit*multiplier")
	}
	// upstream: speed <= threshold immediately ends the episode (no hysteresis)
	if step(20*time.Second, 22) != nil || st.Active {
		t.Fatal("upstream mode: episode ends at speed <= limit*multiplier")
	}
	if step(30*time.Second, 23) != nil || !st.Active {
		t.Fatal("restart")
	}
	ev := step(45*time.Second, 23)
	if ev == nil || ev.Attributes["speedLimit"] != 20.0 {
		t.Fatalf("event after minimal duration with the configured (not multiplied) limit: %+v", ev)
	}
	if step(60*time.Second, 30) != nil || !st.Active {
		t.Fatal("overspeedTime reset after the event: no second event in the episode")
	}
	// invalid multiplier falls back to 1
	st = overspeedState{}
	if updateOverspeed(&st, pos(1, 0, 21, nil), 20, overspeedConfig{Multiplier: -3}, nil) == nil {
		t.Fatal("multiplier <= 0 must behave as 1.0")
	}
	// settings resolution: device attribute overrides, default 1.0
	s := &Service{}
	if c := s.settingsFor(map[string]any{}); c.overspeed.Multiplier != 1 {
		t.Fatalf("default multiplier: %v", c.overspeed.Multiplier)
	}
	c := s.settingsFor(map[string]any{"event.overspeed.thresholdMultiplier": 1.2, "event.overspeed.hysteresis": 0,
		"event.overspeed.minimalDuration": 5, "event.overspeed.preferLowest": true})
	if c.overspeed.Multiplier != 1.2 || c.overspeed.Hysteresis != 0 || c.overspeed.MinDuration != 5*time.Second || !c.preferLowest {
		t.Fatalf("overrides: %+v", c.overspeed)
	}
}

func TestGeofenceLimit(t *testing.T) {
	a, b, c := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002"),
		uuid.MustParse("00000000-0000-0000-0000-000000000003")
	gs := []contracts.GeofenceInfo{
		{ID: b, Attributes: map[string]any{"speedLimit": 30.0}},
		{ID: a, Attributes: map[string]any{"speedLimit": 10.0}},
		{ID: c, Attributes: map[string]any{"speedLimit": -1.0}},
		{ID: uuid.New(), Attributes: map[string]any{}},
	}
	if l, id := geofenceLimit(gs, false); l != 30 || *id != b {
		t.Fatalf("highest: %v %v", l, id)
	}
	if l, id := geofenceLimit(gs, true); l != 10 || *id != a {
		t.Fatalf("lowest: %v %v", l, id)
	}
	if l, id := geofenceLimit(nil, false); l != 0 || id != nil {
		t.Fatal("no geofences")
	}
}

func peerAt(dev uuid.UUID, lat, lon float64) contracts.Position {
	return contracts.Position{ID: 900, TenantID: tenX, DeviceID: dev, FixTime: t0, Latitude: lat, Longitude: lon}
}

func at(id int64, lat, lon float64) contracts.Position {
	p := pos(id, time.Duration(id)*time.Minute, 0, nil)
	p.Latitude, p.Longitude = lat, lon
	return p
}

// TC-13-008: proximityEnter/Exit and unaccompaniedMotion, ported from
// upstream ProximityEventHandler (previous vs current position).
func TestDetectProximity(t *testing.T) {
	peer := uuid.MustParse("00000000-0000-0000-0000-0000000000cc")
	linked := []contracts.Position{peerAt(peer, 52.5, 13.4)}
	far := snapshotOf(at(1, 52.51, 13.4), nil)    // ~1112 m
	near := snapshotOf(at(1, 52.5003, 13.4), nil) // ~33 m
	cfg := proximityConfig{Enter: 100, Exit: 200}

	evs := detectProximity(at(2, 52.5003, 13.4), far, false, linked, cfg)
	if !reflect.DeepEqual(types(evs), []string{contracts.EventProximityEnter}) || evs[0].Attributes["linkedDeviceId"] != peer.String() {
		t.Fatalf("enter: %+v", evs)
	}
	if d, _ := evs[0].Attributes["distance"].(float64); d < 30 || d > 40 {
		t.Fatalf("distance: %v", evs[0].Attributes["distance"])
	}
	if evs[0].Key != fmt.Sprintf("proximityEnter:%s:2:%s", devX, peer) {
		t.Fatalf("key: %s", evs[0].Key)
	}
	// staying inside: no event; moving to 150 m: inside exit distance, no event
	if evs := detectProximity(at(3, 52.5004, 13.4), near, false, linked, cfg); len(evs) != 0 {
		t.Fatalf("still near: %+v", evs)
	}
	if evs := detectProximity(at(3, 52.50135, 13.4), near, false, linked, cfg); len(evs) != 0 {
		t.Fatalf("between enter and exit: %+v", evs)
	}
	// leaving beyond the exit distance (and outside the prefilter box)
	evs = detectProximity(at(4, 52.51, 13.4), near, false, linked, cfg)
	if !reflect.DeepEqual(types(evs), []string{contracts.EventProximityExit}) {
		t.Fatalf("exit: %+v", evs)
	}
	if _, ok := evs[0].Attributes["distance"]; ok {
		t.Fatal("prefiltered distance (+Inf) must not be serialised")
	}
	// exit within the box keeps the distance
	evs = detectProximity(at(4, 52.5021, 13.4), near, false, linked, proximityConfig{Enter: 300, Exit: 200})
	if len(evs) != 1 || evs[0].Type != contracts.EventProximityExit || evs[0].Attributes["distance"] == nil {
		t.Fatalf("exit in box: %+v", evs)
	}
	// prefilter: longitude far apart -> treated as infinitely far
	if d := boundedDistance(52.5, 13.4, 52.5, 14.4, latitudeDelta(200), longitudeDelta(200, 52.5)); !math.IsInf(d, 1) {
		t.Fatalf("prefilter: %v", d)
	}
	// no last position / no linked devices / nothing configured: nothing (upstream early returns)
	if detectProximity(at(2, 52.5003, 13.4), nil, true, linked, cfg) != nil {
		t.Fatal("no last position")
	}
	if detectProximity(at(2, 52.5003, 13.4), far, true, nil, proximityConfig{Enter: 100, Unaccompanied: 50}) != nil {
		t.Fatal("no linked devices: upstream returns before any check (also no unaccompaniedMotion)")
	}
	if detectProximity(at(2, 52.5003, 13.4), far, false, linked, proximityConfig{}) != nil {
		t.Fatal("nothing configured")
	}
	if proximityChecks(far, true, proximityConfig{}) || !proximityChecks(far, true, proximityConfig{Unaccompanied: 1}) ||
		proximityChecks(nil, true, cfg) {
		t.Fatal("proximityChecks")
	}
	// the device itself is never its own linked device
	self := []contracts.Position{peerAt(devX, 52.5, 13.4)}
	if evs := detectProximity(at(2, 52.5003, 13.4), far, false, self, cfg); len(evs) != 0 {
		t.Fatalf("self: %+v", evs)
	}
}

func TestDetectUnaccompaniedMotion(t *testing.T) {
	peer := uuid.MustParse("00000000-0000-0000-0000-0000000000cc")
	stopped := snapshotOf(at(1, 52.5, 13.4), nil)
	moving := snapshotOf(at(1, 52.5, 13.4), nil)
	moving.Motion = true
	cfg := proximityConfig{Unaccompanied: 100}
	farPeer := []contracts.Position{peerAt(peer, 52.51, 13.4)}
	nearPeer := []contracts.Position{peerAt(peer, 52.5005, 13.4)}

	evs := detectProximity(at(2, 52.5, 13.4), stopped, true, farPeer, cfg)
	if !reflect.DeepEqual(types(evs), []string{contracts.EventUnaccompaniedMotion}) || evs[0].Key != fmt.Sprintf("unaccompaniedMotion:%s:2", devX) {
		t.Fatalf("unaccompanied: %+v", evs)
	}
	if evs := detectProximity(at(2, 52.5, 13.4), stopped, true, nearPeer, cfg); len(evs) != 0 {
		t.Fatalf("accompanied: %+v", evs)
	}
	// only on the stopped -> moving transition
	if evs := detectProximity(at(2, 52.5, 13.4), moving, true, farPeer, cfg); len(evs) != 0 {
		t.Fatalf("already moving: %+v", evs)
	}
	if evs := detectProximity(at(2, 52.5, 13.4), stopped, false, farPeer, cfg); len(evs) != 0 {
		t.Fatalf("still stopped: %+v", evs)
	}
	// one accompanying device among several suffices
	both := append(append([]contracts.Position{}, farPeer...), peerAt(uuid.New(), 52.5002, 13.4))
	if evs := detectProximity(at(2, 52.5, 13.4), stopped, true, both, cfg); len(evs) != 0 {
		t.Fatalf("any accompanied: %+v", evs)
	}
	// motion flag: attribute wins, else speed threshold
	if !positionMotion(pos(1, 0, 0, map[string]any{"motion": true}), 1) || positionMotion(pos(1, 0, 5, map[string]any{"motion": false}), 1) ||
		!positionMotion(pos(1, 0, 2, nil), 1) || positionMotion(pos(1, 0, 0.5, nil), 1) {
		t.Fatal("positionMotion")
	}
	if d := distance(52.5, 13.4, 52.5, 13.4); d != 0 {
		t.Fatal(d)
	}
	if d := distance(0, 0, 0, 1); math.Abs(d-111319.49) > 1 {
		t.Fatalf("1 degree at equator: %v", d)
	}
}

func TestProximitySettings(t *testing.T) {
	s := &Service{}
	a, b := uuid.New(), uuid.New()
	c := s.settingsFor(map[string]any{"proximityDistance": 100.0})
	if c.proximity.Enter != 100 || c.proximity.Exit != 100 || c.hasProximityDevices {
		t.Fatalf("alias: %+v", c.proximity)
	}
	c = s.settingsFor(map[string]any{"proximityDistance": 100.0, "proximityEnterDistance": 50.0, "proximityExitDistance": 0.0,
		"unaccompaniedDistance": 30.0, "proximityDevices": a.String() + ", bogus," + b.String()})
	if c.proximity.Enter != 50 || c.proximity.Exit != 0 || c.proximity.Unaccompanied != 30 ||
		!reflect.DeepEqual(c.proximityDevices, []uuid.UUID{a, b}) || !c.hasProximityDevices {
		t.Fatalf("upstream keys override alias: %+v %v", c.proximity, c.proximityDevices)
	}
	c = s.settingsFor(map[string]any{"proximityDevices": []any{a.String()}})
	if !reflect.DeepEqual(c.proximityDevices, []uuid.UUID{a}) {
		t.Fatalf("array: %v", c.proximityDevices)
	}
}

func TestAttributeHelpers(t *testing.T) {
	m := map[string]any{"n": "12.5", "b": "on", "i": int64(3), "l": "a, b,,a", "arr": []any{"x", 1.0, "y"}, "nan": math.NaN()}
	if v, ok := numAttr(m, "n"); !ok || v != 12.5 {
		t.Fatal("numeric string")
	}
	if _, ok := numAttr(m, "nan"); ok {
		t.Fatal("NaN accepted")
	}
	if v, ok := boolAttr(m, "b"); !ok || !v {
		t.Fatal("bool string")
	}
	if v, ok := numAttr(m, "i"); !ok || v != 3 {
		t.Fatal("int64")
	}
	if got := listAttr(m, "l"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("list: %v", got)
	}
	if got := listAttr(m, "arr"); !reflect.DeepEqual(got, []string{"x", "y"}) {
		t.Fatalf("array: %v", got)
	}
	// state documents survive a JSON round trip (persisted in event_device_state)
	st := deviceState{Last: snapshotOf(pos(1, 0, 3, map[string]any{"ignition": true, "fuel": 10.0, "alarm": "sos", "driverUniqueId": "d"}), nil)}
	b, _ := json.Marshal(st)
	var back deviceState
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(st, back) {
		t.Fatalf("round trip: %v %+v", err, back)
	}
}

// New-logic motion settings use the same server defaults as the trips module
// (trips.minDistance / minDuration / stopGap), device attributes override,
// and zero config values fall back to the upstream defaults 200 m / 180 s / 1 h.
func TestNewMotionSettingsFollowTripsConfig(t *testing.T) {
	s := &Service{d: Deps{Trips: config.TripsConfig{MinDistance: 350, MinDuration: config.Duration{Duration: 4 * time.Minute},
		StopGap: config.Duration{Duration: 2 * time.Hour}}}}
	c := s.settingsFor(map[string]any{}).newMotion
	if c.MinDistance != 350 || c.MinDuration != 4*time.Minute || c.StopGap != 2*time.Hour {
		t.Fatalf("trips config not applied: %+v", c)
	}
	c = s.settingsFor(map[string]any{"report.trip.minDistance": 120.0, "report.trip.minDuration": 60.0, "report.trip.stopGap": 600.0}).newMotion
	if c.MinDistance != 120 || c.MinDuration != time.Minute || c.StopGap != 10*time.Minute {
		t.Fatalf("device attributes must override config: %+v", c)
	}
	s = &Service{}
	c = s.settingsFor(nil).newMotion
	if c.MinDistance != 200 || c.MinDuration != 180*time.Second || c.StopGap != time.Hour {
		t.Fatalf("zero config must use upstream defaults: %+v", c)
	}
}
