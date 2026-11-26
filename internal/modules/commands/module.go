// Package commands implements TC-16: supported-command discovery per
// device protocol, saved commands with device/group links, schema-checked
// custom commands, idempotent requests, risky-command approval, fail-closed
// safe-state validation, online session routing with an offline queue,
// TCP and SMS delivery, expiry/timeout/retry, result correlation with
// commandResult events, and an audit record for every step.
//
// Provenance: org.traccar.model.Command (TYPE_*/KEY_*), QueuedCommand,
// database/CommandsManager and api/resource/CommandResource (Traccar
// v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
package commands

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the commands service into the module registry.
type Module struct {
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "commands", Version: "1.0.0", Required: false,
		Dependencies: []string{"devices", "protocolsdk", "identity"},
		Permissions:  []string{"command:send", "command:approve", "command:read", "command:saved:write"},
		Routes:       []string{"/api/v1/commands"},
		OwnedTables:  []string{"saved_commands", "command_devices", "command_groups", "commands", "command_transitions"},
		Description:  "Device commands: discovery, saved commands, approval, safe-state checks, delivery and results",
	}
}

// Start implements module.Module (registers the offline-queue flush).
func (m *Module) Start(ctx context.Context) error { return m.Service.Start(ctx) }

// Stop implements module.Module.
func (m *Module) Stop(ctx context.Context) error { return m.Service.Stop(ctx) }

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job { return []scheduler.Job{m.Service.Job()} }

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// ResultSink returns the contracts.CommandResultSink implementation.
func (m *Module) ResultSink() contracts.CommandResultSink { return m.Service }

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/commands", func(r chi.Router) {
		r.Get("/", h.list)
		r.Get("/types", h.types)
		r.Post("/send", h.send)
		r.Get("/saved", h.listSaved)
		r.Post("/saved", h.createSaved)
		r.Get("/saved/{id}", h.getSaved)
		r.Put("/saved/{id}", h.updateSaved)
		r.Delete("/saved/{id}", h.deleteSaved)
		r.Get("/{id}", h.get)
		r.Post("/{id}/approve", h.approve)
		r.Post("/{id}/cancel", h.cancel)
	})
}

type handler struct{ s *Service }

func optUUID(r *http.Request, name string) (*uuid.UUID, error) {
	ids, err := httpx.QueryUUIDs(r, name)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return &ids[0], nil
}

func (h handler) types(w http.ResponseWriter, r *http.Request) {
	dev, err := optUUID(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := h.s.Types(r.Context(), dev, httpx.QueryBool(r, "textChannel"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) send(w http.ResponseWriter, r *http.Request) {
	var in SendInput
	if err := httpx.Decode(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, created, err := h.s.Send(r.Context(), in, r.Header.Get("Idempotency-Key"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if created {
		httpx.Created(w, c)
		return
	}
	w.Header().Set("Idempotent-Replayed", "true")
	httpx.OK(w, c)
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dev, err := optUUID(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.List(r.Context(), ListFilter{DeviceID: dev, State: r.URL.Query().Get("state"), Page: page})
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
	c, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) approve(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.Approve(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.Cancel(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) listSaved(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dev, err := optUUID(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.ListSaved(r.Context(), dev, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getSaved(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.GetSaved(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) createSaved(w http.ResponseWriter, r *http.Request) {
	var in SavedInput
	if err := httpx.Decode(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.CreateSaved(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, c)
}

func (h handler) updateSaved(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in SavedInput
	if err := httpx.Decode(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.UpdateSaved(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) deleteSaved(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.DeleteSaved(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
