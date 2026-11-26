package telemetry

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

// upstreamKeys are the Traccar v6.17.0 Position KEY_* values (model/Position.java).
var upstreamKeys = []string{"raw", "index", "hdop", "vdop", "pdop", "sat", "satVisible", "rssi", "gps", "roaming", "event",
	"alarm", "status", "odometer", "serviceOdometer", "tripOdometer", "hours", "steps", "heartRate", "input", "output",
	"image", "video", "audio", "power", "battery", "batteryLevel", "fuel", "fuelUsed", "fuelConsumption", "fuelLevel",
	"energy", "energyLevel", "versionFw", "versionHw", "type", "ignition", "business", "flags", "antenna", "charge", "ip",
	"archive", "distance", "totalDistance", "rpm", "vin", "approximate", "throttle", "motion", "armed", "geofence",
	"acceleration", "humidity", "deviceTemp", "coolantTemp", "engineLoad", "engineTemp", "operator", "command", "blocked",
	"lock", "door", "axleWeight", "gSensor", "iccid", "phone", "speedLimit", "drivingTime", "dtcs", "obdSpeed",
	"obdOdometer", "result", "driverUniqueId", "card"}

// TC-11-001: every upstream key is typed; families resolve; unknown keys are preserved.
func TestRegistryCoversUpstreamKeys(t *testing.T) {
	for _, k := range upstreamKeys {
		s, ok := Lookup(k)
		if !ok || s.ValueType == "" || s.Category == "" || s.Description == "" {
			t.Errorf("upstream key %q not typed: %+v", k, s)
		}
	}
	seen := map[string]bool{}
	for _, s := range Sensors() {
		if seen[s.Key] {
			t.Errorf("duplicate registry key %q", s.Key)
		}
		seen[s.Key] = true
	}
	cases := map[string]struct{ cat, typ, unit string }{
		"temp1": {CatEnvironment, TypeNumber, "°C"}, "temp12": {CatEnvironment, TypeNumber, "°C"},
		"adc3": {CatAnalog, TypeNumber, "V"}, "io239": {CatIO, TypeNumber, ""}, "count2": {CatIO, TypeInteger, ""},
		"in4": {CatIO, TypeBoolean, ""}, "out2": {CatIO, TypeBoolean, ""}, "canSpeed": {CatCAN, TypeNumber, ""},
		"bleTemp1": {CatBLE, TypeNumber, ""}, "fuel2": {CatFuel, TypeNumber, "l"}, "humidity2": {CatEnvironment, TypeNumber, "%"},
	}
	for k, want := range cases {
		s, ok := Lookup(k)
		if !ok || s.Category != want.cat || s.ValueType != want.typ || s.Unit != want.unit || s.Family == "" {
			t.Errorf("family %q: %+v", k, s)
		}
	}
	// exact keys win over families and prefixes need the right suffix
	for _, k := range []string{"input", "index", "iccid", "ip", "card", "fuelLevel", "temperature", "inX", "candy", "blebar"} {
		s, _ := Lookup(k)
		if s.Family != "" {
			t.Errorf("%q wrongly resolved to family %s", k, s.Family)
		}
	}
	if s, ok := Lookup("myCustomSensor"); ok || s.Category != CatUnknown {
		t.Fatalf("unknown key: %+v %v", s, ok)
	}
	if !IsCoreField("speed") || IsCoreField("rpm") {
		t.Fatal("core field detection")
	}
}

