package geofences

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// Optional distinguishes "absent" from "null" in partial updates.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON marks the field present; JSON null yields Value == nil.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// Some returns a present Optional.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

// Input is used for create (geometry required) and update (present fields
// only). A full geometry replacement is a PUT with `geometry` or `area`.
type Input struct {
	Name        Optional[string]          `json:"name"`
	Description Optional[string]          `json:"description"`
	Type        Optional[string]          `json:"type"`
	Geometry    Optional[json.RawMessage] `json:"geometry"`
	Area        Optional[string]          `json:"area"`
	Radius      Optional[float64]         `json:"radius"`
	Width       Optional[float64]         `json:"width"`
	CalendarID  Optional[uuid.UUID]       `json:"calendarId"`
	SpeedLimit  Optional[float64]         `json:"speedLimit"`
	Attributes  Optional[map[string]any]  `json:"attributes"`
}

// MaxAttributesBytes bounds custom attribute payloads.
const MaxAttributesBytes = 64 << 10

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func (in *Input) touchesGeometry() bool {
	return in.Type.Set || in.Geometry.Set || in.Area.Set || in.Radius.Set || in.Width.Set
}

// Validate checks scalar fields; geometry is validated by buildShape.
func (in *Input) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "", "name", "required")
		v.Check(utf8.RuneCountInString(n) <= 200, "name", "at most 200 characters")
	}
	v.Check(utf8.RuneCountInString(str(in.Description)) <= 2000, "description", "at most 2000 characters")
	if in.Type.Set && in.Type.Value != nil {
		switch *in.Type.Value {
		case KindCircle, KindPolygon, KindPolyline, KindCorridor:
		default:
			v.Add("type", "must be circle, polygon, polyline or corridor")
		}
	}
	if in.SpeedLimit.Set && in.SpeedLimit.Value != nil {
		sl := *in.SpeedLimit.Value
		v.Check(!math.IsNaN(sl) && sl > 0 && sl <= 1000, "speedLimit", "must be > 0 and <= 1000 m/s")
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
		if d, ok := (*in.Attributes.Value)["dwellSeconds"]; ok {
			f, isNum := d.(float64)
			v.Check(isNum && f >= 0 && f <= 30*24*3600, "attributes.dwellSeconds", "must be a number of seconds between 0 and 2592000")
		}
	}
	if create && !in.Geometry.Set && !in.Area.Set {
		v.Add("geometry", "geometry (GeoJSON) or area (WKT) required")
	}
	return v.Err()
}

// buildShape merges the geometry-related input fields onto prev (nil on
// create) and validates the result.
func (in *Input) buildShape(prev *Shape) (Shape, error) {
	var s Shape
	if prev != nil {
		s = *prev
		s.Points = append([]LatLon(nil), prev.Points...)
	}
	parsed := false
	switch {
	case in.Geometry.Set && in.Geometry.Value != nil && in.Area.Set && in.Area.Value != nil && strings.TrimSpace(*in.Area.Value) != "":
		return Shape{}, httpx.Invalid("geometry", "provide either geometry or area, not both")
	case in.Geometry.Set && in.Geometry.Value != nil:
		g, err := ParseGeoJSON(*in.Geometry.Value)
		if err != nil {
			return Shape{}, asInvalid(err)
		}
		s.Kind, s.Points, parsed = g.Kind, g.Points, true
	case in.Area.Set && in.Area.Value != nil:
		g, err := ParseUpstreamWKT(*in.Area.Value)
		if err != nil {
			return Shape{}, asInvalid(err)
		}
		s.Kind, s.Points, parsed = g.Kind, g.Points, true
		if g.Kind == KindCircle && !(in.Radius.Set && in.Radius.Value != nil) {
			s.Radius = g.Radius
		}
	case in.Geometry.Set || in.Area.Set:
		return Shape{}, httpx.Invalid("geometry", "must not be null")
	}
	if prev == nil && !parsed {
		return Shape{}, httpx.Invalid("geometry", errNoGeometry.Error())
	}
	if in.Type.Set && in.Type.Value != nil {
		t := *in.Type.Value
		switch {
		case t == KindCorridor && (s.Kind == KindPolyline || s.Kind == KindCorridor):
			s.Kind = KindCorridor
		case t == KindPolyline && (s.Kind == KindPolyline || s.Kind == KindCorridor):
			s.Kind = KindPolyline
		case t != s.Kind:
			return Shape{}, httpx.Invalid("type", "type "+t+" does not match the supplied geometry ("+s.Kind+")")
		}
	} else if parsed && prev != nil && prev.Kind == KindCorridor && s.Kind == KindPolyline {
		s.Kind = KindCorridor // keep corridor semantics when only the line is redrawn
	}
	if in.Radius.Set {
		if in.Radius.Value == nil {
			s.Radius = 0
		} else {
			s.Radius = *in.Radius.Value
		}
	}
	if in.Width.Set {
		if in.Width.Value == nil {
			s.Width = 0
		} else {
			s.Width = *in.Width.Value
		}
	}
	if s.Kind == KindPolyline && s.Width == 0 {
		s.Width = DefaultPolyline
	}
	if s.Kind != KindCircle {
		s.Radius = 0
	}
	if s.Kind != KindPolyline && s.Kind != KindCorridor {
		s.Width = 0
	}
	field := "geometry"
	if in.Area.Set && !in.Geometry.Set {
		field = "area"
	}
	if err := s.Validate(field); err != nil {
		return Shape{}, asInvalid(err)
	}
	return s, nil
}

func asInvalid(err error) error {
	if ge, ok := err.(*GeometryError); ok {
		return httpx.Invalid(ge.Field, ge.Message)
	}
	return err
}

// ListFilter filters geofence listings.
type ListFilter struct {
	Query    string
	DeviceID *uuid.UUID
	Page     httpx.Page
}
