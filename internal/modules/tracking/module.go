// Package tracking implements TC-07: the latest-position snapshot API, the
// WebSocket snapshot + sequenced delta stream with bounded per-client
// queues and access revalidation, per-user favorites, map layer settings
// and attribution, and the separation of connection status
// (online/offline/unknown) from motion status (moving/idle/stopped).
// Device entries carry course, status, motion, last update and live sensor
// values so the UI can implement search, sort, follow, fit-all,
// directional markers and clustering client side. Location sharing
// (TC-07-009) is provided by the sharing module.
package tracking

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// Module wires the tracking service into the module registry.
type Module struct {
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "tracking", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions", "identity"},
		Permissions:  []string{"tracking:read"},
		Routes: []string{"/api/v1/tracking/snapshot", "/api/v1/tracking/favorites", "/api/v1/tracking/map-config",
			"/ws/v1/tracking"},
		OwnedTables: []string{"tracking_favorites"},
		Description: "Live map snapshot, WebSocket deltas, favorites and map configuration",
	}
}

// Start implements module.Module.
func (m *Module) Start(context.Context) error { return nil }

// Stop closes all WebSocket streams (going away) within ctx.
func (m *Module) Stop(ctx context.Context) error { return m.Service.shutdown(ctx) }

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	s := m.Service
	r.Route("/tracking", func(r chi.Router) {
		r.Get("/snapshot", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			f := SnapshotFilter{Query: q.Get("q"), Connection: q.Get("status"), Motion: q.Get("motion"),
				Favorites: httpx.QueryBool(r, "favorites"), Sort: q.Get("sort")}
			snap, err := s.GetSnapshot(r.Context(), f)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			httpx.OK(w, snap)
		})
		r.Get("/favorites", func(w http.ResponseWriter, r *http.Request) {
			f, err := s.GetFavorites(r.Context())
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			httpx.OK(w, f)
		})
		r.Put("/favorites", func(w http.ResponseWriter, r *http.Request) {
			var in Favorites
			if err := httpx.Decode(w, r, &in, 64<<10); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			f, err := s.SetFavorites(r.Context(), in)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			httpx.OK(w, f)
		})
		r.Get("/map-config", func(w http.ResponseWriter, r *http.Request) {
			c, err := s.GetMapConfig(r.Context())
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			httpx.OK(w, c)
		})
	})
}

// WSRoutes implements module.WSRouter (/ws/v1/tracking).
func (m *Module) WSRoutes(r chi.Router) {
	r.Get("/tracking", m.Service.ServeWS)
}
