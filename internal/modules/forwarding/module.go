// Package forwarding implements TC-23: per-tenant position, event and raw
// forwarding (json-http, url-template http, raw tcp/udp) with a bounded
// persistent retry queue fed by outbox consumers, authentication headers,
// HMAC-SHA256 signing, SSRF-guarded egress and a delivery log.
// See WIRING.md and FORMATS.md.
package forwarding

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Module wires the forwarding service into the registry.
type Module struct {
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.ConsumerProvider = (*Module)(nil)
	_ module.JobProvider      = (*Module)(nil)
)

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "forwarding", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions", "events"},
		Permissions:  []string{"forwarder:admin"},
		Routes:       []string{"/api/v1/forwarders"},
		OwnedTables:  []string{"forwarders", "forwarding_queue", "forwarding_deliveries"},
		Description:  "Position/event/raw forwarding with bounded retry queue, signing and SSRF egress policy",
	}
}

// Start launches the delivery worker.
func (m *Module) Start(ctx context.Context) error { return m.Service.Start(ctx) }

// Stop stops the delivery worker.
func (m *Module) Stop(ctx context.Context) error { return m.Service.Stop(ctx) }

// Routes implements module.Router (mounted under /api/v1, authenticated).
func (m *Module) Routes(r chi.Router) { handler{m.Service}.routes(r) }

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer { return m.Service.Consumers() }

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{
		Name: "forwarding.deliveries.purge", Every: time.Hour, Timeout: 10 * time.Minute,
		Run: func(ctx context.Context) error { _, err := m.Service.PurgeDeliveries(ctx); return err },
	}}
}
