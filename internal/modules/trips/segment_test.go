package trips

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

var (
	t0      = time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	testDev = uuid.MustParse("8c1f6a52-6f0e-4d33-9b0c-6d1f00000001")
)

// builder generates deterministic position fixtures (one per minute offset).
type builder struct {
	dev   uuid.UUID
	ps    []contracts.Position
	total float64
	id    int64
}

func newBuilder(dev uuid.UUID) *builder { return &builder{dev: dev, id: 1000} }

// at adds a position `min` minutes after t0 that moved `dist` metres since
// the previous one.
func (b *builder) at(min int, speed, dist float64, attrs map[string]any) *builder {
	b.id++
	b.total += dist
	if attrs == nil {
		attrs = map[string]any{}
	}
	// geometry follows the travelled distance (eastwards along latitude 52)
	// so the geographic new logic sees the same movement as totalDistance.
	b.ps = append(b.ps, contracts.Position{ID: b.id, DeviceID: b.dev, FixTime: t0.Add(time.Duration(min) * time.Minute),
		Valid: true, Latitude: 52, Longitude: 13 + b.total/(111319.49*math.Cos(52*math.Pi/180)), Speed: speed,
		Distance: dist, TotalDistance: b.total, Attributes: attrs})
	return b
}

// span adds positions for minutes [from, to).
func (b *builder) span(from, to int, speed, dist float64, attrs func(min int) map[string]any) *builder {
	for m := from; m < to; m++ {
		var a map[string]any
		if attrs != nil {
			a = attrs(m)
		}
		b.at(m, speed, dist, a)
	}
	return b
}

// defaultCfg is the service default: upstream 6.17.0 new logic.
func defaultCfg() Config {
	return ConfigFrom(config.Default().Trips)
}

// legacyCfg selects the old MotionProcessor logic (report.trip.newLogic=false).
func legacyCfg() Config {
	c := ConfigFrom(config.Default().Trips)
	c.Legacy = true
	return c
}

func pos(b *builder, min int) contracts.Position {
	for _, p := range b.ps {
		if p.FixTime.Equal(t0.Add(time.Duration(min) * time.Minute)) {
			return p
		}
	}
	panic("no position at minute")
}

func mins(t time.Time) int { return int(t.Sub(t0) / time.Minute) }

type span struct{ from, to int }

func tripSpans(ts []contracts.Trip) []span {
	var out []span
	for _, t := range ts {
		out = append(out, span{mins(t.StartTime), mins(t.EndTime)})
	}
	return out
}

func stopSpans(ss []contracts.Stop) []span {
	var out []span
	for _, s := range ss {
		out = append(out, span{mins(s.StartTime), mins(s.EndTime)})
	}
	return out
}

func wantSpans(t *testing.T, what string, got, want []span) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s spans: got %v, want %v", what, got, want)
	}
}

// TC-09-001 / TC-09-003 / TC-09-004: speed-based segmentation with
// distance, duration, average and maximum speed.
func TestSegmentSpeedBased(t *testing.T) {
	b := newBuilder(testDev)
	b.span(0, 10, 0, 0, nil)
	b.at(10, 10, 0, nil)
	b.span(11, 30, 10, 600, nil)
	b.at(30, 0, 600, nil)
	b.span(31, 45, 0, 0, nil)
	trips, stops := Segment(b.ps, legacyCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{10, 30}})
	wantSpans(t, "stops", stopSpans(stops), []span{{0, 10}, {30, 44}})
	tr := trips[0]
	if tr.Distance != 12000 || tr.Duration != 1200 || tr.AverageSpeed != 10 || tr.MaxSpeed != 10 {
		t.Fatalf("trip aggregates: %+v", tr)
	}
	if tr.StartPositionID != pos(b, 10).ID || tr.EndPositionID != pos(b, 30).ID {
		t.Fatalf("trip boundary positions: %+v", tr)
	}
	if tr.StartOdometer != 0 || tr.EndOdometer != 12000 {
		t.Fatalf("odometer from totalDistance: %+v", tr)
	}
	if stops[0].Duration != 600 || stops[0].Idle || stops[0].EngineHours != 0 {
		t.Fatalf("parking stop: %+v", stops[0])
	}
	if trips[0].ID == uuid.Nil || stops[0].ID == stops[1].ID {
		t.Fatal("segment ids must be deterministic and distinct")
	}
	// only the trailing (ongoing) segment is open
	if trips[0].Open || stops[0].Open || !stops[1].Open {
		t.Fatalf("open flags: trip=%v stop0=%v stop1=%v", trips[0].Open, stops[0].Open, stops[1].Open)
	}
}