func TestReadingsPreserveUnknownJSON(t *testing.T) {
	var attrs map[string]any
	if err := json.Unmarshal([]byte(`{"vendorBlob":{"a":[1,2]},"vendorFlag":true,"vendorCount":7,"vendorRatio":0.5,"vendorName":"x","battery":"12.6"}`), &attrs); err != nil {
		t.Fatal(err)
	}
	rs := Readings(attrs)
	byKey := map[string]Reading{}
	for _, r := range rs {
		byKey[r.Key] = r
	}
	if r := byKey["vendorBlob"]; r.Known || r.ValueType != TypeObject || r.Category != CatUnknown {
		t.Fatalf("object: %+v", r)
	} else if b, _ := json.Marshal(r.Raw); string(b) != `{"a":[1,2]}` {
		t.Fatalf("unknown JSON not preserved: %s", b)
	}
	if r := byKey["vendorFlag"]; r.ValueType != TypeBoolean || r.Bool == nil || !*r.Bool {
		t.Fatalf("bool: %+v", r)
	}
	if r := byKey["vendorCount"]; r.ValueType != TypeInteger || *r.Number != 7 {
		t.Fatalf("int: %+v", r)
	}
	if r := byKey["vendorRatio"]; r.ValueType != TypeNumber || *r.Number != 0.5 {
		t.Fatalf("num: %+v", r)
	}
	if r := byKey["vendorName"]; r.ValueType != TypeString || *r.Text != "x" {
		t.Fatalf("string: %+v", r)
	}
	// numeric string coerced for a known numeric sensor, raw string kept
	if r := byKey["battery"]; !r.Known || r.Number == nil || *r.Number != 12.6 || r.Raw != "12.6" || r.Unit != "V" {
		t.Fatalf("battery: %+v", r)
	}
}

// TC-11-002: voltage, battery, GSM, satellite readings.
func TestPowerGSMSatelliteReadings(t *testing.T) {
	attrs := map[string]any{"power": 13.8, "battery": 4.1, "batteryLevel": 87.0, "rssi": -71.0, "sat": 9.0,
		"satVisible": 14.0, "hdop": 0.9, "charge": true, "operator": "Telkomsel", "roaming": "false"}
	for _, r := range Readings(attrs) {
		switch r.Key {
		case "power", "battery":
			if r.Category != CatPower || r.Unit != "V" || r.Number == nil {
				t.Errorf("%s: %+v", r.Key, r)
			}
		case "batteryLevel":
			if r.Unit != "%" || *r.Number != 87 {
				t.Errorf("batteryLevel: %+v", r)
			}
		case "rssi":
			if r.Category != CatGSM || r.Unit != "dBm" || *r.Number != -71 {
				t.Errorf("rssi: %+v", r)
			}
		case "sat", "satVisible":
			if r.Category != CatGNSS || r.ValueType != TypeInteger || r.Number == nil {
				t.Errorf("%s: %+v", r.Key, r)
			}
		case "roaming":
			if r.Bool == nil || *r.Bool {
				t.Errorf("roaming string bool: %+v", r)
			}
		case "operator":
			if r.Text == nil || *r.Text != "Telkomsel" || r.Category != CatGSM {
				t.Errorf("operator: %+v", r)
			}
		}
	}
	if r := Decode("battery", "not-a-number"); r.Number != nil || r.Raw != "not-a-number" {
		t.Fatalf("invalid battery must keep raw and no number: %+v", r)
	}
}

// TC-11-003: temperature, humidity, fuel and RPM.
func TestTemperatureHumidityFuelRPM(t *testing.T) {
	for k, want := range map[string]struct {
		cat, unit string
		v         float64
	}{
		"temp1": {CatEnvironment, "°C", -18.5}, "deviceTemp": {CatEnvironment, "°C", 41}, "humidity": {CatEnvironment, "%", 55},
		"fuel": {CatFuel, "l", 120.5}, "fuelLevel": {CatFuel, "%", 40}, "fuelUsed": {CatFuel, "l", 3021},
		"rpm": {CatEngine, "rpm", 2100}, "coolantTemp": {CatEngine, "°C", 90},
	} {
		r := Decode(k, want.v)
		if r.Category != want.cat || r.Unit != want.unit || r.Number == nil || *r.Number != want.v {
			t.Errorf("%s: %+v", k, r)
		}
	}
	if f, _ := Convert(-18.5, "C", "F"); !near(f, -1.3, 1e-9) {
		t.Fatalf("freezer temp in F: %v", f)
	}
}

