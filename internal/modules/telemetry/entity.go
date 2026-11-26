package telemetry

import (
	"math"
	"time"

	"github.com/google/uuid"
)

// Calibration methods.
const (
	MethodLinear = "linear"
	MethodTable  = "table"
)

// Calibration limits.
const (
	MinTablePoints = 2
	MaxTablePoints = 256
	maxKeyLength   = 64
)

// Point is one lookup-table entry (x = raw sensor value, y = calibrated value).
type Point [2]float64

// Calibration converts a raw numeric attribute (SourceKey) into a calibrated
// attribute (TargetKey), e.g. adc1 voltage → fuel litres via a tank table.
type Calibration struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"-"`
	DeviceID    uuid.UUID `json:"deviceId"`
	SourceKey   string    `json:"sourceKey"`
	TargetKey   string    `json:"targetKey"`
	Method      string    `json:"method"`
	Factor      float64   `json:"factor"`
	Offset      float64   `json:"offset"`
	Points      []Point   `json:"points"`
	Clamp       bool      `json:"clamp"`
	Unit        string    `json:"unit"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Apply returns the calibrated value of x. ok=false when the result is not
// a finite number (bad configuration) so callers skip the target.
func (c *Calibration) Apply(x float64) (float64, bool) {
	var y float64
	switch c.Method {
	case MethodLinear:
		y = x*c.Factor + c.Offset
	case MethodTable:
		var ok bool
		if y, ok = Interpolate(c.Points, x, c.Clamp); !ok {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(y) || math.IsInf(y, 0) {
		return 0, false
	}
	return y, true
}

// Interpolate evaluates a piecewise-linear lookup table with strictly
// increasing x. Outside the table the value is clamped to the edge y
// (clamp=true) or linearly extrapolated from the edge segment.
func Interpolate(points []Point, x float64, clamp bool) (float64, bool) {
	n := len(points)
	if n < MinTablePoints || math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, false
	}
	seg := func(a, b Point) float64 {
		if b[0] == a[0] {
			return a[1]
		}
		return a[1] + (x-a[0])*(b[1]-a[1])/(b[0]-a[0])
	}
	if x <= points[0][0] {
		if clamp || x == points[0][0] {
			return points[0][1], true
		}
		return seg(points[0], points[1]), true
	}
	if x >= points[n-1][0] {
		if clamp || x == points[n-1][0] {
			return points[n-1][1], true
		}
		return seg(points[n-2], points[n-1]), true
	}
	// binary search for the segment containing x
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if points[mid][0] <= x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return seg(points[lo], points[hi]), true
}
