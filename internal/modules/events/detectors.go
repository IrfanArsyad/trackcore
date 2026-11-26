package events

// Pure, deterministic per-position detectors. Each returns the events to
// emit (with stable dedupe keys) and never touches the database; the
// consumer (consumer.go) supplies the previous in-order snapshot, the
// device's effective attributes and resolved thresholds.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

func posID(p contracts.Position) *int64 {
	id := p.ID
	return &id
}

func newEvent(p contracts.Position, typ, key string, attrs map[string]any) contracts.NewEvent {
	if attrs == nil {
		attrs = map[string]any{}
	}
	return contracts.NewEvent{TenantID: p.TenantID, DeviceID: p.DeviceID, Type: typ, Key: key,
		EventTime: p.FixTime.UTC(), PositionID: posID(p), Attributes: attrs}
}

// ---------------------------------------------------------------- alarms (TC-13-004/005/006)

// splitAlarms splits upstream comma-separated alarm strings, trimming and
// dropping empty/oversized tokens; order is preserved, duplicates removed.
func splitAlarms(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range strings.Split(s, ",") {
		a = strings.TrimSpace(a)
		if a == "" || len(a) > 64 || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

// detectAlarms emits one alarm event per subtype in attributes.alarm (sos,
// powerCut, lowBattery, tampering, hardBraking, hardAcceleration,
// hardCornering, tow, vibration, jamming, ...). With ignoreDuplicates,
// subtypes already present on the previous position are dropped.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.AlarmEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: events are emitted in the order reported (upstream uses a HashSet).
func detectAlarms(p contracts.Position, prevAlarm string, ignoreDuplicates bool) []contracts.NewEvent {
	s, _ := p.Attributes["alarm"].(string)
	alarms := splitAlarms(s)
	if len(alarms) == 0 {
		return nil
	}
	drop := map[string]bool{}
	if ignoreDuplicates {
		for _, a := range splitAlarms(prevAlarm) {
			drop[a] = true
		}
	}
	var out []contracts.NewEvent
	for _, a := range alarms {
		if drop[a] {
			continue
		}
		out = append(out, newEvent(p, contracts.EventAlarm, fmt.Sprintf("alarm:%s:%d:%s", p.DeviceID, p.ID, a),
			map[string]any{"alarm": a}))
	}
	return out
}

// detectBehavior derives hardAcceleration / hardBraking alarms from the
// speed change between consecutive positions (SI: m/s²). A zero threshold
// disables the check.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.BehaviorEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: speeds are m/s (no knots conversion) and thresholds m/s².
func detectBehavior(p contracts.Position, prev *snapshot, accel, brake float64) []contracts.NewEvent {
	if prev == nil || (accel <= 0 && brake <= 0) {
		return nil
	}
	dt := p.FixTime.Sub(prev.FixTime).Seconds()
	if dt <= 0 {
		return nil
	}
	a := (p.Speed - prev.Speed) / dt
	var sub string
	switch {
	case accel > 0 && a >= accel:
		sub = "hardAcceleration"
	case brake > 0 && a <= -brake:
		sub = "hardBraking"
	default:
		return nil
	}
	return []contracts.NewEvent{newEvent(p, contracts.EventAlarm, fmt.Sprintf("alarm:%s:%d:%s", p.DeviceID, p.ID, sub),
		map[string]any{"alarm": sub, "acceleration": a})}
}

// ---------------------------------------------------------------- text, driver, ignition, fuel

// detectText emits textMessage for a non-empty attributes.message.
func detectText(p contracts.Position) []contracts.NewEvent {
	msg, ok := p.Attributes["message"].(string)
	if !ok || strings.TrimSpace(msg) == "" {
		return nil
	}
	if len(msg) > 4096 {
		msg = msg[:4096]
	}
	return []contracts.NewEvent{newEvent(p, contracts.EventTextMessage, fmt.Sprintf("textMessage:%s:%d", p.DeviceID, p.ID),
		map[string]any{"message": msg})}
}

// detectDriver emits driverChanged when driverUniqueId differs from the
// previous position's value (including the first identification).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.DriverEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func detectDriver(p contracts.Position, prev *snapshot) []contracts.NewEvent {
	d, ok := stringAttr(p.Attributes, "driverUniqueId")
	if !ok {
		return nil
	}
	if prev != nil && prev.Driver != nil && *prev.Driver == d {
		return nil
	}
	return []contracts.NewEvent{newEvent(p, contracts.EventDriverChanged, fmt.Sprintf("driverChanged:%s:%d", p.DeviceID, p.ID),
		map[string]any{"driverUniqueId": d})}
}

// detectIgnition emits ignitionOn/ignitionOff on transitions; both the
// current and the previous position must report ignition.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.IgnitionEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func detectIgnition(p contracts.Position, prev *snapshot) []contracts.NewEvent {
	on, ok := boolAttr(p.Attributes, "ignition")
	if !ok || prev == nil || prev.Ignition == nil || *prev.Ignition == on {
		return nil
	}
	typ := contracts.EventIgnitionOff
	if on {
		typ = contracts.EventIgnitionOn
	}
	return []contracts.NewEvent{newEvent(p, typ, fmt.Sprintf("%s:%s:%d", typ, p.DeviceID, p.ID), nil)}
}