// TC-11-004: CAN, OBD, digital, analog and BLE inputs.
func TestCANOBDDigitalAnalogBLE(t *testing.T) {
	attrs := map[string]any{"input": 5.0, "output": 2.0, "in2": true, "adc1": 3.3, "canFuelLevel": 70.0,
		"bleTemp1": 4.5, "obdSpeed": 88.0, "obdOdometer": 1.5e7, "io200": 1.0, "dtcs": "P0301"}
	byKey := map[string]Reading{}
	for _, r := range Readings(attrs) {
		byKey[r.Key] = r
	}
	// input=5 → in1, in3 true; explicit in2 overrides the mask bit
	for k, want := range map[string]bool{"in1": true, "in2": true, "in3": true, "in4": false, "in8": false, "out1": false, "out2": true} {
		r, ok := byKey[k]
		if !ok || r.Bool == nil || *r.Bool != want {
			t.Errorf("%s: %+v", k, r)
		}
	}
	if byKey["in1"].Derived != true || byKey["in2"].Derived {
		t.Fatal("derived flag wrong")
	}
	if byKey["adc1"].Category != CatAnalog || byKey["canFuelLevel"].Category != CatCAN || byKey["bleTemp1"].Category != CatBLE {
		t.Fatalf("categories: %+v", byKey)
	}
	if byKey["obdSpeed"].Category != CatOBD || byKey["obdOdometer"].Unit != "m" || byKey["dtcs"].Text == nil {
		t.Fatal("obd readings")
	}
	if _, ok := DigitalLines(map[string]any{"input": -1.0}, "input"); ok {
		t.Fatal("negative mask accepted")
	}
	if _, ok := DigitalLines(map[string]any{"input": "abc"}, "input"); ok {
		t.Fatal("non-numeric mask accepted")
	}
	if v, ok := Value(nil, map[string]any{"output": 128.0}, "out8"); !ok || v != true {
		t.Fatalf("out8 derived: %v %v", v, ok)
	}
	if _, ok := Value(nil, map[string]any{"output": 1.0}, "out9"); ok {
		t.Fatal("out9 beyond 8 lines")
	}
}

// TC-11-005: RFID / iButton / door state.
func TestRFIDIButtonDoor(t *testing.T) {
	if id, src, ok := Identification(map[string]any{"driverUniqueId": " 00A1B2 ", "card": "x"}); !ok || id != "00A1B2" || src != "driverUniqueId" {
		t.Fatalf("driverUniqueId: %q %q", id, src)
	}
	if id, src, ok := Identification(map[string]any{"iButton": "01020304"}); !ok || id != "01020304" || src != "iButton" {
		t.Fatalf("iButton: %q %q", id, src)
	}
	if id, _, ok := Identification(map[string]any{"rfid": 123456.0}); !ok || id != "123456" {
		t.Fatalf("numeric rfid: %q", id)
	}
	if _, _, ok := Identification(map[string]any{"rfid": "  "}); ok {
		t.Fatal("blank id accepted")
	}
	if open, src, ok := DoorState(map[string]any{"door": 1.0}); !ok || !open || src != "door" {
		t.Fatal("door numeric")
	}
	if open, _, ok := DoorState(map[string]any{"door": false, "alarm": "door"}); !ok || open {
		t.Fatal("explicit door state wins over alarm")
	}
	if open, src, ok := DoorState(map[string]any{"alarm": "sos,door"}); !ok || !open || src != "alarm" {
		t.Fatal("door alarm")
	}
	if _, _, ok := DoorState(map[string]any{"alarm": "sos"}); ok {
		t.Fatal("no door info expected")
	}
	if s, _ := Lookup("iButton"); s.Category != CatIdentification {
		t.Fatal("iButton category")
	}
}

// TC-11-006: unit conversions.
func TestUnitConversions(t *testing.T) {
	cases := []struct {
		v        float64
		from, to string
		want     float64
	}{
		{100, "km/h", "mps", 27.7777777778}, {1, "kn", "m/s", 0.514444444}, {32, "F", "C", 0}, {212, "F", "C", 100},
		{0, "C", "K", 273.15}, {1, "usGal", "l", 3.785411784}, {1, "impGal", "l", 4.54609}, {1, "psi", "kPa", 6.894757},
		{1, "bar", "psi", 14.503773773}, {1, "mi", "m", 1609.344}, {1, "nmi", "km", 1.852}, {1, "ft", "m", 0.3048},
		{60, "mph", "km/h", 96.56064}, {10, "ltr", "gal", 2.641720524},
	}
	for _, c := range cases {
		got, err := Convert(c.v, c.from, c.to)
		if err != nil || !near(got, c.want, 1e-6) {
			t.Errorf("%v %s→%s = %v (%v), want %v", c.v, c.from, c.to, got, err, c.want)
		}
		back, err := Convert(got, c.to, c.from)
		if err != nil || !near(back, c.v, 1e-9) {
			t.Errorf("round trip %s→%s→%s: %v", c.from, c.to, c.from, back)
		}
	}
	if _, err := Convert(1, "furlong", "m"); err == nil {
		t.Fatal("unknown unit accepted")
	}
	if _, err := Convert(1, "m", "kPa"); err == nil {
		t.Fatal("dimension mismatch accepted")
	}
	if d, ok := UnitDimension("°F"); !ok || d != DimTemperature {
		t.Fatal("alias")
	}
	if len(Units()) != len(units) {
		t.Fatal("units listing")
	}
}

