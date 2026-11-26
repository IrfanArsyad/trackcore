package app

import (
	"net/http"

	"trackcore/internal/core/module"
	"trackcore/internal/modules/compatibility"
	"trackcore/internal/modules/quality"
)

// optionalWiring builds the upstream-compatibility adapter (TC-29, gated by
// server.enableTraccarApi inside the module) and the manifest-only quality
// module (TC-31). The adapter gets the native /api/v1 handler after the HTTP
// router is built (afterHTTPHooks).
func (a *App) optionalWiring() []module.Module {
	idSvc := a.Identity.Service
	compat := compatibility.New(compatibility.Deps{DB: a.DB, Auth: idSvc, CSRFToken: idSvc.CSRFToken,
		DeviceAccess: a.Devices.Service, Bus: a.Bus, Config: a.Cfg, Version: a.Build.Version, Log: a.Log})
	a.Compat = compat
	return []module.Module{compat, quality.New()}
}

func init() {
	afterHTTPHooks = append(afterHTTPHooks, func(a *App) {
		if a.Compat != nil {
			if h, ok := a.native.(http.Handler); ok {
				a.Compat.SetNative(h)
			}
		}
	})
}
