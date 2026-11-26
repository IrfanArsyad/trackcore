package geofences

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/core/httpx"
)

// Upstream fixtures: Traccar v6.17.0 src/test/java/org/traccar/geofence/
// GeofenceCircleTest, GeofencePolygonTest, GeofencePolylineTest
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0).
func TestUpstreamWKTRoundTrip(t *testing.T) {
	for _, wkt := range []string{
		"CIRCLE (55.75414 37.6204, 100)",
		"POLYGON ((55.75474 37.61823, 55.75513 37.61888, 55.7535 37.6222, 55.75315 37.62165))",
		"LINESTRING (55.75474 37.61823, 55.75513 37.61888, 55.7535 37.6222, 55.75315 37.62165)",
	} {
		s, err := ParseUpstreamWKT(wkt)
		if err != nil {
			t.Fatalf("%s: %v", wkt, err)
		}
		if got := s.FormatUpstreamWKT(); got != wkt {
			t.Fatalf("round trip:\n got %s\nwant %s", got, wkt)
		}
	}
	// lat-lon order is preserved: first number is latitude
	s, _ := ParseUpstreamWKT("CIRCLE (55.75414 37.6204, 100)")
	if s.Points[0].Lat != 55.75414 || s.Points[0].Lon != 37.6204 || s.Radius != 100 || s.Kind != KindCircle {
		t.Fatalf("circle decode: %+v", s)
	}
	if got := s.PostGISWKT(); got != "POINT(37.6204 55.75414)" {
		t.Fatalf("postgis order: %s", got)
	}
	// upstream accepts POLYGON(( without space and unclosed rings; PostGIS ring is closed
	p, err := ParseUpstreamWKT("POLYGON((-23.559204099194772 148.8653145299711, -23.6000443437826 148.85956016213583, -23.600411843430095 148.89462111436828))")
	if err != nil || p.Kind != KindPolygon || len(p.Points) != 3 {
		t.Fatalf("polygon: %+v %v", p, err)
	}
	ring := strings.Split(strings.TrimSuffix(strings.TrimPrefix(p.PostGISWKT(), "POLYGON(("), "))"), ",")
	if len(ring) != 4 || ring[0] != ring[3] || !strings.HasPrefix(ring[0], "148.8653145299711 ") {
		t.Fatalf("ring not closed / not lon-lat: %s", p.PostGISWKT())
	}
}

func TestJavaDoubleFormatting(t *testing.T) {
	cases := map[float64]string{55.0: "55.0", 37.6204: "37.6204", -0.6207: "-0.6207", 0: "0.0", 0.0005: "5.0E-4", 1.5e7: "1.5E7", 179.838: "179.838"}
	for v, want := range cases {
		if got := javaDouble(v); got != want {
			t.Fatalf("javaDouble(%v) = %s, want %s", v, got, want)
		}
	}
	s := Shape{Kind: KindCircle, Points: []LatLon{{1, 2}}, Radius: 25.25}
	if got := s.FormatUpstreamWKT(); got != "CIRCLE (1.0 2.0, 25.3)" {
		t.Fatalf("radius DecimalFormat(0.#): %s", got)
	}
}

func TestUpstreamWKTErrors(t *testing.T) {
	for _, wkt := range []string{
		"", "SQUARE (1 2, 3)", "CIRCLE (55.7 37.6)", "CIRCLE (55.7, 100)", "CIRCLE (a b, 100)", "CIRCLE (1 2, x)",
		"POLYGON ((1 2, 3 4))", "POLYGON ((1 2, 3 4, 5))", "POLYGON ((1 2, 3 4, 5 6)) junk", "POLYGON (())",
		"LINESTRING (1 2)", "POLYGON ((1 2, 3 4, 5 6), (7 8, 9 10, 11 12))",
	} {
		if _, err := ParseUpstreamWKT(wkt); err == nil {
			t.Fatalf("%q: expected error", wkt)
		}
	}
	big := "LINESTRING (" + strings.Repeat("1 2, ", MaxVertices+1) + "1 2)"
	if _, err := ParseUpstreamWKT(big); err == nil {
		t.Fatal("vertex limit not enforced")
	}
}