// detectFuel emits deviceFuelIncrease/deviceFuelDrop when the fuel level
// changes by at least the threshold (0 disables).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.FuelEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func detectFuel(p contracts.Position, prev *snapshot, dropThreshold, increaseThreshold float64) []contracts.NewEvent {
	after, ok := numAttr(p.Attributes, "fuel")
	if !ok || prev == nil || prev.Fuel == nil {
		return nil
	}
	before := *prev.Fuel
	change := after - before
	var typ string
	switch {
	case change > 0 && increaseThreshold > 0 && change >= increaseThreshold:
		typ = contracts.EventDeviceFuelIncrease
	case change < 0 && dropThreshold > 0 && -change >= dropThreshold:
		typ = contracts.EventDeviceFuelDrop
	default:
		return nil
	}
	return []contracts.NewEvent{newEvent(p, typ, fmt.Sprintf("%s:%s:%d", typ, p.DeviceID, p.ID),
		map[string]any{"before": before, "after": after})}
}

// ---------------------------------------------------------------- custom alarms (TC-13-008)

// detectCustom emits a custom event when a boolean attribute listed in the
// device attribute customAlarms turns true (absent/false → true).
func detectCustom(p contracts.Position, prev *snapshot, keys []string) []contracts.NewEvent {
	var out []contracts.NewEvent
	for _, k := range keys {
		v, ok := boolAttr(p.Attributes, k)
		if !ok || !v {
			continue
		}
		if prev != nil && prev.Custom[k] {
			continue
		}
		out = append(out, newEvent(p, contracts.EventCustom, fmt.Sprintf("custom:%s:%d:%s", p.DeviceID, p.ID, k),
			map[string]any{"alarm": k}))
	}
	return out
}

// ---------------------------------------------------------------- motion (TC-13-002)

// motionConfig holds the motion thresholds (trips.* config, device overridable).
type motionConfig struct {
	MinTripDuration    time.Duration
	MinTripDistance    float64
	MinParkingDuration time.Duration
	MinNoDataDuration  time.Duration
	UseIgnition        bool
	SpeedThreshold     float64 // m/s
}

// motionValue is the raw motion state of a position: ignition when
// useIgnition and reported, else attributes.motion when boolean, else
// speed above the threshold.
func motionValue(p contracts.Position, c motionConfig) bool {
	if c.UseIgnition {
		if v, ok := boolAttr(p.Attributes, "ignition"); ok {
			return v
		}
	}
	if v, ok := p.Attributes["motion"].(bool); ok {
		return v
	}
	return p.Speed > c.SpeedThreshold
}