// TC-11-006: calibration math.
func TestCalibrationMath(t *testing.T) {
	lin := &Calibration{Method: MethodLinear, Factor: 0.5, Offset: -2}
	if y, ok := lin.Apply(10); !ok || y != 3 {
		t.Fatalf("linear: %v", y)
	}
	// fuel tank: adc volts → litres (non-linear tank shape)
	pts := []Point{{0.5, 0}, {1.5, 20}, {3.0, 80}, {4.5, 100}}
	tab := &Calibration{Method: MethodTable, Points: pts, Clamp: true}
	for x, want := range map[float64]float64{0.5: 0, 1.0: 10, 1.5: 20, 2.25: 50, 3.75: 90, 4.5: 100, 0.1: 0, 9: 100} {
		if y, ok := tab.Apply(x); !ok || !near(y, want, 1e-9) {
			t.Errorf("table clamp x=%v: %v want %v", x, y, want)
		}
	}
	tab.Clamp = false
	for x, want := range map[float64]float64{0: -10, 6: 120} {
		if y, ok := tab.Apply(x); !ok || !near(y, want, 1e-9) {
			t.Errorf("table extrapolate x=%v: %v want %v", x, y, want)
		}
	}
	if _, ok := (&Calibration{Method: MethodTable, Points: []Point{{1, 1}}}).Apply(1); ok {
		t.Fatal("single point table applied")
	}
	if _, ok := (&Calibration{Method: "bogus"}).Apply(1); ok {
		t.Fatal("unknown method applied")
	}
	if _, ok := (&Calibration{Method: MethodLinear, Factor: math.MaxFloat64}).Apply(math.MaxFloat64); ok {
		t.Fatal("overflow must be skipped")
	}
	if _, ok := Interpolate(pts, math.NaN(), true); ok {
		t.Fatal("NaN input")
	}
}

func fp(f float64) *float64 { return &f }

func TestCalibrationValidation(t *testing.T) {
	dev := uuid.New()
	ok := CalibrationInput{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable,
		Points: []Point{{0, 0}, {5, 100}}}
	c, err := ok.Validate()
	if err != nil || !c.Clamp || !c.Enabled || len(c.Points) != 2 {
		t.Fatalf("valid table: %+v %v", c, err)
	}
	bad := []CalibrationInput{
		{SourceKey: "adc1", TargetKey: "fuel", Method: MethodLinear},                                                               // no device
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "adc1", Method: MethodLinear},                                                // same key
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "speed", Method: MethodLinear},                                               // core field
		{DeviceID: dev, SourceKey: "1bad", TargetKey: "fuel", Method: MethodLinear},                                                // key pattern
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: "spline"},                                                    // method
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: []Point{{1, 1}}},                        // too few
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: []Point{{2, 1}, {1, 2}}},                // unsorted
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: []Point{{1, 1}, {1, 2}}},                // duplicate x
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: []Point{{0, 0}, {1, 1}}, Factor: fp(2)}, // factor on table
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodLinear, Points: []Point{{0, 0}, {1, 1}}},               // points on linear
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodLinear, Factor: fp(math.Inf(1))},                       // non-finite
		{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodLinear, Unit: strings.Repeat("x", 33)},                 // unit
	}
	many := make([]Point, MaxTablePoints+1)
	for i := range many {
		many[i] = Point{float64(i), float64(i)}
	}
	bad = append(bad, CalibrationInput{DeviceID: dev, SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: many})
	for i, in := range bad {
		if _, err := in.Validate(); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("case %d accepted: %v", i, err)
		}
	}
}

