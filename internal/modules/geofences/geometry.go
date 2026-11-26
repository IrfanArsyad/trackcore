package geofences

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Geofence shape kinds.
const (
	KindCircle   = "circle"
	KindPolygon  = "polygon"
	KindPolyline = "polyline"
	KindCorridor = "corridor"
)

// Geometry limits (TC-10-002).
const (
	MaxVertices     = 10000
	MinRadius       = 1.0
	MaxRadius       = 100000.0
	MinWidth        = 1.0
	MaxWidth        = 10000.0
	DefaultPolyline = 25.0 // upstream Geofence "polylineDistance" default (metres)
	maxWKTBytes     = 512 << 10
)

// LatLon is one vertex (degrees, WGS84).
type LatLon struct {
	Lat float64
	Lon float64
}

// Shape is the validated, storage-independent geofence geometry.
// Points holds the circle centre (one point), the polygon exterior ring or
// the line vertices in input order. Polygon rings may be stored unclosed
// (upstream WKT allows it); PostGISWKT closes them.
type Shape struct {
	Kind   string
	Points []LatLon
	Radius float64 // circle
	Width  float64 // polyline: distance from line; corridor: total width
}

// GeometryError is a client-facing geometry validation problem.
type GeometryError struct {
	Field   string
	Message string
}

func (e *GeometryError) Error() string { return e.Field + ": " + e.Message }

func gerr(field, format string, args ...any) error {
	return &GeometryError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// BufferMeters is the containment distance from the stored geometry.
func (s Shape) BufferMeters() float64 {
	switch s.Kind {
	case KindCircle:
		return s.Radius
	case KindPolyline:
		return s.Width
	case KindCorridor:
		return s.Width / 2
	}
	return 0
}

// Validate checks coordinate bounds, vertex counts, ring closure and
// radius/width limits. Planar validity (self-intersection) is checked by
// PostGIS ST_IsValid on save.
func (s Shape) Validate(field string) error {
	if len(s.Points) > MaxVertices {
		return gerr(field, "too many vertices (%d > %d)", len(s.Points), MaxVertices)
	}
	for i, p := range s.Points {
		if math.IsNaN(p.Lat) || math.IsInf(p.Lat, 0) || p.Lat < -90 || p.Lat > 90 {
			return gerr(field, "vertex %d: latitude %v out of range [-90, 90]", i, p.Lat)
		}
		if math.IsNaN(p.Lon) || math.IsInf(p.Lon, 0) || p.Lon < -180 || p.Lon > 180 {
			return gerr(field, "vertex %d: longitude %v out of range [-180, 180]", i, p.Lon)
		}
	}
	switch s.Kind {
	case KindCircle:
		if len(s.Points) != 1 {
			return gerr(field, "circle requires exactly one centre point")
		}
		if math.IsNaN(s.Radius) || s.Radius < MinRadius || s.Radius > MaxRadius {
			return gerr("radius", "must be between %g and %g metres", MinRadius, MaxRadius)
		}
	case KindPolygon:
		ring := closeRing(s.Points)
		if len(ring) < 4 {
			return gerr(field, "polygon requires at least 3 distinct vertices")
		}
		if distinct(ring) < 3 {
			return gerr(field, "polygon requires at least 3 distinct vertices")
		}
	case KindPolyline, KindCorridor:
		if len(s.Points) < 2 {
			return gerr(field, "line requires at least 2 vertices")
		}
		if distinct(s.Points) < 2 {
			return gerr(field, "line requires at least 2 distinct vertices")
		}
		if math.IsNaN(s.Width) || s.Width < MinWidth || s.Width > MaxWidth {
			return gerr("width", "must be between %g and %g metres", MinWidth, MaxWidth)
		}
	default:
		return gerr("type", "must be circle, polygon, polyline or corridor")
	}
	return nil
}

func distinct(ps []LatLon) int {
	seen := map[LatLon]bool{}
	for _, p := range ps {
		seen[p] = true
	}
	return len(seen)
}

func closeRing(ps []LatLon) []LatLon {
	if len(ps) == 0 || ps[0] == ps[len(ps)-1] {
		return ps
	}
	out := append(append([]LatLon{}, ps...), ps[0])
	return out
}

// PostGISWKT renders standard OGC WKT (lon lat order, closed rings).
func (s Shape) PostGISWKT() string {
	var b strings.Builder
	coord := func(p LatLon) {
		b.WriteString(strconv.FormatFloat(p.Lon, 'f', -1, 64))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatFloat(p.Lat, 'f', -1, 64))
	}
	list := func(ps []LatLon) {
		for i, p := range ps {
			if i > 0 {
				b.WriteByte(',')
			}
			coord(p)
		}
	}
	switch s.Kind {
	case KindCircle:
		b.WriteString("POINT(")
		coord(s.Points[0])
		b.WriteString(")")
	case KindPolygon:
		b.WriteString("POLYGON((")
		list(closeRing(s.Points))
		b.WriteString("))")
	default:
		b.WriteString("LINESTRING(")
		list(s.Points)
		b.WriteString(")")
	}
	return b.String()
}

