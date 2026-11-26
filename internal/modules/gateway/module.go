// Package gateway is the gateway module (TC-03) and the gateway part of
// the admin API (TC-26-002 protocol enable/disable and port mapping,
// TC-26-003 connection statistics and packet inspector, TC-26-004 unknown
// devices and isolated replay). It wires the runtime in internal/gateway to
// configuration, persistence (protocol overrides, unknown devices, packet
// captures) and the scheduler (capture retention), and exposes
// contracts.SessionRouter for the commands module.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
	gw "trackcore/internal/gateway"
)

// Module is the gateway module.
type Module struct {
	Service *Service

	mu        sync.Mutex
	listening bool
	startErr  error
}

// New constructs the module; it fails only on invalid configuration
// (e.g. tracking.registerUnknown without a valid tracking.defaultTenant).
func New(d Deps) (*Module, error) {
	s, err := NewService(d)
	if err != nil {
		return nil, err
	}
	m := &Module{Service: s}
	m.registerMetrics()
	return m, nil
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "gateway", Version: "1.0.0", Required: true,
		Dependencies: []string{"platform"},
		Permissions:  []string{"admin:gateway"},
		Routes: []string{"/api/v1/admin/protocols", "/api/v1/admin/protocols/{id}", "/api/v1/admin/connections",
			"/api/v1/admin/packets", "/api/v1/admin/packets/replay", "/api/v1/admin/unknown-devices",
			"/api/v1/admin/unknown-devices/{uniqueId}", "/api/v1/admin/unknown-devices/{uniqueId}/register"},
		OwnedTables: []string{"gateway_protocol_overrides", "unknown_devices", "packet_captures"},
		Description: "Device TCP/UDP/HTTP listeners, sessions, backpressure, quarantine, packet capture",
	}
}

// Router returns the contracts.SessionRouter (commands module).
func (m *Module) Router() contracts.SessionRouter { return m.Service.gw }

// Gateway returns the runtime.
func (m *Module) Gateway() *gw.Gateway { return m.Service.gw }

// Start implements module.Module. Listeners bind here unless
// Deps.DeferListeners is set, in which case the wiring must call
// StartListeners after all modules started.
func (m *Module) Start(ctx context.Context) error {
	if m.Service.d.DeferListeners {
		return nil
	}
	return m.StartListeners(ctx)
}

// StartListeners binds every enabled protocol listener (config + admin
// overrides). Port conflicts and bind errors are returned with protocol and
// address; no listener stays bound when any fails.
func (m *Module) StartListeners(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listening {
		return nil
	}
	specs, err := m.Service.Specs(ctx)
	if err == nil {
		err = m.Service.gw.Start(ctx, specs)
	}
	m.startErr = err
	if err != nil {
		return fmt.Errorf("gateway: start listeners: %w", err)
	}
	m.listening = true
	return nil
}

// Ready reports listener readiness (/readyz).
func (m *Module) Ready() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.startErr != nil {
		return m.startErr
	}
	if !m.listening {
		return errors.New("gateway: listeners not started")
	}
	return nil
}

// Stop implements module.Module: stop accepting, drain in-flight work
// within gateway.drainTimeout, close sessions.
func (m *Module) Stop(ctx context.Context) error {
	m.mu.Lock()
	m.listening = false
	m.mu.Unlock()
	return m.Service.gw.Stop(ctx)
}

// Routes implements module.Router (server administrators only; enforced
// in the service).
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/admin", func(r chi.Router) {
		r.Get("/protocols", h.listProtocols)
		r.Get("/protocols/{id}", h.getProtocol)
		r.Put("/protocols/{id}", h.updateProtocol)
		r.Get("/connections", h.connections)
		r.Get("/packets", h.packets)
		r.Post("/packets/replay", h.replay)
		r.Get("/unknown-devices", h.listUnknown)
		r.Post("/unknown-devices/{uniqueId}/register", h.registerUnknown)
		r.Delete("/unknown-devices/{uniqueId}", h.deleteUnknown)
	})
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{Name: "gateway.capture-retention", Every: time.Hour, Timeout: 10 * time.Minute,
		Run: m.Service.Purge}}
}

func (m *Module) registerMetrics() {
	mx := m.Service.d.Metrics
	if mx == nil {
		return
	}
	g := m.Service.gw
	gauges := []struct {
		name, help string
		f          func() float64
	}{
		{"trackcore_gateway_sessions", "Open device sessions", func() float64 { return float64(g.P.Table.Count()) }},
		{"trackcore_gateway_devices_online", "Devices with a live session", func() float64 { return float64(g.P.Table.Devices()) }},
		{"trackcore_gateway_ingest_queue_depth", "Queued ingest jobs", func() float64 { return float64(g.P.Pool.Stats().Depth) }},
		{"trackcore_gateway_ingest_inflight", "Running ingest jobs", func() float64 { return float64(g.P.Pool.Stats().InFlight) }},
		{"trackcore_gateway_ingest_backpressure_total", "Ingest submissions that waited for queue space",
			func() float64 { return float64(g.P.Pool.Stats().Waits) }},
		{"trackcore_gateway_quarantined", "Quarantined identifiers and addresses", func() float64 { return float64(g.P.Quarantine.QuarantinedCount()) }},
	}
	for _, x := range gauges {
		if err := mx.Registry.Register(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: x.name, Help: x.help}, x.f)); err != nil {
			var are prometheus.AlreadyRegisteredError
			if !errors.As(err, &are) {
				m.Service.d.Log.Warn("gateway metric registration failed", "metric", x.name, "err", err)
			}
		}
	}
}

var (
	_ module.Module      = (*Module)(nil)
	_ module.Router      = (*Module)(nil)
	_ module.JobProvider = (*Module)(nil)
)
