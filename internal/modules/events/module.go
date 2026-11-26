// Package events implements TC-13: the immutable, deduplicated event
// history (contracts.EventEmitter / contracts.EventReader) and the event
// detectors ported from Traccar v6.17.0 handler/events: device
// online/offline/unknown/inactive, moving/stopped and ignition transitions,
// overspeed with minimal duration and hysteresis (device, position and
// geofence speed limits), alarms (SOS, power cut, low battery, tampering,
// harsh braking/acceleration/cornering, tow, vibration, jamming, ...), fuel
// drop/increase, driver changes, text messages, proximity and custom
// alarms. Maintenance and command-result events are emitted by their
// modules through Emit (helpers in emit.go).
package events

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Module wires the events service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "events", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions", "trips", "geofences", "telemetry"},
		Permissions:  []string{"event:read"},
		Routes:       []string{"/api/v1/events", "/api/v1/events/{id}"},
		OwnedTables:  []string{"events", "event_device_state"},
		Description:  "Event detection (status, motion, ignition, overspeed, alarms, fuel, driver, proximity, custom), dedupe and history",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Get("/events", h.list)
	r.Get("/events/{id}", h.get)
}

// Consumers implements module.ConsumerProvider. Concurrency is left at 0 so
// the outbox default (outbox.workers) applies: distinct devices run in
// parallel, each device strictly in order. Handlers are safe for that: all
// per-device state is serialized by the event_device_state row lock (shared
// by the position and status consumers and the jobs), Emit dedupes
// concurrent inserts, and the only in-memory state (attribute cache) is
// mutex-protected and read-only for callers.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{
		{Name: ConsumerPositions, Topics: []string{contracts.TopicPositionCreated}, Handler: m.Service.HandlePositionCreated},
		{Name: ConsumerStatus, Topics: []string{contracts.TopicDeviceStatus}, Handler: m.Service.HandleDeviceStatus},
		{Name: ConsumerLive, Topics: []string{contracts.TopicEventCreated}, Handler: m.Service.HandleLive},
	}
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job { return m.Service.Jobs() }

// Emitter returns the contracts.EventEmitter implementation.
func (m *Module) Emitter() contracts.EventEmitter { return m.Service }

// Reader returns the contracts.EventReader implementation.
func (m *Module) Reader() contracts.EventReader { return m.Service }

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.ConsumerProvider = (*Module)(nil)
	_ module.JobProvider      = (*Module)(nil)
)
