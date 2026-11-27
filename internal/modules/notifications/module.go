// Package notifications implements TC-15: notification rules (event type,
// alarm subtypes, geofence filter, calendar, always, device/group links),
// localized templates (en, id) with tenant overrides, the delivery ledger
// with exponential-backoff retry and history, and the channels web
// (notification.web bus), push (Web Push + VAPID), mail (SMTP, also
// contracts.Mailer), telegram, sms (HTTP gateway, also contracts.SMSSender),
// signed webhooks and saved commands. See CHANNELS.md for the upstream
// notificator inventory.
//
// Provenance: org.traccar.model.Notification, database/NotificationManager,
// notification/*, notificators/* and templates/notifications (Traccar
// v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
package notifications

import (
	"bytes"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Module wires the notifications service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "notifications", Version: "1.0.0", Required: false,
		Dependencies: []string{"events", "calendars"},
		Permissions:  []string{"notification:read", "notification:write", "notification:template:write"},
		Routes:       []string{"/api/v1/notifications"},
		OwnedTables: []string{"notifications", "notification_devices", "notification_groups", "notification_templates",
			"notification_deliveries", "push_subscriptions"},
		Description: "Notification rules, templates, channels, delivery retry and history",
	}
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{m.Service.Consumer(), m.Service.CalendarConsumer()}
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job { return m.Service.Jobs() }

// Links implements module.LinkProvider.
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Mailer returns the contracts.Mailer implementation (reports).
func (m *Module) Mailer() contracts.Mailer { return m.Service }

// SMS returns the contracts.SMSSender implementation (commands).
func (m *Module) SMS() contracts.SMSSender { return m.Service }

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/notifications", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/types", h.types)
		r.Get("/channels", h.channels)
		r.Post("/test", h.test)
		r.Get("/deliveries", h.deliveries)
		r.Get("/templates", h.templates)
		r.Get("/templates/{type}/{lang}", h.template)
		r.Put("/templates/{type}/{lang}", h.putTemplate)
		r.Delete("/templates/{type}/{lang}", h.deleteTemplate)
		r.Post("/push/subscribe", h.subscribe)
		r.Delete("/push/subscribe", h.unsubscribe)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
	})
}

type handler struct{ s *Service }

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.List(r.Context(), page)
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
	n, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, n)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in NotificationInput
	if err := httpx.Decode(w, r, &in, 32<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, n)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in NotificationInput
	if err := httpx.Decode(w, r, &in, 32<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, n)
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

func (h handler) types(w http.ResponseWriter, r *http.Request) {
	items, err := h.s.Types(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) channels(w http.ResponseWriter, r *http.Request) {
	items, err := h.s.Channels(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) test(w http.ResponseWriter, r *http.Request) {
	var in TestInput
	// the body is optional: decode whenever one is present, whatever the
	// framing (Content-Length or chunked)
	if r.Body != nil && r.Body != http.NoBody {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
		if err != nil {
			httpx.WriteError(w, r, httpx.ErrTooLarge)
			return
		}
		if len(bytes.TrimSpace(b)) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(b))
			if err := httpx.Decode(w, r, &in, 4<<10); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
	}
	res, err := h.s.Test(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(res, ""))
}

func (h handler) deliveries(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := DeliveryFilter{Status: r.URL.Query().Get("status"), Channel: r.URL.Query().Get("channel"), Page: page}
	if ids, err := httpx.QueryUUIDs(r, "notificationId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if len(ids) > 0 {
		f.NotificationID = &ids[0]
	}
	if ids, err := httpx.QueryUUIDs(r, "eventId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if len(ids) > 0 {
		f.EventID = &ids[0]
	}
	items, next, err := h.s.Deliveries(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) templates(w http.ResponseWriter, r *http.Request) {
	out, err := h.s.Templates(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

func (h handler) template(w http.ResponseWriter, r *http.Request) {
	out, err := h.s.Template(r.Context(), chi.URLParam(r, "type"), chi.URLParam(r, "lang"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

func (h handler) putTemplate(w http.ResponseWriter, r *http.Request) {
	var in TemplateInput
	if err := httpx.Decode(w, r, &in, 128<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.s.PutTemplate(r.Context(), chi.URLParam(r, "type"), chi.URLParam(r, "lang"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

func (h handler) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	if err := h.s.DeleteTemplate(r.Context(), chi.URLParam(r, "type"), chi.URLParam(r, "lang")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) subscribe(w http.ResponseWriter, r *http.Request) {
	var in SubscribeInput
	if err := httpx.Decode(w, r, &in, 8<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sub, err := h.s.Subscribe(r.Context(), in, r.UserAgent())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, sub)
}

func (h handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if err := httpx.Decode(w, r, &in, 8<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.Unsubscribe(r.Context(), in.Endpoint); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
