package identity

import (
	"context"

	"trackcore/internal/core/auth"
)

// Server settings (admin module, contracts.Settings) that override the static
// configuration for account provisioning. Every lookup is nil-safe: without a
// settings store (unit tests, admin module disabled) the static config and
// the historical defaults apply.
//
//	registration              security.registration (and !oidc.force)
//	registration.defaultRole  role of self-registered users (viewer|operator|manager)
//	registration.tenantId     tenant receiving self-registered users
//	limits.deviceLimit        device quota of new accounts (-1 = unlimited)
//	limits.userLimit          user quota of new managers (-1 = unlimited)

func (s *Service) settingBool(ctx context.Context, key string, def bool) bool {
	if s.d.Settings == nil {
		return def
	}
	var v bool
	if ok, err := s.d.Settings.Get(ctx, key, &v); err != nil || !ok {
		return def
	}
	return v
}

func (s *Service) settingInt(ctx context.Context, key string, def int) int {
	if s.d.Settings == nil {
		return def
	}
	var v int
	if ok, err := s.d.Settings.Get(ctx, key, &v); err != nil || !ok || v < -1 {
		return def
	}
	return v
}

func (s *Service) settingString(ctx context.Context, key, def string) string {
	if s.d.Settings == nil {
		return def
	}
	var v string
	if ok, err := s.d.Settings.Get(ctx, key, &v); err != nil || !ok {
		return def
	}
	return v
}

// registrationOpen reports whether self-registration is allowed.
func (s *Service) registrationOpen(ctx context.Context) bool {
	if s.cfg.OIDC.Enabled && s.cfg.OIDC.Force {
		return false
	}
	return s.settingBool(ctx, "registration", s.cfg.Security.Registration)
}

// registrationRole is the role of self-registered accounts. Administrator is
// never granted through self-registration, whatever the stored value.
func (s *Service) registrationRole(ctx context.Context) auth.Role {
	r := auth.Role(s.settingString(ctx, "registration.defaultRole", string(auth.RoleOperator)))
	if !r.Valid() || r == auth.RoleAdmin {
		return auth.RoleOperator
	}
	return r
}

// registrationTenant is the configured tenant id for self-registration ("" =
// fall back to the static configuration chain).
func (s *Service) registrationTenant(ctx context.Context) string {
	return s.settingString(ctx, "registration.tenantId", s.cfg.Security.RegistrationTenant)
}

// defaultDeviceLimit / defaultUserLimit are the quotas of new accounts.
func (s *Service) defaultDeviceLimit(ctx context.Context) int {
	return s.settingInt(ctx, "limits.deviceLimit", -1)
}

func (s *Service) defaultUserLimit(ctx context.Context) int {
	return s.settingInt(ctx, "limits.userLimit", -1)
}

// UserDefaults are the server-side defaults applied to new accounts when
// the create request omits deviceLimit / userLimit (GET /users/defaults).
type UserDefaults struct {
	// DeviceLimit is limits.deviceLimit (-1 = unlimited); administrators are
	// always unlimited.
	DeviceLimit int `json:"deviceLimit"`
	// UserLimit is limits.userLimit for new managers (-1 = unlimited, 0 =
	// may not create users); other roles get 0, administrators -1.
	UserLimit int `json:"userLimit"`
}

// UserDefaults returns the quota defaults for the user form. Tenant
// administrators only (the only accounts that may set quotas).
func (s *Service) UserDefaults(ctx context.Context) (*UserDefaults, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return &UserDefaults{DeviceLimit: s.defaultDeviceLimit(ctx), UserLimit: s.defaultUserLimit(ctx)}, nil
}

// quotasFor returns the default quotas for a new account of the given role:
// managers get limits.userLimit, administrators are unlimited, everybody else
// may not create users.
func (s *Service) quotasFor(ctx context.Context, role auth.Role) (deviceLimit, userLimit int) {
	deviceLimit = s.defaultDeviceLimit(ctx)
	switch role {
	case auth.RoleAdmin:
		return -1, -1
	case auth.RoleManager:
		return deviceLimit, s.defaultUserLimit(ctx)
	}
	return deviceLimit, 0
}