// updateMotion advances the motion state with a new in-order position and
// returns a deviceMoving/deviceStopped event once the state change lasted
// for the minimal trip (duration or distance) or parking duration. The
// event is attributed to the position where the change began.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.state.MotionProcessor @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: a zero minimalNoDataDuration disables the no-data check
// (upstream would stop on every position).
func updateMotion(st *motionState, last *snapshot, p contracts.Position, c motionConfig) *contracts.NewEvent {
	newState := motionValue(p, c)
	if last != nil && c.MinNoDataDuration > 0 && st.Streak && p.FixTime.Sub(last.FixTime) >= c.MinNoDataDuration {
		*st = motionState{}
		ev := contracts.NewEvent{TenantID: p.TenantID, DeviceID: p.DeviceID, Type: contracts.EventDeviceStopped,
			Key:       fmt.Sprintf("%s:%s:%d", contracts.EventDeviceStopped, p.DeviceID, last.ID),
			EventTime: last.FixTime.UTC(), PositionID: &last.ID, Attributes: map[string]any{"reason": "noData"}}
		return &ev
	}
	if st.State == newState {
		if st.Time == nil {
			return nil
		}
		elapsed := p.FixTime.Sub(*st.Time)
		dist := p.TotalDistance - st.Distance
		var ignition *bool
		if c.UseIgnition {
			if v, ok := boolAttr(p.Attributes, "ignition"); ok {
				ignition = &v
			}
		}
		generate := false
		if newState {
			generate = elapsed >= c.MinTripDuration || dist >= c.MinTripDistance
		} else {
			generate = elapsed >= c.MinParkingDuration || (ignition != nil && !*ignition)
		}
		if !generate {
			return nil
		}
		typ := contracts.EventDeviceStopped
		if newState {
			typ = contracts.EventDeviceMoving
		}
		pid, at := st.PositionID, st.Time.UTC()
		ev := contracts.NewEvent{TenantID: p.TenantID, DeviceID: p.DeviceID, Type: typ,
			Key: fmt.Sprintf("%s:%s:%d", typ, p.DeviceID, pid), EventTime: at, PositionID: &pid, Attributes: map[string]any{}}
		*st = motionState{Streak: newState, State: newState}
		return &ev
	}
	st.State = newState
	if st.Streak == newState {
		st.PositionID, st.Time, st.Distance = 0, nil, 0
	} else {
		t := p.FixTime.UTC()
		st.PositionID, st.Time, st.Distance = p.ID, &t, p.TotalDistance
	}
	return nil
}

// ---------------------------------------------------------------- new motion logic (TC-13-002, default)

// Upstream defaults (config/Keys.java): report.trip.minDistance 200 m,
// report.trip.minDuration 180 s, report.trip.stopGap 3600 s.
const (
	defaultTripMinDistance = 200.0
	defaultTripMinDuration = 180 * time.Second
	defaultTripStopGap     = 3600 * time.Second
	// maxMotionPositions bounds the persisted motion deque (TrackCore safety
	// limit; upstream's in-memory deque is bounded only by minDuration).
	maxMotionPositions = 2000
)

// newMotionConfig are the parameters of upstream NewMotionProcessor.
type newMotionConfig struct {
	MinDistance float64       // metres
	MinDuration time.Duration // window for stop detection and average speed
	StopGap     time.Duration // no-data gap that splits trips
	UseIgnition bool
}

// motionSnap is the compact copy of a position held in the motion deque.
type motionSnap struct {
	ID     int64     `json:"id"`
	Fix    time.Time `json:"fix"`
	Server time.Time `json:"server"`
	Lat    float64   `json:"lat"`
	Lon    float64   `json:"lon"`
}

func snapOf(p contracts.Position) motionSnap {
	return motionSnap{ID: p.ID, Fix: p.FixTime.UTC(), Server: p.ServerTime.UTC(), Lat: p.Latitude, Lon: p.Longitude}
}

// newMotionState mirrors upstream NewMotionState plus the device fields
// motionStreak/motionTime/motionLatitude/motionLongitude and the
// CacheManager position deque (which excludes the current position).
type newMotionState struct {
	Streak    bool         `json:"streak"`
	EventTime *time.Time   `json:"eventTime,omitempty"`
	EventLat  float64      `json:"eventLat"`
	EventLon  float64      `json:"eventLon"`
	Positions []motionSnap `json:"positions,omitempty"`
}

func (st *newMotionState) setEvent(s motionSnap) {
	t := s.Fix
	st.EventTime, st.EventLat, st.EventLon = &t, s.Lat, s.Lon
}

// positionDistance is upstream KEY_DISTANCE (distance from the previous position).
func positionDistance(p contracts.Position) float64 {
	if p.Distance != 0 {
		return p.Distance
	}
	v, _ := numAttr(p.Attributes, "distance")
	return v
}

