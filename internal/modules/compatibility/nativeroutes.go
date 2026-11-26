package compatibility

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

type chiRouter = chi.Router

// nativeFromRoutes returns a router serving native routes (relative to
// /api/v1) that requires a principal already in the request context. It is
// only ever reachable in-process (importer CLI, tests); never mount it on a
// listener.
func nativeFromRoutes(mount func(r chi.Router)) http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.NotFound("route")) })
	r.Group(func(g chi.Router) {
		g.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, ok := auth.FromContext(r.Context()); !ok {
					httpx.WriteError(w, r, httpx.ErrUnauthenticated)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		mount(g)
	})
	return r
}

// NativeFromRegistry builds the in-process, context-principal native handler
// from the authenticated routes (module.Router) of every enabled module.
func NativeFromRegistry(reg *module.Registry) (http.Handler, error) {
	var err error
	h := nativeFromRoutes(func(r chi.Router) {
		err = reg.MountRoutes(module.Mounts{Authed: r})
	})
	return h, err
}
