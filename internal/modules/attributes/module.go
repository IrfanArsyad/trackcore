// Package attributes implements TC-12: CEL computed attributes with compile
// and type checks on save, a preview endpoint, number/boolean/string output
// coercion, device/group assignment with precedence (device first, then the
// nearest group to the root, then priority), execution cost/time/input
// limits, a position enricher (Order 200) and an upstream JEXL compatibility
// converter with diagnostics (ADR-006).
package attributes

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
)

// Module wires the attributes service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "attributes", Version: "1.0.0", Required: false,
		Dependencies: []string{"telemetry", "devices"},
		Permissions:  []string{"attribute:read", "attribute:write"},
		Routes: []string{"/api/v1/attributes/computed", "/api/v1/attributes/computed/{id}",
			"/api/v1/attributes/computed/test", "/api/v1/attributes/computed/convert-jexl"},
		OwnedTables: []string{"computed_attributes", "attribute_device_links", "attribute_group_links"},
		Description: "CEL computed attributes, assignments, limits, JEXL conversion",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/attributes/computed", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Post("/test", h.test)
		r.Post("/convert-jexl", h.convert)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
	})
}

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Enrichers implements module.EnricherProvider.
func (m *Module) Enrichers() []contracts.PositionEnricher {
	return []contracts.PositionEnricher{m.Service.Enricher()}
}

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.LinkProvider     = (*Module)(nil)
	_ module.EnricherProvider = (*Module)(nil)
)
