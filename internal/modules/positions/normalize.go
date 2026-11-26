package positions

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"trackcore/internal/protocol"
)

// ---------------------------------------------------------------- units (TC-06-002)

// Unit conversion factors (upstream org.traccar.helper.UnitsConverter).
const (
	knotsPerMps = 1.943844 // 1 m/s = 1.943844 kn
	kmhPerMps   = 3.6
	mphPerMps   = 2.236936
)

// KnotsToMps converts knots to metres per second.
func KnotsToMps(v float64) float64 { return v / knotsPerMps }

// MpsToKnots converts metres per second to knots.
func MpsToKnots(v float64) float64 { return v * knotsPerMps }

// KmhToMps converts km/h to metres per second.
func KmhToMps(v float64) float64 { return v / kmhPerMps }

// MpsToKmh converts metres per second to km/h.
func MpsToKmh(v float64) float64 { return v * kmhPerMps }

// MphToMps converts miles per hour to metres per second.
func MphToMps(v float64) float64 { return v / mphPerMps }

// SpeedToMps converts a speed in the named unit (kn|kmh|mph|mps) to m/s.
func SpeedToMps(v float64, unit string) (float64, error) {
	switch unit {
	case "", "mps":
		return v, nil
	case "kn", "knots":
		return KnotsToMps(v), nil
	case "kmh":
		return KmhToMps(v), nil
	case "mph":
		return MphToMps(v), nil
	}
	return 0, fmt.Errorf("unknown speed unit %q", unit)
}

// ---------------------------------------------------------------- validation (TC-06-001)

// Rejection reasons reported in metrics and debug logs.
const (
	reasonInvalidCoordinates = "invalid_coordinates"
	reasonInvalidTime        = "invalid_time"
	reasonAttributesTooLarge = "attributes_too_large"
)

// MaxAttributesBytes bounds the encoded attribute map of one position.
const MaxAttributesBytes = 32 << 10

// maxAttributes bounds the number of attribute keys of one position.
const maxAttributes = 256

// errRejected marks a position that fails structural validation.
type errRejected struct{ reason string }

func (e errRejected) Error() string { return "position rejected: " + e.reason }

func rejected(reason string) error { return errRejected{reason} }