// processNewMotion runs upstream NewMotionProcessor.updateState for p over
// the deque st.Positions (which must not contain p) and returns the
// detected deviceMoving/deviceStopped events, each attributed to the
// position upstream attaches it to (positionId and eventTime = its fixTime).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.state.NewMotionProcessor @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Times are compared in seconds instead of milliseconds; the ratios
// (minDistance/minDuration, gapDistance/gap) are identical.
func processNewMotion(st *newMotionState, p contracts.Position, c newMotionConfig) []contracts.NewEvent {
	var events []contracts.NewEvent
	cur := snapOf(p)
	add := func(typ string, s motionSnap) {
		id := s.ID
		events = append(events, contracts.NewEvent{TenantID: p.TenantID, DeviceID: p.DeviceID, Type: typ,
			Key:       fmt.Sprintf("%s:%s:%d", typ, p.DeviceID, s.ID),
			EventTime: s.Fix, PositionID: &id, Attributes: map[string]any{}})
		st.setEvent(s)
	}
	if c.UseIgnition {
		if ignition, ok := boolAttr(p.Attributes, "ignition"); ok {
			if st.Streak != ignition {
				st.Streak = ignition
				typ := contracts.EventDeviceStopped
				if ignition {
					typ = contracts.EventDeviceMoving
				}
				add(typ, cur)
			}
			return events
		}
	}
	if len(st.Positions) == 0 {
		return events
	}
	minAverageSpeed := math.Inf(1)
	if c.MinDuration > 0 {
		minAverageSpeed = c.MinDistance / c.MinDuration.Seconds()
	}
	last := st.Positions[len(st.Positions)-1]
	gap := cur.Fix.Sub(last.Fix)
	gapDistance := positionDistance(p)
	gapAverageSpeed := math.NaN()
	if gap > 0 {
		gapAverageSpeed = gapDistance / gap.Seconds()
	}
	if gap > c.StopGap && gapDistance >= c.MinDistance && gapAverageSpeed > minAverageSpeed {
		if st.Streak {
			add(contracts.EventDeviceStopped, last)
		}
		add(contracts.EventDeviceMoving, last)
		add(contracts.EventDeviceStopped, cur)
		st.Streak = false
		return events
	}
	if st.Streak {
		for i := len(st.Positions) - 1; i >= 0; i-- {
			c0 := st.Positions[i]
			if distance(c0.Lat, c0.Lon, cur.Lat, cur.Lon) >= c.MinDistance {
				return events
			}
		}
		oldest := st.Positions[0]
		if cur.Fix.Sub(oldest.Fix) >= c.MinDuration {
			st.Streak = false
			add(contracts.EventDeviceStopped, cur)
		}
		return events
	}
	if st.EventTime == nil {
		return events // cannot happen: the caller initialises the event position
	}
	if distance(st.EventLat, st.EventLon, cur.Lat, cur.Lon) >= c.MinDistance {
		st.Streak = true
		start, next, first := cur, cur, true
		for i := len(st.Positions) - 1; i >= 0; i-- {
			cand := st.Positions[i]
			beforeStop := !cand.Fix.After(*st.EventTime)
			legDistance := distance(cand.Lat, cand.Lon, next.Lat, next.Lon)
			legDuration := next.Fix.Sub(cand.Fix)
			legMoving := legDuration > 0 && legDistance/legDuration.Seconds() > minAverageSpeed
			if beforeStop || (!first && !legMoving) {
				break
			}
			start, next, first = cand, cand, false
		}
		add(contracts.EventDeviceMoving, start)
	}
	return events
}

// appendMotionPosition adds an in-order (latest) position to the deque and
// prunes it so the oldest kept position is the newest one that is at least
// minDuration older than the last.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.cache.CacheManager#appendPosition/#updatePosition
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (new trip logic branch).
func appendMotionPosition(st *newMotionState, p contracts.Position, minDuration time.Duration) {
	s := snapOf(p)
	if n := len(st.Positions); n > 0 {
		prev := st.Positions[n-1]
		if s.Fix.Before(prev.Fix) {
			return
		}
		if s.Fix.Equal(prev.Fix) {
			if s.Server.Before(prev.Server) {
				return
			}
			st.Positions = st.Positions[:n-1]
		}
	}
	st.Positions = append(st.Positions, s)
	lastTime := s.Fix
	prune := 0
	for i := 1; i < len(st.Positions) && lastTime.Sub(st.Positions[i].Fix) >= minDuration; i++ {
		prune++
	}
	if over := len(st.Positions) - prune - maxMotionPositions; over > 0 {
		prune += over
	}
	if prune > 0 {
		st.Positions = append([]motionSnap(nil), st.Positions[prune:]...)
	}
}

