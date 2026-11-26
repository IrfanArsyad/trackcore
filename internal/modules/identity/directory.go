package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// contracts.UserDirectory implementation (no principal checks: callers are
// internal consumers such as notifications and reports that already
// operate within a tenant).

// GetUser implements contracts.UserDirectory.
func (d directory) GetUser(ctx context.Context, tenant, id uuid.UUID) (contracts.UserInfo, error) {
	var u *User
	err := d.s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		u, err = d.s.loadUser(ctx, tx, tenant, id)
		return err
	})
	if err != nil {
		return contracts.UserInfo{}, err
	}
	return u.Info(), nil
}

// directory adapts Service to contracts.UserDirectory without clashing with
// the principal-checked GetUser of the HTTP API.
type directory struct{ s *Service }

// Directory returns the contracts.UserDirectory implementation.
func (s *Service) Directory() contracts.UserDirectory { return directory{s} }

// UsersForDevice implements contracts.UserDirectory: enabled, unexpired
// tenant admins plus users linked to the device or to any ancestor of its
// group.
func (d directory) UsersForDevice(ctx context.Context, tenant, deviceID uuid.UUID) ([]contracts.UserInfo, error) {
	var groups []uuid.UUID
	if dir := d.s.deviceDirectory(); dir != nil {
		info, err := dir.Get(ctx, tenant, deviceID)
		if err != nil && !errors.Is(err, httpx.ErrNotFound) {
			return nil, err
		}
		if err == nil && info.GroupID != nil {
			if groups, err = dir.GroupAncestors(ctx, tenant, *info.GroupID); err != nil {
				return nil, err
			}
		}
	}
	return d.collect(ctx, tenant, func(tx pgx.Tx) ([]uuid.UUID, error) {
		ids, err := d.s.repo.usersLinkedTo(ctx, tx, tenant, auth.ObjDevice, []uuid.UUID{deviceID})
		if err != nil || len(groups) == 0 {
			return ids, err
		}
		viaGroups, err := d.s.repo.usersLinkedTo(ctx, tx, tenant, auth.ObjGroup, groups)
		return append(ids, viaGroups...), err
	}, true)
}

// LinkedUsers implements contracts.UserDirectory: enabled users directly
// linked to the object.
func (d directory) LinkedUsers(ctx context.Context, tenant uuid.UUID, objectType string, id uuid.UUID) ([]contracts.UserInfo, error) {
	t := auth.ObjectType(objectType)
	if !t.Valid() {
		return nil, errInvalidType
	}
	return d.collect(ctx, tenant, func(tx pgx.Tx) ([]uuid.UUID, error) {
		return d.s.repo.usersLinkedTo(ctx, tx, tenant, t, []uuid.UUID{id})
	}, false)
}

func (d directory) collect(ctx context.Context, tenant uuid.UUID, ids func(pgx.Tx) ([]uuid.UUID, error), admins bool) ([]contracts.UserInfo, error) {
	now := d.s.now()
	out := []contracts.UserInfo{}
	err := d.s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		linked, err := ids(tx)
		if err != nil {
			return err
		}
		users, err := d.s.repo.getMany(ctx, tx, tenant, dedupe(linked))
		if err != nil {
			return err
		}
		if admins {
			as, err := d.s.repo.admins(ctx, tx, tenant)
			if err != nil {
				return err
			}
			users = append(as, users...)
		}
		seen := map[uuid.UUID]bool{}
		for _, u := range users {
			if seen[u.ID] || !u.Active(now) {
				continue
			}
			seen[u.ID] = true
			out = append(out, u.Info())
		}
		return nil
	})
	return out, err
}
