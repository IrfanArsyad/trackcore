// Package trips implements TC-09: deterministic motion/ignition based trip
// and stop segmentation (ported from Traccar v6.17.0 MotionProcessor and
// ReportUtils), configurable minimum duration/distance/parking and no-data
// gaps, stop vs idle detection, average/maximum speed and mileage, engine
// hours and odometer, versioned materialization with late-data
// recomputation, and trip/stop queries and summaries.
package trips

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
)

// ConsumerName is the durable outbox consumer of position.created.
const ConsumerName = "trips.positions"

// Module wires the trips service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "trips", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions"},
		Permissions:  []string{"device:read", "trips:recalculate(admin)"},
		Routes:       []string{"/api/v1/trips", "/api/v1/stops", "/api/v1/trips/summary", "/api/v1/trips/recalculate"},
		OwnedTables:  []string{"trips", "stops", "trip_state"},
		Description:  "Trip/stop segmentation, idle detection, versioned late-data recalculation, summaries",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Get("/trips", h.listTrips)
	r.Get("/trips/summary", h.summary)
	r.Post("/trips/recalculate", h.recalculate)
	r.Get("/stops", h.listStops)
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{{
		Name:    ConsumerName,
		Topics:  []string{contracts.TopicPositionCreated},
		Handler: m.Service.HandlePositionCreated,
		// Concurrency 0 = outbox.Options.Workers partitions (devices) in
		// parallel; per-device order is preserved by the outbox and the
		// trip_state row lock serializes against POST /trips/recalculate.
		Concurrency: 0,
	}}
}

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.ConsumerProvider = (*Module)(nil)
)