// rejectReason returns the reason of a validation rejection.
func rejectReason(err error) (string, bool) {
	var r errRejected
	if errors.As(err, &r) {
		return r.reason, true
	}
	return "", false
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// ValidCoordinates reports WGS-84 bounds and finiteness.
func ValidCoordinates(lat, lon float64) bool {
	return finite(lat) && finite(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// gpsEpoch is the GPS time origin (upstream OutdatedHandler.GPS_EPOCH).
var gpsEpoch = time.Date(1980, 1, 6, 0, 0, 0, 0, time.UTC)

// GPS week number rollover (upstream TimeHandler): 1024 weeks cycle,
// adjustment applied when a time is more than cycle-90d in the past.
const (
	rolloverCycle     = 1024 * 7 * 24 * time.Hour
	rolloverThreshold = rolloverCycle - 90*24*time.Hour
)

// AdjustRollover corrects GPS week-number rollover (port of upstream
// TimeHandler.adjustRollover).
func AdjustRollover(now, t time.Time) time.Time {
	out := t
	for out.After(gpsEpoch) && now.Sub(out) > rolloverThreshold {
		out = out.Add(rolloverCycle)
	}
	return out
}

// normalize validates and normalizes one decoded position in place.
//
//   - coordinates must be finite and inside WGS-84 bounds (else rejected)
//   - times are converted to UTC and truncated to microseconds (database
//     precision, so replays compare equal); a missing fix time falls back to
//     the device time and vice versa, both missing fall back to server time;
//     GPS week rollover is corrected
//   - speed (m/s) NaN/Inf/negative → 0; course normalized into [0,360);
//     altitude/accuracy NaN/Inf → 0, accuracy negative → 0
//   - attributes: non-finite numbers are dropped, size and key count bounded
func normalize(p *protocol.Position, serverTime time.Time) error {
	if !ValidCoordinates(p.Latitude, p.Longitude) {
		return rejected(reasonInvalidCoordinates)
	}
	p.DeviceTime = utcMicro(p.DeviceTime)
	p.FixTime = utcMicro(p.FixTime)
	switch {
	case p.FixTime.IsZero() && p.DeviceTime.IsZero():
		p.FixTime, p.DeviceTime = serverTime, serverTime
	case p.FixTime.IsZero():
		p.FixTime = p.DeviceTime
	case p.DeviceTime.IsZero():
		p.DeviceTime = p.FixTime
	}
	p.DeviceTime = AdjustRollover(serverTime, p.DeviceTime)
	p.FixTime = AdjustRollover(serverTime, p.FixTime)
	if p.FixTime.Year() < 1970 || p.FixTime.Year() > 9999 || p.DeviceTime.Year() < 1970 || p.DeviceTime.Year() > 9999 {
		return rejected(reasonInvalidTime)
	}
	if !finite(p.Speed) || p.Speed < 0 {
		p.Speed = 0
	}
	p.Course = NormalizeCourse(p.Course)
	if !finite(p.Altitude) || math.Abs(p.Altitude) > 1e6 {
		p.Altitude = 0
	}
	if !finite(p.Accuracy) || p.Accuracy < 0 {
		p.Accuracy = 0
	}
	if len(p.Attributes) > 0 {
		clean, err := sanitizeAttributes(p.Attributes)
		if err != nil {
			return err
		}
		p.Attributes = clean
	}
	return nil
}

// NormalizeCourse maps any heading into [0,360); non-finite → 0.
func NormalizeCourse(c float64) float64 {
	if !finite(c) {
		return 0
	}
	c = math.Mod(c, 360)
	if c < 0 {
		c += 360
	}
	if c >= 360 { // guards -0 rounding edge (e.g. -1e-15 + 360)
		c = 0
	}
	return c
}

func utcMicro(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Microsecond)
}

func sanitizeAttributes(in map[string]any) (map[string]any, error) {
	if len(in) > maxAttributes {
		return nil, rejected(reasonAttributesTooLarge)
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if k == "" || len(k) > 128 {
			continue
		}
		if cv, ok := cleanValue(v); ok {
			out[k] = cv
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, rejected(reasonAttributesTooLarge)
	}
	if len(b) > MaxAttributesBytes {
		return nil, rejected(reasonAttributesTooLarge)
	}
	// Round-trip through JSON so the in-memory representation equals what
	// is stored (int → float64 etc.), keeping filters and hashes stable
	// between live processing and replays read back from the database.
	var rt map[string]any
	if err := json.Unmarshal(b, &rt); err != nil {
		return nil, rejected(reasonAttributesTooLarge)
	}
	return rt, nil
}

func cleanValue(v any) (any, bool) {
	switch x := v.(type) {
	case float64:
		return x, finite(x)
	case float32:
		return x, finite(float64(x))
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, vv := range x {
			if cv, ok := cleanValue(vv); ok {
				m[k] = cv
			}
		}
		return m, true
	case []any:
		s := make([]any, 0, len(x))
		for _, vv := range x {
			if cv, ok := cleanValue(vv); ok {
				s = append(s, cv)
			}
		}
		return s, true
	}
	return v, true
}

// timeOverride ports upstream TimeHandler.handleOverride: device attribute
// "time.override" = deviceTime (fix time := device time) or serverTime
// (device and fix time := server time). It returns (deviceTime, fixTime).
func timeOverride(override string, device, fix, server time.Time) (time.Time, time.Time) {
	switch override {
	case "":
		return device, fix
	case "serverTime":
		return server, server
	default: // "deviceTime" and unknown values, as upstream
		return device, device
	}
}
