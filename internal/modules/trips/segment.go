package trips

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

// Config drives the deterministic segmentation (TC-09-001/002). Durations
// are wall-clock spans between fix times, distances are metres, speeds m/s.
//
// Two algorithms exist, as upstream: the default "new logic"
// (report.trip.newLogic=true in Traccar 6.17.0: NewMotionProcessor driven by
// MinDistance/MinDuration/StopGap/UseIgnition) and the legacy MotionProcessor
// (Legacy=true, driven by the Minimal* keys).
type Config struct {
	// Legacy selects the old MotionProcessor logic (upstream
	// report.trip.newLogic=false).
	Legacy bool `json:"legacy"`
	// MinDistance / MinDuration / StopGap drive the new logic (upstream
	// report.trip.minDistance 200 m, report.trip.minDuration 180 s,
	// report.trip.stopGap 3600 s).
	MinDistance float64       `json:"minDistance"`
	MinDuration time.Duration `json:"minDuration"`
	StopGap     time.Duration `json:"stopGap"`
	// MinimalTripDuration / MinimalTripDistance (legacy): a movement candidate becomes
	// a trip once it lasted at least this long OR covered this distance.
	MinimalTripDuration time.Duration `json:"minimalTripDuration"`
	MinimalTripDistance float64       `json:"minimalTripDistance"`
	// MinimalParkingDuration: a stop candidate becomes a stop once it lasted
	// at least this long (or immediately on ignition off with UseIgnition).
	MinimalParkingDuration time.Duration `json:"minimalParkingDuration"`
	// MinimalNoDataDuration: a gap of at least this long while in a trip
	// ends the trip at the last position before the gap (0 disables).
	MinimalNoDataDuration time.Duration `json:"minimalNoDataDuration"`
	// SpeedThreshold: speed above which a position counts as moving.
	SpeedThreshold float64 `json:"speedThreshold"`
	// UseIgnition: motion follows the ignition attribute when reported and
	// ignition off confirms a stop immediately.
	UseIgnition bool `json:"useIgnition"`
	// IgnoreOdometer: use totalDistance even when a device odometer exists.
	IgnoreOdometer bool `json:"ignoreOdometer"`
	// ProcessInvalid: include positions without a valid fix.
	ProcessInvalid bool `json:"processInvalid"`
	// FuelCapacity (litres) converts fuelLevel percentages into spent fuel.
	FuelCapacity float64 `json:"fuelCapacity"`
}

// Upstream defaults of the new-logic keys (config/Keys.java @45ae7321).
const (
	DefaultMinDistance = 200.0
	DefaultMinDuration = 180 * time.Second
	DefaultStopGap     = 3600 * time.Second
)

// ConfigFrom converts the server configuration (trips.* keys). The new logic
// is the default (upstream report.trip.newLogic=true) with upstream defaults
// for minDistance/minDuration/stopGap (core TripsConfig has no fields yet;
// Deps can override them).
func ConfigFrom(c config.TripsConfig) Config {
	return Config{
		MinDistance:            DefaultMinDistance,
		MinDuration:            DefaultMinDuration,
		StopGap:                DefaultStopGap,
		MinimalTripDuration:    c.MinimalTripDuration.Duration,
		MinimalTripDistance:    c.MinimalTripDistance,
		MinimalParkingDuration: c.MinimalParkingDuration.Duration,
		MinimalNoDataDuration:  c.MinimalNoDataDuration.Duration,
		SpeedThreshold:         c.SpeedThreshold,
		UseIgnition:            c.UseIgnition,
		ProcessInvalid:         c.ProcessInvalid,
	}
}

