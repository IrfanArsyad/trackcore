// Package maintenance implements TC-18: maintenance CRUD with device and
// group assignment, mileage / engine-hours / attribute / date thresholds
// (start + k·period), recurring schedules with completion history and due
// status, and maintenance events (delivered by the notifications module).
//
// Provenance: org.traccar.model.Maintenance and
// org.traccar.handler.events.MaintenanceEventHandler (Traccar v6.17.0,
// commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
package maintenance

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Module wires the maintenance service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "maintenance", Version: "1.0.0", Required: false,
		Dependencies: []string{"devices", "trips"},
		Permissions:  []string{"maintenance:read", "maintenance:write"},
		Routes:       []string{"/api/v1/maintenance"},
		OwnedTables:  []string{"maintenances", "maintenance_devices", "maintenance_groups", "maintenance_state", "maintenance_completions"},
		Description:  "Maintenance schedules, thresholds, completion history and due events",
	}
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer { return []outbox.Consumer{m.Service.Consumer()} }

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job { return []scheduler.Job{m.Service.Job()} }

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Reader returns the contracts.MaintenanceReader implementation.
func (m *Module) Reader() contracts.MaintenanceReader { return m.Service }

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/maintenance", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/status", h.status)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Post("/{id}/complete", h.complete)
		r.Get("/{id}/history", h.history)
	})
}

type handler struct{ s *Service }

func optDevice(r *http.Request) (*uuid.UUID, error) {
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return &ids[0], nil
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dev, err := optDevice(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.List(r.Context(), dev, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, m)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in MaintenanceInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, m)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in MaintenanceInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, m)
}

func (h handler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.Delete(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) complete(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in CompleteInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.Complete(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, c)
}

func (h handler) history(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dev, err := optDevice(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.History(r.Context(), id, dev, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) status(w http.ResponseWriter, r *http.Request) {
	dev, err := optDevice(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if dev == nil {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "required"))
		return
	}
	items, err := h.s.Status(r.Context(), *dev)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"deviceId": dev, "items": items})
}
