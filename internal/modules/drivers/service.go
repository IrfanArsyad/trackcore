package drivers

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the drivers service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access               // object permission graph (ObjDriver)
	Devices   auth.DeviceAccess         // device visibility
	Directory contracts.DeviceDirectory // group ancestry for assignment lookups
	Events    contracts.EventEmitter    // optional: driverChanged events
	Outbox    *outbox.Outbox            // optional: wake workers after emitting events
	// IdentifierKeys are the position attributes inspected (in order) for a
	// driver identifier; defaults to DefaultIdentifierKeys.
	IdentifierKeys []string
	Log            *slog.Logger
	Now            func() time.Time
}

// DefaultIdentifierKeys lists position attributes carrying driver
// identification: the normalized upstream key (Position.KEY_DRIVER_UNIQUE_ID)
// followed by raw RFID / iButton / card keys reported by protocol decoders.
var DefaultIdentifierKeys = []string{"driverUniqueId", "rfid", "iButton", "ibutton", "card"}

// Service implements driver CRUD, assignment links, RFID/iButton mapping,
// historical association and contracts.DriverReader (TC-17).
type Service struct {
	d    Deps
	repo repo

	cacheMu sync.Mutex
	cache   map[cacheKey]cacheEntry
}

type cacheKey struct {
	tenant uuid.UUID
	ident  string
}

type cacheEntry struct {
	uniqueID string // canonical driver uniqueId ("" = unknown identifier)
	driverID uuid.UUID
	exp      time.Time
}

const (
	cacheTTL = 30 * time.Second
	cacheMax = 50000
)

var _ contracts.DriverReader = (*Service)(nil)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if len(d.IdentifierKeys) == 0 {
		d.IdentifierKeys = DefaultIdentifierKeys
	}
	return &Service{d: d, cache: map[cacheKey]cacheEntry{}}
}

func (s *Service) invalidate() {
	s.cacheMu.Lock()
	s.cache = map[cacheKey]cacheEntry{}
	s.cacheMu.Unlock()
}

func (s *Service) visible(ctx context.Context, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjDriver)
	if err != nil || all {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func mapErr(err error) error {
	switch {
	case database.IsUniqueViolation(err, "drivers_unique_id"):
		return httpx.Conflict("a driver with this uniqueId already exists")
	case database.IsUniqueViolation(err, "driver_identifiers_pkey"):
		return httpx.Conflict("identifier is already assigned to another driver")
	case database.IsNoRows(err):
		return httpx.NotFound("driver")
	}
	return err
}

func apply(d *Driver, in *DriverInput) {
	if in.Name.Set {
		d.Name = str(in.Name)
	}
	if in.UniqueID.Set {
		d.UniqueID = str(in.UniqueID)
	}
	if in.Identifiers.Set {
		d.Identifiers = []string{}
		if in.Identifiers.Value != nil {
			for _, id := range *in.Identifiers.Value {
				d.Identifiers = append(d.Identifiers, strings.TrimSpace(id))
			}
		}
	}
	if in.Attributes.Set {
		d.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			d.Attributes = *in.Attributes.Value
		}
	}
}

// groupsOf returns the device's group and ancestors (nearest first).
func (s *Service) groupsOf(ctx context.Context, tenant, device uuid.UUID) ([]uuid.UUID, error) {
	if s.d.Directory == nil {
		return nil, nil
	}
	info, err := s.d.Directory.Get(ctx, tenant, device)
	if err != nil {
		return nil, err
	}
	if info.GroupID == nil {
		return nil, nil
	}
	return s.d.Directory.GroupAncestors(ctx, tenant, *info.GroupID)
}

// List returns visible drivers, optionally only those assigned to a
// (visible) device directly or through its group ancestry.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Driver, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var groups []uuid.UUID
	if f.DeviceID != nil {
		if err := s.d.Devices.CanReadDevice(ctx, p, *f.DeviceID); err != nil {
			return nil, "", err
		}
		if groups, err = s.groupsOf(ctx, p.TenantID, *f.DeviceID); err != nil {
			return nil, "", err
		}
	}
	var out []*Driver
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var assigned []uuid.UUID
		if f.DeviceID != nil {
			if assigned, err = s.repo.assignedTo(ctx, tx, p.TenantID, *f.DeviceID, groups); err != nil {
				return err
			}
			if assigned == nil {
				assigned = []uuid.UUID{}
			}
		}
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, assigned, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, f.Page), f.Page.Next(len(out)), nil
}

// Get returns one visible driver.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Driver, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjDriver, id); err != nil {
		return nil, err
	}
	var d *Driver
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		d, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	return d, mapErr(err)
}

