package telemetry

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Value types of sensors.
const (
	TypeNumber  = "number"
	TypeInteger = "integer"
	TypeBoolean = "boolean"
	TypeString  = "string"
	TypeObject  = "object"
)

// Sensor categories.
const (
	CatPosition       = "position"
	CatPower          = "power"
	CatGSM            = "gsm"
	CatGNSS           = "gnss"
	CatEnvironment    = "environment"
	CatFuel           = "fuel"
	CatEngine         = "engine"
	CatOBD            = "obd"
	CatCAN            = "can"
	CatIO             = "io"
	CatAnalog         = "analog"
	CatBLE            = "ble"
	CatIdentification = "identification"
	CatSecurity       = "security"
	CatMotion         = "motion"
	CatMedia          = "media"
	CatDevice         = "device"
	CatHealth         = "health"
	CatOther          = "other"
	CatUnknown        = "unknown"
)

// Sensor is one typed registry entry (TC-11-001).
type Sensor struct {
	Key         string `json:"key"`
	ValueType   string `json:"valueType"`
	Unit        string `json:"unit,omitempty"`
	Description string `json:"description"`
	Category    string `json:"category"`
	// Core marks fields of the position itself (not the attributes map).
	Core bool `json:"core,omitempty"`
	// Family is set when the sensor was resolved through a prefix family.
	Family string `json:"family,omitempty"`
}

// Family describes a numbered/prefixed attribute family such as temp1..n.
type Family struct {
	Prefix      string `json:"prefix"`
	Pattern     string `json:"pattern"` // human readable, e.g. "temp<n>"
	ValueType   string `json:"valueType"`
	Unit        string `json:"unit,omitempty"`
	Description string `json:"description"`
	Category    string `json:"category"`
	// numeric families require a decimal suffix; named families (can*, ble*)
	// require an upper-case letter or digit after the prefix.
	numeric bool
}

