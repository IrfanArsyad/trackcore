package poi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// Feature is a GeoJSON Feature (RFC 7946) restricted to Point geometries.
type Feature struct {
	Type       string          `json:"type"`
	ID         any             `json:"id,omitempty"`
	Geometry   *Geometry       `json:"geometry"`
	Properties json.RawMessage `json:"properties"`
}

// Geometry is a GeoJSON geometry.
type Geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// FeatureCollection is a GeoJSON FeatureCollection.
type FeatureCollection struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

// ExportFeature is the exported representation.
type ExportFeature struct {
	Type       string         `json:"type"`
	ID         string         `json:"id"`
	Geometry   map[string]any `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

// ExportCollection is the exported FeatureCollection.
type ExportCollection struct {
	Type     string          `json:"type"`
	Features []ExportFeature `json:"features"`
}

// reserved properties mapped to POI columns.
var reserved = map[string]bool{"name": true, "category": true, "description": true, "attributes": true, "id": true}

// featureInput converts and validates one feature.
func featureInput(f Feature) (POIInput, error) {
	var in POIInput
	if f.Type != "Feature" {
		return in, errors.New(`type must be "Feature"`)
	}
	if f.Geometry == nil || f.Geometry.Type != "Point" {
		return in, errors.New("geometry must be a Point")
	}
	var coords []float64
	if err := json.Unmarshal(f.Geometry.Coordinates, &coords); err != nil || len(coords) < 2 || len(coords) > 3 {
		return in, errors.New("point coordinates must be [longitude, latitude(, altitude)]")
	}
	in.Longitude, in.Latitude = Some(coords[0]), Some(coords[1])
	props := map[string]any{}
	if len(f.Properties) > 0 && string(f.Properties) != "null" {
		if err := json.Unmarshal(f.Properties, &props); err != nil {
			return in, errors.New("properties must be an object")
		}
	}
	attrs := map[string]any{}
	if a, ok := props["attributes"].(map[string]any); ok {
		for k, v := range a {
			attrs[k] = v
		}
	}
	for k, v := range props {
		if !reserved[k] {
			attrs[k] = v
		}
	}
	strProp := func(k string) (Optional[string], error) {
		v, ok := props[k]
		if !ok || v == nil {
			return Optional[string]{}, nil
		}
		s, ok := v.(string)
		if !ok {
			return Optional[string]{}, fmt.Errorf("property %q must be a string", k)
		}
		return Some(s), nil
	}
	var err error
	if in.Name, err = strProp("name"); err != nil {
		return in, err
	}
	if in.Category, err = strProp("category"); err != nil {
		return in, err
	}
	if in.Description, err = strProp("description"); err != nil {
		return in, err
	}
	in.Attributes = Some(attrs)
	if err := in.Validate(true); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			if fe, ok := he.Details.([]httpx.FieldError); ok && len(fe) > 0 {
				return in, fmt.Errorf("%s: %s", fe[0].Field, fe[0].Message)
			}
		}
		return in, err
	}
	return in, nil
}

// ReadCollection decodes a bounded GeoJSON FeatureCollection body.
func ReadCollection(w http.ResponseWriter, r *http.Request) (*FeatureCollection, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxImportBytes))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, httpx.ErrTooLarge
		}
		return nil, httpx.BadRequest("unreadable body")
	}
	return ParseCollection(body)
}

// ParseCollection validates the envelope and the feature count limit.
func ParseCollection(body []byte) (*FeatureCollection, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, httpx.BadRequest("request body is empty")
	}
	var fc FeatureCollection
	if err := json.Unmarshal(body, &fc); err != nil {
		return nil, httpx.BadRequest("malformed GeoJSON")
	}
	if fc.Type != "FeatureCollection" {
		return nil, httpx.Invalid("type", `must be "FeatureCollection"`)
	}
	if len(fc.Features) > MaxImportFeatures {
		return nil, httpx.Invalid("features", fmt.Sprintf("at most %d features per import", MaxImportFeatures))
	}
	return &fc, nil
}

// Import validates every feature and (unless dryRun) inserts the valid ones
// in one transaction, linking each new POI to the importing user.
func (s *Service) Import(ctx context.Context, fc *FeatureCollection, dryRun bool) (*ImportReport, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	rep := &ImportReport{DryRun: dryRun, Rows: []ImportRow{}}
	var valid []POIInput
	var idx []int
	for i, f := range fc.Features {
		in, err := featureInput(f)
		row := ImportRow{Index: i, Name: str(in.Name)}
		if err != nil {
			row.Status, row.Message = "error", err.Error()
			rep.Errors++
			rep.Rows = append(rep.Rows, row)
			continue
		}
		row.Status = "created"
		rep.Rows = append(rep.Rows, row)
		valid = append(valid, in)
		idx = append(idx, len(rep.Rows)-1)
	}
	rep.Created = len(valid)
	if dryRun || len(valid) == 0 {
		return rep, nil
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		for i, in := range valid {
			item := &POI{TenantID: p.TenantID, Attributes: map[string]any{}}
			apply(item, &in)
			created, err := s.repo.insert(ctx, tx, item)
			if err != nil {
				return err
			}
			if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjPOI, created.ID); err != nil {
				return err
			}
			rep.Rows[idx[i]].ID = created.ID.String()
		}
		e := audit.FromContext(ctx, "poi.import", "poi", "")
		e.Details = map[string]any{"created": rep.Created, "errors": rep.Errors}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return rep, nil
}

func jsonEncode(w io.Writer, v any) error { return json.NewEncoder(w).Encode(v) }

// MaxExport bounds one export.
const MaxExport = 50000

// Export returns visible POIs as a GeoJSON FeatureCollection.
func (s *Service) Export(ctx context.Context) (*ExportCollection, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, err
	}
	var items []*POI
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		items, err = s.repo.all(ctx, tx, p.TenantID, vis, MaxExport)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &ExportCollection{Type: "FeatureCollection", Features: make([]ExportFeature, 0, len(items))}
	for _, it := range items {
		out.Features = append(out.Features, ExportFeature{Type: "Feature", ID: it.ID.String(),
			Geometry: map[string]any{"type": "Point", "coordinates": []float64{it.Longitude, it.Latitude}},
			Properties: map[string]any{"name": it.Name, "category": it.Category, "description": it.Description,
				"attributes": it.Attributes}})
	}
	return out, nil
}
