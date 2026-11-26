// Package telemetry implements TC-11: a typed sensor registry covering the
// upstream Position attributes (power, GSM, GNSS, temperature, humidity,
// fuel, RPM, CAN/OBD, digital/analog/BLE inputs, RFID/iButton, door) with
// unknown attributes preserved, unit conversions, per-device calibration
// (linear and lookup-table) as a position enricher, and historical chart
// series with explicit missing-data handling.
package telemetry

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
)

// Module wires the telemetry service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "telemetry", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions"},
		Permissions:  []string{"device:read", "device:write"},
		Routes: []string{"/api/v1/telemetry/sensors", "/api/v1/telemetry/series",
			"/api/v1/telemetry/calibrations", "/api/v1/telemetry/calibrations/{id}"},
		OwnedTables: []string{"telemetry_calibrations"},
		Description: "Typed sensor registry, unit conversion, calibration enricher, telemetry chart series",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/telemetry", func(r chi.Router) {
		r.Get("/sensors", h.sensors)
		r.Get("/series", h.series)
		r.Get("/calibrations", h.listCalibrations)
		r.Post("/calibrations", h.createCalibration)
		r.Get("/calibrations/{id}", h.getCalibration)
		r.Put("/calibrations/{id}", h.updateCalibration)
		r.Delete("/calibrations/{id}", h.deleteCalibration)
	})
}

// Enrichers implements module.EnricherProvider.
func (m *Module) Enrichers() []contracts.PositionEnricher {
	return []contracts.PositionEnricher{m.Service.Enricher()}
}

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.EnricherProvider = (*Module)(nil)
)