// Per-device override keys (upstream Keys.REPORT_TRIP_* names, resolved
// through DeviceDirectory.EffectiveAttributes: device > group chain > server).
const (
	AttrMinimalTripDuration    = "report.trip.minimalTripDuration"    // seconds
	AttrMinimalTripDistance    = "report.trip.minimalTripDistance"    // metres
	AttrMinimalParkingDuration = "report.trip.minimalParkingDuration" // seconds
	AttrMinimalNoDataDuration  = "report.trip.minimalNoDataDuration"  // seconds
	AttrUseIgnition            = "report.trip.useIgnition"
	AttrMinDistance            = "report.trip.minDistance" // metres (new logic)
	AttrMinDuration            = "report.trip.minDuration" // seconds (new logic)
	AttrStopGap                = "report.trip.stopGap"     // seconds (new logic)
	AttrIgnoreOdometer         = "report.ignoreOdometer"
	AttrSpeedThreshold         = "report.trip.speedThreshold" // m/s (TrackCore extension)
	AttrFuelCapacity           = "fuelCapacity"               // litres
)

// WithAttributes applies per-device overrides. Malformed or negative values
// are ignored so a bad attribute can never stop segmentation.
func (c Config) WithAttributes(attrs map[string]any) Config {
	secs := func(key string, dst *time.Duration) {
		if v, ok := number(attrs[key]); ok && v >= 0 {
			*dst = time.Duration(v * float64(time.Second))
		}
	}
	nonNeg := func(key string, dst *float64) {
		if v, ok := number(attrs[key]); ok && v >= 0 {
			*dst = v
		}
	}
	secs(AttrMinimalTripDuration, &c.MinimalTripDuration)
	secs(AttrMinimalParkingDuration, &c.MinimalParkingDuration)
	secs(AttrMinimalNoDataDuration, &c.MinimalNoDataDuration)
	secs(AttrMinDuration, &c.MinDuration)
	secs(AttrStopGap, &c.StopGap)
	nonNeg(AttrMinDistance, &c.MinDistance)
	nonNeg(AttrMinimalTripDistance, &c.MinimalTripDistance)
	nonNeg(AttrSpeedThreshold, &c.SpeedThreshold)
	nonNeg(AttrFuelCapacity, &c.FuelCapacity)
	if b, ok := boolean(attrs[AttrUseIgnition]); ok {
		c.UseIgnition = b
	}
	if b, ok := boolean(attrs[AttrIgnoreOdometer]); ok {
		c.IgnoreOdometer = b
	}
	return c
}

// Validate rejects nonsensical configurations.
func (c Config) Validate() error {
	if c.MinimalTripDuration < 0 || c.MinimalParkingDuration < 0 || c.MinimalNoDataDuration < 0 ||
		c.MinimalTripDistance < 0 || c.SpeedThreshold < 0 || c.FuelCapacity < 0 ||
		c.MinDistance < 0 || c.MinDuration < 0 || c.StopGap < 0 {
		return fmt.Errorf("trips: configuration values must be non-negative")
	}
	if !c.Legacy && c.MinDuration <= 0 {
		return fmt.Errorf("trips: report.trip.minDuration must be positive")
	}
	return nil
}

// ---------------------------------------------------------------- attribute helpers

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func boolean(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	case float64:
		return x != 0, true
	case int:
		return x != 0, true
	case int64:
		return x != 0, true
	}
	return false, false
}

func numPtr(attrs map[string]any, key string) *float64 {
	if v, ok := number(attrs[key]); ok {
		return &v
	}
	return nil
}

// ---------------------------------------------------------------- snapshots