// TC-11-006: the enricher logic writes targets, keeps raw values and skips bad calibrations.
func TestApplyCalibrationsPreservesRaw(t *testing.T) {
	cals := []*Calibration{
		{ID: uuid.New(), SourceKey: "adc1", TargetKey: "fuel", Method: MethodTable, Points: []Point{{0, 0}, {5, 100}}, Clamp: true, Enabled: true},
		{ID: uuid.New(), SourceKey: "temp1", TargetKey: "temp1F", Method: MethodLinear, Factor: 1.8, Offset: 32, Enabled: true},
		{ID: uuid.New(), SourceKey: "adc2", TargetKey: "x2", Method: MethodTable, Points: []Point{{0, 0}}, Enabled: true}, // broken
		{ID: uuid.New(), SourceKey: "missing", TargetKey: "y", Method: MethodLinear, Factor: 1, Enabled: true},
		{ID: uuid.New(), SourceKey: "name", TargetKey: "z", Method: MethodLinear, Factor: 1, Enabled: true},
		{ID: uuid.New(), SourceKey: "fuel", TargetKey: "adc1", Method: MethodLinear, Factor: 1, Enabled: true},  // would clobber raw adc1
		{ID: uuid.New(), SourceKey: "adc1", TargetKey: "speed", Method: MethodLinear, Factor: 1, Enabled: true}, // core field
	}
	attrs := map[string]any{"adc1": "2.5", "temp1": 20.0, "adc2": 1.0, "name": "abc"}
	var skipped []string
	n := ApplyCalibrations(cals, attrs, func(c *Calibration, reason string) { skipped = append(skipped, c.TargetKey+":"+reason) })
	if f, _ := attrs["temp1F"].(float64); n != 2 || attrs["fuel"] != 50.0 || !near(f, 68, 1e-9) {
		t.Fatalf("applied %d: %v", n, attrs)
	}
	if attrs["adc1"] != "2.5" || attrs["temp1"] != 20.0 || attrs["adc2"] != 1.0 {
		t.Fatalf("raw values modified: %v", attrs)
	}
	if _, ok := attrs["x2"]; ok {
		t.Fatal("broken calibration wrote output")
	}
	if len(skipped) != 4 {
		t.Fatalf("skipped: %v", skipped)
	}
}

func pos(id int64, at time.Time, attrs map[string]any) contracts.Position {
	return contracts.Position{ID: id, FixTime: at, Speed: float64(id), Valid: true, Attributes: attrs}
}

// TC-11-007: bucketed aggregation with explicit nulls for gaps.
func TestSeriesBuilderBucketsAndGaps(t *testing.T) {
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	q := SeriesQuery{Keys: []string{"fuel", "ignition", "operator", "speed", "vendorX", "in2"}, From: t0, To: t0.Add(4 * time.Minute), Bucket: time.Minute}
	b := newSeriesBuilder(q)
	for _, p := range []contracts.Position{
		pos(1, t0.Add(10*time.Second), map[string]any{"fuel": 10.0, "ignition": true, "operator": "A", "vendorX": 2.0, "input": 2.0}),
		pos(2, t0.Add(40*time.Second), map[string]any{"fuel": 20.0, "ignition": false, "operator": "B", "vendorX": 4.0}),
		// minute 1 has no data at all
		pos(3, t0.Add(2*time.Minute), map[string]any{"fuel": "30", "ignition": true}),
		pos(4, t0.Add(-time.Second), map[string]any{"fuel": 999.0}),  // outside range: ignored
		pos(5, t0.Add(4*time.Minute), map[string]any{"fuel": 999.0}), // to is exclusive
	} {
		p := p
		b.add(&p)
	}
	res := b.result()
	fuel := res[0].Points
	if len(fuel) != 4 {
		t.Fatalf("buckets: %d", len(fuel))
	}
	if fuel[0].Value != 15.0 || *fuel[0].Min != 10 || *fuel[0].Max != 20 || fuel[0].Count != 2 {
		t.Fatalf("bucket0: %+v", fuel[0])
	}
	if fuel[1].Value != nil || fuel[1].Min != nil || fuel[1].Count != 0 || !fuel[1].T.Equal(t0.Add(time.Minute)) {
		t.Fatalf("gap bucket must be explicit null: %+v", fuel[1])
	}
	if fuel[2].Value != 30.0 || fuel[3].Value != nil {
		t.Fatalf("bucket2/3: %+v %+v", fuel[2], fuel[3])
	}
	ign := res[1].Points
	if ign[0].Value != 0.5 || *ign[0].Min != 0 || *ign[0].Max != 1 || ign[2].Value != 1.0 {
		t.Fatalf("boolean ratio: %+v", ign)
	}
	if res[2].Points[0].Value != "B" || res[2].Points[0].Min != nil {
		t.Fatalf("string last: %+v", res[2].Points[0])
	}
	if res[3].Points[0].Value != 1.5 || res[3].Unit != "m/s" {
		t.Fatalf("core speed: %+v", res[3])
	}
	if res[4].Known || res[4].ValueType != TypeInteger || res[4].Points[0].Value != 3.0 {
		t.Fatalf("unknown numeric inferred: %+v", res[4])
	}
	if res[5].Points[0].Value != 1.0 {
		t.Fatalf("derived in2: %+v", res[5].Points[0])
	}
	b2, _ := json.Marshal(fuel[1])
	if !strings.Contains(string(b2), `"value":null`) || !strings.Contains(string(b2), `"min":null`) {
		t.Fatalf("JSON nulls: %s", b2)
	}
}

