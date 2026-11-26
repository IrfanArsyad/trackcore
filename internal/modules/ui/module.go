// Package ui registers the embedded Vue application (TC-28) in the module
// graph. Static serving is delegated to an injected http.Handler (the SPA
// handler from internal/webassets) mounted at the server root as fallback.
package ui

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
)

// Module serves the single-page application.
type Module struct {
	module.Base
	spa http.Handler
}

// New creates the module with the SPA handler.
func New(spa http.Handler) *Module { return &Module{spa: spa} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{ID: "ui", Version: "1.0.0", Required: true, Dependencies: []string{"foundation"},
		Routes: []string{"/*"}, Description: "Embedded Vue 3 web application"}
}

// Handler returns the SPA handler used as the router NotFound fallback.
func (m *Module) Handler() http.Handler {
	if m.spa == nil {
		return http.NotFoundHandler()
	}
	return m.spa
}

// RootRoutes implements module.RootRouter (no explicit routes: the SPA is the
// router fallback so API 404s stay JSON).
func (m *Module) RootRoutes(chi.Router) {}