// TC-09-002: minimal trip duration/distance and minimal parking duration.
func TestSegmentMinimumFiltering(t *testing.T) {
	t.Run("short movement is absorbed into the stop", func(t *testing.T) {
		b := newBuilder(testDev)
		b.span(0, 10, 0, 0, nil).span(10, 12, 3, 100, nil).span(12, 30, 0, 0, nil)
		trips, stops := Segment(b.ps, legacyCfg())
		wantSpans(t, "trips", tripSpans(trips), nil)
		wantSpans(t, "stops", stopSpans(stops), []span{{0, 29}})
	})
	short := func() *builder {
		b := newBuilder(testDev)
		b.span(0, 11, 10, 600, nil).span(11, 14, 0, 0, nil).span(14, 31, 10, 600, nil).span(31, 41, 0, 0, nil)
		return b
	}
	t.Run("short stop is absorbed into the trip", func(t *testing.T) {
		trips, stops := Segment(short().ps, legacyCfg())
		wantSpans(t, "trips", tripSpans(trips), []span{{0, 31}})
		wantSpans(t, "stops", stopSpans(stops), []span{{31, 40}})
		if trips[0].Distance != 16200 { // totalDistance 16800 at minute 31 minus 600 at minute 0
			t.Fatalf("distance %v", trips[0].Distance)
		}
	})
	t.Run("configurable parking duration splits the trip", func(t *testing.T) {
		cfg := legacyCfg()
		cfg.MinimalParkingDuration = 2 * time.Minute
		trips, stops := Segment(short().ps, cfg)
		wantSpans(t, "trips", tripSpans(trips), []span{{0, 11}, {14, 31}})
		wantSpans(t, "stops", stopSpans(stops), []span{{11, 14}, {31, 40}})
	})
	t.Run("duration alone confirms a slow trip", func(t *testing.T) {
		b := newBuilder(testDev)
		b.span(0, 5, 0, 0, nil).span(5, 20, 1, 20, nil).span(20, 30, 0, 0, nil)
		trips, _ := Segment(b.ps, legacyCfg())
		wantSpans(t, "trips", tripSpans(trips), []span{{5, 20}})
		cfg := legacyCfg()
		cfg.MinimalTripDuration = time.Hour
		trips, _ = Segment(b.ps, cfg)
		wantSpans(t, "trips with 1h minimum", tripSpans(trips), nil)
	})
}

// TC-09-002: no-data gaps split trips (legacy minimalNoDataDuration). As
// upstream MotionProcessor, the position after the gap is not evaluated, so
// the next trip starts at the following position.
func TestSegmentNoDataGap(t *testing.T) {
	b := newBuilder(testDev)
	b.span(0, 11, 10, 600, nil).at(130, 10, 0, nil).span(131, 141, 10, 600, nil)
	trips, stops := Segment(b.ps, legacyCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{0, 10}, {131, 140}})
	wantSpans(t, "stops", stopSpans(stops), []span{{10, 131}})
	cfg := legacyCfg()
	cfg.MinimalNoDataDuration = 0
	trips, stops = Segment(b.ps, cfg)
	wantSpans(t, "trips without gap split", tripSpans(trips), []span{{0, 140}})
	wantSpans(t, "stops without gap split", stopSpans(stops), nil)
}

func ign(on func(min int) bool) func(int) map[string]any {
	return func(m int) map[string]any { return map[string]any{"ignition": on(m)} }
}