// Create stores a driver with its identifiers and links it to its creator.
func (s *Service) Create(ctx context.Context, in DriverInput) (*Driver, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	d := &Driver{TenantID: p.TenantID, Attributes: map[string]any{}, Identifiers: []string{}}
	apply(d, &in)
	var created *Driver
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		id, err := s.repo.insert(ctx, tx, d)
		if err != nil {
			return mapErr(err)
		}
		if err := s.repo.setIdentifiers(ctx, tx, p.TenantID, id, d.UniqueID, d.Identifiers); err != nil {
			return mapErr(err)
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjDriver, id); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "driver.create", "driver", id.String())
		e.Details = map[string]any{"uniqueId": d.UniqueID}
		if err := audit.Record(ctx, tx, e); err != nil {
			return err
		}
		created, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return created, nil
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in DriverInput) (*Driver, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjDriver, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *Driver
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		d, err := s.repo.get(ctx, tx, p.TenantID, id)
		if err != nil {
			return mapErr(err)
		}
		apply(d, &in)
		if err := s.repo.update(ctx, tx, d); err != nil {
			return mapErr(err)
		}
		if in.UniqueID.Set || in.Identifiers.Set {
			if err := s.repo.setIdentifiers(ctx, tx, p.TenantID, id, d.UniqueID, d.Identifiers); err != nil {
				return mapErr(err)
			}
		}
		if err := audit.Record(ctx, tx, audit.FromContext(ctx, "driver.update", "driver", id.String())); err != nil {
			return err
		}
		updated, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return updated, nil
}

// Delete removes a driver; historical associations keep the identifier.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjDriver, id); err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("driver")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjDriver, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "driver.delete", "driver", id.String()))
	})
	if err == nil {
		s.invalidate()
	}
	return err
}

// History returns the device associations of a visible driver within
// [from, to), restricted to devices visible to the caller.
func (s *Service) History(ctx context.Context, id uuid.UUID, from, to time.Time, page httpx.Page) ([]Association, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjDriver, id); err != nil {
		return nil, "", err
	}
	devs, all, err := s.d.Devices.VisibleDevices(ctx, p)
	if err != nil {
		return nil, "", err
	}
	if all {
		devs = nil
	} else if devs == nil {
		devs = []uuid.UUID{}
	}
	var out []Association
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.exists(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		out, err = s.repo.history(ctx, tx, p.TenantID, &id, nil, devs, from, to, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

// DeviceAssociations returns driver associations of a device within
// [from, to) for reports (callers authorize device access first).
func (s *Service) DeviceAssociations(ctx context.Context, tenant, deviceID uuid.UUID, from, to time.Time, limit int) ([]Association, error) {
	var out []Association
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.history(ctx, tx, tenant, nil, &deviceID, nil, from, to, limit, 0)
		return err
	})
	return out, err
}

// ------------------------------------------------------------ contracts.DriverReader

// ByUniqueID implements contracts.DriverReader; it also resolves RFID /
// iButton aliases. Unknown identifiers return (nil, nil).
func (s *Service) ByUniqueID(ctx context.Context, tenant uuid.UUID, uniqueID string) (*contracts.DriverInfo, error) {
	var d *Driver
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		d, err = s.repo.byIdentifier(ctx, tx, tenant, strings.TrimSpace(uniqueID))
		return err
	})
	if database.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	info := d.Info()
	return &info, nil
}

// GetMany implements contracts.DriverReader.
func (s *Service) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DriverInfo, error) {
	var ds []*Driver
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		ds, err = s.repo.getMany(ctx, tx, tenant, ids)
		return err
	})
	out := make([]contracts.DriverInfo, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Info())
	}
	return out, err
}

// ------------------------------------------------------------ links

// Links implements module.LinkProvider: device→driver and group→driver.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	mk := func(table, col string) auth.LinkHandler {
		return auth.LinkHandler{
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, driver uuid.UUID) error {
				if err := s.repo.exists(ctx, tx, tenant, driver); err != nil {
					return err
				}
				err := s.repo.link(ctx, tx, table, col, tenant, owner, driver)
				if database.IsForeignKeyViolation(err) {
					return httpx.NotFound(strings.TrimSuffix(col, "_id"))
				}
				return err
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, driver uuid.UUID) error {
				return s.repo.unlink(ctx, tx, table, col, tenant, owner, driver)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.linked(ctx, tx, table, col, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.owners(ctx, tx, table, col, tenant, property)
			},
		}
	}
	return map[auth.LinkKey]auth.LinkHandler{
		{Owner: auth.ObjDevice, Property: auth.ObjDriver}: mk("driver_devices", "device_id"),
		{Owner: auth.ObjGroup, Property: auth.ObjDriver}:  mk("driver_groups", "group_id"),
	}
}
