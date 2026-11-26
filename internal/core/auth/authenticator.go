package auth

import (
	"context"
	"net/http"
)

// Authenticator is implemented by the identity module and used by the HTTP
// server, the tracking WebSocket and the upstream-compatibility adapter.
type Authenticator interface {
	// Authenticate resolves the principal from a session cookie or an API
	// token (Authorization: Bearer, or ?token= for WebSocket upgrades only).
	// It returns httpx.ErrUnauthenticated when no valid credential is present.
	Authenticate(r *http.Request) (*Principal, error)
	// Middleware authenticates, enforces CSRF for cookie sessions on unsafe
	// methods and stores the principal in the request context.
	Middleware(next http.Handler) http.Handler
	// Optional middleware stores the principal when present but never rejects.
	Optional(next http.Handler) http.Handler
	// Login verifies credentials (and TOTP when enabled), rotates and sets the
	// session cookie and returns the principal.
	Login(w http.ResponseWriter, r *http.Request, email, password, totpCode string) (*Principal, error)
	// LoginToken exchanges an API token for a cookie session (upstream
	// GET /api/session?token=).
	LoginToken(w http.ResponseWriter, r *http.Request, token string) (*Principal, error)
	// Logout revokes the current session and clears the cookie.
	Logout(w http.ResponseWriter, r *http.Request) error
	// Revalidate reloads the principal (role/flags/expiry/disabled) for
	// long-lived connections; returns an error when access must end.
	Revalidate(ctx context.Context, p *Principal) (*Principal, error)
}