// ---------------------------------------------------------------- upstream WKT

// FormatUpstreamWKT renders the upstream Traccar `area` format (lat lon order).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.geofence.GeofenceCircle#toWkt,
// GeofencePolygon#toWkt and GeofencePolyline#toWkt @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Coordinates use Java Double.toString formatting, the radius DecimalFormat("0.#").
func (s Shape) FormatUpstreamWKT() string {
	var b strings.Builder
	list := func(ps []LatLon) {
		for i, p := range ps {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(javaDouble(p.Lat))
			b.WriteByte(' ')
			b.WriteString(javaDouble(p.Lon))
		}
	}
	switch s.Kind {
	case KindCircle:
		b.WriteString("CIRCLE (")
		list(s.Points[:1])
		b.WriteString(", ")
		b.WriteString(strconv.FormatFloat(math.Round(s.Radius*10)/10, 'f', -1, 64))
		b.WriteString(")")
	case KindPolygon:
		b.WriteString("POLYGON ((")
		list(s.Points)
		b.WriteString("))")
	default:
		b.WriteString("LINESTRING (")
		list(s.Points)
		b.WriteString(")")
	}
	return b.String()
}

// javaDouble mimics java.lang.Double.toString for finite values.
func javaDouble(v float64) string {
	a := math.Abs(v)
	if v != 0 && (a < 1e-3 || a >= 1e7) {
		s := strconv.FormatFloat(v, 'E', -1, 64) // e.g. 1E-04, 1.5E+07
		mant, exp, _ := strings.Cut(s, "E")
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		neg := strings.HasPrefix(exp, "-")
		exp = strings.TrimLeft(strings.TrimLeft(exp, "+-"), "0")
		if exp == "" {
			exp = "0"
		}
		if neg {
			exp = "-" + exp
		}
		return mant + "E" + exp
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// ParseUpstreamWKT parses the upstream Traccar `area` format:
// `CIRCLE (lat lon, radius)`, `POLYGON ((lat lon, lat lon, ...))` and
// `LINESTRING (lat lon, ...)` (note: latitude first). Unclosed polygon rings
// are accepted (upstream semantics) and closed for PostGIS.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.geofence.GeofenceCircle#fromWkt,
// GeofencePolygon#fromWkt, GeofencePolyline#fromWkt @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: whitespace is tolerated more liberally (tabs, repeated spaces).
func ParseUpstreamWKT(wkt string) (Shape, error) {
	wkt = strings.TrimSpace(wkt)
	if len(wkt) > maxWKTBytes {
		return Shape{}, gerr("area", "too large")
	}
	upper := strings.ToUpper(wkt)
	switch {
	case strings.HasPrefix(upper, "CIRCLE"):
		content, err := between(wkt, "(", ")")
		if err != nil {
			return Shape{}, err
		}
		parts := strings.Split(content, ",")
		if len(parts) != 2 {
			return Shape{}, gerr("area", "circle must be CIRCLE (lat lon, radius)")
		}
		p, err := parsePair(parts[0])
		if err != nil {
			return Shape{}, err
		}
		r, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil {
			return Shape{}, gerr("area", "%q is not a number", strings.TrimSpace(parts[1]))
		}
		return Shape{Kind: KindCircle, Points: []LatLon{p}, Radius: r}, nil
	case strings.HasPrefix(upper, "POLYGON"):
		content, err := between(wkt, "((", "))")
		if err != nil {
			return Shape{}, err
		}
		pts, err := parseList(content, 3)
		if err != nil {
			return Shape{}, err
		}
		return Shape{Kind: KindPolygon, Points: pts}, nil
	case strings.HasPrefix(upper, "LINESTRING"):
		content, err := between(wkt, "(", ")")
		if err != nil {
			return Shape{}, err
		}
		pts, err := parseList(content, 2)
		if err != nil {
			return Shape{}, err
		}
		return Shape{Kind: KindPolyline, Points: pts}, nil
	}
	return Shape{}, gerr("area", "unknown geometry type (expected CIRCLE, POLYGON or LINESTRING)")
}

func between(s, open, close string) (string, error) {
	i := strings.Index(s, open)
	j := strings.LastIndex(s, close)
	if i < 0 || j < 0 || j < i+len(open) {
		return "", gerr("area", "malformed WKT")
	}
	if strings.TrimSpace(s[j+len(close):]) != "" {
		return "", gerr("area", "unexpected trailing content")
	}
	c := strings.TrimSpace(s[i+len(open) : j])
	if c == "" {
		return "", gerr("area", "no content")
	}
	if strings.ContainsAny(c, "()") {
		return "", gerr("area", "nested rings are not supported")
	}
	return c, nil
}

func parseList(content string, min int) ([]LatLon, error) {
	parts := strings.Split(content, ",")
	if len(parts) < min {
		return nil, gerr("area", "at least %d coordinates required", min)
	}
	if len(parts) > MaxVertices+1 {
		return nil, gerr("area", "too many vertices (> %d)", MaxVertices)
	}
	out := make([]LatLon, 0, len(parts))
	for _, p := range parts {
		ll, err := parsePair(p)
		if err != nil {
			return nil, err
		}
		out = append(out, ll)
	}
	return out, nil
}

func parsePair(s string) (LatLon, error) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return LatLon{}, gerr("area", "expected two coordinates in %q", strings.TrimSpace(s))
	}
	lat, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return LatLon{}, gerr("area", "%q is not a number", f[0])
	}
	lon, err := strconv.ParseFloat(f[1], 64)
	if err != nil {
		return LatLon{}, gerr("area", "%q is not a number", f[1])
	}
	return LatLon{Lat: lat, Lon: lon}, nil
}

