package identity

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// User management (TC-02-007/008/009). Rules (upstream
// org.traccar.api.security.PermissionsService.checkUserUpdate and
// UserResource.add, adapted to roles):
//   - tenant admins manage every user of their tenant; managers manage the
//     users they created (manager→user link, transitive); everybody else
//     only reads themselves;
//   - nobody assigns a role ranked above their own; only server admins
//     grant or revoke serverAdmin;
//   - quotas (deviceLimit/userLimit) are admin-only; managers are bounded by
//     userLimit (-1 unlimited, 0 none) and their own expiration time;
//   - users cannot change their own role, flags, quotas or expiration and
//     cannot delete themselves; the last active admin of a tenant (and the
//     last server admin) can be neither demoted, disabled nor deleted;
//   - disabling, deleting, a role/serverAdmin change or an administrative
//     password reset revokes the target's sessions.

func mapUserUnique(err error) error {
	if database.IsUniqueViolation(err, "users_email_key") {
		return httpx.Conflict("a user with this email already exists")
	}
	return err
}

// ListUsers returns users the caller may manage.
func (s *Service) ListUsers(ctx context.Context, q string, page httpx.Page) ([]*User, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var out []*User
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var ids []uuid.UUID
		if !p.IsAdmin() {
			ids = []uuid.UUID{}
			if p.Role == auth.RoleManager {
				if ids, err = s.repo.managedClosure(ctx, tx, p.TenantID, p.UserID); err != nil {
					return err
				}
			}
			if len(ids) == 0 {
				return nil
			}
		}
		out, err = s.repo.listUsers(ctx, tx, p.TenantID, ids, q, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// GetUser returns one visible user.
func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (*User, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var u *User
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.canReadUserTx(ctx, tx, p, id); err != nil {
			return err
		}
		u, err = s.loadUser(ctx, tx, p.TenantID, id)
		return err
	})
	return u, err
}

func (s *Service) canManage(ctx context.Context, tx pgx.Tx, p *auth.Principal, id uuid.UUID) error {
	if p.IsAdmin() {
		return nil
	}
	ok, err := s.managedBy(ctx, tx, p, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("user")
	}
	return nil
}

// CreateUser creates a user in the caller's tenant.
func (s *Service) CreateUser(ctx context.Context, in UserInput) (*User, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.IsAdmin() && p.Role != auth.RoleManager {
		return nil, httpx.Forbidden("manager or administrator role required")
	}
	if err := in.Validate(true, s.cfg.Security.PasswordMinLength); err != nil {
		return nil, err
	}
	u := &User{TenantID: p.TenantID, Role: auth.RoleOperator, Attributes: map[string]any{}}
	if in.Role.Set {
		u.Role = *in.Role.Value
	}
	if u.Role.Rank() > p.Role.Rank() {
		return nil, httpx.Forbidden("cannot assign a role above your own")
	}
	// defaults: limits.deviceLimit / limits.userLimit (policy.go)
	u.DeviceLimit, u.UserLimit = s.quotasFor(ctx, u.Role)
	applyProfile(u, &in)
	applyFlags(u, &in)
	if in.ServerAdmin.Set && *in.ServerAdmin.Value && !p.ServerAdmin {
		return nil, httpx.Forbidden("only server administrators may grant server administration")
	}
	if in.ServerAdmin.Set {
		u.ServerAdmin = *in.ServerAdmin.Value
	}
	if !p.IsAdmin() && (in.DeviceLimit.Set || in.UserLimit.Set) {
		return nil, httpx.Forbidden("only administrators may set quotas")
	}
	if in.DeviceLimit.Set {
		u.DeviceLimit = *in.DeviceLimit.Value
	}
	if in.UserLimit.Set {
		u.UserLimit = *in.UserLimit.Value
	}
	if in.Password.Set {
		if u.passwordHash, err = s.hasher.Hash(*in.Password.Value); err != nil {
			return nil, err
		}
	}
	creator := p.UserID
	u.createdBy = &creator
	var created *User
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if !p.IsAdmin() {
			mgr, err := s.self(ctx, tx, p)
			if err != nil {
				return err
			}
			if err := s.checkManagerQuota(ctx, tx, p); err != nil {
				return err
			}
			// managed users inherit the manager's device quota and can never
			// outlive the manager (upstream checkUserUpdate).
			u.DeviceLimit, u.UserLimit = mgr.DeviceLimit, 0
			if mgr.ExpirationTime != nil {
				if !in.ExpirationTime.Set {
					t := *mgr.ExpirationTime
					u.ExpirationTime = &t
				} else if u.ExpirationTime == nil || u.ExpirationTime.After(*mgr.ExpirationTime) {
					return httpx.Forbidden("expiration time cannot exceed your own")
				}
			}
		}
		var err error
		if created, err = s.repo.insertUser(ctx, tx, u); err != nil {
			return mapUserUnique(err)
		}
		if !p.IsAdmin() {
			if _, err := s.repo.insertLink(ctx, tx, p.TenantID, p.UserID, auth.ObjUser, created.ID); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "user.create", "user", created.ID.String())
		e.Details = map[string]any{"email": created.Email, "role": created.Role, "serverAdmin": created.ServerAdmin}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	if !p.IsAdmin() {
		s.publishPermissions(p.TenantID, []uuid.UUID{p.UserID}, false)
	}
	s.publishUserChanged(p.TenantID, created.ID, "create")
	return created, nil
}

