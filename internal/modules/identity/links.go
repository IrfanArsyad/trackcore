package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// MaxBulkLinks bounds POST/DELETE /permissions/bulk.
const MaxBulkLinks = 1000

// Links implements module.LinkProvider: user→X handlers for every linkable
// object type, backed by user_links. user→user is the manager relation.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	out := make(map[auth.LinkKey]auth.LinkHandler, len(auth.AllObjectTypes))
	for _, t := range auth.AllObjectTypes {
		t := t
		out[auth.LinkKey{Owner: auth.ObjUser, Property: t}] = auth.LinkHandler{
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				if t == auth.ObjUser && owner == property {
					return httpx.Invalid("propertyId", "a user cannot be linked to itself")
				}
				if _, err := s.repo.getUser(ctx, tx, tenant, owner); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return httpx.NotFound("user")
					}
					return err
				}
				_, err := s.repo.insertLink(ctx, tx, tenant, owner, t, property)
				return err
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				_, err := s.repo.deleteLink(ctx, tx, tenant, owner, t, property)
				return err
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.listLinks(ctx, tx, tenant, owner, t)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.listOwners(ctx, tx, tenant, t, property)
			},
		}
	}
	return out
}

func (s *Service) validateLink(l Link) error {
	var v httpx.Validation
	v.Check(l.OwnerType.Valid(), "ownerType", "unknown object type")
	v.Check(l.PropertyType.Valid(), "propertyType", "unknown object type")
	v.Check(l.OwnerID != uuid.Nil, "ownerId", "required")
	v.Check(l.PropertyID != uuid.Nil, "propertyId", "required")
	if err := v.Err(); err != nil {
		return err
	}
	if _, ok := s.d.Links.Get(l.key()); !ok {
		return httpx.Invalid("propertyType", "linking "+string(l.PropertyType)+" to "+string(l.OwnerType)+" is not supported")
	}
	if l.OwnerType == l.PropertyType && l.OwnerID == l.PropertyID {
		return httpx.Invalid("propertyId", "an object cannot be linked to itself")
	}
	return nil
}

// canReadObject checks visibility and existence of a link endpoint.
func (s *Service) canReadObject(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	switch t {
	case auth.ObjDevice:
		if dir := s.deviceDirectory(); dir != nil {
			if _, err := dir.Get(ctx, p.TenantID, id); err != nil {
				if errors.Is(err, httpx.ErrNotFound) {
					return httpx.NotFound("device")
				}
				return err
			}
		}
		if da := s.deviceAccess(); da != nil {
			return da.CanReadDevice(ctx, p, id)
		}
	case auth.ObjGroup:
		if dir := s.deviceDirectory(); dir != nil {
			chain, err := dir.GroupAncestors(ctx, p.TenantID, id)
			if err != nil {
				return err
			}
			if len(chain) == 0 {
				return httpx.NotFound("group")
			}
		}
	}
	return s.CanRead(ctx, p, t, id)
}

func (s *Service) canWriteObject(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	if t == auth.ObjDevice {
		if err := s.canReadObject(ctx, p, t, id); err != nil {
			return err
		}
		if da := s.deviceAccess(); da != nil {
			return da.CanWriteDevice(ctx, p, id)
		}
	}
	if t == auth.ObjGroup {
		if err := s.canReadObject(ctx, p, t, id); err != nil {
			return err
		}
	}
	return s.CanWrite(ctx, p, t, id)
}

// authorizeLink enforces who may change a link (upstream
// PermissionsResource.checkPermission, tightened for managers):
//   - owner user: tenant admin, or a manager who manages the owner (managers
//     can never grant themselves anything);
//   - other owners: the caller must be able to write the owner;
//   - the property must be visible to the caller; non-admins may only hand
//     out management of users they manage themselves.
func (s *Service) authorizeLink(ctx context.Context, p *auth.Principal, l Link) error {
	if l.OwnerType == auth.ObjUser {
		if err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
			if _, err := s.loadUser(ctx, tx, p.TenantID, l.OwnerID); err != nil {
				return err
			}
			if p.IsAdmin() {
				return nil
			}
			if l.OwnerID == p.UserID {
				return httpx.Forbidden("you cannot change your own permissions")
			}
			ok, err := s.managedBy(ctx, tx, p, l.OwnerID)
			if err != nil {
				return err
			}
			if !ok {
				return httpx.NotFound("user")
			}
			return nil
		}); err != nil {
			return err
		}
	} else if err := s.canWriteObject(ctx, p, l.OwnerType, l.OwnerID); err != nil {
		return err
	}
	if l.PropertyType == auth.ObjUser && !p.IsAdmin() && l.PropertyID == p.UserID {
		return httpx.Forbidden("you cannot delegate management of yourself")
	}
	return s.canReadObject(ctx, p, l.PropertyType, l.PropertyID)
}

