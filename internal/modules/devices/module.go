// Package devices implements TC-05: device CRUD with globally unique
// identifiers, model/category/contact/SIM/expiration, enable/disable and
// custom attributes, nested groups with cycle prevention, device↔group
// association, attribute inheritance, object permission mapping, bulk
// CSV import/export with diagnostics and connection status / last update.
package devices

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
)

// Module wires the devices service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "devices", Version: "1.0.0", Required: true,
		Dependencies: []string{"identity", "protocolsdk"},
		Permissions:  []string{"device:read", "device:write", "group:read", "group:write"},
		Routes:       []string{"/api/v1/devices", "/api/v1/groups"},
		OwnedTables:  []string{"devices", "device_groups"},
		Description:  "Devices, nested groups, attribute inheritance, bulk import/export",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/devices", func(r chi.Router) {
		r.Get("/", h.listDevices)
		r.Post("/", h.createDevice)
		r.Get("/export", h.exportDevices)
		r.Post("/import", h.importDevices)
		r.Get("/{id}", h.getDevice)
		r.Put("/{id}", h.updateDevice)
		r.Patch("/{id}", h.updateDevice)
		r.Delete("/{id}", h.deleteDevice)
		r.Get("/{id}/effective-attributes", h.effectiveAttributes)
	})
	r.Route("/groups", func(r chi.Router) {
		r.Get("/", h.listGroups)
		r.Post("/", h.createGroup)
		r.Get("/{id}", h.getGroup)
		r.Put("/{id}", h.updateGroup)
		r.Patch("/{id}", h.updateGroup)
		r.Delete("/{id}", h.deleteGroup)
	})
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{m.Service.CalendarConsumer()}
}

var _ module.ConsumerProvider = (*Module)(nil)