func (s *Service) checkManagerQuota(ctx context.Context, tx pgx.Tx, p *auth.Principal) error {
	if p.UserLimit < 0 {
		return nil
	}
	n, err := s.repo.countDirectManaged(ctx, tx, p.TenantID, p.UserID)
	if err != nil {
		return err
	}
	if n >= p.UserLimit {
		return httpx.ErrQuotaExceeded.WithDetails(map[string]int{"userLimit": p.UserLimit})
	}
	return nil
}

func applyProfile(u *User, in *UserInput) {
	if in.Email.Set {
		u.Email = normalizeEmail(str(in.Email))
	}
	if in.Name.Set {
		u.Name = str(in.Name)
	}
	if in.Phone.Set {
		u.Phone = str(in.Phone)
	}
	if in.Attributes.Set {
		u.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			u.Attributes = *in.Attributes.Value
		}
	}
	if in.Preferences.Set {
		u.Preferences = Preferences{}
		if in.Preferences.Value != nil {
			u.Preferences = *in.Preferences.Value
		}
	}
}

func applyFlags(u *User, in *UserInput) {
	for _, f := range []struct {
		o   Optional[bool]
		dst *bool
	}{{in.Readonly, &u.Readonly}, {in.DeviceReadonly, &u.DeviceReadonly}, {in.LimitCommands, &u.LimitCommands}, {in.Disabled, &u.Disabled}} {
		if f.o.Set && f.o.Value != nil {
			*f.dst = *f.o.Value
		}
	}
	if in.ExpirationTime.Set {
		if in.ExpirationTime.Value == nil {
			u.ExpirationTime = nil
		} else {
			t := in.ExpirationTime.Value.UTC()
			u.ExpirationTime = &t
		}
	}
}