// Registry entries for upstream Position KEY_* attributes.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.model.Position
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (KEY_*, PREFIX_* constants).
// Units follow TrackCore SI conventions (contracts/API.md): distances in
// metres, speeds in m/s, durations in milliseconds where upstream stores
// milliseconds (hours, drivingTime), temperatures in °C, volumes in litres.
var sensors = []Sensor{
	// core position fields (addressable by series and computed attributes)
	{Key: "latitude", ValueType: TypeNumber, Unit: "°", Description: "Latitude (WGS84)", Category: CatPosition, Core: true},
	{Key: "longitude", ValueType: TypeNumber, Unit: "°", Description: "Longitude (WGS84)", Category: CatPosition, Core: true},
	{Key: "altitude", ValueType: TypeNumber, Unit: "m", Description: "Altitude above sea level", Category: CatPosition, Core: true},
	{Key: "speed", ValueType: TypeNumber, Unit: "m/s", Description: "Ground speed", Category: CatPosition, Core: true},
	{Key: "course", ValueType: TypeNumber, Unit: "°", Description: "Course over ground", Category: CatPosition, Core: true},
	{Key: "accuracy", ValueType: TypeNumber, Unit: "m", Description: "Horizontal accuracy", Category: CatPosition, Core: true},
	{Key: "valid", ValueType: TypeBoolean, Description: "GNSS fix valid", Category: CatPosition, Core: true},

	// GNSS quality
	{Key: "hdop", ValueType: TypeNumber, Description: "Horizontal dilution of precision", Category: CatGNSS},
	{Key: "vdop", ValueType: TypeNumber, Description: "Vertical dilution of precision", Category: CatGNSS},
	{Key: "pdop", ValueType: TypeNumber, Description: "Position dilution of precision", Category: CatGNSS},
	{Key: "sat", ValueType: TypeInteger, Description: "Satellites in use", Category: CatGNSS},
	{Key: "satVisible", ValueType: TypeInteger, Description: "Satellites visible", Category: CatGNSS},
	{Key: "gps", ValueType: TypeInteger, Description: "GNSS module status", Category: CatGNSS},
	{Key: "antenna", ValueType: TypeInteger, Description: "GNSS antenna status", Category: CatGNSS},
	{Key: "approximate", ValueType: TypeBoolean, Description: "Approximate (network based) location", Category: CatGNSS},

	// GSM / network
	{Key: "rssi", ValueType: TypeNumber, Unit: "dBm", Description: "Cellular signal strength", Category: CatGSM},
	{Key: "roaming", ValueType: TypeBoolean, Description: "Cellular roaming", Category: CatGSM},
	{Key: "operator", ValueType: TypeString, Description: "Cellular operator", Category: CatGSM},
	{Key: "iccid", ValueType: TypeString, Description: "SIM card ICCID", Category: CatGSM},
	{Key: "phone", ValueType: TypeString, Description: "SIM phone number", Category: CatGSM},
	{Key: "ip", ValueType: TypeString, Description: "Device IP address", Category: CatGSM},

	// power
	{Key: "power", ValueType: TypeNumber, Unit: "V", Description: "External power voltage", Category: CatPower},
	{Key: "battery", ValueType: TypeNumber, Unit: "V", Description: "Battery voltage", Category: CatPower},
	{Key: "batteryLevel", ValueType: TypeNumber, Unit: "%", Description: "Battery level", Category: CatPower},
	{Key: "charge", ValueType: TypeBoolean, Description: "Battery charging", Category: CatPower},
	{Key: "energy", ValueType: TypeNumber, Unit: "kWh", Description: "Energy consumed", Category: CatPower},
	{Key: "energyLevel", ValueType: TypeNumber, Unit: "%", Description: "Traction battery state of charge", Category: CatPower},

	// fuel
	{Key: "fuel", ValueType: TypeNumber, Unit: "l", Description: "Fuel volume", Category: CatFuel},
	{Key: "fuelLevel", ValueType: TypeNumber, Unit: "%", Description: "Fuel level", Category: CatFuel},
	{Key: "fuelUsed", ValueType: TypeNumber, Unit: "l", Description: "Fuel used (cumulative)", Category: CatFuel},
	{Key: "fuelConsumption", ValueType: TypeNumber, Unit: "l/h", Description: "Instant fuel consumption", Category: CatFuel},

	// engine / vehicle
	{Key: "ignition", ValueType: TypeBoolean, Description: "Ignition on", Category: CatEngine},
	{Key: "rpm", ValueType: TypeNumber, Unit: "rpm", Description: "Engine speed", Category: CatEngine},
	{Key: "engineLoad", ValueType: TypeNumber, Unit: "%", Description: "Engine load", Category: CatEngine},
	{Key: "engineTemp", ValueType: TypeNumber, Unit: "°C", Description: "Engine temperature", Category: CatEngine},
	{Key: "coolantTemp", ValueType: TypeNumber, Unit: "°C", Description: "Coolant temperature", Category: CatEngine},
	{Key: "throttle", ValueType: TypeNumber, Unit: "%", Description: "Throttle position", Category: CatEngine},
	{Key: "hours", ValueType: TypeInteger, Unit: "ms", Description: "Engine hours (milliseconds, upstream convention)", Category: CatEngine},
	{Key: "vin", ValueType: TypeString, Description: "Vehicle identification number", Category: CatEngine},
	{Key: "axleWeight", ValueType: TypeNumber, Unit: "kg", Description: "Axle weight", Category: CatEngine},
	{Key: "drivingTime", ValueType: TypeInteger, Unit: "ms", Description: "Continuous driving time", Category: CatEngine},

	// OBD
	{Key: "obdSpeed", ValueType: TypeNumber, Unit: "km/h", Description: "OBD vehicle speed", Category: CatOBD},
	{Key: "obdOdometer", ValueType: TypeNumber, Unit: "m", Description: "OBD odometer", Category: CatOBD},
	{Key: "dtcs", ValueType: TypeString, Description: "OBD diagnostic trouble codes", Category: CatOBD},

	// distance / odometer
	{Key: "distance", ValueType: TypeNumber, Unit: "m", Description: "Distance from previous position", Category: CatMotion},
	{Key: "totalDistance", ValueType: TypeNumber, Unit: "m", Description: "Accumulated distance", Category: CatMotion},
	{Key: "odometer", ValueType: TypeNumber, Unit: "m", Description: "Device odometer", Category: CatMotion},
	{Key: "serviceOdometer", ValueType: TypeNumber, Unit: "m", Description: "Distance to service", Category: CatMotion},
	{Key: "tripOdometer", ValueType: TypeNumber, Unit: "m", Description: "Trip odometer", Category: CatMotion},
	{Key: "motion", ValueType: TypeBoolean, Description: "Device in motion", Category: CatMotion},
	{Key: "acceleration", ValueType: TypeNumber, Unit: "m/s²", Description: "Acceleration", Category: CatMotion},
	{Key: "gSensor", ValueType: TypeString, Description: "Accelerometer raw data", Category: CatMotion},
	{Key: "speedLimit", ValueType: TypeNumber, Unit: "m/s", Description: "Road speed limit", Category: CatMotion},
	{Key: "steps", ValueType: TypeInteger, Description: "Step counter", Category: CatHealth},
	{Key: "heartRate", ValueType: TypeInteger, Unit: "bpm", Description: "Heart rate", Category: CatHealth},

	// environment
	{Key: "humidity", ValueType: TypeNumber, Unit: "%", Description: "Relative humidity", Category: CatEnvironment},
	{Key: "deviceTemp", ValueType: TypeNumber, Unit: "°C", Description: "Device internal temperature", Category: CatEnvironment},

	// digital / analog I/O
	{Key: "input", ValueType: TypeInteger, Description: "Digital inputs bit mask (bit 0 = in1)", Category: CatIO},
	{Key: "output", ValueType: TypeInteger, Description: "Digital outputs bit mask (bit 0 = out1)", Category: CatIO},

	// security / state
	{Key: "door", ValueType: TypeBoolean, Description: "Door open", Category: CatSecurity},
	{Key: "armed", ValueType: TypeBoolean, Description: "Alarm system armed", Category: CatSecurity},
	{Key: "blocked", ValueType: TypeBoolean, Description: "Engine blocked (immobiliser)", Category: CatSecurity},
	{Key: "lock", ValueType: TypeBoolean, Description: "Lock engaged", Category: CatSecurity},
	{Key: "alarm", ValueType: TypeString, Description: "Alarm codes (comma separated)", Category: CatSecurity},
	{Key: "event", ValueType: TypeInteger, Description: "Protocol event code", Category: CatDevice},
	{Key: "status", ValueType: TypeInteger, Description: "Protocol status flags", Category: CatDevice},
	{Key: "flags", ValueType: TypeInteger, Description: "Protocol flags", Category: CatDevice},
	{Key: "type", ValueType: TypeString, Description: "Message type", Category: CatDevice},
	{Key: "index", ValueType: TypeInteger, Description: "Message index", Category: CatDevice},
	{Key: "archive", ValueType: TypeBoolean, Description: "Archived (buffered) record", Category: CatDevice},
	{Key: "versionFw", ValueType: TypeString, Description: "Firmware version", Category: CatDevice},
	{Key: "versionHw", ValueType: TypeString, Description: "Hardware version", Category: CatDevice},
	{Key: "raw", ValueType: TypeString, Description: "Original raw data (hex)", Category: CatDevice},
	{Key: "command", ValueType: TypeString, Description: "Command name", Category: CatDevice},
	{Key: "result", ValueType: TypeString, Description: "Command result", Category: CatDevice},
	{Key: "business", ValueType: TypeBoolean, Description: "Business trip mode", Category: CatOther},
	{Key: "geofence", ValueType: TypeString, Description: "Device-side geofence", Category: CatOther},

	// identification (RFID / iButton / driver card)
	{Key: "driverUniqueId", ValueType: TypeString, Description: "Driver identifier (RFID / iButton)", Category: CatIdentification},
	{Key: "card", ValueType: TypeString, Description: "Driver card number", Category: CatIdentification},
	{Key: "rfid", ValueType: TypeString, Description: "RFID tag identifier (alias of driverUniqueId)", Category: CatIdentification},
	{Key: "iButton", ValueType: TypeString, Description: "iButton key identifier (alias of driverUniqueId)", Category: CatIdentification},

	// media
	{Key: "image", ValueType: TypeString, Description: "Image file reference", Category: CatMedia},
	{Key: "video", ValueType: TypeString, Description: "Video file reference", Category: CatMedia},
	{Key: "audio", ValueType: TypeString, Description: "Audio file reference", Category: CatMedia},
}

