// Package auth defines the authenticated principal carried in request
// context, roles and flags, object types and the cross-module access
// interfaces. The identity module implements authentication and the
// permission graph; every module service performs explicit object-level
// checks through these interfaces (ADR-004).
package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Role is a tenant-level role (PRD users).
type Role string

const (
	RoleAdmin    Role = "admin"    // full access inside the tenant
	RoleManager  Role = "manager"  // manages own users within limits, sees linked objects
	RoleOperator Role = "operator" // operates linked objects, may send commands
	RoleViewer   Role = "viewer"   // read-only viewer
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleManager, RoleOperator, RoleViewer:
		return true
	}
	return false
}

// Rank orders roles for "may assign" checks.
func (r Role) Rank() int {
	switch r {
	case RoleAdmin:
		return 4
	case RoleManager:
		return 3
	case RoleOperator:
		return 2
	case RoleViewer:
		return 1
	}
	return 0
}

// Method describes how the principal authenticated.
type Method string

const (
	MethodSession Method = "session"
	MethodToken   Method = "token"
	MethodSystem  Method = "system"
)

// Principal is the authenticated actor.
type Principal struct {
	UserID         uuid.UUID `json:"userId"`
	TenantID       uuid.UUID `json:"tenantId"`
	Email          string    `json:"email"`
	Name           string    `json:"name"`
	Role           Role      `json:"role"`
	ServerAdmin    bool      `json:"serverAdmin"`
	Readonly       bool      `json:"readonly"`
	DeviceReadonly bool      `json:"deviceReadonly"`
	LimitCommands  bool      `json:"limitCommands"`
	// DeviceLimit / UserLimit are quotas (-1 = unlimited, 0 = none allowed).
	DeviceLimit int       `json:"deviceLimit"`
	UserLimit   int       `json:"userLimit"`
	Language    string    `json:"language,omitempty"`
	Timezone    string    `json:"timezone,omitempty"`
	Method      Method    `json:"method"`
	SessionID   string    `json:"-"`
	TokenID     uuid.UUID `json:"-"`
}

// Scope returns the RLS scope for this principal's tenant.
func (p *Principal) Scope() database.Scope { return database.Tenant(p.TenantID) }

// IsAdmin reports tenant administrator.
func (p *Principal) IsAdmin() bool { return p.Role == RoleAdmin }

// IsManager reports manager or admin.
func (p *Principal) IsManager() bool { return p.Role == RoleAdmin || p.Role == RoleManager }

// CanWrite reports whether the principal may modify any data.
func (p *Principal) CanWrite() bool { return !p.Readonly && p.Role != RoleViewer }

// CanWriteDevices reports whether device/group definitions may be modified.
func (p *Principal) CanWriteDevices() bool { return p.CanWrite() && !p.DeviceReadonly }

// CanSendCommands reports whether device commands may be issued.
func (p *Principal) CanSendCommands() bool {
	return !p.LimitCommands && p.Role != RoleViewer && !p.Readonly
}

// System returns a synthetic principal for internal jobs of a tenant.
func System(tenant uuid.UUID) *Principal {
	return &Principal{TenantID: tenant, Role: RoleAdmin, Method: MethodSystem, Name: "system", DeviceLimit: -1, UserLimit: -1}
}

type ctxKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the principal, if any.
func FromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(*Principal)
	return p, ok && p != nil
}

// Require returns the principal or ErrUnauthenticated.
func Require(ctx context.Context) (*Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return nil, httpx.ErrUnauthenticated
	}
	return p, nil
}

// RequireWrite returns the principal when it may write.
func RequireWrite(ctx context.Context) (*Principal, error) {
	p, err := Require(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanWrite() {
		return nil, httpx.Forbidden("read-only account")
	}
	return p, nil
}

// RequireAdmin returns the principal when it is a tenant admin.
func RequireAdmin(ctx context.Context) (*Principal, error) {
	p, err := Require(ctx)
	if err != nil {
		return nil, err
	}
	if !p.IsAdmin() || p.Readonly {
		return nil, httpx.Forbidden("administrator role required")
	}
	return p, nil
}

// RequireServerAdmin returns the principal when it is a server administrator.
func RequireServerAdmin(ctx context.Context) (*Principal, error) {
	p, err := Require(ctx)
	if err != nil {
		return nil, err
	}
	if !p.ServerAdmin || p.Readonly {
		return nil, httpx.Forbidden("server administrator required")
	}
	return p, nil
}

// ErrNotVisible is returned for objects outside the principal's permission
// set; handlers map it to 404 to avoid object enumeration.
var ErrNotVisible = httpx.ErrNotFound

// IsDenied reports authorization failures.
func IsDenied(err error) bool {
	return errors.Is(err, httpx.ErrForbidden) || errors.Is(err, httpx.ErrNotFound)
}
