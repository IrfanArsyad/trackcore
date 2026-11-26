package history

import (
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Point is one route point. Index in Route.Points is the timeline index.
type Point struct {
	ID      int64     `json:"id"`
	T       time.Time `json:"t"`
	Lat     float64   `json:"lat"`
	Lon     float64   `json:"lon"`
	Speed   float64   `json:"speed"`  // m/s
	Course  float64   `json:"course"` // degrees
	Stop    bool      `json:"stop,omitempty"`
	Event   string    `json:"event,omitempty"` // type of the first event at this point
	Matched bool      `json:"matched,omitempty"`
}

// Segment is a run of consecutive points in one speed band.
type Segment struct {
	FromIndex int    `json:"fromIndex"`
	ToIndex   int    `json:"toIndex"`
	SpeedBand string `json:"speedBand"`
	Band      int    `json:"band"`
}

// Band describes one speed band (km/h bounds, display convention).
type Band struct {
	Index  int      `json:"index"`
	Label  string   `json:"label"`
	MinKmh float64  `json:"minKmh"`
	MaxKmh *float64 `json:"maxKmh,omitempty"`
	MinMps float64  `json:"minMps"`
	MaxMps *float64 `json:"maxMps,omitempty"`
}

// StopMarker marks a parking/idle period on the route.
type StopMarker struct {
	StartTime  time.Time `json:"startTime"`
	EndTime    time.Time `json:"endTime"`
	Duration   int64     `json:"duration"` // seconds
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	PositionID int64     `json:"positionId,omitempty"`
	PointIndex int       `json:"pointIndex"` // -1 when outside the returned points
	Address    *string   `json:"address,omitempty"`
	Source     string    `json:"source"` // trips|detected
}

// EventMarker marks a domain event on the route.
type EventMarker struct {
	ID         uuid.UUID      `json:"id"`
	Type       string         `json:"type"`
	EventTime  time.Time      `json:"eventTime"`
	PositionID *int64         `json:"positionId,omitempty"`
	PointIndex int            `json:"pointIndex"` // -1 when not on a returned point
	Latitude   *float64       `json:"latitude,omitempty"`
	Longitude  *float64       `json:"longitude,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// Stats summarise the (unsimplified) page of positions.
type Stats struct {
	Distance         float64 `json:"distance"` // metres
	Duration         int64   `json:"duration"` // seconds
	MaxSpeed         float64 `json:"maxSpeed"`
	AverageSpeed     float64 `json:"averageSpeed"`
	MovingAverage    float64 `json:"movingAverageSpeed"`
	Points           int     `json:"points"`
	SimplifiedPoints int     `json:"simplifiedPoints"`
	// Partial is true when more pages follow (stats cover this page only).
	Partial bool `json:"partial"`
}

// Timeline supports play/pause/seek/rate in the UI (TC-08-003): points are
// strictly time ordered; SeekIndex answers ?seek= (last point at or before
// the time, -1 before the first point).
type Timeline struct {
	Start     *time.Time `json:"start,omitempty"`
	End       *time.Time `json:"end,omitempty"`
	Duration  int64      `json:"duration"` // seconds
	SeekIndex *int       `json:"seekIndex,omitempty"`
}

// Route is GET /history/route.
type Route struct {
	DeviceID   uuid.UUID     `json:"deviceId"`
	From       time.Time     `json:"from"`
	To         time.Time     `json:"to"`
	Points     []Point       `json:"points"`
	Segments   []Segment     `json:"segments"`
	Bands      []Band        `json:"bands"`
	Stops      []StopMarker  `json:"stops"`
	Events     []EventMarker `json:"events"`
	Stats      Stats         `json:"stats"`
	Timeline   Timeline      `json:"timeline"`
	Simplified bool          `json:"simplified"`
	Tolerance  float64       `json:"tolerance,omitempty"`
	Matched    string        `json:"matched,omitempty"` // provenance, e.g. "osrm"
	MatchError string        `json:"matchError,omitempty"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// ---------------------------------------------------------------- speed bands (TC-08-002)

// DefaultBands are the km/h thresholds <20, 20–60, 60–90, >90.
var DefaultBands = []float64{20, 60, 90}

func fmtKmh(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// buildBands converts ascending km/h thresholds into band descriptors.
func buildBands(thresholds []float64) []Band {
	out := make([]Band, 0, len(thresholds)+1)
	lo := 0.0
	for i, th := range thresholds {
		hi, hiMps := th, th/3.6
		out = append(out, Band{Index: i, Label: fmtKmh(lo) + "-" + fmtKmh(th), MinKmh: lo, MaxKmh: &hi, MinMps: lo / 3.6, MaxMps: &hiMps})
		lo = th
	}
	out = append(out, Band{Index: len(thresholds), Label: fmtKmh(lo) + "+", MinKmh: lo, MinMps: lo / 3.6})
	return out
}

// bandOf returns the band index for a speed in m/s.
func bandOf(speedMps float64, thresholds []float64) int {
	kmh := speedMps * 3.6
	return sort.Search(len(thresholds), func(i int) bool { return kmh < thresholds[i] })
}

// segments groups consecutive edges with the same band. The band of the
// edge i→i+1 uses the mean speed of both points.
func segments(pts []Point, thresholds []float64, bands []Band) []Segment {
	out := []Segment{}
	if len(pts) < 2 {
		return out
	}
	for i := 0; i+1 < len(pts); i++ {
		b := bandOf((pts[i].Speed+pts[i+1].Speed)/2, thresholds)
		if n := len(out); n > 0 && out[n-1].Band == b && out[n-1].ToIndex == i {
			out[n-1].ToIndex = i + 1
			continue
		}
		out = append(out, Segment{FromIndex: i, ToIndex: i + 1, Band: b, SpeedBand: bands[b].Label})
	}
	return out
}

// ---------------------------------------------------------------- geometry

const earthRadius = 6378137.0 // matches positions.Distance (upstream DistanceCalculator)

func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	s1, s2 := math.Sin(dLat/2), math.Sin(dLon/2)
	a := s1*s1 + math.Cos(lat1*rad)*math.Cos(lat2*rad)*s2*s2
	return earthRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// ---------------------------------------------------------------- simplification (TC-08-006)

// simplify returns the indices kept by Douglas–Peucker with tolerance
// (metres). Indices in keep (first, last, stops, event points) are always
// preserved: the polyline is split at them and every piece is simplified
// independently, so preserved points are never removed and the shape
// between them stays within tolerance. Coordinates are projected locally
// (equirectangular around the route's mean latitude), adequate for the
// metre-scale tolerances used for display.
func simplify(pts []Point, tolerance float64, keep map[int]bool) []int {
	n := len(pts)
	if n <= 2 || tolerance <= 0 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	meanLat := 0.0
	for _, p := range pts {
		meanLat += p.Lat
	}
	meanLat /= float64(n)
	kx := math.Cos(meanLat*math.Pi/180) * earthRadius * math.Pi / 180
	ky := earthRadius * math.Pi / 180
	xs, ys := make([]float64, n), make([]float64, n)
	for i, p := range pts {
		xs[i], ys[i] = p.Lon*kx, p.Lat*ky
	}
	marked := make([]bool, n)
	marked[0], marked[n-1] = true, true
	anchors := []int{0}
	for i := 1; i < n-1; i++ {
		if keep[i] {
			marked[i] = true
			anchors = append(anchors, i)
		}
	}
	anchors = append(anchors, n-1)
	type span struct{ a, b int }
	var stack []span
	for i := 0; i+1 < len(anchors); i++ {
		stack = append(stack, span{anchors[i], anchors[i+1]})
	}
	for len(stack) > 0 {
		sp := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if sp.b-sp.a < 2 {
			continue
		}
		maxD, idx := -1.0, -1
		for i := sp.a + 1; i < sp.b; i++ {
			if d := segDist(xs[i], ys[i], xs[sp.a], ys[sp.a], xs[sp.b], ys[sp.b]); d > maxD {
				maxD, idx = d, i
			}
		}
		if maxD > tolerance {
			marked[idx] = true
			stack = append(stack, span{sp.a, idx}, span{idx, sp.b})
		}
	}
	out := make([]int, 0, n)
	for i, m := range marked {
		if m {
			out = append(out, i)
		}
	}
	return out
}

// segDist is the distance from (px,py) to the segment (ax,ay)-(bx,by).
func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// ---------------------------------------------------------------- stops (TC-08-004)

// detectStops finds periods where the device stayed below the speed
// threshold for at least minDuration (fallback when no trips module is
// available). The marker is placed at the first stationary point.
func detectStops(ps []contracts.Position, threshold float64, minDuration time.Duration) []StopMarker {
	var out []StopMarker
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		d := ps[end].FixTime.Sub(ps[start].FixTime)
		if d >= minDuration && end > start {
			p := ps[start]
			out = append(out, StopMarker{StartTime: p.FixTime, EndTime: ps[end].FixTime, Duration: int64(d.Seconds()),
				Latitude: p.Latitude, Longitude: p.Longitude, PositionID: p.ID, PointIndex: start, Address: p.Address, Source: "detected"})
		}
		start = -1
	}
	for i, p := range ps {
		if p.Speed <= threshold {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			flush(i) // stop ends when movement resumes
		}
	}
	if start >= 0 {
		flush(len(ps) - 1)
	}
	return out
}

// nearestIndex returns the index of the point closest in time to t.
func nearestIndex(pts []Point, t time.Time) int {
	if len(pts) == 0 {
		return -1
	}
	i := sort.Search(len(pts), func(i int) bool { return !pts[i].T.Before(t) })
	switch {
	case i == 0:
		return 0
	case i == len(pts):
		return len(pts) - 1
	}
	if t.Sub(pts[i-1].T) <= pts[i].T.Sub(t) {
		return i - 1
	}
	return i
}

// seekIndex returns the last index with T <= t (-1 before the first point).
func seekIndex(pts []Point, t time.Time) int {
	return sort.Search(len(pts), func(i int) bool { return pts[i].T.After(t) }) - 1
}

// computeStats summarises raw positions.
func computeStats(ps []contracts.Position, movingThreshold float64) Stats {
	st := Stats{Points: len(ps)}
	if len(ps) == 0 {
		return st
	}
	var sum, movingSum float64
	moving := 0
	for i, p := range ps {
		if i > 0 {
			st.Distance += haversine(ps[i-1].Latitude, ps[i-1].Longitude, p.Latitude, p.Longitude)
		}
		st.MaxSpeed = math.Max(st.MaxSpeed, p.Speed)
		sum += p.Speed
		if p.Speed > movingThreshold {
			movingSum += p.Speed
			moving++
		}
	}
	st.Distance = math.Round(st.Distance*100) / 100
	st.Duration = int64(ps[len(ps)-1].FixTime.Sub(ps[0].FixTime).Seconds())
	st.AverageSpeed = sum / float64(len(ps))
	if moving > 0 {
		st.MovingAverage = movingSum / float64(moving)
	}
	return st
}
