package poi

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Placeholders accepted in overlay URL templates (MapLibre/Leaflet style).
var placeholderRe = regexp.MustCompile(`\{[^{}]*\}`)

var placeholderSamples = map[string]string{
	"{z}": "1", "{x}": "1", "{y}": "1", "{-y}": "1", "{s}": "a", "{r}": "", "{quadkey}": "0",
	"{bbox-epsg-3857}": "0,0,1,1", "{width}": "256", "{height}": "256", "{ratio}": "1",
}

// ValidateTemplate statically checks an overlay URL template: known
// placeholders only, required tile placeholders per type, https (unless
// allowed), no embedded credentials or fragments, and the host must pass
// the egress policy (no loopback/private/metadata literals or internal names).
func (s *Service) ValidateTemplate(typ, tmpl string) error {
	if tmpl == "" || len(tmpl) > 2048 || strings.ContainsAny(tmpl, " \t\r\n\"'<>\\") {
		return fmt.Errorf("must be a URL of at most 2048 characters without whitespace or quotes")
	}
	for _, ph := range placeholderRe.FindAllString(tmpl, -1) {
		if _, ok := placeholderSamples[ph]; !ok {
			return fmt.Errorf("unknown placeholder %s", ph)
		}
	}
	switch typ {
	case "xyz":
		if !strings.Contains(tmpl, "{z}") || !strings.Contains(tmpl, "{x}") ||
			!(strings.Contains(tmpl, "{y}") || strings.Contains(tmpl, "{-y}")) {
			if !strings.Contains(tmpl, "{quadkey}") {
				return fmt.Errorf("xyz templates need {z}, {x} and {y} (or {quadkey})")
			}
		}
	case "wms":
		if !strings.Contains(tmpl, "{bbox-epsg-3857}") {
			return fmt.Errorf("wms templates need {bbox-epsg-3857}")
		}
	}
	sample := placeholderRe.ReplaceAllStringFunc(tmpl, func(ph string) string { return placeholderSamples[ph] })
	if strings.ContainsAny(sample, "{}") {
		return fmt.Errorf("unbalanced braces")
	}
	u, err := s.d.Egress.ValidateURL(sample)
	if err != nil {
		return fmt.Errorf("URL not allowed by egress policy: %v", err)
	}
	if u.Scheme != "https" && !s.d.AllowHTTPLayers {
		return fmt.Errorf("only https layers are allowed")
	}
	if u.User != nil {
		return fmt.Errorf("credentials in URL are not allowed")
	}
	if u.Fragment != "" {
		return fmt.Errorf("fragments are not allowed")
	}
	// only the {s} subdomain placeholder may appear in the authority part
	if i := strings.Index(tmpl, "://"); i >= 0 {
		authority := tmpl[i+3:]
		if j := strings.IndexAny(authority, "/?"); j >= 0 {
			authority = authority[:j]
		}
		if strings.Contains(strings.ReplaceAll(authority, "{s}", ""), "{") {
			return fmt.Errorf("only the {s} placeholder is allowed in the host")
		}
	}
	return nil
}

func validateLayers(s *Service, in []LayerInput) ([]Layer, error) {
	var v httpx.Validation
	if len(in) > MaxLayers {
		v.Addf("layers", "at most %d layers", MaxLayers)
		return nil, v.Err()
	}
	in = append([]LayerInput{}, in...)
	sort.SliceStable(in, func(i, j int) bool {
		pi, pj := i, j
		if in[i].Position != nil {
			pi = *in[i].Position
		}
		if in[j].Position != nil {
			pj = *in[j].Position
		}
		return pi < pj
	})
	out := make([]Layer, 0, len(in))
	names := map[string]bool{}
	for i, l := range in {
		f := func(name string) string { return fmt.Sprintf("layers[%d].%s", i, name) }
		ly := Layer{Name: strings.TrimSpace(l.Name), Type: l.Type, URLTemplate: strings.TrimSpace(l.URLTemplate),
			Attribution: strings.TrimSpace(l.Attribution), MinZoom: 0, MaxZoom: 22, Opacity: 1, Enabled: true}
		if ly.Type == "" {
			ly.Type = "xyz"
		}
		if l.MinZoom != nil {
			ly.MinZoom = *l.MinZoom
		}
		if l.MaxZoom != nil {
			ly.MaxZoom = *l.MaxZoom
		}
		if l.Opacity != nil {
			ly.Opacity = *l.Opacity
		}
		if l.Enabled != nil {
			ly.Enabled = *l.Enabled
		}
		v.Check(ly.Name != "" && utf8.RuneCountInString(ly.Name) <= 100 && !hasControl(ly.Name, false), f("name"), "required, at most 100 characters")
		v.Check(!names[strings.ToLower(ly.Name)], f("name"), "duplicate layer name")
		names[strings.ToLower(ly.Name)] = true
		v.Check(ly.Type == "xyz" || ly.Type == "wms", f("type"), "must be xyz or wms")
		if ly.Type == "xyz" || ly.Type == "wms" {
			if err := s.ValidateTemplate(ly.Type, ly.URLTemplate); err != nil {
				v.Add(f("urlTemplate"), err.Error())
			}
		}
		// attribution is rendered as text by the UI; markup is rejected outright
		v.Check(utf8.RuneCountInString(ly.Attribution) <= 500, f("attribution"), "at most 500 characters")
		v.Check(!strings.ContainsAny(ly.Attribution, "<>") && !hasControl(ly.Attribution, false), f("attribution"), "plain text only")
		v.Check(ly.MinZoom >= 0 && ly.MinZoom <= 24, f("minZoom"), "between 0 and 24")
		v.Check(ly.MaxZoom >= 0 && ly.MaxZoom <= 24, f("maxZoom"), "between 0 and 24")
		v.Check(ly.MinZoom <= ly.MaxZoom, f("minZoom"), "must not exceed maxZoom")
		v.Check(!math.IsNaN(ly.Opacity) && ly.Opacity >= 0 && ly.Opacity <= 1, f("opacity"), "between 0 and 1")
		ly.Position = i
		out = append(out, ly)
	}
	return out, v.Err()
}

// Layers returns the tenant overlay layers (any authenticated user).
func (s *Service) Layers(ctx context.Context) ([]Layer, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var out []Layer
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.layers(ctx, tx, p.TenantID)
		return err
	})
	return out, err
}

// TenantLayers returns the enabled overlay layers of a tenant for other
// modules (tracking map-config); callers have authenticated the tenant.
func (s *Service) TenantLayers(ctx context.Context, tenant uuid.UUID) ([]Layer, error) {
	var all []Layer
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		all, err = s.repo.layers(ctx, tx, tenant)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Layer, 0, len(all))
	for _, l := range all {
		if l.Enabled {
			out = append(out, l)
		}
	}
	return out, nil
}

// SetLayers replaces the tenant overlay layer list (tenant administrators).
func (s *Service) SetLayers(ctx context.Context, in []LayerInput) ([]Layer, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	ls, err := validateLayers(s, in)
	if err != nil {
		return nil, err
	}
	var out []Layer
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.replaceLayers(ctx, tx, p.TenantID, p.UserID, ls); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "map.layers.update", "map_layers", p.TenantID.String())
		e.Details = map[string]any{"count": len(ls)}
		if err := audit.Record(ctx, tx, e); err != nil {
			return err
		}
		out, err = s.repo.layers(ctx, tx, p.TenantID)
		return err
	})
	return out, err
}
