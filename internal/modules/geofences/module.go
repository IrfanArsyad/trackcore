// Package geofences implements TC-10: circle, polygon, polyline and corridor
// geofences on PostGIS geography with validation and GIST indexes, GeoJSON
// and upstream WKT (`area`) input/output, assignment to devices and nested
// groups, calendar applicability, entry/exit/dwell detection with hysteresis
// and duplicate suppression, visits, per-geofence speed limits
// (contracts.GeofenceReader) and full geometry update for map editing.
package geofences

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
)

// ConsumerName is the durable outbox consumer of position.created.
const ConsumerName = "geofences.positions"

// Module wires the geofences service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "geofences", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions", "devices"},
		Permissions:  []string{"geofence:read", "geofence:write", "device->geofence:link", "group->geofence:link"},
		Routes:       []string{"/api/v1/geofences", "/api/v1/geofences/{id}", "/api/v1/geofences/visits"},
		OwnedTables: []string{"geofences", "geofence_device_links", "geofence_group_links", "geofence_device_cursor",
			"geofence_state", "geofence_visits"},
		Description: "Geofence geometry (PostGIS), assignment, calendar applicability, entry/exit/dwell, visits, speed limits",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/geofences", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/visits", h.visits)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Patch("/{id}", h.update)
		r.Delete("/{id}", h.delete)
	})
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{{
		Name:        ConsumerName,
		Topics:      []string{contracts.TopicPositionCreated},
		Handler:     m.Service.HandlePositionCreated,
		Concurrency: 4,
	}, m.Service.CalendarConsumer()}
}

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Enrichers implements module.EnricherProvider: geofences.containment
// (Order 350) sets Position.GeofenceIDs before persistence (upstream GeofenceHandler).
func (m *Module) Enrichers() []contracts.PositionEnricher {
	return []contracts.PositionEnricher{m.Service.Enricher()}
}

// Reader returns the contracts.GeofenceReader implementation.
func (m *Module) Reader() contracts.GeofenceReader { return m.Service }

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.ConsumerProvider = (*Module)(nil)
	_ module.LinkProvider     = (*Module)(nil)
	_ module.EnricherProvider = (*Module)(nil)
)
