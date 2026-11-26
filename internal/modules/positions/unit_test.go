package positions

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

var t0 = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

// TC-06-001
func TestNormalizeValidatesCoordinates(t *testing.T) {
	cases := []struct {
		name     string
		lat, lon float64
		ok       bool
	}{
		{"ok", 52.5, 13.4, true},
		{"bounds", 90, -180, true},
		{"lat too big", 90.0001, 0, false},
		{"lon too small", 0, -180.5, false},
		{"nan", math.NaN(), 1, false},
		{"inf", 1, math.Inf(1), false},
	}
	for _, c := range cases {
		p := protocol.Position{Latitude: c.lat, Longitude: c.lon, FixTime: t0, Valid: true}
		err := normalize(&p, t0)
		if (err == nil) != c.ok {
			t.Fatalf("%s: ok=%v err=%v", c.name, c.ok, err)
		}
		if err != nil {
			if r, ok := rejectReason(err); !ok || r != reasonInvalidCoordinates {
				t.Fatalf("%s: reason %q", c.name, r)
			}
		}
	}
}

// TC-06-002
func TestNormalizeUnitsHeadingAltitude(t *testing.T) {
	p := protocol.Position{Latitude: 1, Longitude: 2, FixTime: t0, Speed: -3, Course: -90, Altitude: math.NaN(),
		Accuracy: -1, Attributes: map[string]any{"ok": 1, "bad": math.Inf(-1), "nested": map[string]any{"x": math.NaN(), "y": 2.5}}}
	if err := normalize(&p, t0); err != nil {
		t.Fatal(err)
	}
	if p.Speed != 0 || p.Course != 270 || p.Altitude != 0 || p.Accuracy != 0 {
		t.Fatalf("not normalized: %+v", p)
	}
	if _, ok := p.Attributes["bad"]; ok {
		t.Fatal("non-finite attribute kept")
	}
	if p.Attributes["ok"] != 1.0 { // JSON round trip → float64, equal to stored form
		t.Fatalf("attribute not round-tripped: %T", p.Attributes["ok"])
	}
	if n := p.Attributes["nested"].(map[string]any); len(n) != 1 {
		t.Fatalf("nested non-finite kept: %v", n)
	}
	for in, want := range map[float64]float64{0: 0, 360: 0, 725: 5, -0.5: 359.5, math.NaN(): 0} {
		if got := NormalizeCourse(in); math.Abs(got-want) > 1e-9 {
			t.Fatalf("course %v → %v want %v", in, got, want)
		}
	}
	if v := MpsToKnots(KnotsToMps(10)); math.Abs(v-10) > 1e-9 {
		t.Fatal("knots round trip")
	}
	if v, _ := SpeedToMps(36, "kmh"); math.Abs(v-10) > 1e-9 {
		t.Fatalf("kmh: %v", v)
	}
	if _, err := SpeedToMps(1, "furlongs"); err == nil {
		t.Fatal("unknown unit accepted")
	}
	big := map[string]any{}
	for i := 0; i < maxAttributes+1; i++ {
		big[string(rune('a'+i%26))+time.Duration(i).String()] = i
	}
	p2 := protocol.Position{Latitude: 1, Longitude: 1, FixTime: t0, Attributes: big}
	if r, _ := rejectReason(normalize(&p2, t0)); r != reasonAttributesTooLarge {
		t.Fatalf("too many attributes: %q", r)
	}
}

