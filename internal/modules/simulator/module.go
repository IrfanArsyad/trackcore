// Package simulator implements TC-27: virtual TCP/UDP/HTTP trackers that
// produce GT06, Teltonika and OsmAnd traffic with the protocol packages'
// traffic builders (protocol.SimBuilder / SimHTTPBuilder), route-following
// vehicles with speed, ignition, sensors and alarms, offline buffering and
// reconnect storms, malformed and fragmented frames, and load metrics (sent,
// acked, errors, connections, ACK latency P50/P95/P99). It is exposed as the
// optional "simulator" module and as the `trackcore simulate` subcommand
// (Main).
package simulator

import (
	"log/slog"
	"time"

	"trackcore/internal/core/module"
	"trackcore/internal/protocol/registry"
)

// Deps are the module dependencies.
type Deps struct {
	// Registry supplies traffic builders from implemented adapters
	// (optional; defaults to protocols/all).
	Registry *registry.Registry
	Log      *slog.Logger
	Now      func() time.Time
}

// Module is the optional simulator module. It owns no tables, routes or
// jobs; simulations run through Main or NewRunner.
type Module struct {
	module.Base
	d Deps
}

// New constructs the module.
func New(d Deps) *Module {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Module{d: d}
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{ID: "simulator", Version: "1.0.0", Dependencies: []string{"protocolsdk"}, Required: false,
		Permissions: []string{}, Routes: []string{}, OwnedTables: []string{},
		Description: "Virtual GT06/Teltonika/OsmAnd devices, route/sensor/alarm simulation and load metrics"}
}

// Builders returns the traffic builders available to simulations.
func (m *Module) Builders() Builders {
	if m.d.Registry != nil {
		return BuildersFromRegistry(m.d.Registry)
	}
	return DefaultBuilders()
}

// NewRunner prepares a simulation with the module's builders.
func (m *Module) NewRunner(cfg Config) (*Runner, error) { return NewRunner(cfg, m.Builders()) }