// ChangePermissions links (add) or unlinks the given pairs atomically.
func (s *Service) ChangePermissions(ctx context.Context, links []Link, add bool) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if len(links) == 0 {
		return httpx.Invalid("permissions", "at least one permission required")
	}
	if len(links) > MaxBulkLinks {
		return httpx.Invalid("permissions", "at most 1000 permissions per request")
	}
	for _, l := range links {
		if err := s.validateLink(l); err != nil {
			return err
		}
	}
	for _, l := range links {
		if err := s.authorizeLink(ctx, p, l); err != nil {
			if auth.IsDenied(err) {
				s.auditDenied(ctx, p, linkAction(add), l)
			}
			return err
		}
	}
	var affected []uuid.UUID
	all := false
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		for _, l := range links {
			h, _ := s.d.Links.Get(l.key())
			var err error
			if add {
				err = h.Link(ctx, tx, p.TenantID, l.OwnerID, l.PropertyID)
			} else {
				err = h.Unlink(ctx, tx, p.TenantID, l.OwnerID, l.PropertyID)
			}
			if err != nil {
				return mapLinkError(err)
			}
			if l.OwnerType == auth.ObjUser {
				managers, err := s.repo.managerClosure(ctx, tx, p.TenantID, l.OwnerID)
				if err != nil {
					return err
				}
				affected = append(affected, l.OwnerID)
				affected = append(affected, managers...)
			} else {
				all = true
			}
			e := audit.FromContext(ctx, linkAction(add), string(l.OwnerType), l.OwnerID.String())
			e.Details = map[string]any{"propertyType": l.PropertyType, "propertyId": l.PropertyID}
			if err := audit.Record(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publishPermissions(p.TenantID, affected, all)
	return nil
}

func linkAction(add bool) string {
	if add {
		return "permission.link"
	}
	return "permission.unlink"
}

func mapLinkError(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return err
	}
	switch {
	case database.IsForeignKeyViolation(err):
		return httpx.NotFound("object")
	case database.IsCheckViolation(err):
		return httpx.Invalid("propertyId", "invalid link")
	}
	return err
}

func (s *Service) auditDenied(ctx context.Context, p *auth.Principal, action string, l Link) {
	e := audit.FromContext(ctx, action, string(l.OwnerType), l.OwnerID.String())
	e.Outcome = audit.Denied
	e.Details = map[string]any{"propertyType": l.PropertyType, "propertyId": l.PropertyID}
	if err := s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error { return audit.Record(ctx, tx, e) }); err != nil {
		s.log.Warn("identity: audit denied permission change", "err", err)
	}
}

// ListPermissions returns links of an owner, optionally restricted to one
// property type. Non-admins only see owners they may read and properties
// they can see themselves.
func (s *Service) ListPermissions(ctx context.Context, ownerType auth.ObjectType, ownerID uuid.UUID, propertyType auth.ObjectType) ([]Link, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var v httpx.Validation
	v.Check(ownerType.Valid(), "ownerType", "unknown object type")
	v.Check(ownerID != uuid.Nil, "ownerId", "required")
	v.Check(propertyType == "" || propertyType.Valid(), "propertyType", "unknown object type")
	if err := v.Err(); err != nil {
		return nil, err
	}
	if err := s.canReadObject(ctx, p, ownerType, ownerID); err != nil {
		return nil, err
	}
	var keys []auth.LinkKey
	for _, k := range s.d.Links.Keys() {
		if k.Owner == ownerType && (propertyType == "" || k.Property == propertyType) {
			keys = append(keys, k)
		}
	}
	out := []Link{}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		for _, k := range keys {
			h, _ := s.d.Links.Get(k)
			if h.List == nil {
				continue
			}
			ids, err := h.List(ctx, tx, p.TenantID, ownerID)
			if err != nil {
				return err
			}
			for _, id := range ids {
				out = append(out, Link{OwnerType: k.Owner, OwnerID: ownerID, PropertyType: k.Property, PropertyID: id})
			}
		}
		return nil
	})
	if err != nil || p.IsAdmin() {
		return out, err
	}
	visible := out[:0]
	for _, l := range out {
		if err := s.canReadObject(ctx, p, l.PropertyType, l.PropertyID); err == nil {
			visible = append(visible, l)
		} else if !auth.IsDenied(err) {
			return nil, err
		}
	}
	return visible, nil
}

// ListPermissionOwners returns every owner→property link pointing at one
// property, across registered link kinds that provide ListOwners, optionally
// restricted to one owner type. The property must be readable by the caller;
// non-admins only see owners they may read themselves.
func (s *Service) ListPermissionOwners(ctx context.Context, propertyType auth.ObjectType, propertyID uuid.UUID, ownerType auth.ObjectType) ([]Link, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var v httpx.Validation
	v.Check(propertyType.Valid(), "propertyType", "unknown object type")
	v.Check(propertyID != uuid.Nil, "propertyId", "required")
	v.Check(ownerType == "" || ownerType.Valid(), "ownerType", "unknown object type")
	if err := v.Err(); err != nil {
		return nil, err
	}
	if err := s.canReadObject(ctx, p, propertyType, propertyID); err != nil {
		return nil, err
	}
	var keys []auth.LinkKey
	for _, k := range s.d.Links.Keys() {
		if k.Property == propertyType && (ownerType == "" || k.Owner == ownerType) {
			keys = append(keys, k)
		}
	}
	out := []Link{}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		for _, k := range keys {
			h, _ := s.d.Links.Get(k)
			if h.ListOwners == nil {
				continue
			}
			ids, err := h.ListOwners(ctx, tx, p.TenantID, propertyID)
			if err != nil {
				return err
			}
			for _, id := range ids {
				out = append(out, Link{OwnerType: k.Owner, OwnerID: id, PropertyType: k.Property, PropertyID: propertyID})
			}
		}
		return nil
	})
	if err != nil || p.IsAdmin() {
		return out, err
	}
	visible := out[:0]
	for _, l := range out {
		if err := s.canReadObject(ctx, p, l.OwnerType, l.OwnerID); err == nil {
			visible = append(visible, l)
		} else if !auth.IsDenied(err) {
			return nil, err
		}
	}
	return visible, nil
}