// TC-06-003
func TestNormalizeTimes(t *testing.T) {
	loc := time.FixedZone("x", 7*3600)
	dev := time.Date(2026, 11, 20, 17, 0, 0, 123456789, loc)
	p := protocol.Position{Latitude: 1, Longitude: 1, DeviceTime: dev}
	if err := normalize(&p, t0); err != nil {
		t.Fatal(err)
	}
	if p.DeviceTime.Location() != time.UTC || !p.FixTime.Equal(p.DeviceTime) || p.FixTime.Nanosecond()%1000 != 0 {
		t.Fatalf("fix/device time: %v %v", p.FixTime, p.DeviceTime)
	}
	p = protocol.Position{Latitude: 1, Longitude: 1}
	_ = normalize(&p, t0)
	if !p.FixTime.Equal(t0) || !p.DeviceTime.Equal(t0) {
		t.Fatalf("missing times must fall back to server time: %v", p.FixTime)
	}
	// GPS week rollover: a time 1024 weeks in the past is corrected
	old := t0.Add(-rolloverCycle).Add(time.Hour)
	if got := AdjustRollover(t0, old); !got.Equal(old.Add(rolloverCycle)) {
		t.Fatalf("rollover: %v", got)
	}
	if got := AdjustRollover(t0, t0.Add(-24*time.Hour)); !got.Equal(t0.Add(-24 * time.Hour)) {
		t.Fatal("recent time changed")
	}
	d, f := timeOverride("serverTime", t0.Add(-time.Hour), t0.Add(-2*time.Hour), t0)
	if !d.Equal(t0) || !f.Equal(t0) {
		t.Fatal("serverTime override")
	}
	d, f = timeOverride("deviceTime", t0.Add(-time.Hour), t0.Add(-2*time.Hour), t0)
	if !f.Equal(d) || !d.Equal(t0.Add(-time.Hour)) {
		t.Fatal("deviceTime override")
	}
}

// TC-06-005
func TestMessageKeyDeterministic(t *testing.T) {
	mk := func(attrs map[string]any) protocol.Position {
		p := protocol.Position{Latitude: 10.123456789, Longitude: 20, FixTime: t0, Speed: 3, Course: 90, Valid: true, Attributes: attrs}
		_ = normalize(&p, t0)
		return p
	}
	a := mk(map[string]any{"ignition": true, "sat": 7})
	b := mk(map[string]any{"sat": 7, "ignition": true})
	if MessageKey(&a) != MessageKey(&b) {
		t.Fatal("attribute order changed key")
	}
	c := mk(map[string]any{"ignition": false, "sat": 7})
	if MessageKey(&a) == MessageKey(&c) {
		t.Fatal("different attributes share key")
	}
	d := mk(map[string]any{"ignition": true, "sat": 7, attrDistance: 5.0})
	if MessageKey(&a) != MessageKey(&d) {
		t.Fatal("server computed attributes must not change identity")
	}
	a.MessageKey = "seq-17"
	if MessageKey(&a) != "m:seq-17" {
		t.Fatal("protocol key not used")
	}
	long := make([]byte, 400)
	for i := range long {
		long[i] = 'x'
	}
	a.MessageKey = string(long)
	if k := MessageKey(&a); len(k) > 160 || k[:2] != "m#" {
		t.Fatalf("long key not hashed: %d", len(k))
	}
}

func pos(lat, lon float64, at time.Time, speed float64, attrs map[string]any) *contracts.Position {
	if attrs == nil {
		attrs = map[string]any{}
	}
	return &contracts.Position{Latitude: lat, Longitude: lon, FixTime: at, DeviceTime: at, ServerTime: at, Valid: true, Speed: speed, Attributes: attrs}
}

