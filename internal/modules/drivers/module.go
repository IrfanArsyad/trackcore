// Package drivers implements TC-17: driver CRUD with unique identifiers,
// RFID / iButton alias mapping (position enricher, Order 300), device and
// group assignment links, the historical device↔driver association with
// driverChanged events, and contracts.DriverReader for reports and
// notifications.
//
// Provenance: org.traccar.model.Driver and
// org.traccar.handler.events.DriverEventHandler (Traccar v6.17.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
package drivers

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
)

// Module wires the drivers service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "drivers", Version: "1.0.0", Required: false,
		Dependencies: []string{"devices", "telemetry"},
		Permissions:  []string{"driver:read", "driver:write"},
		Routes:       []string{"/api/v1/drivers"},
		OwnedTables:  []string{"drivers", "driver_identifiers", "driver_devices", "driver_groups", "driver_history"},
		Description:  "Drivers, RFID/iButton mapping, assignment and association history",
	}
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer { return []outbox.Consumer{m.Service.Consumer()} }

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Enrichers implements module.EnricherProvider.
func (m *Module) Enrichers() []contracts.PositionEnricher {
	return []contracts.PositionEnricher{m.Service.Enricher()}
}

// Reader returns the contracts.DriverReader implementation.
func (m *Module) Reader() contracts.DriverReader { return m.Service }

// MaxHistoryRange bounds GET /drivers/{id}/history.
const MaxHistoryRange = 366 * 24 * time.Hour

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/drivers", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Get("/{id}/history", h.history)
	})
}

type handler struct{ s *Service }

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := ListFilter{Query: r.URL.Query().Get("q"), Page: page}
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ids) > 0 {
		f.DeviceID = &ids[0]
	}
	items, next, err := h.s.List(r.Context(), f)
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
	d, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, d)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in DriverInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, d)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in DriverInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, d)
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

func (h handler) history(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	from, to, err := httpx.TimeRange(r, MaxHistoryRange)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := httpx.ParsePage(r, 500, 5000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.History(r.Context(), id, from, to, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}