// TC-09-001 / TC-09-003 / TC-09-005: ignition-based segmentation (new logic:
// motion follows ignition, events at the ignition change position), engine
// hours from ignition time, idle stops.
func TestSegmentIgnition(t *testing.T) {
	b := newBuilder(testDev)
	b.span(0, 31, 0, 0, ign(func(m int) bool { return m >= 5 && m <= 20 }))
	cfg := defaultCfg()
	cfg.UseIgnition = true
	trips, stops := Segment(b.ps, cfg)
	wantSpans(t, "trips", tripSpans(trips), []span{{5, 21}})
	wantSpans(t, "stops", stopSpans(stops), []span{{0, 5}, {21, 30}})
	if trips[0].EngineHours != 16*60 || trips[0].Duration != 16*60 {
		t.Fatalf("engine hours from ignition: %+v", trips[0])
	}
	// legacy logic: motion is KEY_MOTION only, ignition never starts a trip
	legacy := legacyCfg()
	legacy.UseIgnition = true
	if lt, _ := Segment(b.ps, legacy); len(lt) != 0 {
		t.Fatalf("legacy logic must not derive motion from ignition: %v", tripSpans(lt))
	}
	// speed-based on the same data: one stop with the engine running (idle)
	trips, stops = Segment(b.ps, defaultCfg())
	wantSpans(t, "speed trips", tripSpans(trips), nil)
	wantSpans(t, "speed stops", stopSpans(stops), []span{{0, 30}})
	if !stops[0].Idle || stops[0].EngineHours != 16*60 {
		t.Fatalf("idle stop: %+v", stops[0])
	}
}

// TC-09-003: stop vs idle detection.
func TestSegmentIdleVsParking(t *testing.T) {
	b := newBuilder(testDev)
	on := func(m int) bool { return m < 25 || (m >= 50 && m < 52) }
	b.span(0, 11, 10, 600, ign(on)).span(11, 31, 0, 0, ign(on)).span(31, 41, 10, 600, ign(on)).
		span(41, 61, 0, 0, ign(on)).span(61, 70, 10, 600, ign(on))
	trips, stops := Segment(b.ps, legacyCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{0, 11}, {31, 41}, {61, 69}})
	wantSpans(t, "stops", stopSpans(stops), []span{{11, 31}, {41, 61}})
	if !stops[0].Idle || stops[0].EngineHours != 14*60 {
		t.Fatalf("first stop should be idle (engine on 14 of 20 min): %+v", stops[0])
	}
	if stops[1].Idle || stops[1].EngineHours != 2*60 {
		t.Fatalf("second stop is parking (engine on 2 of 20 min): %+v", stops[1])
	}
}

// TC-09-005: device odometer vs totalDistance and engine hours attribute.
func TestSegmentOdometerAndEngineHours(t *testing.T) {
	b := newBuilder(testDev)
	attrs := func(m int) map[string]any {
		return map[string]any{"odometer": 100000.0 + float64(m)*700, "hours": 3600000.0 + float64(m)*60000}
	}
	b.span(0, 5, 0, 0, attrs).span(5, 25, 10, 600, attrs).span(25, 40, 0, 0, attrs)
	trips, stops := Segment(b.ps, legacyCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{5, 25}})
	tr := trips[0]
	if tr.StartOdometer != 100000+5*700 || tr.EndOdometer != 100000+25*700 || tr.Distance != 20*700 {
		t.Fatalf("odometer-based distance: %+v", tr)
	}
	if tr.EngineHours != 20*60 {
		t.Fatalf("engine hours from hours attribute (ms): %d", tr.EngineHours)
	}
	if stops[0].EngineHours != 5*60 {
		t.Fatalf("stop engine hours from hours attribute: %+v", stops[0])
	}
	cfg := legacyCfg()
	cfg.IgnoreOdometer = true
	trips, _ = Segment(b.ps, cfg)
	if trips[0].Distance != 11400 || trips[0].StartOdometer != 600 || trips[0].EndOdometer != 12000 {
		t.Fatalf("ignoreOdometer must use totalDistance: %+v", trips[0])
	}
}

