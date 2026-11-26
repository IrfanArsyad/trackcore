package simulator

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/checksum"
	"trackcore/internal/protocol/framing"
)

// ---------------------------------------------------------------- routes (TC-27-003)

func TestRouteInterpolationAndCourse(t *testing.T) {
	// 0.01 deg of latitude northwards then eastwards
	r, err := NewRoute([]Point{{0, 0}, {0.01, 0}, {0.01, 0.01}})
	if err != nil {
		t.Fatal(err)
	}
	leg := Haversine(Point{0, 0}, Point{0.01, 0})
	if math.Abs(leg-1111.95) > 1 {
		t.Fatalf("haversine %v", leg)
	}
	p, course := r.At(leg / 2)
	if math.Abs(p.Lat-0.005) > 1e-6 || p.Lon != 0 || math.Abs(course) > 1e-6 {
		t.Fatalf("midpoint %+v course %v", p, course)
	}
	_, course = r.At(leg + 10)
	if math.Abs(course-90) > 0.01 {
		t.Fatalf("east course %v", course)
	}
	// closed loop: last leg heads back south-west, distances wrap
	want := leg + Haversine(Point{0.01, 0}, Point{0.01, 0.01}) + Haversine(Point{0.01, 0.01}, Point{0, 0})
	if math.Abs(r.Length()-want) > 1e-6 {
		t.Fatal("loop length")
	}
	a, _ := r.At(10)
	b, _ := r.At(10 + r.Length())
	c, _ := r.At(10 - r.Length())
	if a != b || math.Abs(a.Lat-c.Lat) > 1e-12 {
		t.Fatal("wrap-around")
	}
	if b := Bearing(Point{0, 0}, Point{-1, 0}); math.Abs(b-180) > 1e-6 {
		t.Fatalf("south bearing %v", b)
	}
}

func TestRouteValidation(t *testing.T) {
	for name, pts := range map[string][]Point{
		"single":    {{1, 1}},
		"lat range": {{91, 0}, {0, 0}},
		"lon range": {{0, 181}, {0, 0}},
		"nan":       {{math.NaN(), 0}, {0, 0}},
		"zero len":  {{1, 1}, {1, 1}},
	} {
		if _, err := NewRoute(pts); !errors.Is(err, ErrRoute) {
			t.Errorf("%s: expected ErrRoute, got %v", name, err)
		}
	}
}

func TestSyntheticLoopTangerangSelatan(t *testing.T) {
	r := SyntheticLoop(TangerangSelatan, 3000, 48)
	if r.Length() < 15000 || r.Length() > 25000 {
		t.Fatalf("loop length %v", r.Length())
	}
	for _, p := range r.Points() {
		if d := Haversine(p, TangerangSelatan); d < 2000 || d > 4000 {
			t.Fatalf("point %+v %vm from centre", p, d)
		}
	}
	if SyntheticLoop(TangerangSelatan, 1, 1).Length() <= 0 {
		t.Fatal("clamped loop")
	}
}