// TC-06-004 (port of upstream FilterHandlerTest semantics)
func TestFilters(t *testing.T) {
	base := config.FilterConfig{Enable: true}
	now := t0
	last := pos(10, 10, t0.Add(-time.Minute), 5, map[string]any{"a": 1.0})
	type tc struct {
		name string
		cfg  func(*config.FilterConfig)
		attr map[string]any
		p    *contracts.Position
		last *contracts.Position
		want string
	}
	cases := []tc{
		{"invalid", func(c *config.FilterConfig) { c.Invalid = true }, nil, func() *contracts.Position { p := pos(1, 1, now, 0, nil); p.Valid = false; return p }(), nil, "Invalid"},
		{"zero", func(c *config.FilterConfig) { c.Zero = true }, nil, pos(0, 0, now, 0, nil), nil, "Zero"},
		{"outdated", func(c *config.FilterConfig) { c.Outdated = true }, nil, func() *contracts.Position { p := pos(1, 1, now, 0, nil); p.Outdated = true; return p }(), nil, "Outdated"},
		{"future", func(c *config.FilterConfig) { c.Future = config.Duration{Duration: time.Hour} }, nil, pos(1, 1, now.Add(2*time.Hour), 0, nil), nil, "Future"},
		{"past", func(c *config.FilterConfig) { c.Past = config.Duration{Duration: time.Hour} }, nil, pos(1, 1, now.Add(-2*time.Hour), 0, nil), nil, "Past"},
		{"accuracy", func(c *config.FilterConfig) { c.Accuracy = 50 }, nil, func() *contracts.Position { p := pos(1, 1, now, 0, nil); p.Accuracy = 51; return p }(), nil, "Accuracy"},
		{"approximate", func(c *config.FilterConfig) { c.Approximate = true }, nil, pos(1, 1, now, 0, map[string]any{"approximate": true}), nil, "Approximate"},
		{"duplicate", func(c *config.FilterConfig) { c.Duplicate = true }, nil, pos(11, 11, last.FixTime, 0, map[string]any{"a": 2.0}), last, "Duplicate"},
		{"static", func(c *config.FilterConfig) { c.Static = true }, nil, pos(1, 1, now, 0, nil), last, "Static"},
		{"distance", func(c *config.FilterConfig) { c.Distance = 100 }, nil, pos(10.0001, 10, now, 5, nil), last, "Distance"},
		{"maxSpeed", func(c *config.FilterConfig) { c.MaxSpeed = 50 }, nil, pos(11, 10, now, 5, nil), last, "MaxSpeed"},
		{"minPeriod", func(c *config.FilterConfig) { c.MinPeriod = config.Duration{Duration: 2 * time.Minute} }, nil, pos(10.1, 10, now, 5, nil), last, "MinPeriod"},
		{"attribute override", nil, map[string]any{"filter.zero": "true"}, pos(0, 0, now, 0, nil), nil, "Zero"},
		{"attribute maxSpeed knots", nil, map[string]any{"filter.maxSpeed": 50.0}, pos(10.02, 10, now, 5, nil), last, "MaxSpeed"},
	}
	for _, c := range cases {
		cfg := base
		if c.cfg != nil {
			c.cfg(&cfg)
		}
		got := resolveFilter(cfg, c.attr).evaluate(filterInput{pos: c.p, last: c.last, now: now})
		if len(got) == 0 || got[0] != c.want {
			t.Fatalf("%s: got %v want %s", c.name, got, c.want)
		}
	}
	// accepted cases
	cfg := base
	cfg.Duplicate, cfg.Static, cfg.Distance = true, true, 100
	if got := resolveFilter(cfg, nil).evaluate(filterInput{pos: pos(10.01, 10, now, 3, nil), last: last, now: now}); len(got) != 0 {
		t.Fatalf("moving position filtered: %v", got)
	}
	// duplicate with a new attribute key is not a duplicate (upstream)
	if got := resolveFilter(cfg, nil).evaluate(filterInput{pos: pos(10.01, 10, last.FixTime, 3, map[string]any{"a": 1.0, "new": 1.0}), last: last, now: now}); len(got) != 0 {
		t.Fatalf("new attribute treated as duplicate: %v", got)
	}
	// skipLimit: static position after a long gap is kept
	cfg.SkipLimit = config.Duration{Duration: 30 * time.Second}
	if got := resolveFilter(cfg, nil).evaluate(filterInput{pos: pos(10, 10, now, 0, nil), last: last, now: now}); len(got) != 0 {
		t.Fatalf("skipLimit ignored: %v", got)
	}
	// skipAttributes: changed alarm bypasses static filter
	cfg.SkipLimit = config.Duration{}
	cfg.SkipAttributes = []string{"alarm"}
	if got := resolveFilter(cfg, nil).evaluate(filterInput{pos: pos(10, 10, now, 0, map[string]any{"alarm": "sos"}), last: last, now: now}); len(got) != 0 {
		t.Fatalf("skipAttributes ignored: %v", got)
	}
	// daily limit
	cfg = base
	cfg.DailyLimit = 2
	if got := resolveFilter(cfg, nil).evaluate(filterInput{pos: pos(1, 1, now, 0, nil), last: last, now: now, storedToday: 2}); len(got) == 0 || got[0] != "DailyLimit" {
		t.Fatalf("daily limit: %v", got)
	}
	// disabled filtering accepts everything
	off := config.FilterConfig{Enable: false, Zero: true}
	if got := resolveFilter(off, nil).evaluate(filterInput{pos: pos(0, 0, now, 0, nil), now: now}); len(got) != 0 {
		t.Fatalf("filter.enable=false still filters: %v", got)
	}
}

