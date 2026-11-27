// Package identity implements TC-02: secure bootstrap of the first
// administrator, password/OIDC/API-token authentication with rotating
// cookie sessions, CSRF and brute-force protection, Argon2id password
// hashing (with transparent upgrade of upstream Traccar PBKDF2 hashes) and
// reset, TOTP, user and tenant management with roles, flags, quotas and
// expiration, the tenant-isolated object permission graph (auth.Access)
// with inheritance and immediate revocation, the generic permissions API,
// contracts.UserDirectory and revalidation support for long-lived
// WebSocket connections.
package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the identity service into the module registry.
type Module struct {
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

var (
	_ module.Module       = (*Module)(nil)
	_ module.Router       = (*Module)(nil)
	_ module.PublicRouter = (*Module)(nil)
	_ module.LinkProvider = (*Module)(nil)
	_ module.JobProvider  = (*Module)(nil)
)

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "identity", Version: "1.0.0", Required: true, Dependencies: []string{"platform"},
		Permissions: []string{"user:read", "user:write", "tenant:admin", "permission:write", "token:write"},
		Routes: []string{"/api/v1/server/info", "/api/v1/setup", "/api/v1/session", "/api/v1/session/oidc",
			"/api/v1/password", "/api/v1/register", "/api/v1/account", "/api/v1/tokens", "/api/v1/sessions",
			"/api/v1/users", "/api/v1/tenants", "/api/v1/permissions"},
		OwnedTables: []string{"users", "user_links", "sessions", "api_tokens", "password_resets", "oidc_identities",
			"oidc_states", "login_attempts"},
		Description: "Authentication, sessions, users, tenants and the object permission graph",
	}
}

// Start announces the setup token while no account exists.
func (m *Module) Start(ctx context.Context) error {
	required, err := m.Service.SetupRequired(ctx)
	if err != nil {
		return fmt.Errorf("identity: check setup state: %w", err)
	}
	if required {
		if _, err := m.Service.ensureSetupToken(); err != nil {
			return err
		}
	}
	return nil
}

// Stop implements module.Module.
func (m *Module) Stop(context.Context) error { return nil }

// Links implements module.LinkProvider (user→X handlers on user_links).
func (m *Module) Links() map[auth.LinkKey]auth.LinkHandler { return m.Service.Links() }

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{Name: "identity.cleanup", Every: 10 * time.Minute, Timeout: 5 * time.Minute, RunAtStart: true,
		Run: m.Service.Cleanup}}
}

// Cleanup removes expired sessions, API tokens (after a 30 day grace period
// so that clients get a clear 401 meanwhile, which they would anyway),
// reset tokens, OIDC states and stale brute-force counters.
func (s *Service) Cleanup(ctx context.Context) error {
	now := s.now()
	idle := s.cfg.Security.SessionIdle.Duration
	if idle <= 0 {
		idle = 365 * 24 * time.Hour
	}
	var n int64
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		n, err = s.repo.cleanup(ctx, tx, now, now.Add(-idle), now.Add(-30*24*time.Hour), now.Add(-24*time.Hour))
		return err
	})
	if err == nil && n > 0 {
		s.log.Debug("identity cleanup", "removed", n)
	}
	return err
}

// Routes implements module.Router (authenticated, under /api/v1). Routes
// are registered flat because /session is shared with PublicRoutes.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Get("/session", h.getSession)
	r.Delete("/session", h.logout)
	r.Get("/account", h.getAccount)
	r.Put("/account", h.updateAccount)
	r.Put("/account/password", h.changePassword)
	r.Post("/account/totp", h.generateTOTP)
	r.Put("/account/totp", h.enableTOTP)
	r.Delete("/account/totp", h.disableTOTP)
	r.Get("/tokens", h.listTokens)
	r.Post("/tokens", h.createToken)
	r.Delete("/tokens/{id}", h.revokeToken)
	r.Get("/sessions", h.listSessions)
	r.Delete("/sessions/{id}", h.revokeSession)
	r.Get("/users", h.listUsers)
	r.Post("/users", h.createUser)
	r.Get("/users/defaults", h.userDefaults)
	r.Get("/users/{id}", h.getUser)
	r.Put("/users/{id}", h.updateUser)
	r.Delete("/users/{id}", h.deleteUser)
	r.Delete("/users/{id}/totp", h.resetUserTOTP)
	r.Get("/tenants", h.listTenants)
	r.Post("/tenants", h.createTenant)
	r.Get("/tenants/{id}", h.getTenant)
	r.Put("/tenants/{id}", h.updateTenant)
	r.Delete("/tenants/{id}", h.deleteTenant)
	r.Get("/permissions", h.listPermissions)
	r.Post("/permissions", h.changePermission(true))
	r.Delete("/permissions", h.changePermission(false))
	r.Post("/permissions/bulk", h.changePermissionsBulk(true))
	r.Delete("/permissions/bulk", h.changePermissionsBulk(false))
}

// PublicRoutes implements module.PublicRouter (unauthenticated, under
// /api/v1). Every route is rate limited per client IP.
func (m *Module) PublicRoutes(r chi.Router) {
	h := handler{m.Service}
	s := m.Service
	public := r.With(httpx.LimitByIP(s.limPublic))
	login := r.With(httpx.LimitByIP(s.limLogin))
	strict := r.With(httpx.LimitByIP(s.limStrict))
	public.Get("/server/info", h.serverInfo)
	strict.Post("/setup", h.setup)
	login.Post("/session", h.login)
	login.Get("/session/oidc/login", h.oidcLogin)
	login.Get("/session/oidc/callback", h.oidcCallback)
	strict.Post("/password/reset", h.resetRequest)
	login.Post("/password/update", h.resetUpdate)
	strict.Post("/register", h.register)
}
