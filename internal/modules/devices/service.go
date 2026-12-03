package devices

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the devices service.
type Deps struct {
	DB       *database.DB
	Access   auth.Access
	Outbox   *outbox.Outbox     // optional (device.status durable fan-out)
	Bus      *eventbus.Bus      // optional (live updates)
	Settings contracts.Settings // optional (server default attributes)
	// RegisterCategory and RegisterGroup (UUID or legacy numeric id) are
	// applied to auto-registered devices (tracking.registerUnknown*).
	RegisterCategory string
	RegisterGroup    string
	Log              *slog.Logger
	Now              func() time.Time
}

// Service implements device/group management, contracts.DeviceDirectory and
// auth.DeviceAccess.
type Service struct {
	d    Deps
	repo repo

	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}

type cacheEntry struct {
	ref contracts.DeviceRef
	exp time.Time
}

const cacheTTL = 30 * time.Second

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{d: d, cache: map[string]cacheEntry{}}
}

var (
	_ contracts.DeviceDirectory = directory{}
	_ auth.DeviceAccess         = (*Service)(nil)
)

// ------------------------------------------------------------ access

// visibleGroups returns visible group IDs (linked groups + descendants) or nil for all.
func (s *Service) visibleGroups(ctx context.Context, tx pgx.Tx, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjGroup)
	if err != nil || all {
		return nil, err
	}
	if len(ids) == 0 {
		return []uuid.UUID{}, nil
	}
	return s.repo.descendants(ctx, tx, p.TenantID, ids)
}

