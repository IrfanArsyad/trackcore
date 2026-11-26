package poi

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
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

// Limits.
const (
	MaxAttributesBytes = 64 << 10
	MaxImportBytes     = 5 << 20
	MaxImportFeatures  = 5000
	MaxLayers          = 20
	MaxQueryLength     = 100
)

var categoryRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)

// POIInput is used for create (name, latitude, longitude required) and update.
type POIInput struct {
	Name        Optional[string]         `json:"name"`
	Category    Optional[string]         `json:"category"`
	Description Optional[string]         `json:"description"`
	Latitude    Optional[float64]        `json:"latitude"`
	Longitude   Optional[float64]        `json:"longitude"`
	Attributes  Optional[map[string]any] `json:"attributes"`
}

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func hasControl(s string, allowNewline bool) bool {
	for _, r := range s {
		if unicode.IsControl(r) && !(allowNewline && (r == '\n' || r == '\r' || r == '\t')) {
			return true
		}
	}
	return false
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// Validate checks the input.
func (in *POIInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "", "name", "required")
		v.Check(utf8.RuneCountInString(n) <= 200, "name", "at most 200 characters")
		v.Check(!hasControl(n, false), "name", "must not contain control characters")
	}
	if c := str(in.Category); c != "" {
		v.Check(categoryRe.MatchString(c), "category", "letters, digits, space, '_', '.', '-' (max 64)")
	}
	d := str(in.Description)
	v.Check(utf8.RuneCountInString(d) <= 4000, "description", "at most 4000 characters")
	v.Check(!hasControl(d, true), "description", "must not contain control characters")
	if create || in.Latitude.Set {
		v.Check(in.Latitude.Value != nil && finite(*in.Latitude.Value) && *in.Latitude.Value >= -90 && *in.Latitude.Value <= 90,
			"latitude", "required, between -90 and 90")
	}
	if create || in.Longitude.Set {
		v.Check(in.Longitude.Value != nil && finite(*in.Longitude.Value) && *in.Longitude.Value >= -180 && *in.Longitude.Value <= 180,
			"longitude", "required, between -180 and 180")
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// ParseBBox parses "minLon,minLat,maxLon,maxLat".
func ParseBBox(s string) (*BBox, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return nil, httpx.Invalid("bbox", "expected minLon,minLat,maxLon,maxLat")
	}
	var f [4]float64
	for i, p := range parts {
		x, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || !finite(x) {
			return nil, httpx.Invalid("bbox", "coordinates must be numbers")
		}
		f[i] = x
	}
	b := &BBox{MinLon: f[0], MinLat: f[1], MaxLon: f[2], MaxLat: f[3]}
	if b.MinLon < -180 || b.MaxLon > 180 || b.MinLat < -90 || b.MaxLat > 90 || b.MinLon > b.MaxLon || b.MinLat > b.MaxLat {
		return nil, httpx.Invalid("bbox", "out of range or min greater than max")
	}
	return b, nil
}

// SearchFilter filters POI listings and searches.
type SearchFilter struct {
	Query    string
	Category string
	BBox     *BBox
	Page     httpx.Page
}

// Validate checks search parameters.
func (f *SearchFilter) Validate() error {
	var v httpx.Validation
	f.Query = strings.TrimSpace(f.Query)
	v.Check(utf8.RuneCountInString(f.Query) <= MaxQueryLength, "q", "too long")
	v.Check(!hasControl(f.Query, false), "q", "must not contain control characters")
	if f.Category != "" {
		v.Check(categoryRe.MatchString(f.Category), "category", "invalid category")
	}
	return v.Err()
}

// LayerInput is one layer in PUT /map/layers.
type LayerInput struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	URLTemplate string   `json:"urlTemplate"`
	Attribution string   `json:"attribution"`
	MinZoom     *int     `json:"minZoom"`
	MaxZoom     *int     `json:"maxZoom"`
	Opacity     *float64 `json:"opacity"`
	Enabled     *bool    `json:"enabled"`
	// Read-only fields returned by GET /map/layers are accepted so the
	// response can be sent back unchanged: id and updatedAt are ignored
	// (layers are replaced), position orders the list (stable; absent =
	// array order).
	ID        *uuid.UUID `json:"id"`
	Position  *int       `json:"position"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

// ImportRow is one GeoJSON import diagnostic.
type ImportRow struct {
	Index   int    `json:"index"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status"` // created|error
	Message string `json:"message,omitempty"`
	ID      string `json:"id,omitempty"`
}

// ImportReport summarises a GeoJSON import.
type ImportReport struct {
	DryRun  bool        `json:"dryRun"`
	Created int         `json:"created"`
	Errors  int         `json:"errors"`
	Rows    []ImportRow `json:"rows"`
}
