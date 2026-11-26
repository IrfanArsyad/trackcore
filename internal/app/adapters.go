package app

import (
	"context"

	"github.com/google/uuid"

	"trackcore/internal/modules/poi"
	"trackcore/internal/modules/tracking"
)

// poiOverlays adapts the poi module's tenant map layers to tracking's
// OverlaySource (ADR-008: adapters live in wiring, not in modules).
type poiOverlays struct{ s *poi.Service }

func (p poiOverlays) Overlays(ctx context.Context, tenant uuid.UUID) ([]tracking.Overlay, error) {
	ls, err := p.s.TenantLayers(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := make([]tracking.Overlay, 0, len(ls))
	for _, l := range ls {
		out = append(out, tracking.Overlay{ID: l.ID.String(), Name: l.Name, URLTemplate: l.URLTemplate, Type: l.Type,
			Attribution: l.Attribution, MinZoom: l.MinZoom, MaxZoom: l.MaxZoom, Opacity: l.Opacity, Position: l.Position})
	}
	return out, nil
}