// snap is the compact, JSON-serialisable part of a position the segmenter
// needs at segment boundaries (persisted in trip_state and as row boundary).
type snap struct {
	ID        int64     `json:"id"`
	Fix       time.Time `json:"t"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	Speed     float64   `json:"spd"`
	Address   *string   `json:"addr,omitempty"`
	Total     float64   `json:"td"`
	Odometer  float64   `json:"odo,omitempty"`
	Hours     *float64  `json:"h,omitempty"`
	FuelUsed  *float64  `json:"fu,omitempty"`
	Fuel      *float64  `json:"f,omitempty"`
	FuelLevel *float64  `json:"fl,omitempty"`
	Ignition  *bool     `json:"ign,omitempty"`
	Driver    string    `json:"drv,omitempty"`
	// CumIgn is the cumulative ignition-on seconds of the device stream up
	// to this position (new logic: segment engine-hours fallback = end-start).
	CumIgn float64 `json:"ci,omitempty"`
}

func snapOf(p contracts.Position) snap {
	s := snap{ID: p.ID, Fix: p.FixTime.UTC(), Lat: p.Latitude, Lon: p.Longitude, Speed: p.Speed,
		Address: p.Address, Total: p.TotalDistance}
	a := p.Attributes
	if v, ok := number(a["odometer"]); ok {
		s.Odometer = v
	}
	s.Hours = numPtr(a, "hours")
	s.FuelUsed = numPtr(a, "fuelUsed")
	s.Fuel = numPtr(a, "fuel")
	s.FuelLevel = numPtr(a, "fuelLevel")
	if b, ok := boolean(a["ignition"]); ok {
		s.Ignition = &b
	}
	if d, ok := a["driverUniqueId"].(string); ok {
		s.Driver = d
	}
	return s
}

// key is the (fixTime, id) total order used by PositionReader.Range.
type key struct {
	Fix time.Time
	ID  int64
}

func keyOf(p contracts.Position) key { return key{p.FixTime.UTC(), p.ID} }

// after reports a > b in (fixTime, id) order.
func (a key) after(b key) bool {
	if a.Fix.Equal(b.Fix) {
		return a.ID > b.ID
	}
	return a.Fix.After(b.Fix)
}

// acc accumulates per-run aggregates.
type acc struct {
	MaxSpeed float64 `json:"max"`
	IgnOn    float64 `json:"ign"` // seconds with ignition on
}

func (a *acc) add(s snap) {
	if s.Speed > a.MaxSpeed {
		a.MaxSpeed = s.Speed
	}
}

func (a acc) merge(b acc) acc {
	return acc{MaxSpeed: math.Max(a.MaxSpeed, b.MaxSpeed), IgnOn: a.IgnOn + b.IgnOn}
}

// State is the persisted streaming segmenter state.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.session.state.MotionState
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562: Streak = motionStreak (confirmed
// state), Motion = motionState (raw state of the last position), Cand =
// motionPositionId/motionTime/motionDistance (flip point awaiting confirmation).
//
// New logic (default): Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.state.NewMotionState + the report loop state of
// ReportUtils.slowTripsAndStops @45ae7321fe56688ca26f2f5b62e6dbb7a4737562:
// Streak = motionStreak, Ev* = eventTime/eventLatitude/eventLongitude,
// Deque = the motion positions deque (bounded to the minDuration window plus
// one older position), MaxSpeed = running maxSpeed since the last event,
// TripStart/StopStart = startPosition of the trips resp. stops pass.
type State struct {
	Started  bool  `json:"started"`
	Streak   bool  `json:"streak"`
	Motion   bool  `json:"motion"`
	SegStart *snap `json:"segStart,omitempty"`
	SegAcc   acc   `json:"segAcc"`
	Cand     *snap `json:"cand,omitempty"`
	CandAcc  acc   `json:"candAcc"`
	Last     *snap `json:"last,omitempty"`

	EvFix     time.Time `json:"evt,omitempty"`
	EvLat     float64   `json:"evLat,omitempty"`
	EvLon     float64   `json:"evLon,omitempty"`
	Deque     []snap    `json:"dq,omitempty"`
	MaxSpeed  float64   `json:"ms,omitempty"`
	TripStart *snap     `json:"ts,omitempty"`
	StopStart *snap     `json:"ss,omitempty"`
	CumIgn    float64   `json:"ci,omitempty"`
}

// clone deep-copies the mutable parts (checkpoints must not alias).
func (s State) clone() State {
	c := s
	c.Deque = append([]snap(nil), s.Deque...)
	cp := func(p *snap) *snap {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	c.SegStart, c.Cand, c.Last, c.TripStart, c.StopStart = cp(s.SegStart), cp(s.Cand), cp(s.Last), cp(s.TripStart), cp(s.StopStart)
	return c
}

// anchor returns the start of the segment that follows a checkpoint (new
// logic): every segment emitted after the checkpoint starts at or after it.
func (s State) anchor() *snap {
	if s.TripStart != nil {
		return s.TripStart
	}
	return s.StopStart
}

// LastKey returns the (fixTime,id) of the last accepted position.
func (s State) LastKey() (key, bool) {
	if s.Last == nil {
		return key{}, false
	}
	return key{s.Last.Fix, s.Last.ID}, true
}

// ---------------------------------------------------------------- segments

const (
	kindTrip = "trip"
	kindStop = "stop"
)

// segmentNS namespaces deterministic segment ids.
var segmentNS = uuid.MustParse("0b6f3f9e-6a51-4c43-9a6f-7d1f3f0c9a10")

// segment is a computed trip or stop (internal superset of contracts.Trip/Stop).
type segment struct {
	Kind        string    `json:"kind"`
	Open        bool      `json:"open"`
	ID          uuid.UUID `json:"id"`
	DeviceID    uuid.UUID `json:"deviceId"`
	Start       snap      `json:"start"`
	End         snap      `json:"end"`
	Distance    float64   `json:"distance"`
	AvgSpeed    float64   `json:"averageSpeed"`
	MaxSpeed    float64   `json:"maxSpeed"`
	Duration    int64     `json:"duration"`
	SpentFuel   float64   `json:"spentFuel"`
	StartOdo    float64   `json:"startOdometer"`
	EndOdo      float64   `json:"endOdometer"`
	EngineHours int64     `json:"engineHours"`
	Idle        bool      `json:"idle"`
	Driver      string    `json:"driver,omitempty"`
	// Ckpt (new logic) is the segmenter state right after the position at
	// which this segment was closed; it is the exact late-data recompute
	// anchor (persisted in the row's boundary document, never fingerprinted).
	Ckpt *State `json:"-"`
}

func segmentID(device uuid.UUID, kind string, start snap) uuid.UUID {
	return uuid.NewSHA1(segmentNS, []byte(fmt.Sprintf("%s|%s|%d|%d", device, kind, start.ID, start.Fix.UnixNano())))
}

// Segmenter is a streaming, deterministic trip/stop segmenter. Positions
// must be pushed in ascending (fixTime, id) order; older or equal positions
// are rejected (callers replay a window instead, see Service.rebuild).
type Segmenter struct {
	cfg    Config
	device uuid.UUID
	st     State
	closed []segment
	trace  *[]motionEvent // tests: records new-logic motion events
}

// NewSegmenter creates an empty segmenter.
func NewSegmenter(cfg Config, device uuid.UUID) *Segmenter {
	return &Segmenter{cfg: cfg, device: device}
}

// Restore continues from a persisted state.
func Restore(cfg Config, device uuid.UUID, st State) *Segmenter {
	return &Segmenter{cfg: cfg, device: device, st: st}
}

// resume starts at a known segment boundary: the confirmed state is the
// boundary segment's kind (see Service.rebuild for why this is exact).
func (g *Segmenter) resume(trip bool, start snap) {
	s := start
	g.st = State{Started: true, Streak: trip, Motion: trip, SegStart: &s, Last: &s}
	g.st.SegAcc.add(s)
	g.closed = nil
}

// State returns a copy of the current state.
func (g *Segmenter) State() State { return g.st }

// Drain returns and clears the segments closed since the last call.
func (g *Segmenter) Drain() []segment {
	out := g.closed
	g.closed = nil
	return out
}

// motion is the upstream Position.KEY_MOTION flag: the `motion` attribute when
// reported, else speed > threshold (Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.MotionHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562).
func (g *Segmenter) motion(p contracts.Position) bool {
	if b, ok := p.Attributes["motion"].(bool); ok {
		return b
	}
	return p.Speed > g.cfg.SpeedThreshold
}

func ignitionOf(p contracts.Position) (bool, bool) {
	return boolean(p.Attributes["ignition"])
}

// Accepts reports whether p passes the validity filters.
func (g *Segmenter) Accepts(p contracts.Position) bool {
	return !p.Outdated && (p.Valid || g.cfg.ProcessInvalid)
}

// Push feeds one position and returns whether it was accepted. Positions
// not after the last accepted (fixTime, id) are rejected.
func (g *Segmenter) Push(p contracts.Position) bool {
	if !g.Accepts(p) {
		return false
	}
	st := &g.st
	if st.Last != nil && !keyOf(p).after(key{st.Last.Fix, st.Last.ID}) {
		return false
	}
	if g.device == uuid.Nil {
		g.device = p.DeviceID
	}
	if g.cfg.Legacy {
		g.pushLegacy(p)
	} else {
		g.pushNew(p)
	}
	return true
}

// ---------------------------------------------------------------- new logic (default)

// motionEvent is a deviceMoving (Moving=true) / deviceStopped event at a position.
type motionEvent struct {
	Moving bool
	At     snap
}

// earthRadius is upstream DistanceCalculator.EQUATORIAL_EARTH_RADIUS.
const earthRadius = 6378137.0

// distanceM is a port of org.traccar.helper.DistanceCalculator#distance
// (haversine on the equatorial radius) @45ae7321.
func distanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dlong := (lon2 - lon1) * rad
	dlat := (lat2 - lat1) * rad
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dlong/2)*math.Sin(dlong/2)
	return earthRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func snapDistance(a, b snap) float64 { return distanceM(a.Lat, a.Lon, b.Lat, b.Lon) }

// pushNew is the per-position body of ReportUtils.slowTripsAndStops (new
// logic branch) around NewMotionProcessor.updateState, with both report
// passes (trips and stops) assembled in one stream.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.reports.common.ReportUtils#slowTripsAndStops and
// org.traccar.session.cache.CacheManager#appendPosition/updatePosition
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562:
//   - first position: motionStreak = ignition (useIgnition and reported) else
//     KEY_MOTION; event position = first position; the pass whose kind
//     matches starts at it; maxSpeed = its speed;
//   - maxSpeed = max(maxSpeed, speed) before updateState; every event of the
//     position carries maxSpeed, which is then reset to 0;
//   - the position is appended to the deque AFTER updateState; a position with
//     the same fix time as the deque tail replaces it (CacheManager); the
//     deque is trimmed while last.fix - second.fix >= minDuration.
func (g *Segmenter) pushNew(p contracts.Position) {
	st := &g.st
	s := snapOf(p)
	if !st.Started {
		init := g.motion(p)
		if g.cfg.UseIgnition {
			if b, ok := ignitionOf(p); ok {
				init = b
			}
		}
		st.Started, st.Streak = true, init
		st.EvFix, st.EvLat, st.EvLon = s.Fix, s.Lat, s.Lon
		st.MaxSpeed = s.Speed
		start := s
		if init {
			st.TripStart = &start
		} else {
			st.StopStart = &start
		}
		st.Deque = []snap{s}
		st.Last = &s
		return
	}
	last := *st.Last
	if dt := s.Fix.Sub(last.Fix); last.Ignition != nil && *last.Ignition && (g.cfg.StopGap <= 0 || dt <= g.cfg.StopGap) {
		st.CumIgn += dt.Seconds()
	}
	s.CumIgn = st.CumIgn
	st.MaxSpeed = math.Max(st.MaxSpeed, s.Speed)
	before := len(g.closed)
	if evs := g.updateMotion(p, s); len(evs) > 0 {
		if g.trace != nil {
			*g.trace = append(*g.trace, evs...)
		}
		for _, ev := range evs {
			g.assemble(ev, st.MaxSpeed)
		}
		st.MaxSpeed = 0
	}
	// append (CacheManager.appendPosition: equal fix time replaces the tail)
	if n := len(st.Deque); n > 0 && st.Deque[n-1].Fix.Equal(s.Fix) {
		st.Deque = st.Deque[:n-1]
	}
	st.Deque = append(st.Deque, s)
	for len(st.Deque) > 1 && s.Fix.Sub(st.Deque[1].Fix) >= g.cfg.MinDuration {
		st.Deque = st.Deque[1:]
	}
	st.Deque = append([]snap(nil), st.Deque...) // drop the trimmed prefix's backing array
	st.Last = &s
	if len(g.closed) > before {
		ck := st.clone()
		for i := before; i < len(g.closed); i++ {
			g.closed[i].Ckpt = &ck
		}
	}
}

// updateMotion is NewMotionProcessor.updateState.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.state.NewMotionProcessor#updateState/addEvent
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562. Durations are compared in
// seconds instead of milliseconds (identical ratios); the gap distance is
// Position.Distance (upstream KEY_DISTANCE, metres from the previous position).
func (g *Segmenter) updateMotion(p contracts.Position, s snap) []motionEvent {
	st := &g.st
	var evs []motionEvent
	add := func(moving bool, at snap) {
		evs = append(evs, motionEvent{Moving: moving, At: at})
		st.EvFix, st.EvLat, st.EvLon = at.Fix, at.Lat, at.Lon
	}
	if g.cfg.UseIgnition {
		if ign, ok := ignitionOf(p); ok {
			if st.Streak != ign {
				st.Streak = ign
				add(ign, s)
			}
			return evs
		}
	}
	if len(st.Deque) == 0 {
		return evs
	}
	minDistance := g.cfg.MinDistance
	minAverageSpeed := minDistance / g.cfg.MinDuration.Seconds()
	last := st.Deque[len(st.Deque)-1]
	gap := s.Fix.Sub(last.Fix).Seconds()
	gapDistance := p.Distance
	gapAverageSpeed := math.NaN()
	if gap > 0 {
		gapAverageSpeed = gapDistance / gap
	}
	if gap > g.cfg.StopGap.Seconds() && gapDistance >= minDistance && gapAverageSpeed > minAverageSpeed {
		if st.Streak {
			add(false, last)
		}
		add(true, last)
		add(false, s)
		st.Streak = false
		return evs
	}
	if st.Streak {
		for i := len(st.Deque) - 1; i >= 0; i-- {
			if snapDistance(st.Deque[i], s) >= minDistance {
				return evs
			}
		}
		oldest := st.Deque[0]
		if s.Fix.Sub(oldest.Fix) >= g.cfg.MinDuration {
			st.Streak = false
			add(false, s)
		}
		return evs
	}
	if distanceM(st.EvLat, st.EvLon, s.Lat, s.Lon) >= minDistance {
		st.Streak = true
		start, next, nextIsPosition := s, s, true
		for i := len(st.Deque) - 1; i >= 0; i-- {
			c := st.Deque[i]
			beforeStop := !c.Fix.After(st.EvFix)
			legDistance := snapDistance(c, next)
			legDuration := next.Fix.Sub(c.Fix).Seconds()
			legMoving := legDuration > 0 && legDistance/legDuration > minAverageSpeed
			if beforeStop || (!nextIsPosition && !legMoving) {
				break
			}
			start, next, nextIsPosition = c, c, false
		}
		add(true, start)
	}
	return evs
}

// assemble turns motion events into trips and stops exactly like the two
// passes of ReportUtils.slowTripsAndStops: a moving event starts a trip and
// ends the current stop; a stopped event ends the current trip (with the
// event's maxSpeed) and starts a stop.
func (g *Segmenter) assemble(ev motionEvent, maxSpeed float64) {
	st := &g.st
	at := ev.At
	if ev.Moving {
		if st.StopStart != nil {
			g.closed = append(g.closed, g.buildNew(false, *st.StopStart, at, 0, false))
			st.StopStart = nil
		}
		st.TripStart = &at
		return
	}
	if st.TripStart != nil {
		g.closed = append(g.closed, g.buildNew(true, *st.TripStart, at, maxSpeed, false))
		st.TripStart = nil
	}
	st.StopStart = &at
}

func (g *Segmenter) buildNew(trip bool, start, end snap, maxSpeed float64, open bool) segment {
	return g.build(trip, start, end, acc{MaxSpeed: maxSpeed, IgnOn: end.CumIgn - start.CumIgn}, open)
}

// ---------------------------------------------------------------- legacy logic

// pushLegacy is the legacy MotionProcessor (upstream report.trip.newLogic=false).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.session.state.MotionProcessor
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (driven by
// report.trip.minimalTrip*/minimalParking/minimalNoData/useIgnition): motion
// is KEY_MOTION (MotionHandler); ignition off only confirms a stop
// immediately; after a no-data gap the trip ends at the last position and the
// current position is not evaluated (upstream returns). Deviation: maxSpeed
// is the true maximum over the segment's positions.
func (g *Segmenter) pushLegacy(p contracts.Position) {
	st := &g.st
	s := snapOf(p)
	if !st.Started {
		m := g.motion(p)
		st.Started, st.Streak, st.Motion = true, m, m
		st.SegStart, st.Last = &s, &s
		st.SegAcc = acc{}
		st.SegAcc.add(s)
		return
	}
	last := *st.Last
	dt := s.Fix.Sub(last.Fix)
	noData := g.cfg.MinimalNoDataDuration
	if st.Streak && noData > 0 && dt >= noData {
		// trip ends at the last position before the gap; upstream returns
		// without evaluating the current position (motionState=false)
		g.emit(true, *st.SegStart, last, st.SegAcc.merge(st.CandAcc))
		l := last
		st.Streak, st.Motion = false, false
		st.SegStart, st.Cand = &l, nil
		st.SegAcc, st.CandAcc = acc{}, acc{}
		st.SegAcc.add(l)
		st.SegAcc.add(s)
		st.Last = &s
		return
	}
	cur := &st.SegAcc
	if st.Cand != nil {
		cur = &st.CandAcc
	}
	if last.Ignition != nil && *last.Ignition && (noData <= 0 || dt < noData) {
		cur.IgnOn += dt.Seconds()
	}
	cur.add(s)
	st.Last = &s

	newState := g.motion(p)
	if st.Motion == newState {
		if st.Cand != nil {
			dur := s.Fix.Sub(st.Cand.Fix)
			generate := false
			if newState {
				generate = dur >= g.cfg.MinimalTripDuration || s.Total-st.Cand.Total >= g.cfg.MinimalTripDistance
			} else {
				generate = dur >= g.cfg.MinimalParkingDuration ||
					(g.cfg.UseIgnition && s.Ignition != nil && !*s.Ignition)
			}
			if generate {
				g.emit(st.Streak, *st.SegStart, *st.Cand, st.SegAcc)
				st.Streak = newState
				st.SegStart, st.SegAcc = st.Cand, st.CandAcc
				st.Cand, st.CandAcc = nil, acc{}
			}
		}
	} else {
		st.Motion = newState
		if st.Streak == newState {
			// candidate cancelled: the run belongs to the confirmed segment
			st.SegAcc = st.SegAcc.merge(st.CandAcc)
			st.Cand, st.CandAcc = nil, acc{}
		} else {
			c := s
			st.Cand = &c
			st.CandAcc = acc{}
			st.CandAcc.add(s)
		}
	}
}

func (g *Segmenter) emit(trip bool, start, end snap, a acc) {
	g.closed = append(g.closed, g.build(trip, start, end, a, false))
}

// Open returns the trailing (not yet confirmed-closed) segment, or nil.
// Upstream reports include it as the last trip/stop (ReportUtils
// slowTripsAndStops: "if (startPosition != null) ... lastPosition"). With the
// new logic it is included even when it has zero duration (start == last), as
// upstream does; trip maxSpeed is the running maxSpeed.
func (g *Segmenter) Open() *segment {
	st := g.st
	if !g.cfg.Legacy {
		if !st.Started || st.Last == nil {
			return nil
		}
		if st.TripStart != nil {
			s := g.buildNew(true, *st.TripStart, *st.Last, st.MaxSpeed, true)
			return &s
		}
		if st.StopStart != nil {
			s := g.buildNew(false, *st.StopStart, *st.Last, 0, true)
			return &s
		}
		return nil
	}
	if !st.Started || st.SegStart == nil || st.Last == nil || st.SegStart.ID == st.Last.ID {
		return nil
	}
	s := g.build(st.Streak, *st.SegStart, *st.Last, st.SegAcc.merge(st.CandAcc), true)
	return &s
}

// build computes segment aggregates.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.reports.common.ReportUtils
// calculateTrip/calculateStop/calculateFuel and helper.model.PositionUtil.calculateDistance
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562. Deviations: SI units (m/s,
// seconds); maxSpeed is the upstream event maxSpeed with the new logic and
// the true maximum over the segment's positions with the legacy logic;
// engine hours fall back to accumulated ignition-on time when the device
// does not report `hours`; refuel/drain events are not netted from fuel-level
// deltas (events module depends on trips, so trips cannot read events).
func (g *Segmenter) build(trip bool, start, end snap, a acc, open bool) segment {
	kind := kindStop
	if trip {
		kind = kindTrip
	}
	seg := segment{Kind: kind, Open: open, DeviceID: g.device, Start: start, End: end, MaxSpeed: a.MaxSpeed}
	seg.ID = segmentID(g.device, kind, start)
	useOdo := !g.cfg.IgnoreOdometer && start.Odometer != 0 && end.Odometer != 0
	if useOdo {
		seg.Distance = end.Odometer - start.Odometer
		seg.StartOdo, seg.EndOdo = start.Odometer, end.Odometer
	} else {
		seg.Distance = end.Total - start.Total
		seg.StartOdo, seg.EndOdo = start.Total, end.Total
	}
	d := end.Fix.Sub(start.Fix)
	seg.Duration = int64(d / time.Second)
	if secs := d.Seconds(); secs > 0 {
		seg.AvgSpeed = seg.Distance / secs
	}
	switch {
	case start.FuelUsed != nil && end.FuelUsed != nil:
		seg.SpentFuel = *end.FuelUsed - *start.FuelUsed
	case start.Fuel != nil && end.Fuel != nil:
		seg.SpentFuel = *start.Fuel - *end.Fuel
	case start.FuelLevel != nil && end.FuelLevel != nil && g.cfg.FuelCapacity > 0:
		seg.SpentFuel = (*start.FuelLevel - *end.FuelLevel) / 100 * g.cfg.FuelCapacity
	}
	if start.Hours != nil && end.Hours != nil {
		// upstream Position.KEY_HOURS is milliseconds
		seg.EngineHours = int64(math.Round((*end.Hours - *start.Hours) / 1000))
	} else {
		seg.EngineHours = int64(math.Round(a.IgnOn))
	}
	if seg.EngineHours < 0 {
		seg.EngineHours = 0
	}
	if trip {
		seg.Driver = start.Driver
		if seg.Driver == "" {
			seg.Driver = end.Driver
		}
	} else {
		seg.Idle = seg.EngineHours > 0 && seg.EngineHours*2 >= seg.Duration
	}
	return seg
}

// Segment is the pure, deterministic segmentation of a device's positions
// (TC-09-001..005). Input order and exact duplicates (same position id) do
// not matter: positions are sorted by (fixTime, id) and deduplicated. The
// trailing open segment is included, matching upstream report semantics.
func Segment(positions []contracts.Position, cfg Config) (trips []contracts.Trip, stops []contracts.Stop) {
	segs := segmentAll(positions, cfg)
	for _, s := range segs {
		if s.Kind == kindTrip {
			trips = append(trips, s.trip(0))
		} else {
			stops = append(stops, s.stop(0))
		}
	}
	return trips, stops
}

func segmentAll(positions []contracts.Position, cfg Config) []segment {
	ps := append([]contracts.Position(nil), positions...)
	sort.SliceStable(ps, func(i, j int) bool { return keyOf(ps[j]).after(keyOf(ps[i])) })
	var device uuid.UUID
	if len(ps) > 0 {
		device = ps[0].DeviceID
	}
	g := NewSegmenter(cfg, device)
	seen := map[int64]bool{}
	for _, p := range ps {
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		g.Push(p)
	}
	out := g.Drain()
	if o := g.Open(); o != nil {
		out = append(out, *o)
	}
	return out
}