// updateNewMotion is the MotionEventHandler.handleNewLogic step for one
// in-order position: initialise the event position from the current
// position when none is stored, run the processor, then append the position
// to the deque (upstream PostProcessHandler runs after the event handlers).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.MotionEventHandler#handleNewLogic @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func updateNewMotion(st *newMotionState, p contracts.Position, c newMotionConfig) []contracts.NewEvent {
	if st.EventTime == nil {
		st.setEvent(snapOf(p))
	}
	evs := processNewMotion(st, p, c)
	appendMotionPosition(st, p, c.MinDuration)
	return evs
}

// ---------------------------------------------------------------- overspeed (TC-13-003)

// overspeedConfig are the resolved overspeed parameters.
type overspeedConfig struct {
	// Multiplier scales the limit into the trigger threshold (upstream
	// event.overspeed.thresholdMultiplier, default 1.0).
	Multiplier float64
	// Hysteresis (m/s) lowers the exit threshold below limit*multiplier;
	// 0 reproduces upstream exactly.
	Hysteresis  float64
	MinDuration time.Duration
}

// updateOverspeed advances the overspeed state machine and returns one
// deviceOverspeed event per episode once the speed stayed above the
// threshold (limit * multiplier) for MinDuration. A zero limit clears the
// state.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.state.OverspeedProcessor @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// With Hysteresis == 0 the semantics are upstream-exact: the episode starts
// when speed > limit*multiplier and ends as soon as speed <= limit*multiplier.
// TrackCore extension: with Hysteresis > 0 the episode only ends when speed
// <= limit*multiplier - Hysteresis; speeds inside that band keep the episode
// alive without producing events, so noise around the threshold does not
// split one episode into several events.
func updateOverspeed(st *overspeedState, p contracts.Position, limit float64, c overspeedConfig,
	geofenceID *uuid.UUID) *contracts.NewEvent {
	if limit <= 0 {
		*st = overspeedState{}
		return nil
	}
	mult := c.Multiplier
	if mult <= 0 {
		mult = 1
	}
	hysteresis := c.Hysteresis
	if hysteresis < 0 {
		hysteresis = 0
	}
	threshold := limit * mult
	if st.Active {
		if p.Speed <= threshold-hysteresis {
			*st = overspeedState{}
			return nil
		}
		if p.Speed <= threshold {
			return nil // inside the hysteresis band: episode continues, no event check
		}
	} else {
		if p.Speed <= threshold {
			return nil
		}
		t := p.FixTime.UTC()
		*st = overspeedState{Active: true, Since: &t, GeofenceID: geofenceID}
	}
	if st.Since == nil || p.FixTime.Sub(*st.Since) < c.MinDuration {
		return nil
	}
	ev := newEvent(p, contracts.EventDeviceOverspeed, fmt.Sprintf("%s:%s:%d", contracts.EventDeviceOverspeed, p.DeviceID, p.ID),
		map[string]any{"speed": p.Speed, "speedLimit": limit})
	if st.GeofenceID != nil {
		g := *st.GeofenceID
		ev.GeofenceID = &g
		ev.Attributes["geofenceId"] = g.String()
	}
	st.Since, st.GeofenceID = nil, nil
	return &ev
}

// geofenceLimit selects the geofence speed limit: the highest positive
// speedLimit (or the lowest with preferLowest), ties broken by id.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.OverspeedEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func geofenceLimit(gs []contracts.GeofenceInfo, preferLowest bool) (float64, *uuid.UUID) {
	sorted := append([]contracts.GeofenceInfo(nil), gs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID.String() < sorted[j].ID.String() })
	var best float64
	var id *uuid.UUID
	for _, g := range sorted {
		l, ok := numAttr(g.Attributes, "speedLimit")
		if !ok || l <= 0 {
			continue
		}
		if best == 0 || (preferLowest && l < best) || (!preferLowest && l > best) {
			best = l
			gid := g.ID
			id = &gid
		}
	}
	return best, id
}

