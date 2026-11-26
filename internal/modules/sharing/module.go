// Package sharing implements TC-24 (and TC-07-009): expiring, revocable,
// opaque location share tokens. Creating a share requires write
// capability and read access to every shared device; tokens are 32 random
// bytes (base64url) stored only as SHA-256; the public view is rate
// limited per client IP and per token, exposes only name, coordinates,
// speed, course, fix time and connection status, returns one constant 404
// for unknown/expired/revoked tokens and records every access (access log
// + audit entry).
package sharing

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the sharing service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "sharing", Version: "1.0.0", Required: false,
		Dependencies: []string{"identity", "tracking"},
		Permissions:  []string{"share:create", "share:revoke", "share:read"},
		Routes:       []string{"/api/v1/shares", "/api/v1/shares/{id}", "/api/v1/shares/{id}/access-log", "/api/v1/public/share/{token}"},
		OwnedTables:  []string{"shares", "share_devices", "share_access_log"},
		Description:  "Expiring, revocable location sharing with public minimal view",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	r.Route("/shares", func(r chi.Router) {
		r.Get("/", m.list)
		r.Post("/", m.create)
		r.Get("/{id}", m.get)
		r.Delete("/{id}", m.revoke)
		r.Get("/{id}/access-log", m.accessLog)
	})
}

// PublicRoutes implements module.PublicRouter (rate limited in the service).
func (m *Module) PublicRoutes(r chi.Router) {
	r.Get("/public/share/{token}", m.public)
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{Name: "sharing.purge", Every: 24 * time.Hour, Timeout: 10 * time.Minute,
		Run: func(ctx context.Context) error { _, err := m.Service.Purge(ctx); return err }}}
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 500)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := m.Service.List(r.Context(), page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := httpx.Decode(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sh, err := m.Service.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, sh)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sh, err := m.Service.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, sh)
}

func (m *Module) revoke(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := m.Service.Revoke(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) accessLog(w http.ResponseWriter, r *http.Request) {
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
	items, next, err := m.Service.AccessLog(r.Context(), id, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func clientIP(r *http.Request) string {
	if ip := httpx.ClientIP(r.Context()); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func (m *Module) public(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	devs, err := m.Service.PublicView(r.Context(), chi.URLParam(r, "token"), clientIP(r), r.UserAgent())
	if err != nil {
		if err == ErrRateLimited {
			w.Header().Set("Retry-After", strconv.Itoa(1))
		}
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, devs)
}