func TestSeriesBuilderRaw(t *testing.T) {
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	b := newSeriesBuilder(SeriesQuery{Keys: []string{"battery", "door"}, From: t0, To: t0.Add(time.Hour)})
	for _, p := range []contracts.Position{
		pos(1, t0, map[string]any{"battery": 4.0, "door": true}),
		pos(2, t0.Add(time.Minute), map[string]any{}),
		pos(3, t0.Add(2*time.Minute), map[string]any{"battery": "bad"}),
	} {
		p := p
		b.add(&p)
	}
	res := b.result()
	bat := res[0].Points
	if len(bat) != 3 || bat[0].Value != 4.0 || bat[1].Value != nil || bat[1].Count != 0 {
		t.Fatalf("raw battery: %+v", bat)
	}
	if bat[2].Value != "bad" || bat[2].Count != 1 {
		t.Fatalf("unconvertible value preserved: %+v", bat[2])
	}
	if res[1].Points[0].Value != true || res[1].Points[1].Value != nil {
		t.Fatalf("raw door: %+v", res[1].Points)
	}
}

func TestSeriesQueryValidation(t *testing.T) {
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	dev := uuid.New()
	good := SeriesQuery{DeviceID: dev, Keys: []string{"fuel", " fuel ", ""}, From: t0, To: t0.Add(time.Hour), Bucket: time.Minute}
	if err := good.Validate(24 * time.Hour); err != nil || len(good.Keys) != 1 {
		t.Fatalf("good: %v %v", err, good.Keys)
	}
	keys := make([]string, MaxSeriesKeys+1)
	for i := range keys {
		keys[i] = "k" + string(rune('a'+i))
	}
	for i, q := range []SeriesQuery{
		{Keys: []string{"fuel"}, From: t0, To: t0.Add(time.Hour)},
		{DeviceID: dev, From: t0, To: t0.Add(time.Hour)},
		{DeviceID: dev, Keys: keys, From: t0, To: t0.Add(time.Hour)},
		{DeviceID: dev, Keys: []string{"bad key"}, From: t0, To: t0.Add(time.Hour)},
		{DeviceID: dev, Keys: []string{"fuel"}, From: t0, To: t0},
		{DeviceID: dev, Keys: []string{"fuel"}, From: t0, To: t0.Add(48 * time.Hour)},
		{DeviceID: dev, Keys: []string{"fuel"}, From: t0, To: t0.Add(time.Hour), Bucket: 500 * time.Millisecond},
		{DeviceID: dev, Keys: []string{"fuel"}, From: t0, To: t0.Add(24 * time.Hour), Bucket: time.Second},
	} {
		if err := q.Validate(24 * time.Hour); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("case %d accepted: %v", i, err)
		}
	}
}
