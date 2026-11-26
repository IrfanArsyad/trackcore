package identity

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Tenant administration (server administrators only). Tenant rows are
// cross-tenant by nature, so these operations run in system scope after the
// server-admin check. Suspending a tenant ends all its sessions and blocks
// every login and API token of its users until it is reactivated.

func serverAudit(ctx context.Context, action string, id uuid.UUID, details map[string]any) audit.Entry {
	e := audit.FromContext(ctx, action, "tenant", id.String())
	e.TenantID = uuid.Nil // server-level entry, visible to server admins only
	e.Details = details
	return e
}

// ListTenants returns a page of tenants.
func (s *Service) ListTenants(ctx context.Context, q string, page httpx.Page) ([]*Tenant, string, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, "", err
	}
	var out []*Tenant
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.listTenants(ctx, tx, strings.TrimSpace(q), page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// GetTenant returns one tenant.
func (s *Service) GetTenant(ctx context.Context, id uuid.UUID) (*Tenant, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	var t *Tenant
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		t, err = s.repo.getTenant(ctx, tx, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("tenant")
	}
	return t, err
}

// CreateTenant creates a tenant and optionally its first administrator.
func (s *Service) CreateTenant(ctx context.Context, in TenantInput) (*Tenant, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	if err := in.Validate(true, s.cfg.Security.PasswordMinLength); err != nil {
		return nil, err
	}
	t := &Tenant{Name: str(in.Name), Status: TenantActive, Attributes: map[string]any{}}
	if in.Status.Set {
		t.Status = str(in.Status)
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		t.Attributes = *in.Attributes.Value
	}
	var admin *User
	if in.Admin != nil {
		admin = &User{Email: normalizeEmail(in.Admin.Email), Name: strings.TrimSpace(in.Admin.Name), Role: auth.RoleAdmin,
			DeviceLimit: -1, UserLimit: -1, Attributes: map[string]any{}}
		var err error
		if admin.passwordHash, err = s.hasher.Hash(in.Admin.Password); err != nil {
			return nil, err
		}
	}
	var created *Tenant
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insertTenant(ctx, tx, t); err != nil {
			return err
		}
		details := map[string]any{"name": created.Name}
		if admin != nil {
			admin.TenantID = created.ID
			u, err := s.repo.insertUser(ctx, tx, admin)
			if err != nil {
				return mapUserUnique(err)
			}
			details["adminId"] = u.ID
		}
		return audit.Record(ctx, tx, serverAudit(ctx, "tenant.create", created.ID, details))
	})
	return created, err
}

// UpdateTenant renames, suspends/reactivates or re-attributes a tenant.
func (s *Service) UpdateTenant(ctx context.Context, id uuid.UUID, in TenantInput) (*Tenant, error) {
	p, err := auth.RequireServerAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(false, s.cfg.Security.PasswordMinLength); err != nil {
		return nil, err
	}
	var updated *Tenant
	var revoked []uuid.UUID
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		t, err := s.repo.getTenant(ctx, tx, id)
		if database.IsNoRows(err) {
			return httpx.NotFound("tenant")
		}
		if err != nil {
			return err
		}
		before := t.Status
		if in.Name.Set {
			t.Name = str(in.Name)
		}
		if in.Status.Set {
			t.Status = str(in.Status)
		}
		if in.Attributes.Set {
			t.Attributes = map[string]any{}
			if in.Attributes.Value != nil {
				t.Attributes = *in.Attributes.Value
			}
		}
		if t.Status == TenantSuspended && id == p.TenantID {
			return httpx.Forbidden("you cannot suspend your own tenant")
		}
		if updated, err = s.repo.updateTenant(ctx, tx, t); err != nil {
			return err
		}
		if before != TenantSuspended && t.Status == TenantSuspended {
			if revoked, err = s.repo.deleteTenantSessions(ctx, tx, id); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, serverAudit(ctx, "tenant.update", id, map[string]any{"name": t.Name, "status": t.Status, "previousStatus": before}))
	})
	if err != nil {
		return nil, err
	}
	for _, u := range revoked {
		s.publishSessionRevoked(id, u, "")
	}
	if len(revoked) > 0 || (in.Status.Set && updated.Status == TenantSuspended) {
		s.publishPermissions(id, nil, true)
	}
	return updated, nil
}

// DeleteTenant deletes a tenant and (by cascade) all of its data.
func (s *Service) DeleteTenant(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireServerAdmin(ctx)
	if err != nil {
		return err
	}
	if id == p.TenantID {
		return httpx.Forbidden("you cannot delete your own tenant")
	}
	var users []uuid.UUID
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		t, err := s.repo.getTenant(ctx, tx, id)
		if database.IsNoRows(err) {
			return httpx.NotFound("tenant")
		}
		if err != nil {
			return err
		}
		if users, err = s.repo.tenantUserIDs(ctx, tx, id); err != nil {
			return err
		}
		if _, err := s.repo.deleteTenant(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, serverAudit(ctx, "tenant.delete", id, map[string]any{"name": t.Name, "users": len(users)}))
	})
	if err != nil {
		return err
	}
	for _, u := range users {
		s.publishSessionRevoked(id, u, "")
	}
	return nil
}