func TestParseGeoJSONAndCSV(t *testing.T) {
	line := `{"type":"LineString","coordinates":[[106.65,-6.30],[106.66,-6.31],[106.67,-6.30]]}`
	feat := `{"type":"Feature","geometry":` + line + `}`
	coll := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[1,2]}},` + feat + `]}`
	multi := `{"type":"MultiLineString","coordinates":[[[106.65,-6.30],[106.66,-6.31]]]}`
	for name, doc := range map[string]string{"line": line, "feature": feat, "collection": coll, "multi": multi} {
		r, err := ParseGeoJSON([]byte(doc))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p := r.Points()[0]; p.Lat != -6.30 || p.Lon != 106.65 {
			t.Fatalf("%s: lon/lat order %+v", name, p)
		}
	}
	for name, doc := range map[string]string{
		"bad json":    `{"type":`,
		"point":       `{"type":"Point","coordinates":[1,2]}`,
		"short coord": `{"type":"LineString","coordinates":[[1],[2,3]]}`,
		"no geometry": `{"type":"Feature"}`,
		"empty coll":  `{"type":"FeatureCollection","features":[]}`,
	} {
		if _, err := ParseGeoJSON([]byte(doc)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	r, err := ParseCSV(strings.NewReader("lat,lon\n# comment\n-6.30,106.65\n-6.31;106.66\n\n-6.30\t106.67\n"))
	if err != nil || len(r.Points()) != 4 {
		t.Fatalf("csv: %v", err)
	}
	if _, err := ParseCSV(strings.NewReader("-6.3,106.6\nx,y\n")); err == nil {
		t.Fatal("invalid csv row accepted")
	}
	if _, err := ParseCSV(strings.NewReader("-6.3\n")); err == nil {
		t.Fatal("single column accepted")
	}
	dir := t.TempDir()
	gj := filepath.Join(dir, "r.geojson")
	cv := filepath.Join(dir, "r.csv")
	_ = os.WriteFile(gj, []byte(line), 0o644)
	_ = os.WriteFile(cv, []byte("-6.30,106.65\n-6.31,106.66\n"), 0o644)
	if _, err := LoadRoute(gj); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRoute(cv); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRoute(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file")
	}
	big := filepath.Join(dir, "big.csv")
	f, _ := os.Create(big)
	_ = f.Truncate(MaxRouteFileBytes + 10)
	f.Close()
	if _, err := LoadRoute(big); !errors.Is(err, ErrRoute) {
		t.Fatalf("file bound: %v", err)
	}
}

// ---------------------------------------------------------------- behaviour (TC-27-003)

func TestVehicleDeterministicAndPlausible(t *testing.T) {
	route := SyntheticLoop(TangerangSelatan, 3000, 48)
	b := Behaviour{SpeedMinKph: 30, SpeedMaxKph: 50, StopProb: 0.1, StopSamples: 3, SensorProb: 1, AlarmProb: 0.2}
	run := func() []protocol.Sample {
		v := NewVehicle(b, route, 100, 42)
		var out []protocol.Sample
		t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for i := 0; i < 300; i++ {
			out = append(out, v.Next(t0.Add(time.Duration(i)*10*time.Second)))
		}
		return out
	}
	a, c := run(), run()
	for i := range a {
		if a[i] != c[i] {
			t.Fatalf("sample %d not deterministic", i)
		}
	}
	stops, alarms, moving := 0, 0, 0
	var prevOdo float64
	for i, s := range a {
		if !s.Valid || s.Satellites < 6 || s.MCC != 510 || s.Battery < 3.5 || s.Battery > 4.2 || s.Fuel <= 0 {
			t.Fatalf("sample %d implausible: %+v", i, s)
		}
		if s.Course < 0 || s.Course > 360 || math.Abs(s.Latitude-TangerangSelatan.Lat) > 0.05 {
			t.Fatalf("sample %d off route: %+v", i, s)
		}
		if s.Odometer < prevOdo {
			t.Fatal("odometer decreased")
		}
		prevOdo = s.Odometer
		kph := protocol.KphFromMps(s.Speed)
		switch {
		case !s.Ignition:
			stops++
			if s.Speed != 0 || s.Power > 13 {
				t.Fatalf("ignition off but moving/charging: %+v", s)
			}
		default:
			moving++
			if kph < 29.9 || kph > 50.1 {
				t.Fatalf("speed %v outside range", kph)
			}
		}
		if s.Alarm != "" {
			alarms++
			found := false
			for _, al := range Alarms {
				found = found || al == s.Alarm
			}
			if !found {
				t.Fatalf("unknown alarm %q", s.Alarm)
			}
		}
	}
	if stops == 0 || alarms == 0 || moving == 0 {
		t.Fatalf("stops=%d alarms=%d moving=%d", stops, alarms, moving)
	}
	if a[len(a)-1].Odometer < 10000 {
		t.Fatalf("vehicle did not travel: %v", a[len(a)-1].Odometer)
	}
	quiet := NewVehicle(Behaviour{SpeedMinKph: 40, SpeedMaxKph: 10}, route, 0, 1).Next(time.Now())
	if quiet.Battery != 0 || quiet.Alarm != "" || !quiet.Ignition {
		t.Fatalf("sensor/alarm probabilities 0 must be respected: %+v", quiet)
	}
}

// ---------------------------------------------------------------- generators (TC-27-005)

func TestIMEILuhn(t *testing.T) {
	id, err := IMEI("35", 1)
	if err != nil || len(id) != 15 || !checksum.LuhnValid(id) || !strings.HasPrefix(id, "35000000000001") {
		t.Fatalf("imei %q %v", id, err)
	}
	seen := map[string]bool{}
	for i := int64(0); i < 1000; i++ {
		id, _ := IMEI("8612", i)
		if seen[id] || !checksum.LuhnValid(id) {
			t.Fatalf("imei %s", id)
		}
		seen[id] = true
	}
	for _, c := range []struct {
		p string
		n int64
	}{{"3a", 1}, {"12345678901234", 1}, {"35", -1}, {"3512345678901", 10}} {
		if _, err := IMEI(c.p, c.n); err == nil {
			t.Errorf("IMEI(%q,%d) accepted", c.p, c.n)
		}
	}
}

func TestMalformAndFragment(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	b := DefaultBuilders()
	gt := b.Stream["gt06"]
	msg, err := gt.SimPositions(protocol.TCP, "350000000000018", 1, []protocol.Sample{{Time: time.Now().UTC(), Latitude: -6.3, Longitude: 106.6, Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	frame := msg.Data
	for _, kind := range MalformKinds {
		bad := MalformKind(rng, frame, kind)
		if bytes.Equal(bad, frame) || len(bad) > 2*len(frame)+16 {
			t.Fatalf("%s: not corrupted or unbounded", kind)
		}
	}
	if got := MalformKind(rng, nil, MalBitFlip); len(got) != 1 {
		t.Fatal("empty frame")
	}
	if !bytes.Equal(frame, msg.Data) {
		t.Fatal("input modified")
	}
	// the real adapter survives every corruption (no panic, bounded framing)
	a, _ := DefaultBuildersAdapters()["gt06"].(protocol.Adapter)
	for i := 0; i < 500; i++ {
		bad, _ := Malform(rng, frame)
		s := protocol.NewSession("gt06", protocol.TCP, nil)
		frames, _, _ := framing.Split(a, bad, s, a.Manifest().MaxFrame)
		for _, f := range frames {
			_, _ = a.Decode(f, s)
		}
	}
	data := bytes.Repeat([]byte{1, 2, 3}, 50)
	chunks := Fragment(rng, data, 4)
	if !bytes.Equal(bytes.Join(chunks, nil), data) || len(chunks) < len(data)/4 {
		t.Fatal("fragment")
	}
	for _, c := range chunks {
		if len(c) < 1 || len(c) > 4 {
			t.Fatalf("chunk size %d", len(c))
		}
	}
	if len(Fragment(rng, []byte{1, 2}, 0)) != 2 {
		t.Fatal("min chunk")
	}
	q := "/?id=1&lat=1&lon=2"
	for i := 0; i < 10; i++ {
		if MalformQuery(rng, q) == q {
			t.Fatal("query not corrupted")
		}
	}
}

// DefaultBuildersAdapters exposes builder values as plain adapters for tests.
func DefaultBuildersAdapters() map[string]any {
	out := map[string]any{}
	for id, b := range DefaultBuilders().Stream {
		out[id] = b
	}
	return out
}

// ---------------------------------------------------------------- metrics (TC-27-006)

func TestHistogramPercentiles(t *testing.T) {
	h := NewHistogram()
	if h.Quantile(0.5) != 0 || h.Summary().Count != 0 {
		t.Fatal("empty")
	}
	for i := 1; i <= 1000; i++ {
		h.Observe(time.Duration(i) * time.Millisecond)
	}
	check := func(q float64, want time.Duration) {
		got := h.Quantile(q)
		if math.Abs(float64(got-want))/float64(want) > 0.06 {
			t.Fatalf("p%v = %v, want ~%v", q*100, got, want)
		}
	}
	check(0.5, 500*time.Millisecond)
	check(0.95, 950*time.Millisecond)
	check(0.99, 990*time.Millisecond)
	s := h.Summary()
	if s.Count != 1000 || s.MaxMs != 1000 || math.Abs(s.MeanMs-500.5) > 0.01 {
		t.Fatalf("summary %+v", s)
	}
	h.Observe(-time.Second)
	h.Observe(time.Hour)
	if h.Quantile(1) != time.Hour {
		t.Fatal("overflow bucket returns max")
	}
}

func TestMetricsConcurrentAndReport(t *testing.T) {
	m := NewMetrics(time.Now().Add(-time.Second))
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				m.ConnOpen()
				m.Samples.Add(1)
				m.Protocol("gt06").Samples.Add(1)
				m.Latency.Observe(time.Millisecond)
				m.Error("connect")
				m.ConnClose()
			}
		}()
	}
	wg.Wait()
	r := m.Snapshot(time.Now(), 16)
	if r.Samples != 8000 || r.Errors["connect"] != 8000 || r.Connections != 0 || r.PeakConnections < 1 ||
		r.Connects != 8000 || r.Protocols["gt06"].Samples != 8000 || r.AckLatency.Count != 8000 || r.SamplesPerSec <= 0 {
		t.Fatalf("report %+v", r)
	}
	var tb, jb bytes.Buffer
	if err := r.WriteText(&tb); err != nil || !strings.Contains(tb.String(), "p99=") || !strings.Contains(tb.String(), "gt06:8000/0") {
		t.Fatalf("text %q", tb.String())
	}
	if err := r.WriteJSON(&jb); err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(jb.Bytes(), &back); err != nil || back.Samples != 8000 {
		t.Fatalf("json %v", err)
	}
}

// ---------------------------------------------------------------- flags / config

func TestParseFlags(t *testing.T) {
	b := DefaultBuilders()
	var out bytes.Buffer
	cfg, err := ParseFlags([]string{"-devices", "5", "-interval", "1s", "-protocols", "gt06:6000=2,teltonika/udp,osmand:6055",
		"-speed", "10-80", "-malformed", "0.1", "-fragment", "-reconnect-storm", "5s", "-json"}, &out, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) != 3 || cfg.Targets[0].Addr != "127.0.0.1:6000" || cfg.Targets[0].Weight != 2 ||
		cfg.Targets[1].Transport != protocol.UDP || cfg.Targets[1].Addr != "127.0.0.1:5027" ||
		cfg.Targets[2].Transport != protocol.HTTP || cfg.Behaviour.SpeedMaxKph != 80 || !cfg.Fragment ||
		cfg.StormAt != 5*time.Second || !cfg.ReportJSON || cfg.Route == nil {
		t.Fatalf("config %+v", cfg)
	}
	ov, err := ParseFlags([]string{"-protocols", "teltonika", "-transport", "teltonika=udp"}, &out, b)
	if err != nil || ov.Targets[0].Transport != protocol.UDP {
		t.Fatalf("override %+v %v", ov.Targets, err)
	}
	bad := [][]string{
		{"-devices", "0"},
		{"-interval", "1ms"},
		{"-protocols", "nope"},
		{"-protocols", "gt06:99999"},
		{"-protocols", "gt06=-1"},
		{"-protocols", "gt06/udp"},
		{"-protocols", "osmand/tcp"},
		{"-protocols", ""},
		{"-transport", "teltonika"},
		{"-speed", "fast"},
		{"-speed", "50-10"},
		{"-malformed", "2"},
		{"-alarm-prob", "-1"},
		{"-offline-buffer", "-5"},
		{"-id-prefix", "abc"},
		{"-route", "/nonexistent/route.csv"},
		{"-target", ""},
		{"-bogus"},
		{"extra-arg"},
	}
	for _, args := range bad {
		if _, err := ParseFlags(args, &out, b); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}

func TestNewRunnerValidation(t *testing.T) {
	b := DefaultBuilders()
	base := Config{Targets: []Target{{Protocol: "gt06", Transport: protocol.TCP, Addr: "127.0.0.1:1", Weight: 1}},
		Devices: 3, Interval: time.Second, IDPrefix: "35", Behaviour: DefaultBehaviour()}
	if _, err := NewRunner(base, b); err != nil {
		t.Fatal(err)
	}
	mods := map[string]func(*Config){
		"zero weights":   func(c *Config) { c.Targets[0].Weight = 0 },
		"no builder":     func(c *Config) { c.Targets[0].Protocol = "h02" },
		"bad transport":  func(c *Config) { c.Targets[0].Transport = protocol.UDP },
		"bad addr":       func(c *Config) { c.Targets[0].Addr = "nohost" },
		"no targets":     func(c *Config) { c.Targets = nil },
		"http no build":  func(c *Config) { c.Targets[0].Transport = protocol.HTTP },
		"unknown transp": func(c *Config) { c.Targets[0].Transport = "sctp" },
	}
	for name, mod := range mods {
		c := base
		c.Targets = append([]Target(nil), base.Targets...)
		mod(&c)
		if _, err := NewRunner(c, b); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// weighted, interleaved allocation
	c := base
	c.Devices = 1000
	c.Targets = []Target{{Protocol: "gt06", Transport: protocol.TCP, Addr: "127.0.0.1:1", Weight: 3},
		{Protocol: "osmand", Transport: protocol.HTTP, Addr: "127.0.0.1:2", Weight: 1}}
	r, err := NewRunner(c, b)
	if err != nil {
		t.Fatal(err)
	}
	gt := 0
	for _, d := range r.devices[:100] {
		if d.target.Protocol == "gt06" {
			gt++
		}
	}
	if gt < 70 || gt > 80 {
		t.Fatalf("weighted allocation not interleaved: %d/100 gt06", gt)
	}
	ids := r.UniqueIDs()
	if len(ids) != 1000 || ids[0] == ids[1] {
		t.Fatal("unique ids")
	}
}

func TestModuleManifest(t *testing.T) {
	m := New(Deps{})
	mf := m.Manifest()
	if mf.ID != "simulator" || mf.Required || len(mf.Dependencies) != 1 || mf.Dependencies[0] != "protocolsdk" || len(mf.OwnedTables) != 0 {
		t.Fatalf("manifest %+v", mf)
	}
	bs := m.Builders()
	if bs.Stream["gt06"] == nil || bs.Stream["teltonika"] == nil || bs.HTTP["osmand"] == nil {
		t.Fatalf("builders %+v", bs)
	}
}
