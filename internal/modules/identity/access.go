package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// Permission graph (TC-02-010 / TC-02-011), implementing auth.Access.
//
// Semantics follow upstream org.traccar.api.security.PermissionsService:
// administrators see every object of their tenant; other users see objects
// linked to them (user_links). Managers additionally see objects linked to
// users they manage, transitively (manager→user links with object_type
// "user"; the traversal is cycle-safe). Group links grant every nested group
// (ancestor lookup through the late-bound DeviceDirectory) and, for
// devices, every device whose group chain contains a linked group. Nothing
// is cached, so revoking a link removes derived access immediately.
// Missing permissions return httpx.NotFound so existence is never leaked.

var errInvalidType = httpx.Invalid("objectType", "unknown object type")

// subjects returns the users whose links grant p access: p itself plus,
// for managers, every transitively managed user.
func (s *Service) subjects(ctx context.Context, tx pgx.Tx, p *auth.Principal) ([]uuid.UUID, error) {
	out := []uuid.UUID{p.UserID}
	if p.Role == auth.RoleManager {
		managed, err := s.repo.managedClosure(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return nil, err
		}
		out = append(out, managed...)
	}
	return out, nil
}

// managedBy reports whether manager p transitively manages user id.
func (s *Service) managedBy(ctx context.Context, tx pgx.Tx, p *auth.Principal, id uuid.UUID) (bool, error) {
	if p.Role != auth.RoleManager {
		return false, nil
	}
	managed, err := s.repo.managedClosure(ctx, tx, p.TenantID, p.UserID)
	if err != nil {
		return false, err
	}
	return contains(managed, id), nil
}

// Visible implements auth.Access. For devices only direct links are
// returned; group-derived devices are resolved by auth.DeviceAccess.
func (s *Service) Visible(ctx context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p == nil {
		return nil, false, httpx.ErrUnauthenticated
	}
	if !t.Valid() {
		return nil, false, errInvalidType
	}
	if p.IsAdmin() {
		return nil, true, nil
	}
	var ids []uuid.UUID
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		ids, err = s.visibleTx(ctx, tx, p, t)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return ids, false, nil
}

func (s *Service) visibleTx(ctx context.Context, tx pgx.Tx, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, error) {
	if t == auth.ObjUser {
		out := []uuid.UUID{p.UserID}
		if p.Role == auth.RoleManager {
			managed, err := s.repo.managedClosure(ctx, tx, p.TenantID, p.UserID)
			if err != nil {
				return nil, err
			}
			out = append(out, managed...)
		}
		return out, nil
	}
	subj, err := s.subjects(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	return s.repo.linkedObjects(ctx, tx, p.TenantID, subj, t)
}

// CanRead implements auth.Access.
func (s *Service) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	if p == nil {
		return httpx.ErrUnauthenticated
	}
	if !t.Valid() {
		return errInvalidType
	}
	if t == auth.ObjUser {
		return s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error { return s.canReadUserTx(ctx, tx, p, id) })
	}
	if p.IsAdmin() {
		return nil
	}
	// Group ancestry comes from the devices module (its own transaction).
	candidates := []uuid.UUID{id}
	var groupChain []uuid.UUID
	if dir := s.deviceDirectory(); dir != nil {
		switch t {
		case auth.ObjGroup:
			chain, err := dir.GroupAncestors(ctx, p.TenantID, id)
			if err != nil {
				return err
			}
			candidates = append(candidates, chain...)
		case auth.ObjDevice:
			info, err := dir.Get(ctx, p.TenantID, id)
			if err != nil && !errors.Is(err, httpx.ErrNotFound) {
				return err
			}
			if err == nil && info.GroupID != nil {
				if groupChain, err = dir.GroupAncestors(ctx, p.TenantID, *info.GroupID); err != nil {
					return err
				}
			}
		}
	}
	return s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		subj, err := s.subjects(ctx, tx, p)
		if err != nil {
			return err
		}
		ok, err := s.repo.hasLink(ctx, tx, p.TenantID, subj, t, candidates)
		if err != nil {
			return err
		}
		if !ok && len(groupChain) > 0 {
			if ok, err = s.repo.hasLink(ctx, tx, p.TenantID, subj, auth.ObjGroup, groupChain); err != nil {
				return err
			}
		}
		if !ok {
			return httpx.NotFound(string(t))
		}
		return nil
	})
}

// canReadUserTx: admins see every user of the tenant, users see themselves,
// managers see the users they (transitively) manage.
func (s *Service) canReadUserTx(ctx context.Context, tx pgx.Tx, p *auth.Principal, id uuid.UUID) error {
	if _, err := s.loadUser(ctx, tx, p.TenantID, id); err != nil {
		return err
	}
	if p.IsAdmin() || id == p.UserID {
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

// CanWrite implements auth.Access: visibility plus write capability
// (Readonly/viewer never write; DeviceReadonly blocks devices and groups).
func (s *Service) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	if err := s.CanRead(ctx, p, t, id); err != nil {
		return err
	}
	if !p.CanWrite() {
		return httpx.Forbidden("read-only account")
	}
	if (t == auth.ObjDevice || t == auth.ObjGroup) && !p.CanWriteDevices() {
		return httpx.Forbidden("device modification not permitted for this account")
	}
	return nil
}

// GrantOwner implements auth.Access: links a newly created object to its
// creator inside the caller's transaction. Principals without a user row
// (system jobs) are ignored.
func (s *Service) GrantOwner(ctx context.Context, tx pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	if p == nil {
		return httpx.ErrUnauthenticated
	}
	if !t.Valid() {
		return errInvalidType
	}
	if p.UserID == uuid.Nil || p.Method == auth.MethodSystem || (t == auth.ObjUser && id == p.UserID) {
		return nil
	}
	_, err := s.repo.insertLink(ctx, tx, p.TenantID, p.UserID, t, id)
	return err
}

// RevokeObject implements auth.Access: removes every user link to a deleted
// object inside the caller's transaction.
func (s *Service) RevokeObject(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t auth.ObjectType, id uuid.UUID) error {
	if !t.Valid() {
		return errInvalidType
	}
	_, err := s.repo.deleteObjectLinks(ctx, tx, tenant, t, id)
	return err
}