// TC-09-004/005: spent fuel and driver.
func TestSegmentFuelAndDriver(t *testing.T) {
	b := newBuilder(testDev)
	attrs := func(m int) map[string]any {
		a := map[string]any{"fuelUsed": 10 + float64(m)*0.1, "fuelLevel": 80 - float64(m)*0.5}
		if m >= 5 {
			a["driverUniqueId"] = "DRV-1"
		}
		return a
	}
	b.span(0, 5, 0, 0, attrs).span(5, 25, 10, 600, attrs).span(25, 40, 0, 0, attrs)
	trips, _ := Segment(b.ps, legacyCfg())
	if got := trips[0].SpentFuel; got < 1.999 || got > 2.001 {
		t.Fatalf("fuelUsed delta: %v", got)
	}
	if trips[0].DriverUniqueID != "DRV-1" {
		t.Fatalf("driver: %q", trips[0].DriverUniqueID)
	}
	// without fuelUsed: fuelLevel percent x capacity
	for i := range b.ps {
		delete(b.ps[i].Attributes, "fuelUsed")
	}
	cfg := legacyCfg()
	cfg.FuelCapacity = 200
	trips, _ = Segment(b.ps, cfg)
	if got := trips[0].SpentFuel; got != 10*2 { // 10 percentage points of 200 l
		t.Fatalf("fuelLevel spent fuel: %v", got)
	}
	trips, _ = Segment(b.ps, legacyCfg())
	if trips[0].SpentFuel != 0 {
		t.Fatalf("fuelLevel without capacity must be 0: %v", trips[0].SpentFuel)
	}
}

// fixtureDay is the shared multi-segment fixture used by unit and
// integration tests: stop, trip, idle stop, trip (with a speed peak), open stop.
func fixtureDay(dev uuid.UUID) *builder {
	b := newBuilder(dev)
	on := func(m int) bool { return m >= 10 && m < 42 || m >= 45 && m < 70 }
	attrs := func(m int) map[string]any {
		a := map[string]any{"ignition": on(m)}
		if m >= 44 && m < 74 {
			a["driverUniqueId"] = "D1"
		}
		return a
	}
	addr := "Main Street 1"
	b.span(0, 10, 0, 0, attrs).span(10, 30, 10, 600, attrs).span(30, 45, 0, 0, attrs).
		span(45, 70, 8, 500, attrs).span(70, 90, 0, 0, attrs)
	for i := range b.ps {
		if mins(b.ps[i].FixTime) == 50 {
			b.ps[i].Speed = 25
		}
		if mins(b.ps[i].FixTime) == 10 {
			b.ps[i].Address = &addr
		}
	}
	return b
}

func TestSegmentFixtureDay(t *testing.T) {
	b := fixtureDay(testDev)
	trips, stops := Segment(b.ps, legacyCfg())
	wantSpans(t, "trips", tripSpans(trips), []span{{10, 30}, {45, 70}})
	wantSpans(t, "stops", stopSpans(stops), []span{{0, 10}, {30, 45}, {70, 89}})
	if trips[1].MaxSpeed != 25 || trips[1].DriverUniqueID != "D1" {
		t.Fatalf("trip 2: %+v", trips[1])
	}
	if trips[0].StartAddress == nil || *trips[0].StartAddress != "Main Street 1" {
		t.Fatalf("start address: %+v", trips[0].StartAddress)
	}
	if !stops[1].Idle {
		t.Fatalf("stop 2 should be idle: %+v", stops[1])
	}
}

// Duplicate, replayed and shuffled input yields identical output (TC-09).
func TestSegmentDeterministicUnderDuplicatesAndOrder(t *testing.T) {
	b := fixtureDay(testDev)
	wantT, wantS := Segment(b.ps, legacyCfg())
	in := append([]contracts.Position{}, b.ps...)
	in = append(in, b.ps[3], b.ps[40], b.ps[len(b.ps)-1]) // duplicates / replays
	r := rand.New(rand.NewPCG(42, 7))
	r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
	gotT, gotS := Segment(in, legacyCfg())
	if !reflect.DeepEqual(gotT, wantT) || !reflect.DeepEqual(gotS, wantS) {
		t.Fatalf("output depends on input order/duplicates")
	}
}