// ---------------------------------------------------------------- proximity (TC-13-008)

// proximityConfig are the resolved proximity distances (metres, 0 = off).
type proximityConfig struct {
	Enter         float64
	Exit          float64
	Unaccompanied float64
}

// metres per degree of latitude used by the bounding prefilter
// (upstream DistanceCalculator.getLatitudeDelta/getLongitudeDelta).
const metresPerDegree = 111320

func latitudeDelta(m float64) float64 { return m / metresPerDegree }

func longitudeDelta(m, lat float64) float64 {
	return m / (metresPerDegree * math.Cos(lat*math.Pi/180))
}

// boundedDistance returns +Inf when the points are outside the bounding
// box, the haversine distance otherwise.
func boundedDistance(lat1, lon1, lat2, lon2, latD, lonD float64) float64 {
	if math.Abs(lat1-lat2) > latD || math.Abs(lon1-lon2) > lonD {
		return math.Inf(1)
	}
	return distance(lat1, lon1, lat2, lon2)
}

// proximityChecks reports whether detectProximity can produce anything for
// this position (cheap pre-check before loading linked devices).
func proximityChecks(last *snapshot, motion bool, c proximityConfig) bool {
	if last == nil {
		return false
	}
	unaccompanied := c.Unaccompanied > 0 && !last.Motion && motion
	return c.Enter > 0 || c.Exit > 0 || unaccompanied
}

// detectProximity emits proximityEnter / proximityExit for every linked
// device whose latest position crossed the enter/exit distance between the
// previous and the current position of this device, and unaccompaniedMotion
// when the device starts moving with no linked device within
// unaccompaniedDistance. motion is the current position's motion flag;
// last.Motion the previous one.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.ProximityEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: upstream links devices through device→device permissions; the
// linked set is supplied by the caller (device attribute proximityDevices,
// else same group, else tenant), see consumer.go.
func detectProximity(p contracts.Position, last *snapshot, motion bool, linked []contracts.Position,
	c proximityConfig) []contracts.NewEvent {
	if len(linked) == 0 || last == nil {
		return nil
	}
	checkUnaccompanied := c.Unaccompanied > 0 && !last.Motion && motion
	if c.Enter <= 0 && c.Exit <= 0 && !checkUnaccompanied {
		return nil
	}
	maxDistance := math.Max(math.Max(c.Enter, c.Exit), c.Unaccompanied)
	latD, lonD := latitudeDelta(maxDistance), longitudeDelta(maxDistance, p.Latitude)
	var out []contracts.NewEvent
	anyAccompanied := false
	for _, lp := range linked {
		if lp.DeviceID == p.DeviceID {
			continue
		}
		dNew := boundedDistance(p.Latitude, p.Longitude, lp.Latitude, lp.Longitude, latD, lonD)
		dOld := boundedDistance(last.Latitude, last.Longitude, lp.Latitude, lp.Longitude, latD, lonD)
		attrs := func() map[string]any {
			return map[string]any{"linkedDeviceId": lp.DeviceID.String(), "distance": dNew}
		}
		switch {
		case c.Enter > 0 && dOld > c.Enter && dNew <= c.Enter:
			out = append(out, newEvent(p, contracts.EventProximityEnter,
				fmt.Sprintf("%s:%s:%d:%s", contracts.EventProximityEnter, p.DeviceID, p.ID, lp.DeviceID), attrs()))
		case c.Exit > 0 && dOld <= c.Exit && dNew > c.Exit:
			a := attrs()
			if math.IsInf(dNew, 1) {
				delete(a, "distance") // outside the prefilter box: exact distance not computed (JSON has no +Inf)
			}
			out = append(out, newEvent(p, contracts.EventProximityExit,
				fmt.Sprintf("%s:%s:%d:%s", contracts.EventProximityExit, p.DeviceID, p.ID, lp.DeviceID), a))
		}
		if dNew <= c.Unaccompanied {
			anyAccompanied = true
		}
	}
	if checkUnaccompanied && !anyAccompanied {
		out = append(out, newEvent(p, contracts.EventUnaccompaniedMotion,
			fmt.Sprintf("%s:%s:%d", contracts.EventUnaccompaniedMotion, p.DeviceID, p.ID), nil))
	}
	return out
}