// ---------------------------------------------------------------- GeoJSON

type geoJSON struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// ParseGeoJSON parses an RFC 7946 geometry: Point (circle centre), Polygon
// (single exterior ring, must be closed) or LineString.
func ParseGeoJSON(raw json.RawMessage) (Shape, error) {
	if len(raw) > maxWKTBytes*2 {
		return Shape{}, gerr("geometry", "too large")
	}
	var g geoJSON
	if err := json.Unmarshal(raw, &g); err != nil {
		return Shape{}, gerr("geometry", "must be a GeoJSON geometry object")
	}
	if len(g.Coordinates) == 0 {
		return Shape{}, gerr("geometry", "coordinates required")
	}
	switch g.Type {
	case "Point":
		var c []float64
		if err := json.Unmarshal(g.Coordinates, &c); err != nil {
			return Shape{}, gerr("geometry", "Point coordinates must be [lon, lat]")
		}
		p, err := position(c)
		if err != nil {
			return Shape{}, err
		}
		return Shape{Kind: KindCircle, Points: []LatLon{p}}, nil
	case "Polygon":
		var rings [][][]float64
		if err := json.Unmarshal(g.Coordinates, &rings); err != nil {
			return Shape{}, gerr("geometry", "Polygon coordinates must be [[[lon, lat], ...]]")
		}
		if len(rings) == 0 {
			return Shape{}, gerr("geometry", "polygon requires an exterior ring")
		}
		if len(rings) > 1 {
			return Shape{}, gerr("geometry", "polygon holes are not supported (upstream compatibility)")
		}
		pts, err := positions(rings[0])
		if err != nil {
			return Shape{}, err
		}
		if len(pts) < 4 {
			return Shape{}, gerr("geometry", "polygon ring requires at least 4 positions")
		}
		if pts[0] != pts[len(pts)-1] {
			return Shape{}, gerr("geometry", "polygon ring must be closed (first and last positions equal)")
		}
		return Shape{Kind: KindPolygon, Points: pts}, nil
	case "LineString":
		var line [][]float64
		if err := json.Unmarshal(g.Coordinates, &line); err != nil {
			return Shape{}, gerr("geometry", "LineString coordinates must be [[lon, lat], ...]")
		}
		pts, err := positions(line)
		if err != nil {
			return Shape{}, err
		}
		return Shape{Kind: KindPolyline, Points: pts}, nil
	}
	return Shape{}, gerr("geometry", "unsupported type %q (Point, Polygon, LineString)", g.Type)
}

func positions(cs [][]float64) ([]LatLon, error) {
	if len(cs) > MaxVertices+1 {
		return nil, gerr("geometry", "too many vertices (> %d)", MaxVertices)
	}
	out := make([]LatLon, 0, len(cs))
	for _, c := range cs {
		p, err := position(c)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func position(c []float64) (LatLon, error) {
	if len(c) < 2 || len(c) > 3 {
		return LatLon{}, gerr("geometry", "position must be [lon, lat] or [lon, lat, alt]")
	}
	return LatLon{Lat: c[1], Lon: c[0]}, nil
}

// errNoGeometry signals that neither geometry nor area was supplied.
var errNoGeometry = errors.New("geometry or area required")