// families are prefix-resolved sensors (upstream PREFIX_* plus TrackCore CAN/BLE).
var families = []Family{
	{Prefix: "temp", Pattern: "temp<n>", ValueType: TypeNumber, Unit: "°C", Description: "Temperature sensor", Category: CatEnvironment, numeric: true},
	{Prefix: "humidity", Pattern: "humidity<n>", ValueType: TypeNumber, Unit: "%", Description: "Humidity sensor", Category: CatEnvironment, numeric: true},
	{Prefix: "fuel", Pattern: "fuel<n>", ValueType: TypeNumber, Unit: "l", Description: "Fuel tank sensor", Category: CatFuel, numeric: true},
	{Prefix: "adc", Pattern: "adc<n>", ValueType: TypeNumber, Unit: "V", Description: "Analog input", Category: CatAnalog, numeric: true},
	{Prefix: "io", Pattern: "io<n>", ValueType: TypeNumber, Description: "Protocol I/O element", Category: CatIO, numeric: true},
	{Prefix: "count", Pattern: "count<n>", ValueType: TypeInteger, Description: "Pulse counter", Category: CatIO, numeric: true},
	{Prefix: "in", Pattern: "in<n>", ValueType: TypeBoolean, Description: "Digital input", Category: CatIO, numeric: true},
	{Prefix: "out", Pattern: "out<n>", ValueType: TypeBoolean, Description: "Digital output", Category: CatIO, numeric: true},
	{Prefix: "can", Pattern: "can<Name>", ValueType: TypeNumber, Description: "CAN bus parameter", Category: CatCAN},
	{Prefix: "ble", Pattern: "ble<Name>", ValueType: TypeNumber, Description: "Bluetooth LE sensor value", Category: CatBLE},
}

