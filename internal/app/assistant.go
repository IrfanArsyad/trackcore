package app

import (
	"trackcore/internal/core/egress"
	"trackcore/internal/core/module"
	"trackcore/internal/modules/assistant"
	"trackcore/internal/modules/compatibility"
)

// Optional AI assistant (ADR-015). The module is always registered (it
// answers GET /assistant/info with enabled=false when assistant.enabled is
// off). When enabled, its read-only tools call the native API in-process
// through the context-principal handler built from every enabled module's
// authenticated routes, so each tool call runs with the requesting user's
// permissions (same handlers, service authorisation and RLS as the UI).
func init() {
	optionalBuilders = append(optionalBuilders, func(a *App) module.Module {
		cfg := a.Cfg
		pol := egress.Policy{AllowPrivate: cfg.Egress.AllowPrivate, AllowHosts: cfg.Egress.AllowHosts, DenyHosts: cfg.Egress.DenyHosts,
			Timeout: cfg.Egress.Timeout.Duration, MaxResponseBytes: cfg.Egress.MaxResponseBytes}
		return assistant.New(assistant.Deps{DB: a.DB, Config: cfg.Assistant, Egress: pol, Log: a.Log})
	})
	afterHTTPHooks = append(afterHTTPHooks, func(a *App) {
		m, ok := a.Registry.Get("assistant")
		if !ok || !a.Registry.Enabled("assistant") {
			return
		}
		am, ok := m.(*assistant.Module)
		if !ok || !am.Enabled() {
			return
		}
		h, err := compatibility.NativeFromRegistry(a.Registry)
		if err != nil {
			a.Log.Error("assistant: native handler", "err", err)
			return
		}
		am.SetNative(h)
	})
}
