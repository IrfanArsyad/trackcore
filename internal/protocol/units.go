package protocol

import "time"

// Unit conversions. Ratios are copied from upstream
// org.traccar.helper.UnitsConverter (Traccar v6.17.0, Apache-2.0) so decoded
// values match the reference implementation bit-for-bit; the m/s helpers are
// TrackCore additions because Position.Speed is stored in m/s (SI).
const (
	knotsToKphRatio = 0.539957
	knotsToMphRatio = 0.868976
	knotsToMpsRatio = 1.94384
	knotsToCpsRatio = 0.0194384449
	metersToFeet    = 0.3048
	metersToMile    = 1609.34
)

// KnotsFromKph converts km/h to knots (UnitsConverter.knotsFromKph).
func KnotsFromKph(v float64) float64 { return v * knotsToKphRatio }

// KphFromKnots converts knots to km/h (UnitsConverter.kphFromKnots).
func KphFromKnots(v float64) float64 { return v / knotsToKphRatio }

// KnotsFromMph converts mph to knots.
func KnotsFromMph(v float64) float64 { return v * knotsToMphRatio }

// MphFromKnots converts knots to mph.
func MphFromKnots(v float64) float64 { return v / knotsToMphRatio }

// KnotsFromMps converts m/s to knots.
func KnotsFromMps(v float64) float64 { return v * knotsToMpsRatio }

// MpsFromKnots converts knots to m/s.
func MpsFromKnots(v float64) float64 { return v / knotsToMpsRatio }

// KnotsFromCps converts cm/s to knots.
func KnotsFromCps(v float64) float64 { return v * knotsToCpsRatio }

// FeetFromMeters converts metres to feet.
func FeetFromMeters(v float64) float64 { return v / metersToFeet }

// MetersFromFeet converts feet to metres.
func MetersFromFeet(v float64) float64 { return v * metersToFeet }

// MilesFromMeters converts metres to miles.
func MilesFromMeters(v float64) float64 { return v / metersToMile }

// MetersFromMiles converts miles to metres.
func MetersFromMiles(v float64) float64 { return v * metersToMile }

// MsFromHours converts hours to milliseconds (KeyHours unit).
func MsFromHours(v float64) int64 { return int64(v * float64(time.Hour/time.Millisecond)) }

// MsFromMinutes converts minutes to milliseconds.
func MsFromMinutes(v int64) int64 { return v * int64(time.Minute/time.Millisecond) }

// MpsFromKph converts km/h to m/s through knots exactly like upstream
// (decoder stores knots from kph, TrackCore converts knots to m/s), so
// round-trips against upstream fixtures agree within float tolerance.
func MpsFromKph(v float64) float64 { return MpsFromKnots(KnotsFromKph(v)) }

// MpsFromMph converts mph to m/s via knots.
func MpsFromMph(v float64) float64 { return MpsFromKnots(KnotsFromMph(v)) }

// KphFromMps converts m/s to km/h (inverse of MpsFromKph).
func KphFromMps(v float64) float64 { return KphFromKnots(KnotsFromMps(v)) }

// SpeedToMps converts a value in the given unit ("kn", "kmh", "mps", "mph";
// upstream protocol.speed config values) to m/s. Unknown units are knots,
// matching BaseProtocolDecoder.convertSpeed's default branch.
func SpeedToMps(v float64, unit string) float64 {
	switch unit {
	case "kmh":
		return MpsFromKph(v)
	case "mps":
		return v
	case "mph":
		return MpsFromMph(v)
	default:
		return MpsFromKnots(v)
	}
}
