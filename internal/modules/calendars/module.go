// Package calendars implements TC-14: calendar CRUD storing RFC 5545
// iCalendar text with validation and .ics import, recurring schedules with
// TZID and correct DST handling, working hours with exceptions
// (EXDATE/EXRULE/RECURRENCE-ID) and extra dates (RDATE), and moment
// evaluation (contracts.CalendarEvaluator) used by devices, geofences,
// notifications and report schedules that store a calendar id.
package calendars

import (
	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
)

// Module wires the calendars service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "calendars", Version: "1.0.0", Required: false,
		Dependencies: []string{"identity"},
		Permissions:  []string{"calendar:read", "calendar:write"},
		Routes:       []string{"/api/v1/calendars", "/api/v1/calendars/import", "/api/v1/calendars/{id}", "/api/v1/calendars/{id}/check"},
		OwnedTables:  []string{"calendars"},
		Description:  "iCalendar schedules (recurrence, TZID/DST, exceptions) and calendar evaluation",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/calendars", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Post("/import", h.importICS)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Post("/{id}/check", h.check)
	})
}

var (
	_ module.Module = (*Module)(nil)
	_ module.Router = (*Module)(nil)
)