func sameTimes(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// userChange summarises what an update touched.
type userChange struct {
	fields      []string
	privilege   bool // role / flags / quotas / expiration / serverAdmin
	revoke      bool // sessions must end
	permissions bool // visibility changed
}

// UpdateUser applies present fields under the rules above.
func (s *Service) UpdateUser(ctx context.Context, id uuid.UUID, in UserInput) (*User, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(false, s.cfg.Security.PasswordMinLength); err != nil {
		return nil, err
	}
	self := id == p.UserID
	if self && in.Password.Set {
		return nil, httpx.Forbidden("change your own password with PUT /account/password")
	}
	var newHash string
	if in.Password.Set {
		if newHash, err = s.hasher.Hash(*in.Password.Value); err != nil {
			return nil, err
		}
	}
	if in.ServerAdmin.Set && !p.ServerAdmin {
		return nil, httpx.Forbidden("only server administrators may change server administration")
	}
	var updated *User
	var ch userChange
	var managers []uuid.UUID
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, id)
		if database.IsNoRows(err) {
			return httpx.NotFound("user")
		}
		if err != nil {
			return err
		}
		if !self {
			if err := s.canManage(ctx, tx, p, id); err != nil {
				return err
			}
			if u.Role.Rank() > p.Role.Rank() {
				return httpx.Forbidden("cannot modify a user with a higher role")
			}
		}
		before := *u
		applyProfile(u, &in)
		applyFlags(u, &in)
		if in.Role.Set {
			u.Role = *in.Role.Value
		}
		if in.ServerAdmin.Set {
			u.ServerAdmin = *in.ServerAdmin.Value
		}
		if in.DeviceLimit.Set {
			u.DeviceLimit = *in.DeviceLimit.Value
		}
		if in.UserLimit.Set {
			u.UserLimit = *in.UserLimit.Value
		}
		ch = diffUser(&before, u, newHash != "")
		if err := s.authorizeUserChange(ctx, tx, p, self, &before, u); err != nil {
			return err
		}
		if ch.revoke && before.ServerAdmin && (!u.ServerAdmin || u.Disabled) {
			if err := s.ensureOtherServerAdmin(ctx, u.ID); err != nil {
				return err
			}
		}
		if updated, err = s.repo.updateUser(ctx, tx, u); err != nil {
			return mapUserUnique(err)
		}
		if newHash != "" {
			if err := s.repo.setPassword(ctx, tx, p.TenantID, id, newHash); err != nil {
				return err
			}
			updated.HasPassword = true
		}
		if ch.revoke {
			if _, err := s.repo.deleteUserSessions(ctx, tx, p.TenantID, id, uuid.Nil); err != nil {
				return err
			}
		}
		if ch.permissions {
			if managers, err = s.repo.managerClosure(ctx, tx, p.TenantID, id); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "user.update", "user", id.String())
		e.Details = map[string]any{"fields": ch.fields, "role": updated.Role, "disabled": updated.Disabled}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	if ch.revoke {
		s.publishSessionRevoked(p.TenantID, id, "")
	}
	if ch.permissions {
		s.publishPermissions(p.TenantID, append(managers, id), false)
	}
	s.publishUserChanged(p.TenantID, id, "update")
	return updated, nil
}

func diffUser(a, b *User, password bool) userChange {
	var c userChange
	add := func(cond bool, f string) {
		if cond {
			c.fields = append(c.fields, f)
		}
	}
	add(a.Email != b.Email, "email")
	add(a.Name != b.Name, "name")
	add(a.Phone != b.Phone, "phone")
	add(a.Role != b.Role, "role")
	add(a.ServerAdmin != b.ServerAdmin, "serverAdmin")
	add(a.Readonly != b.Readonly, "readonly")
	add(a.DeviceReadonly != b.DeviceReadonly, "deviceReadonly")
	add(a.LimitCommands != b.LimitCommands, "limitCommands")
	add(a.Disabled != b.Disabled, "disabled")
	add(!sameTimes(a.ExpirationTime, b.ExpirationTime), "expirationTime")
	add(a.DeviceLimit != b.DeviceLimit, "deviceLimit")
	add(a.UserLimit != b.UserLimit, "userLimit")
	add(password, "password")
	sort.Strings(c.fields)
	for _, f := range c.fields {
		switch f {
		case "role", "serverAdmin", "readonly", "deviceReadonly", "limitCommands", "disabled", "expirationTime", "deviceLimit", "userLimit":
			c.privilege = true
		}
		switch f {
		case "role", "serverAdmin", "password":
			c.revoke = true
		case "disabled":
			c.revoke = c.revoke || b.Disabled
		}
		if f == "role" {
			c.permissions = true
		}
	}
	return c
}

// authorizeUserChange enforces role ranks, self-service limits, quotas,
// expiration bounds and the last-admin invariant.
func (s *Service) authorizeUserChange(ctx context.Context, tx pgx.Tx, p *auth.Principal, self bool, before, after *User) error {
	if after.Role.Rank() > p.Role.Rank() {
		return httpx.Forbidden("cannot assign a role above your own")
	}
	privileged := before.Role != after.Role || before.Readonly != after.Readonly || before.DeviceReadonly != after.DeviceReadonly ||
		before.LimitCommands != after.LimitCommands || before.Disabled != after.Disabled ||
		!sameTimes(before.ExpirationTime, after.ExpirationTime)
	if self && privileged && !p.IsAdmin() {
		return httpx.Forbidden("you cannot change your own role, restrictions or expiration")
	}
	if self && before.Disabled != after.Disabled && after.Disabled {
		return httpx.Forbidden("you cannot disable your own account")
	}
	if (before.DeviceLimit != after.DeviceLimit || before.UserLimit != after.UserLimit) && !p.IsAdmin() {
		return httpx.Forbidden("only administrators may change quotas")
	}
	if !p.IsAdmin() && !sameTimes(before.ExpirationTime, after.ExpirationTime) {
		mgr, err := s.self(ctx, tx, p)
		if err != nil {
			return err
		}
		if mgr.ExpirationTime != nil && (after.ExpirationTime == nil || after.ExpirationTime.After(*mgr.ExpirationTime)) {
			return httpx.Forbidden("expiration time cannot exceed your own")
		}
	}
	now := s.now()
	if before.Role == auth.RoleAdmin && before.Active(now) && (after.Role != auth.RoleAdmin || !after.Active(now)) {
		n, err := s.repo.countOtherActiveAdmins(ctx, tx, after.TenantID, after.ID, now)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.Conflict("the last administrator of a tenant cannot be demoted, disabled or expired")
		}
	}
	return nil
}