// Streaming with a JSON round trip of the state after every position is
// equivalent to the pure function (the consumer persists the state).
func TestSegmenterStateRoundTrip(t *testing.T) {
	b := fixtureDay(testDev)
	want := segmentAll(b.ps, legacyCfg())
	var st State
	var got []segment
	for _, p := range b.ps {
		g := Restore(legacyCfg(), testDev, st)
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
	g := Restore(legacyCfg(), testDev, st)
	if o := g.Open(); o != nil {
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
	// pushing an older or equal position is rejected (replays must rebuild)
	if g.Push(b.ps[5]) || g.Push(b.ps[len(b.ps)-1]) {
		t.Fatal("older/equal position accepted by streaming segmenter")
	}
}

// Resuming at the boundary preceding a segment reproduces the suffix
// exactly (the late-data recompute anchor, see Service.rebuild).
func TestSegmenterResumeAtBoundary(t *testing.T) {
	b := fixtureDay(testDev)
	all := segmentAll(b.ps, legacyCfg())
	for k := 0; k < len(all)-1; k++ {
		if all[k].Open {
			continue
		}
		g := NewSegmenter(legacyCfg(), testDev)
		g.resume(all[k].Kind == kindTrip, all[k].Start)
		for _, p := range b.ps {
			g.Push(p)
		}
		got := g.Drain()
		if o := g.Open(); o != nil {
			got = append(got, *o)
		}
		want := all[k:]
		if len(got) != len(want) {
			t.Fatalf("resume at %d: got %d segments want %d", k, len(got), len(want))
		}
		for i := range want {
			if got[i].fingerprint() != want[i].fingerprint() {
				t.Fatalf("resume at %d: segment %d differs", k, i)
			}
		}
	}
}

func TestSegmentInvalidAndOutdatedPositions(t *testing.T) {
	b := newBuilder(testDev)
	b.span(0, 10, 0, 0, nil).span(10, 20, 10, 600, nil).span(20, 30, 0, 0, nil)
	for i := range b.ps {
		m := mins(b.ps[i].FixTime)
		if m >= 10 && m < 20 {
			b.ps[i].Valid = false
		}
	}
	trips, _ := Segment(b.ps, legacyCfg())
	if len(trips) != 0 {
		t.Fatalf("invalid positions must be ignored by default: %v", tripSpans(trips))
	}
	cfg := legacyCfg()
	cfg.ProcessInvalid = true
	trips, _ = Segment(b.ps, cfg)
	wantSpans(t, "trips with processInvalid", tripSpans(trips), []span{{10, 20}})
	for i := range b.ps {
		b.ps[i].Outdated = true
	}
	trips, stops := Segment(b.ps, cfg)
	if len(trips)+len(stops) != 0 {
		t.Fatal("outdated positions must never be segmented")
	}
	if tr, st := Segment(nil, cfg); tr != nil || st != nil {
		t.Fatal("empty input must yield no segments")
	}
}

func TestConfigOverridesAndValidation(t *testing.T) {
	cfg := legacyCfg().WithAttributes(map[string]any{
		AttrMinimalTripDuration:    120.0,
		AttrMinimalTripDistance:    "250",
		AttrMinimalParkingDuration: 60,
		AttrMinimalNoDataDuration:  "bogus",
		AttrUseIgnition:            "true",
		AttrIgnoreOdometer:         true,
		AttrFuelCapacity:           -5.0,
	})
	if cfg.MinimalTripDuration != 2*time.Minute || cfg.MinimalTripDistance != 250 || cfg.MinimalParkingDuration != time.Minute {
		t.Fatalf("overrides not applied: %+v", cfg)
	}
	if cfg.MinimalNoDataDuration != time.Hour || cfg.FuelCapacity != 0 {
		t.Fatalf("malformed/negative overrides must be ignored: %+v", cfg)
	}
	if !cfg.UseIgnition || !cfg.IgnoreOdometer {
		t.Fatalf("boolean overrides: %+v", cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := cfg
	bad.MinimalTripDistance = -1
	if bad.Validate() == nil {
		t.Fatal("negative config accepted")
	}
}