// visibleDevicesTx returns visible device IDs or nil for all.
func (s *Service) visibleDevicesTx(ctx context.Context, tx pgx.Tx, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjDevice)
	if err != nil {
		return nil, err
	}
	if all {
		return nil, nil
	}
	groups, err := s.visibleGroups(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	set := map[uuid.UUID]struct{}{}
	for _, id := range ids {
		set[id] = struct{}{}
	}
	if len(groups) > 0 {
		inGroups, err := s.repo.devicesInGroups(ctx, tx, p.TenantID, groups)
		if err != nil {
			return nil, err
		}
		for _, id := range inGroups {
			set[id] = struct{}{}
		}
	}
	out := make([]uuid.UUID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out, nil
}

// VisibleDevices implements auth.DeviceAccess.
func (s *Service) VisibleDevices(ctx context.Context, p *auth.Principal) (ids []uuid.UUID, all bool, err error) {
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ids, err = s.visibleDevicesTx(ctx, tx, p)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	if ids == nil {
		return nil, true, nil
	}
	return ids, false, nil
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// CanReadDevice implements auth.DeviceAccess (404 when not visible).
func (s *Service) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	ids, all, err := s.VisibleDevices(ctx, p)
	if err != nil {
		return err
	}
	if !all {
		if !contains(ids, id) {
			return httpx.NotFound("device")
		}
		return nil
	}
	// tenant admins see every device of their tenant — but only of their tenant
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var one int
		return tx.QueryRow(ctx, `SELECT 1 FROM devices WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&one)
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("device")
	}
	return err
}

// CanWriteDevice implements auth.DeviceAccess.
func (s *Service) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if err := s.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if !p.CanWriteDevices() {
		return httpx.Forbidden("device modification not permitted for this account")
	}
	return nil
}

func (s *Service) checkGroupVisible(ctx context.Context, tx pgx.Tx, p *auth.Principal, gid *uuid.UUID) error {
	if gid == nil {
		return nil
	}
	if _, err := s.repo.getGroup(ctx, tx, p.TenantID, *gid); err != nil {
		if database.IsNoRows(err) {
			return httpx.Invalid("groupId", "group not found")
		}
		return err
	}
	vis, err := s.visibleGroups(ctx, tx, p)
	if err != nil {
		return err
	}
	if vis != nil && !contains(vis, *gid) {
		return httpx.Invalid("groupId", "group not found")
	}
	return nil
}

// ------------------------------------------------------------ devices

// List returns a page of visible devices.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Device, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var out []*Device
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		vis, err := s.visibleDevicesTx(ctx, tx, p)
		if err != nil {
			return err
		}
		var groupDevices []uuid.UUID
		if f.GroupID != nil {
			sub, err := s.repo.descendants(ctx, tx, p.TenantID, []uuid.UUID{*f.GroupID})
			if err != nil {
				return err
			}
			if groupDevices, err = s.repo.devicesInGroups(ctx, tx, p.TenantID, sub); err != nil {
				return err
			}
			if groupDevices == nil {
				groupDevices = []uuid.UUID{}
			}
		}
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, f, groupDevices)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := f.Page.Next(len(out))
	return httpx.Trim(out, f.Page), next, nil
}

// Get returns one visible device.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Device, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.CanReadDevice(ctx, p, id); err != nil {
		return nil, err
	}
	var d *Device
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		d, err = s.repo.getDevice(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("device")
	}
	return d, err
}

func applyDevice(d *Device, in *DeviceInput) {
	if in.UniqueID.Set {
		d.UniqueID = str(in.UniqueID)
	}
	if in.Name.Set {
		d.Name = str(in.Name)
	}
	if in.GroupID.Set {
		d.GroupID = in.GroupID.Value
	}
	if in.CalendarID.Set {
		d.CalendarID = in.CalendarID.Value
	}
	if in.Phone.Set {
		d.Phone = str(in.Phone)
	}
	if in.Model.Set {
		d.Model = str(in.Model)
	}
	if in.Contact.Set {
		d.Contact = str(in.Contact)
	}
	if in.Category.Set {
		d.Category = str(in.Category)
	}
	if in.Disabled.Set && in.Disabled.Value != nil {
		d.Disabled = *in.Disabled.Value
	}
	if in.ExpirationTime.Set {
		if in.ExpirationTime.Value == nil {
			d.ExpirationTime = nil
		} else {
			t := in.ExpirationTime.Value.UTC()
			d.ExpirationTime = &t
		}
	}
	if in.Attributes.Set {
		d.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			d.Attributes = *in.Attributes.Value
		}
	}
}

func mapUnique(err error) error {
	if database.IsUniqueViolation(err, "devices_unique_id") {
		return httpx.Conflict("a device with this identifier is already registered")
	}
	return err
}

// Create registers a device and links it to its creator.
func (s *Service) Create(ctx context.Context, in DeviceInput) (*Device, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanWriteDevices() {
		return nil, httpx.Forbidden("device modification not permitted for this account")
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	d := &Device{TenantID: p.TenantID, Attributes: map[string]any{}}
	applyDevice(d, &in)
	if !p.IsAdmin() && d.ExpirationTime != nil {
		return nil, httpx.Forbidden("only administrators may set device expiration")
	}
	var created *Device
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.checkGroupVisible(ctx, tx, p, d.GroupID); err != nil {
			return err
		}
		if !p.IsAdmin() && p.DeviceLimit >= 0 {
			vis, err := s.visibleDevicesTx(ctx, tx, p)
			if err != nil {
				return err
			}
			if len(vis) >= p.DeviceLimit {
				return httpx.ErrQuotaExceeded.WithDetails(map[string]int{"deviceLimit": p.DeviceLimit})
			}
		}
		var err error
		created, err = s.repo.insertDevice(ctx, tx, d)
		if err != nil {
			return mapUnique(err)
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjDevice, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "device.create", "device", created.ID.String())
		e.Details = map[string]any{"uniqueId": created.UniqueID, "name": created.Name}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.invalidate(created.UniqueID)
	s.publishChanged(p.TenantID, created.ID, "create")
	return created, nil
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in DeviceInput) (*Device, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.CanWriteDevice(ctx, p, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *Device
	var oldUnique string
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		d, err := s.repo.getDeviceForUpdate(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		oldUnique = d.UniqueID
		before := *d
		applyDevice(d, &in)
		if in.GroupID.Set {
			if err := s.checkGroupVisible(ctx, tx, p, d.GroupID); err != nil {
				return err
			}
		}
		if !p.IsAdmin() && in.ExpirationTime.Set && !sameTime(before.ExpirationTime, d.ExpirationTime) {
			return httpx.Forbidden("only administrators may change device expiration")
		}
		if updated, err = s.repo.updateDevice(ctx, tx, d); err != nil {
			return mapUnique(err)
		}
		e := audit.FromContext(ctx, "device.update", "device", id.String())
		e.Details = map[string]any{"uniqueId": updated.UniqueID}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("device")
	}
	if err != nil {
		return nil, err
	}
	s.invalidate(oldUnique, updated.UniqueID)
	s.publishChanged(p.TenantID, id, "update")
	return updated, nil
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// Delete removes a device (positions and dependent rows cascade).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.CanWriteDevice(ctx, p, id); err != nil {
		return err
	}
	var uniqueID string
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		d, err := s.repo.getDeviceForUpdate(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		uniqueID = d.UniqueID
		if _, err := s.repo.deleteDevice(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjDevice, id); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "device.delete", "device", id.String())
		e.Details = map[string]any{"uniqueId": uniqueID}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("device")
	}
	if err != nil {
		return err
	}
	s.invalidate(uniqueID)
	s.publishChanged(p.TenantID, id, "delete")
	return nil
}

// EffectiveAttributesFor returns merged attributes for a visible device.
func (s *Service) EffectiveAttributesFor(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.CanReadDevice(ctx, p, id); err != nil {
		return nil, err
	}
	return s.EffectiveAttributes(ctx, p.TenantID, id)
}

// ------------------------------------------------------------ groups

// ListGroups returns visible groups.
func (s *Service) ListGroups(ctx context.Context) ([]*Group, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var out []*Group
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		vis, err := s.visibleGroups(ctx, tx, p)
		if err != nil {
			return err
		}
		out, err = s.repo.listGroups(ctx, tx, p.TenantID, vis)
		return err
	})
	return out, err
}

func (s *Service) requireGroup(ctx context.Context, tx pgx.Tx, p *auth.Principal, id uuid.UUID) (*Group, error) {
	g, err := s.repo.getGroup(ctx, tx, p.TenantID, id)
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("group")
	}
	if err != nil {
		return nil, err
	}
	vis, err := s.visibleGroups(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	if vis != nil && !contains(vis, id) {
		return nil, httpx.NotFound("group")
	}
	return g, nil
}

// GetGroup returns one visible group.
func (s *Service) GetGroup(ctx context.Context, id uuid.UUID) (*Group, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var g *Group
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		g, err = s.requireGroup(ctx, tx, p, id)
		return err
	})
	return g, err
}

func applyGroup(g *Group, in *GroupInput) {
	if in.Name.Set {
		g.Name = str(in.Name)
	}
	if in.ParentID.Set {
		g.ParentID = in.ParentID.Value
	}
	if in.Attributes.Set {
		g.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			g.Attributes = *in.Attributes.Value
		}
	}
}

// CreateGroup creates a group (parent must be visible).
func (s *Service) CreateGroup(ctx context.Context, in GroupInput) (*Group, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanWriteDevices() {
		return nil, httpx.Forbidden("group modification not permitted for this account")
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	g := &Group{TenantID: p.TenantID, Attributes: map[string]any{}}
	applyGroup(g, &in)
	var created *Group
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if g.ParentID != nil {
			if _, err := s.requireGroup(ctx, tx, p, *g.ParentID); err != nil {
				return httpx.Invalid("parentId", "group not found")
			}
		}
		var err error
		if created, err = s.repo.insertGroup(ctx, tx, g); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjGroup, created.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "group.create", "group", created.ID.String()))
	})
	return created, err
}

// UpdateGroup updates a group, preventing hierarchy cycles.
func (s *Service) UpdateGroup(ctx context.Context, id uuid.UUID, in GroupInput) (*Group, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanWriteDevices() {
		return nil, httpx.Forbidden("group modification not permitted for this account")
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *Group
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		g, err := s.requireGroup(ctx, tx, p, id)
		if err != nil {
			return err
		}
		applyGroup(g, &in)
		if in.ParentID.Set && g.ParentID != nil {
			if *g.ParentID == id {
				return httpx.Invalid("parentId", "a group cannot be its own parent")
			}
			if _, err := s.requireGroup(ctx, tx, p, *g.ParentID); err != nil {
				return httpx.Invalid("parentId", "group not found")
			}
			sub, err := s.repo.descendants(ctx, tx, p.TenantID, []uuid.UUID{id})
			if err != nil {
				return err
			}
			if contains(sub, *g.ParentID) {
				return httpx.Invalid("parentId", "would create a cycle in the group hierarchy")
			}
		}
		if updated, err = s.repo.updateGroup(ctx, tx, g); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "group.update", "group", id.String()))
	})
	return updated, err
}

// DeleteGroup deletes a group; children and devices move to its parent.
func (s *Service) DeleteGroup(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if !p.CanWriteDevices() {
		return httpx.Forbidden("group modification not permitted for this account")
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.requireGroup(ctx, tx, p, id); err != nil {
			return err
		}
		if _, err := s.repo.deleteGroup(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjGroup, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "group.delete", "group", id.String()))
	})
}

// ------------------------------------------------------------ directory (contracts.DeviceDirectory)

func (s *Service) invalidate(uniqueIDs ...string) {
	s.cacheMu.Lock()
	for _, u := range uniqueIDs {
		delete(s.cache, u)
	}
	s.cacheMu.Unlock()
}

// ResolveUniqueID implements contracts.DeviceDirectory (system scope, cached).
func (s *Service) ResolveUniqueID(ctx context.Context, uniqueID string) (contracts.DeviceRef, error) {
	now := s.d.Now()
	s.cacheMu.Lock()
	if e, ok := s.cache[uniqueID]; ok && now.Before(e.exp) {
		s.cacheMu.Unlock()
		if e.ref.Expired || (e.ref.Disabled) {
			return e.ref, contracts.ErrDeviceDisabled
		}
		return e.ref, nil
	}
	s.cacheMu.Unlock()
	var d *Device
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		d, err = s.repo.byUniqueID(ctx, tx, uniqueID)
		return err
	})
	if database.IsNoRows(err) {
		return contracts.DeviceRef{}, contracts.ErrUnknownDevice
	}
	if err != nil {
		return contracts.DeviceRef{}, err
	}
	ref := d.Ref(now)
	s.cacheMu.Lock()
	if len(s.cache) > 200000 {
		s.cache = map[string]cacheEntry{}
	}
	s.cache[uniqueID] = cacheEntry{ref: ref, exp: now.Add(cacheTTL)}
	s.cacheMu.Unlock()
	if ref.Disabled || ref.Expired {
		return ref, contracts.ErrDeviceDisabled
	}
	return ref, nil
}

// Get implements contracts.DeviceDirectory (no principal check: callers authorize).
func (s *Service) getInfo(ctx context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	var d *Device
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		d, err = s.repo.getDevice(ctx, tx, tenant, id)
		return err
	})
	if database.IsNoRows(err) {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	if err != nil {
		return contracts.DeviceInfo{}, err
	}
	return d.Info(), nil
}

// directory adapts Service to contracts.DeviceDirectory without clashing
// with the principal-checked Get/List methods.
type directory struct{ s *Service }

// Directory returns the contracts.DeviceDirectory implementation.
func (s *Service) Directory() contracts.DeviceDirectory { return directory{s} }

func (d directory) ResolveUniqueID(ctx context.Context, u string) (contracts.DeviceRef, error) {
	return d.s.ResolveUniqueID(ctx, u)
}
func (d directory) Get(ctx context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	return d.s.getInfo(ctx, tenant, id)
}
func (d directory) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return d.s.GetManyInfo(ctx, tenant, ids)
}
func (d directory) ListAll(ctx context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	return d.s.ListAllInfo(ctx, tenant)
}
func (d directory) EffectiveAttributes(ctx context.Context, tenant, id uuid.UUID) (map[string]any, error) {
	return d.s.EffectiveAttributes(ctx, tenant, id)
}
func (d directory) GroupAncestors(ctx context.Context, tenant, gid uuid.UUID) ([]uuid.UUID, error) {
	return d.s.GroupAncestors(ctx, tenant, gid)
}
func (d directory) DevicesInGroups(ctx context.Context, tenant uuid.UUID, gids []uuid.UUID) ([]uuid.UUID, error) {
	return d.s.DevicesInGroups(ctx, tenant, gids)
}
func (d directory) SetStatus(ctx context.Context, tenant, id uuid.UUID, status string, at time.Time) error {
	return d.s.SetStatus(ctx, tenant, id, status, at)
}
func (d directory) MarkUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, protocol string, at time.Time) error {
	return d.s.MarkUpdate(ctx, tx, tenant, id, protocol, at)
}
func (d directory) RegisterUnknown(ctx context.Context, tenant uuid.UUID, uniqueID, protocol, name string) (contracts.DeviceRef, error) {
	return d.s.RegisterUnknown(ctx, tenant, uniqueID, protocol, name)
}

// GetManyInfo returns devices by id within a tenant.
func (s *Service) GetManyInfo(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	var ds []*Device
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		ds, err = s.repo.getMany(ctx, tx, tenant, ids)
		return err
	})
	out := make([]contracts.DeviceInfo, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Info())
	}
	return out, err
}

// ListAllInfo returns all devices of a tenant.
func (s *Service) ListAllInfo(ctx context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	var ds []*Device
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		ds, err = s.repo.listAll(ctx, tx, tenant)
		return err
	})
	out := make([]contracts.DeviceInfo, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Info())
	}
	return out, err
}

// EffectiveAttributes merges server defaults < root group … leaf group < device.
func (s *Service) EffectiveAttributes(ctx context.Context, tenant, id uuid.UUID) (map[string]any, error) {
	out := map[string]any{}
	if s.d.Settings != nil {
		var defaults map[string]any
		if ok, err := s.d.Settings.Get(ctx, "device.defaultAttributes", &defaults); err == nil && ok {
			for k, v := range defaults {
				out[k] = v
			}
		}
	}
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		d, err := s.repo.getDevice(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if d.GroupID != nil {
			chain, err := s.repo.ancestors(ctx, tx, tenant, *d.GroupID)
			if err != nil {
				return err
			}
			attrs, err := s.repo.groupAttributes(ctx, tx, tenant, chain)
			if err != nil {
				return err
			}
			for i := len(chain) - 1; i >= 0; i-- { // root first, leaf last
				for k, v := range attrs[chain[i]] {
					out[k] = v
				}
			}
		}
		for k, v := range d.Attributes {
			out[k] = v
		}
		return nil
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("device")
	}
	return out, err
}

// GroupAncestors returns gid and ancestors nearest first.
func (s *Service) GroupAncestors(ctx context.Context, tenant, gid uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.ancestors(ctx, tx, tenant, gid)
		return err
	})
	return out, err
}

// DevicesInGroups returns devices in groups and nested subgroups.
func (s *Service) DevicesInGroups(ctx context.Context, tenant uuid.UUID, gids []uuid.UUID) ([]uuid.UUID, error) {
	if len(gids) == 0 {
		return nil, nil
	}
	var out []uuid.UUID
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		sub, err := s.repo.descendants(ctx, tx, tenant, gids)
		if err != nil {
			return err
		}
		out, err = s.repo.devicesInGroups(ctx, tx, tenant, sub)
		return err
	})
	return out, err
}

// SetStatus records connection status; on change it enqueues device.status
// durably (events module creates online/offline events) and publishes live.
func (s *Service) SetStatus(ctx context.Context, tenant, id uuid.UUID, status string, at time.Time) error {
	switch status {
	case contracts.StatusOnline, contracts.StatusOffline, contracts.StatusUnknown:
	default:
		return errors.New("devices: invalid status " + status)
	}
	var env eventbus.Envelope
	var changed bool
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		prev, ch, err := s.repo.setStatus(ctx, tx, tenant, id, status, at.UTC())
		if err != nil || !ch {
			return err
		}
		changed = true
		payload := contracts.DeviceStatusChanged{DeviceID: id, Status: status, Previous: prev, At: at.UTC()}
		env, err = eventbus.New(contracts.TopicDeviceStatus, 1, tenant, at, payload)
		if err != nil {
			return err
		}
		if s.d.Outbox != nil {
			_, err = s.d.Outbox.Enqueue(ctx, tx, env, id.String())
		}
		return err
	})
	if err != nil || !changed {
		return err
	}
	if s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	if s.d.Bus != nil {
		s.d.Bus.Publish(env)
	}
	return nil
}

// MarkUpdate records last communication inside the caller's transaction.
func (s *Service) MarkUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, protocol string, at time.Time) error {
	return s.repo.markUpdate(ctx, tx, tenant, id, protocol, at.UTC())
}

// RegisterUnknown auto-registers an unknown identifier in tenant.
func (s *Service) RegisterUnknown(ctx context.Context, tenant uuid.UUID, uniqueID, protocol, name string) (contracts.DeviceRef, error) {
	uniqueID = strings.TrimSpace(uniqueID)
	if name = strings.TrimSpace(name); name == "" {
		name = uniqueID
	}
	in := DeviceInput{UniqueID: Optional[string]{Set: true, Value: &uniqueID}, Name: Optional[string]{Set: true, Value: &name}}
	if err := in.Validate(true); err != nil {
		return contracts.DeviceRef{}, err
	}
	var d *Device
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		dev := &Device{TenantID: tenant, UniqueID: uniqueID, Name: name, Attributes: map[string]any{}}
		if c := s.d.RegisterCategory; c != "" && validCategory(c) {
			dev.Category = c
		}
		if s.d.RegisterGroup != "" {
			dev.GroupID = s.registerGroup(ctx, tx, tenant)
		}
		d, err = s.repo.insertDevice(ctx, tx, dev)
		if err != nil {
			return mapUnique(err)
		}
		e := audit.Entry{TenantID: tenant, ActorType: "device", Action: "device.autoregister", ObjectType: "device",
			ObjectID: d.ID.String(), Details: map[string]any{"uniqueId": uniqueID, "protocol": protocol}}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return contracts.DeviceRef{}, err
	}
	s.invalidate(uniqueID)
	s.publishChanged(tenant, d.ID, "create")
	return d.Ref(s.d.Now()), nil
}

// registerGroup resolves Deps.RegisterGroup (UUID or legacy id) in tenant;
// an unknown group is logged and ignored, as upstream ignores missing ids.
func (s *Service) registerGroup(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) *uuid.UUID {
	var id uuid.UUID
	var err error
	if u, perr := uuid.Parse(s.d.RegisterGroup); perr == nil {
		err = tx.QueryRow(ctx, `SELECT id FROM device_groups WHERE tenant_id=$1 AND id=$2`, tenant, u).Scan(&id)
	} else if n, perr := strconv.ParseInt(s.d.RegisterGroup, 10, 64); perr == nil {
		err = tx.QueryRow(ctx, `SELECT id FROM device_groups WHERE tenant_id=$1 AND legacy_id=$2`, tenant, n).Scan(&id)
	} else {
		err = errors.New("not a UUID or numeric id")
	}
	if err != nil {
		s.d.Log.Warn("devices: tracking.registerUnknownGroup not found; device registered without group", "group", s.d.RegisterGroup, "err", err)
		return nil
	}
	return &id
}

func (s *Service) publishChanged(tenant, id uuid.UUID, op string) {
	if s.d.Bus == nil {
		return
	}
	env, err := eventbus.New(contracts.TopicDeviceChanged, 1, tenant, s.d.Now(), contracts.DeviceChanged{DeviceID: id, Op: op})
	if err == nil {
		s.d.Bus.Publish(env)
	}
}