// ensureOtherServerAdmin refuses to remove the last active server admin.
func (s *Service) ensureOtherServerAdmin(ctx context.Context, id uuid.UUID) error {
	var n int
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		n, err = s.repo.countOtherServerAdmins(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.Conflict("the last server administrator cannot be removed")
	}
	return nil
}

// ResetUserTOTP removes another user's second factor (lost authenticator).
// Allowed for the same callers as UpdateUser on that user (tenant admins;
// managers for users they manage, never above their own role); only server
// administrators may reset a server administrator. Callers use
// DELETE /account/totp for themselves. Every session of the target is
// revoked; with security.totpEnforce the next login is restricted to
// enrolment again.
func (s *Service) ResetUserTOTP(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if id == p.UserID {
		return httpx.Forbidden("reset your own two-factor authentication on the account page")
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, id)
		if database.IsNoRows(err) {
			return httpx.NotFound("user")
		}
		if err != nil {
			return err
		}
		if err := s.canManage(ctx, tx, p, id); err != nil {
			return err
		}
		if u.Role.Rank() > p.Role.Rank() {
			return httpx.Forbidden("cannot modify a user with a higher role")
		}
		if u.ServerAdmin && !p.ServerAdmin {
			return httpx.Forbidden("only server administrators may reset a server administrator")
		}
		if u.totpSecret == "" && u.totpPending == "" {
			return httpx.Conflict("two-factor authentication is not enabled")
		}
		if err := s.repo.setTOTP(ctx, tx, p.TenantID, id, nil, nil, 0); err != nil {
			return err
		}
		if _, err := s.repo.deleteUserSessions(ctx, tx, p.TenantID, id, uuid.Nil); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "user.totp_reset", "user", id.String())
		e.Details = map[string]any{"email": u.Email, "wasEnabled": u.totpSecret != ""}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return err
	}
	s.publishSessionRevoked(p.TenantID, id, "")
	s.publishUserChanged(p.TenantID, id, "update")
	return nil
}

// DeleteUser removes a user (sessions, tokens and links cascade).
func (s *Service) DeleteUser(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if id == p.UserID {
		return httpx.Forbidden("you cannot delete your own account")
	}
	var managers []uuid.UUID
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, id)
		if database.IsNoRows(err) {
			return httpx.NotFound("user")
		}
		if err != nil {
			return err
		}
		if err := s.canManage(ctx, tx, p, id); err != nil {
			return err
		}
		if u.Role.Rank() > p.Role.Rank() {
			return httpx.Forbidden("cannot delete a user with a higher role")
		}
		if u.ServerAdmin {
			if !p.ServerAdmin {
				return httpx.Forbidden("only server administrators may delete a server administrator")
			}
			if err := s.ensureOtherServerAdmin(ctx, id); err != nil {
				return err
			}
		}
		now := s.now()
		if u.Role == auth.RoleAdmin && u.Active(now) {
			n, err := s.repo.countOtherActiveAdmins(ctx, tx, p.TenantID, id, now)
			if err != nil {
				return err
			}
			if n == 0 {
				return httpx.Conflict("the last administrator of a tenant cannot be deleted")
			}
		}
		if managers, err = s.repo.managerClosure(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		if _, err := s.repo.deleteObjectLinks(ctx, tx, p.TenantID, auth.ObjUser, id); err != nil {
			return err
		}
		if _, err := s.repo.deleteUser(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "user.delete", "user", id.String())
		e.Details = map[string]any{"email": u.Email}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return err
	}
	s.publishSessionRevoked(p.TenantID, id, "")
	s.publishPermissions(p.TenantID, managers, false)
	s.publishUserChanged(p.TenantID, id, "delete")
	return nil
}