var sensorIndex = func() map[string]Sensor {
	m := make(map[string]Sensor, len(sensors))
	for _, s := range sensors {
		m[s.Key] = s
	}
	return m
}()

// Sensors returns the static registry sorted by category then key.
func Sensors() []Sensor {
	out := append([]Sensor(nil), sensors...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Families returns the prefix families.
func Families() []Family { return append([]Family(nil), families...) }

// IsCoreField reports whether key names a position field rather than an attribute.
func IsCoreField(key string) bool {
	s, ok := sensorIndex[key]
	return ok && s.Core
}

// Lookup resolves a key to a registry sensor: exact entries first, then
// prefix families (temp3 → temperature family). known=false for unknown keys.
func Lookup(key string) (Sensor, bool) {
	if s, ok := sensorIndex[key]; ok {
		return s, true
	}
	for _, f := range families {
		if !strings.HasPrefix(key, f.Prefix) || len(key) == len(f.Prefix) {
			continue
		}
		rest := key[len(f.Prefix):]
		if f.numeric {
			if !allDigits(rest) {
				continue
			}
		} else {
			r := rune(rest[0])
			if !unicode.IsUpper(r) && !unicode.IsDigit(r) {
				continue
			}
		}
		desc := f.Description + " " + rest
		return Sensor{Key: key, ValueType: f.ValueType, Unit: f.Unit, Description: desc, Category: f.Category, Family: f.Pattern}, true
	}
	return Sensor{Key: key, Category: CatUnknown, Description: "Unknown attribute (preserved as received)"}, false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- typed readings

// Reading is one typed attribute value. Raw holds the value exactly as
// stored (unknown JSON is preserved); Number/Bool/Text hold the coerced view
// according to the sensor's value type.
type Reading struct {
	Key       string   `json:"key"`
	Raw       any      `json:"value"`
	ValueType string   `json:"valueType"`
	Unit      string   `json:"unit,omitempty"`
	Category  string   `json:"category"`
	Known     bool     `json:"known"`
	Derived   bool     `json:"derived,omitempty"` // e.g. in3 expanded from the input bit mask
	Number    *float64 `json:"number,omitempty"`
	Bool      *bool    `json:"bool,omitempty"`
	Text      *string  `json:"text,omitempty"`
}

// InferType infers the JSON value type of an unknown attribute.
func InferType(v any) string {
	switch x := v.(type) {
	case bool:
		return TypeBoolean
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return TypeInteger
		}
		return TypeNumber
	case float32:
		return TypeNumber
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return TypeInteger
	case json.Number:
		if _, err := x.Int64(); err == nil {
			return TypeInteger
		}
		return TypeNumber
	case string:
		return TypeString
	case nil:
		return TypeString
	default:
		return TypeObject
	}
}

// ToFloat coerces JSON numbers, Go numeric types, booleans and numeric
// strings ("12.5", " 3 ") to float64.
func ToFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// ToBool coerces booleans, numbers (non-zero = true) and the strings
// true/false/1/0/on/off/yes/no.
func ToBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "on", "yes":
			return true, true
		case "false", "0", "off", "no":
			return false, true
		}
		return false, false
	}
	if f, ok := ToFloat(v); ok {
		return f != 0, true
	}
	return false, false
}