// TC-06-008
func TestAccumulate(t *testing.T) {
	// 1 degree of latitude on the upstream sphere
	if d := Distance(0, 0, 1, 0); math.Abs(d-111319.49) > 1 {
		t.Fatalf("distance: %v", d)
	}
	prev := pos(0, 0, t0, 10, map[string]any{"ignition": true, "hours": 1000.0})
	prev.TotalDistance = 500
	cur := pos(0.001, 0, t0.Add(time.Minute), 10, map[string]any{"ignition": true})
	accumulate(cur, prev, accumulatorOptions{IgnitionHours: true, MotionThreshold: 0.5})
	if math.Abs(cur.Distance-111.32) > 0.01 || math.Abs(cur.TotalDistance-611.32) > 0.01 {
		t.Fatalf("distance/odometer: %v %v", cur.Distance, cur.TotalDistance)
	}
	if cur.Attributes["hours"] != 61000.0 {
		t.Fatalf("engine hours: %v", cur.Attributes["hours"])
	}
	if cur.Attributes["motion"] != true {
		t.Fatal("motion")
	}
	// ignition off: hours carried, not increased
	off := pos(0.002, 0, t0.Add(2*time.Minute), 0, map[string]any{"ignition": false})
	accumulate(off, cur, accumulatorOptions{IgnitionHours: true, MotionThreshold: 0.5})
	if off.Attributes["hours"] != 61000.0 || off.Attributes["motion"] != false {
		t.Fatalf("ignition off: %v", off.Attributes)
	}
	// device distance + device odometer
	dev := pos(1, 1, t0.Add(3*time.Minute), 0, map[string]any{"distance": 42.0, "odometer": 99999.0})
	accumulate(dev, off, accumulatorOptions{UseDeviceOdometer: true})
	if dev.Distance != 42 || dev.TotalDistance != 99999 {
		t.Fatalf("device odometer: %v %v", dev.Distance, dev.TotalDistance)
	}
	first := pos(1, 1, t0, 0, nil)
	accumulate(first, nil, accumulatorOptions{})
	if first.Distance != 0 || first.TotalDistance != 0 {
		t.Fatal("first position must start at zero")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := contracts.Cursor{FixTime: t0, ID: 42}
	got, err := DecodeCursor(EncodeCursor(c))
	if err != nil || got.ID != 42 || !got.FixTime.Equal(t0) {
		t.Fatalf("cursor: %+v %v", got, err)
	}
	for _, bad := range []string{"%%%", "e30", "bm90LWpzb24"} {
		if _, err := DecodeCursor(bad); err == nil {
			t.Fatalf("bad cursor %q accepted", bad)
		}
	}
}

// TC-06-004: upstream HemisphereHandler and coordinates.filter (DistanceHandler).
func TestHemisphereAndCoordinatesFilter(t *testing.T) {
	p := pos(10, 20, t0, 0, nil)
	applyHemisphere(p, "s", "W")
	if p.Latitude != -10 || p.Longitude != -20 {
		t.Fatalf("hemisphere: %v %v", p.Latitude, p.Longitude)
	}
	applyHemisphere(p, "N", "")
	if p.Latitude != 10 || p.Longitude != -20 {
		t.Fatalf("hemisphere N only: %v %v", p.Latitude, p.Longitude)
	}
	last := pos(10, 20, t0.Add(-time.Minute), 0, nil)
	cfg := config.CoordinatesConfig{Filter: true, MinError: 30, MaxError: 5000}
	jitter := pos(10.0001, 20, t0, 0, nil) // ~11 m
	jitter.Valid = false
	applyCoordinatesFilter(jitter, last, cfg)
	if jitter.Latitude != 10 || !jitter.Valid {
		t.Fatalf("jitter not suppressed: %+v", jitter)
	}
	outlier := pos(11, 20, t0, 0, map[string]any{"distance": 111000.0})
	applyCoordinatesFilter(outlier, last, cfg)
	if outlier.Latitude != 10 || outlier.Attributes["distance"] != 0.0 {
		t.Fatalf("outlier not suppressed: %+v", outlier)
	}
	move := pos(10.001, 20, t0, 0, nil) // ~111 m
	applyCoordinatesFilter(move, last, cfg)
	if move.Latitude != 10.001 {
		t.Fatal("genuine movement suppressed")
	}
	zeroLast := pos(0, 0, t0, 0, nil)
	j2 := pos(0.00001, 0.00001, t0, 0, nil)
	applyCoordinatesFilter(j2, zeroLast, cfg)
	if j2.Latitude != 0.00001 {
		t.Fatal("must skip when last is 0,0")
	}
	off := pos(10.0001, 20, t0, 0, nil)
	applyCoordinatesFilter(off, last, config.CoordinatesConfig{MinError: 30})
	if off.Latitude != 10.0001 {
		t.Fatal("coordinates.filter=false must not change positions")
	}
	// filter.globalDailyLimit: server-wide count across devices (config only)
	g := resolveFilter(config.FilterConfig{Enable: true, GlobalDailyLimit: 100}, map[string]any{"filter.globalDailyLimit": 1.0})
	if got := g.evaluate(filterInput{pos: pos(1, 1, t0, 0, nil), now: t0, storedToday: 0, storedTotal: 100}); len(got) == 0 || got[0] != "DailyLimit" {
		t.Fatalf("global daily limit: %v", got)
	}
	if got := g.evaluate(filterInput{pos: pos(1, 1, t0, 0, nil), now: t0, storedToday: 0, storedTotal: 99}); len(got) != 0 {
		t.Fatalf("below global limit / attribute must not override: %v", got)
	}
	var dc dailyCounter
	dc.add(uuid.New(), 3, t0)
	dc.add(uuid.New(), 2, t0)
	if dc.getTotal(t0) != 5 || dc.getTotal(t0.Add(24*time.Hour)) != 0 {
		t.Fatal("global counter / daily roll")
	}
	// filter.dailyLimit from config, device attribute override wins
	if got := resolveFilter(config.FilterConfig{Enable: true, DailyLimit: 10}, map[string]any{"filter.dailyLimit": 2.0}).DailyLimit; got != 2 {
		t.Fatalf("dailyLimit override: %d", got)
	}
	if got := resolveFilter(config.FilterConfig{Enable: true, DailyLimit: 10}, nil).DailyLimit; got != 10 {
		t.Fatalf("dailyLimit config: %d", got)
	}
	// dailyLimitInterval from config
	f := resolveFilter(config.FilterConfig{Enable: true, DailyLimit: 1, DailyLimitInterval: config.Duration{Duration: time.Hour}}, nil)
	if got := f.evaluate(filterInput{pos: pos(1, 1, t0, 0, nil), last: pos(1, 1, t0.Add(-2*time.Hour), 0, nil), now: t0, storedToday: 5}); len(got) != 0 {
		t.Fatalf("interval elapsed must pass: %v", got)
	}
	if got := f.evaluate(filterInput{pos: pos(1, 1, t0, 0, nil), last: pos(1, 1, t0.Add(-time.Minute), 0, nil), now: t0, storedToday: 5}); len(got) == 0 {
		t.Fatal("within interval must be filtered")
	}
	if !resolveFilter(config.FilterConfig{}, map[string]any{"filter.calendar": true}).Calendar {
		t.Fatal("filter.calendar attribute")
	}
}
