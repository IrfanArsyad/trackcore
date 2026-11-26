// Package orders implements TC-19: order CRUD with device assignment,
// from/to location description, a validated lifecycle
// (pending → assigned → in_progress → completed | cancelled) and an
// append-only history, with object permissions (auth.ObjOrder).
//
// Provenance: field set ported from org.traccar.model.Order (Traccar
// v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
package orders

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// Module wires the orders service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "orders", Version: "1.0.0", Required: false,
		Dependencies: []string{"devices", "identity"},
		Permissions:  []string{"order:read", "order:write"},
		Routes:       []string{"/api/v1/orders"},
		OwnedTables:  []string{"orders", "order_history"},
		Description:  "Orders with device assignment, lifecycle and history",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/orders", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Post("/{id}/transition", h.transition)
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
	f := ListFilter{Status: r.URL.Query().Get("status"), Query: r.URL.Query().Get("q"), Page: page}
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
	o, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in OrderInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, o)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in OrderInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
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

func (h handler) transition(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in TransitionInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.s.Transition(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

func (h handler) history(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := httpx.ParsePage(r, 200, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.History(r.Context(), id, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}
