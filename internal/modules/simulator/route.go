package simulator

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Route bounds.
const (
	MaxRouteFileBytes = 8 << 20
	MaxRoutePoints    = 100000
	earthRadiusM      = 6371008.8
)

// Point is a WGS84 coordinate.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Route is a closed polyline traversed in a loop. Distances are metres.
type Route struct {
	points []Point
	cum    []float64 // cumulative distance at points[i]
	total  float64
}

// ErrRoute reports an invalid route definition.
var ErrRoute = errors.New("simulator: invalid route")

// NewRoute validates points (>= 2 distinct, valid coordinates) and closes
// the loop (last -> first) so vehicles can drive indefinitely.
func NewRoute(points []Point) (*Route, error) {
	if len(points) < 2 {
		return nil, fmt.Errorf("%w: at least 2 points required", ErrRoute)
	}
	if len(points) > MaxRoutePoints {
		return nil, fmt.Errorf("%w: more than %d points", ErrRoute, MaxRoutePoints)
	}
	for i, p := range points {
		if math.IsNaN(p.Lat) || math.IsNaN(p.Lon) || p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
			return nil, fmt.Errorf("%w: point %d out of range (%v,%v)", ErrRoute, i, p.Lat, p.Lon)
		}
	}
	pts := append([]Point(nil), points...)
	if pts[0] != pts[len(pts)-1] {
		pts = append(pts, pts[0])
	}
	r := &Route{points: pts, cum: make([]float64, len(pts))}
	for i := 1; i < len(pts); i++ {
		r.cum[i] = r.cum[i-1] + Haversine(pts[i-1], pts[i])
	}
	r.total = r.cum[len(pts)-1]
	if r.total < 1 {
		return nil, fmt.Errorf("%w: route length below 1 m", ErrRoute)
	}
	return r, nil
}

// Length returns the loop length in metres.
func (r *Route) Length() float64 { return r.total }

// Points returns a copy of the closed polyline.
func (r *Route) Points() []Point { return append([]Point(nil), r.points...) }

// At returns the position and course (degrees) at distance d along the loop.
func (r *Route) At(d float64) (Point, float64) {
	d = math.Mod(d, r.total)
	if d < 0 {
		d += r.total
	}
	i := sort.SearchFloat64s(r.cum, d)
	if i == 0 {
		i = 1
	}
	if i >= len(r.points) {
		i = len(r.points) - 1
	}
	a, b := r.points[i-1], r.points[i]
	seg := r.cum[i] - r.cum[i-1]
	f := 0.0
	if seg > 0 {
		f = (d - r.cum[i-1]) / seg
	}
	p := Point{Lat: a.Lat + (b.Lat-a.Lat)*f, Lon: a.Lon + (b.Lon-a.Lon)*f}
	return p, Bearing(a, b)
}

// Haversine returns the great-circle distance in metres.
func Haversine(a, b Point) float64 {
	la1, la2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dla := la2 - la1
	dlo := (b.Lon - a.Lon) * math.Pi / 180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * earthRadiusM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// Bearing returns the initial course from a to b in degrees [0,360).
func Bearing(a, b Point) float64 {
	la1, la2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dlo := (b.Lon - a.Lon) * math.Pi / 180
	y := math.Sin(dlo) * math.Cos(la2)
	x := math.Cos(la1)*math.Sin(la2) - math.Sin(la1)*math.Cos(la2)*math.Cos(dlo)
	deg := math.Atan2(y, x) * 180 / math.Pi
	return math.Mod(deg+360, 360)
}

// TangerangSelatan is the centre of the built-in synthetic loop (BSD City,
// Serpong, Tangerang Selatan, Indonesia).
var TangerangSelatan = Point{Lat: -6.3005, Lon: 106.6528}

// SyntheticLoop returns a deterministic, slightly irregular closed loop of n
// points with the given radius (metres) around centre.
func SyntheticLoop(centre Point, radiusM float64, n int) *Route {
	if n < 8 {
		n = 8
	}
	if radiusM < 100 {
		radiusM = 100
	}
	pts := make([]Point, n)
	for i := 0; i < n; i++ {
		th := 2 * math.Pi * float64(i) / float64(n)
		// deterministic irregularity (+-15%) so courses and speeds vary
		rr := radiusM * (1 + 0.15*math.Sin(3*th) + 0.05*math.Cos(7*th))
		dLat := rr * math.Cos(th) / earthRadiusM * 180 / math.Pi
		dLon := rr * math.Sin(th) / (earthRadiusM * math.Cos(centre.Lat*math.Pi/180)) * 180 / math.Pi
		pts[i] = Point{Lat: centre.Lat + dLat, Lon: centre.Lon + dLon}
	}
	r, err := NewRoute(pts)
	if err != nil {
		panic(err) // unreachable for valid centres
	}
	return r
}

// LoadRoute reads a GeoJSON (LineString, MultiLineString, Feature,
// FeatureCollection) or CSV ("lat,lon" rows, optional header, '#' comments)
// route file, bounded to MaxRouteFileBytes.
func LoadRoute(path string) (*Route, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxRouteFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxRouteFileBytes {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", ErrRoute, MaxRouteFileBytes)
	}
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return ParseGeoJSON(trimmed)
	}
	return ParseCSV(bytes.NewReader(b))
}

