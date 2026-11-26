package positions

import (
	"math"

	"trackcore/internal/core/contracts"
)

// Upstream-compatible attribute keys (org.traccar.model.Position.KEY_*).
const (
	attrDistance      = "distance"
	attrTotalDistance = "totalDistance"
	attrOdometer      = "odometer" // device odometer, metres
	attrHours         = "hours"    // engine hours, milliseconds (upstream unit)
	attrIgnition      = "ignition"
	attrMotion        = "motion"
	attrApproximate   = "approximate"
	attrInvalidFix    = "invalidFix" // provenance of the invalid-fix policy
)

// equatorialRadius matches upstream DistanceCalculator.
const equatorialRadius = 6378137.0

// Distance returns the great-circle (haversine) distance in metres — port
// of upstream org.traccar.helper.DistanceCalculator.distance.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dLon := (lon2 - lon1) * rad
	dLat := (lat2 - lat1) * rad
	sLat, sLon := math.Sin(dLat/2), math.Sin(dLon/2)
	a := sLat*sLat + math.Cos(lat1*rad)*math.Cos(lat2*rad)*sLon*sLon
	return equatorialRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// accumulatorOptions configures odometer/engine-hour accumulation.
type accumulatorOptions struct {
	UseDeviceOdometer bool
	IgnitionHours     bool
	MotionThreshold   float64 // m/s
}

// accumulate computes distance, odometer, engine hours and motion for pos
// relative to prev (the previous position by fix time) — ports of upstream
// DistanceHandler, EngineHoursHandler and MotionHandler.
//
//   - distance: the device supplied "distance" attribute, otherwise the
//     haversine distance from prev (0 without prev)
//   - totalDistance: prev.TotalDistance + distance; with
//     tracking.useDeviceOdometer the device "odometer" attribute (metres)
//     replaces the computed odometer when present
//   - hours (ms): unless the device reports "hours", carried forward from
//     prev and increased by the device-time delta while ignition stayed on
//     (tracking.ignitionHours)
//   - motion: speed > events.motionSpeedThreshold unless reported
func accumulate(pos *contracts.Position, prev *contracts.Position, o accumulatorOptions) {
	if pos.Attributes == nil {
		pos.Attributes = map[string]any{}
	}
	dist := 0.0
	if d, ok := attrNumber(pos.Attributes, attrDistance); ok && d >= 0 {
		dist = d
	} else if prev != nil {
		dist = Distance(prev.Latitude, prev.Longitude, pos.Latitude, pos.Longitude)
	}
	total := dist
	if prev != nil {
		total += prev.TotalDistance
	}
	if o.UseDeviceOdometer {
		if odo, ok := attrNumber(pos.Attributes, attrOdometer); ok && odo > 0 {
			total = odo
		}
	}
	pos.Distance, pos.TotalDistance = round2(dist), round2(total)

	if _, ok := pos.Attributes[attrHours]; !ok && prev != nil {
		hours, _ := attrNumber(prev.Attributes, attrHours)
		if o.IgnitionHours && truthy(prev.Attributes[attrIgnition]) && truthy(pos.Attributes[attrIgnition]) {
			if d := pos.DeviceTime.Sub(prev.DeviceTime).Milliseconds(); d > 0 {
				hours += float64(d)
			}
		}
		if hours != 0 {
			pos.Attributes[attrHours] = hours
		}
	}

	if _, ok := pos.Attributes[attrMotion]; !ok {
		pos.Attributes[attrMotion] = pos.Speed > o.MotionThreshold
	}
}

// round2 keeps centimetre precision so accumulated floats stay stable.
func round2(v float64) float64 { return math.Round(v*100) / 100 }
