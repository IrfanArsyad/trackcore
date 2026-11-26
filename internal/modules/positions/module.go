// Package positions implements TC-06: coordinate/GPS-fix validation, unit
// and time normalization (device vs fix vs server time), upstream-compatible
// filtering and invalid-fix policy, protocol message identity
// deduplication, late data that never rewinds live state, batched inserts
// into monthly fix_time partitions, distance/odometer/engine hours,
// atomic latest-position + outbox writes, retention partition maintenance
// and bounded position queries. It implements contracts.Ingestor and
// contracts.PositionReader.
package positions

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the positions service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "positions", Version: "1.0.0", Required: true,
		Dependencies: []string{"devices", "platform"},
		Permissions:  []string{"position:read", "position:delete"},
		Routes:       []string{"/api/v1/positions", "/api/v1/positions/{id}", "/api/v1/positions/accumulators/{deviceId}"},
		OwnedTables:  []string{"positions", "latest_positions"},
		Description:  "Position ingest pipeline, partitioned storage, live state and queries",
	}
}

// Start ensures the current and upcoming partitions exist before listeners accept data.
func (m *Module) Start(ctx context.Context) error {
	_, err := m.Service.MaintainPartitions(ctx)
	return err
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/positions", func(r chi.Router) {
		r.Get("/", h.list)
		r.Delete("/", h.deleteRange)
		r.Put("/accumulators/{deviceId}", h.accumulators)
		r.Get("/{id}", h.get)
	})
}

// Jobs implements module.JobProvider (retention partition maintenance).
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{
		Name: "positions.partitions", Every: 6 * time.Hour, Timeout: 10 * time.Minute, RunAtStart: true,
		Run: func(ctx context.Context) error {
			_, err := m.Service.MaintainPartitions(ctx)
			return err
		},
	}}
}