type geoJSON struct {
	Type        string            `json:"type"`
	Coordinates json.RawMessage   `json:"coordinates"`
	Geometry    *geoJSON          `json:"geometry"`
	Features    []json.RawMessage `json:"features"`
}

// ParseGeoJSON extracts the first LineString of a GeoJSON document.
func ParseGeoJSON(b []byte) (*Route, error) {
	var g geoJSON
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRoute, err)
	}
	pts, err := geoPoints(&g, 0)
	if err != nil {
		return nil, err
	}
	return NewRoute(pts)
}

func geoPoints(g *geoJSON, depth int) ([]Point, error) {
	if depth > 4 {
		return nil, fmt.Errorf("%w: nesting too deep", ErrRoute)
	}
	switch g.Type {
	case "LineString":
		var c [][]float64
		if err := json.Unmarshal(g.Coordinates, &c); err != nil {
			return nil, fmt.Errorf("%w: coordinates: %v", ErrRoute, err)
		}
		return coords(c)
	case "MultiLineString":
		var c [][][]float64
		if err := json.Unmarshal(g.Coordinates, &c); err != nil || len(c) == 0 {
			return nil, fmt.Errorf("%w: coordinates", ErrRoute)
		}
		return coords(c[0])
	case "Feature":
		if g.Geometry == nil {
			return nil, fmt.Errorf("%w: feature without geometry", ErrRoute)
		}
		return geoPoints(g.Geometry, depth+1)
	case "FeatureCollection":
		for _, raw := range g.Features {
			var f geoJSON
			if json.Unmarshal(raw, &f) != nil {
				continue
			}
			if pts, err := geoPoints(&f, depth+1); err == nil {
				return pts, nil
			}
		}
		return nil, fmt.Errorf("%w: no LineString feature", ErrRoute)
	}
	return nil, fmt.Errorf("%w: unsupported GeoJSON type %q", ErrRoute, g.Type)
}

func coords(c [][]float64) ([]Point, error) {
	pts := make([]Point, 0, len(c))
	for i, xy := range c {
		if len(xy) < 2 {
			return nil, fmt.Errorf("%w: position %d needs [lon,lat]", ErrRoute, i)
		}
		pts = append(pts, Point{Lat: xy[1], Lon: xy[0]})
	}
	return pts, nil
}

// ParseCSV reads "lat,lon" rows.
func ParseCSV(r io.Reader) (*Route, error) {
	sc := bufio.NewScanner(io.LimitReader(r, MaxRouteFileBytes))
	sc.Buffer(make([]byte, 4096), 64<<10)
	var pts []Point
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		if len(parts) < 2 {
			return nil, fmt.Errorf("%w: line %d: expected lat,lon", ErrRoute, line)
		}
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil {
			if len(pts) == 0 && line == 1 {
				continue // header row
			}
			return nil, fmt.Errorf("%w: line %d: invalid number", ErrRoute, line)
		}
		pts = append(pts, Point{Lat: lat, Lon: lon})
		if len(pts) > MaxRoutePoints {
			return nil, fmt.Errorf("%w: more than %d points", ErrRoute, MaxRoutePoints)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRoute, err)
	}
	return NewRoute(pts)
}