func toText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case nil:
		return "", false
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case json.Number:
		return x.String(), true
	}
	if f, ok := ToFloat(v); ok {
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// Decode returns the typed reading of one attribute value.
func Decode(key string, v any) Reading {
	s, known := Lookup(key)
	r := Reading{Key: key, Raw: v, Unit: s.Unit, Category: s.Category, Known: known, ValueType: s.ValueType}
	if !known {
		r.ValueType = InferType(v)
	}
	switch r.ValueType {
	case TypeNumber, TypeInteger:
		if f, ok := ToFloat(v); ok {
			r.Number = &f
		}
	case TypeBoolean:
		if b, ok := ToBool(v); ok {
			r.Bool = &b
		}
	case TypeString:
		if t, ok := toText(v); ok {
			r.Text = &t
		}
	}
	return r
}

// digitalBits is the number of in<n>/out<n> lines expanded from bit masks.
const digitalBits = 8

// Readings decodes every attribute (unknown ones preserved verbatim) and
// derives in1..8 / out1..8 from the input/output bit masks when those keys
// are not reported explicitly (TC-11-004). Results are sorted by key.
func Readings(attrs map[string]any) []Reading {
	out := make([]Reading, 0, len(attrs)+2*digitalBits)
	for k, v := range attrs {
		out = append(out, Decode(k, v))
	}
	for _, mask := range []struct{ key, prefix string }{{"input", "in"}, {"output", "out"}} {
		bits, ok := DigitalLines(attrs, mask.key)
		if !ok {
			continue
		}
		for i := 1; i <= digitalBits; i++ {
			k := mask.prefix + strconv.Itoa(i)
			if _, explicit := attrs[k]; explicit {
				continue
			}
			r := Decode(k, bits[i-1])
			r.Derived = true
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// DigitalLines expands an integer bit mask attribute (input/output) to
// eight booleans; bit 0 maps to line 1.
func DigitalLines(attrs map[string]any, maskKey string) ([digitalBits]bool, bool) {
	var out [digitalBits]bool
	v, ok := attrs[maskKey]
	if !ok {
		return out, false
	}
	f, ok := ToFloat(v)
	if !ok || f < 0 || f != math.Trunc(f) || f > math.MaxUint32 {
		return out, false
	}
	mask := uint64(f)
	for i := 0; i < digitalBits; i++ {
		out[i] = mask&(1<<uint(i)) != 0
	}
	return out, true
}

// Value resolves a series/sensor key against a position: core fields,
// explicit attributes, then values derived from bit masks.
func Value(core map[string]any, attrs map[string]any, key string) (any, bool) {
	if v, ok := core[key]; ok {
		return v, true
	}
	if v, ok := attrs[key]; ok {
		return v, true
	}
	for _, mask := range []struct{ key, prefix string }{{"input", "in"}, {"output", "out"}} {
		if !strings.HasPrefix(key, mask.prefix) {
			continue
		}
		n, err := strconv.Atoi(key[len(mask.prefix):])
		if err != nil || n < 1 || n > digitalBits {
			continue
		}
		if bits, ok := DigitalLines(attrs, mask.key); ok {
			return bits[n-1], true
		}
	}
	return nil, false
}

// Identification returns the driver/tag identifier reported by RFID,
// iButton or card readers (TC-11-005), in upstream precedence order.
func Identification(attrs map[string]any) (id, source string, ok bool) {
	for _, k := range []string{"driverUniqueId", "rfid", "iButton", "card"} {
		if v, present := attrs[k]; present {
			if t, okT := toText(v); okT && strings.TrimSpace(t) != "" {
				return strings.TrimSpace(t), k, true
			}
		}
	}
	return "", "", false
}

// DoorState returns the door state (TC-11-005): the boolean `door`
// attribute when present, otherwise a `door` alarm code implies open.
func DoorState(attrs map[string]any) (open bool, source string, ok bool) {
	if v, present := attrs["door"]; present {
		if b, okB := ToBool(v); okB {
			return b, "door", true
		}
	}
	if v, present := attrs["alarm"]; present {
		if t, okT := toText(v); okT {
			for _, a := range strings.Split(t, ",") {
				if strings.TrimSpace(a) == "door" {
					return true, "alarm", true
				}
			}
		}
	}
	return false, "", false
}