func TestGeoJSONParsing(t *testing.T) {
	s, err := ParseGeoJSON(json.RawMessage(`{"type":"Polygon","coordinates":[[[37.61823,55.75474],[37.61888,55.75513],[37.6222,55.7535],[37.61823,55.75474]]]}`))
	if err != nil || s.Kind != KindPolygon || s.Points[0] != (LatLon{55.75474, 37.61823}) {
		t.Fatalf("polygon: %+v %v", s, err)
	}
	s, err = ParseGeoJSON(json.RawMessage(`{"type":"Point","coordinates":[37.6204,55.75414]}`))
	if err != nil || s.Kind != KindCircle || s.Points[0].Lat != 55.75414 {
		t.Fatalf("point: %+v %v", s, err)
	}
	s, err = ParseGeoJSON(json.RawMessage(`{"type":"LineString","coordinates":[[60.59833,56.83777],[60.5968,56.83766,12]]}`))
	if err != nil || s.Kind != KindPolyline || len(s.Points) != 2 {
		t.Fatalf("line: %+v %v", s, err)
	}
	bad := map[string]string{
		"unclosed ring": `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1]]]}`,
		"short ring":    `{"type":"Polygon","coordinates":[[[0,0],[1,0],[0,0]]]}`,
		"holes":         `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]],[[0.1,0.1],[0.2,0.1],[0.2,0.2],[0.1,0.1]]]}`,
		"no rings":      `{"type":"Polygon","coordinates":[]}`,
		"bad type":      `{"type":"MultiPolygon","coordinates":[]}`,
		"bad position":  `{"type":"Point","coordinates":[1]}`,
		"not object":    `[1,2]`,
		"no coords":     `{"type":"Point"}`,
		"wrong nesting": `{"type":"LineString","coordinates":[1,2]}`,
	}
	for name, raw := range bad {
		if _, err := ParseGeoJSON(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
}

func TestShapeValidation(t *testing.T) {
	pt := []LatLon{{10, 10}}
	line := []LatLon{{0, 0}, {0.01, 0.01}}
	tri := []LatLon{{0, 0}, {0, 1}, {1, 1}}
	ok := []Shape{
		{Kind: KindCircle, Points: pt, Radius: 1},
		{Kind: KindCircle, Points: pt, Radius: MaxRadius},
		{Kind: KindPolygon, Points: tri},
		{Kind: KindPolyline, Points: line, Width: 25},
		{Kind: KindCorridor, Points: line, Width: MaxWidth},
	}
	for _, s := range ok {
		if err := s.Validate("geometry"); err != nil {
			t.Fatalf("%+v: %v", s, err)
		}
	}
	bad := map[string]Shape{
		"radius zero":    {Kind: KindCircle, Points: pt, Radius: 0},
		"radius big":     {Kind: KindCircle, Points: pt, Radius: MaxRadius + 1},
		"lat range":      {Kind: KindCircle, Points: []LatLon{{91, 0}}, Radius: 10},
		"lon range":      {Kind: KindCircle, Points: []LatLon{{0, 180.5}}, Radius: 10},
		"degenerate":     {Kind: KindPolygon, Points: []LatLon{{0, 0}, {0, 0}, {1, 1}}},
		"line one point": {Kind: KindPolyline, Points: []LatLon{{0, 0}}, Width: 10},
		"line same":      {Kind: KindPolyline, Points: []LatLon{{0, 0}, {0, 0}}, Width: 10},
		"width small":    {Kind: KindCorridor, Points: line, Width: 0.5},
		"width big":      {Kind: KindCorridor, Points: line, Width: MaxWidth + 1},
		"kind":           {Kind: "square", Points: pt},
	}
	for name, s := range bad {
		if err := s.Validate("geometry"); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
	many := make([]LatLon, MaxVertices+1)
	for i := range many {
		many[i] = LatLon{float64(i%80) / 10, float64(i) / 1000}
	}
	if err := (Shape{Kind: KindPolyline, Points: many, Width: 10}).Validate("geometry"); err == nil {
		t.Fatal("vertex limit not enforced")
	}
	if b := (Shape{Kind: KindCorridor, Width: 40}).BufferMeters(); b != 20 {
		t.Fatalf("corridor buffer: %v", b)
	}
	if b := (Shape{Kind: KindPolyline, Width: 40}).BufferMeters(); b != 40 {
		t.Fatalf("polyline buffer: %v", b)
	}
}

func raw(s string) Optional[json.RawMessage] {
	r := json.RawMessage(s)
	return Optional[json.RawMessage]{Set: true, Value: &r}
}

func TestBuildShapeMerging(t *testing.T) {
	in := Input{Area: Some("LINESTRING (1 2, 3 4)")}
	s, err := in.buildShape(nil)
	if err != nil || s.Kind != KindPolyline || s.Width != DefaultPolyline {
		t.Fatalf("polyline default width: %+v %v", s, err)
	}
	in = Input{Area: Some("LINESTRING (1 2, 3 4)"), Type: Some(KindCorridor), Width: Some(50.0)}
	s, err = in.buildShape(nil)
	if err != nil || s.Kind != KindCorridor || s.Width != 50 {
		t.Fatalf("corridor: %+v %v", s, err)
	}
	// radius-only update keeps the centre
	prev := Shape{Kind: KindCircle, Points: []LatLon{{1, 2}}, Radius: 100}
	s, err = (&Input{Radius: Some(250.0)}).buildShape(&prev)
	if err != nil || s.Radius != 250 || s.Points[0] != (LatLon{1, 2}) {
		t.Fatalf("radius update: %+v %v", s, err)
	}
	// redrawing a corridor line keeps corridor semantics and width
	prevC := Shape{Kind: KindCorridor, Points: []LatLon{{1, 2}, {3, 4}}, Width: 30}
	s, err = (&Input{Geometry: raw(`{"type":"LineString","coordinates":[[2,1],[5,6]]}`)}).buildShape(&prevC)
	if err != nil || s.Kind != KindCorridor || s.Width != 30 || s.Points[1] != (LatLon{6, 5}) {
		t.Fatalf("corridor redraw: %+v %v", s, err)
	}
	// circle geometry from GeoJSON needs a radius
	if _, err := (&Input{Geometry: raw(`{"type":"Point","coordinates":[2,1]}`)}).buildShape(nil); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing radius: %v", err)
	}
	for name, in := range map[string]Input{
		"type mismatch": {Area: Some("CIRCLE (1 2, 10)"), Type: Some(KindPolygon)},
		"both":          {Area: Some("CIRCLE (1 2, 10)"), Geometry: raw(`{"type":"Point","coordinates":[2,1]}`), Radius: Some(5.0)},
		"none":          {Name: Some("x")},
		"null geometry": {Geometry: Optional[json.RawMessage]{Set: true}},
	} {
		if _, err := in.buildShape(nil); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	// validation of scalar fields
	for name, in := range map[string]Input{
		"no name":     {Area: Some("CIRCLE (1 2, 10)")},
		"long name":   {Name: Some(strings.Repeat("x", 201)), Area: Some("CIRCLE (1 2, 10)")},
		"bad type":    {Name: Some("x"), Type: Some("square"), Area: Some("CIRCLE (1 2, 10)")},
		"speed":       {Name: Some("x"), SpeedLimit: Some(-1.0), Area: Some("CIRCLE (1 2, 10)")},
		"dwell":       {Name: Some("x"), Area: Some("CIRCLE (1 2, 10)"), Attributes: Some(map[string]any{"dwellSeconds": "ten"})},
		"no geometry": {Name: Some("x")},
		"attrs size":  {Name: Some("x"), Area: Some("CIRCLE (1 2, 10)"), Attributes: Some(map[string]any{"a": strings.Repeat("y", MaxAttributesBytes)})},
	} {
		if err := in.Validate(true); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
}
