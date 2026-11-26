package geofences

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the geofences service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access
	Devices   auth.DeviceAccess
	Directory contracts.DeviceDirectory   // optional: group ancestry + device existence
	Calendars contracts.CalendarEvaluator // optional: nil = always active
	Events    contracts.EventEmitter      // optional: nil = state/visits only
	Outbox    *outbox.Outbox              // optional: Notify after emitting
	// Hysteresis is events.geofenceHysteresis (metres outside the area before exit).
	Hysteresis float64
	// SegmentCrossing enables geofenceCrossed for every geofence (upstream
	// config event.geofence.segmentCrossing, default false). A geofence can
	// also opt in individually with attribute segmentCrossing=true.
	SegmentCrossing bool
	// MaxRange bounds visit queries (tracking.maxQueryRange).
	MaxRange time.Duration
	Log      *slog.Logger
	Now      func() time.Time
}

// Service implements geofence CRUD, assignment links, contracts.GeofenceReader
// and the position.created containment consumer.
type Service struct {
	d    Deps
	repo repo

	cacheMu sync.Mutex
	chains  map[chainKey]chainEntry
	// assign caches per-device assigned geofence ids for the containment
	// enricher; assignGen is bumped on every invalidation.
	assign    map[assignKey]assignEntry
	assignGen uint64
}

type chainKey struct{ tenant, group uuid.UUID }

type chainEntry struct {
	ids []uuid.UUID
	exp time.Time
}

const chainTTL = 30 * time.Second

var _ contracts.GeofenceReader = (*Service)(nil)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.MaxRange <= 0 {
		d.MaxRange = 31 * 24 * time.Hour
	}
	if d.Hysteresis < 0 {
		d.Hysteresis = 0
	}
	return &Service{d: d, chains: map[chainKey]chainEntry{}, assign: map[assignKey]assignEntry{}}
}

// ---------------------------------------------------------------- device context

// groupChain returns the group and its ancestors (nearest first), cached.
func (s *Service) groupChain(ctx context.Context, tenant uuid.UUID, group *uuid.UUID) ([]uuid.UUID, error) {
	if group == nil || *group == uuid.Nil {
		return []uuid.UUID{}, nil
	}
	if s.d.Directory == nil {
		return []uuid.UUID{*group}, nil
	}
	k := chainKey{tenant, *group}
	now := s.d.Now()
	s.cacheMu.Lock()
	if e, ok := s.chains[k]; ok && now.Before(e.exp) {
		s.cacheMu.Unlock()
		// copy: consumers of different devices run concurrently and must
		// never share (and possibly append to) the cached backing array
		return append([]uuid.UUID(nil), e.ids...), nil
	}
	s.cacheMu.Unlock()
	ids, err := s.d.Directory.GroupAncestors(ctx, tenant, *group)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	s.cacheMu.Lock()
	if len(s.chains) > 50000 {
		s.chains = map[chainKey]chainEntry{}
	}
	s.chains[k] = chainEntry{ids: append([]uuid.UUID(nil), ids...), exp: now.Add(chainTTL)}
	s.cacheMu.Unlock()
	return ids, nil
}

// InvalidateGroups drops cached group ancestry and the enricher's per-device
// assignment sets (e.g. on device.changed).
func (s *Service) InvalidateGroups() {
	s.cacheMu.Lock()
	s.chains = map[chainKey]chainEntry{}
	s.assign = map[assignKey]assignEntry{}
	s.assignGen++
	s.cacheMu.Unlock()
}

// deviceGroups resolves the device's group chain via the directory.
func (s *Service) deviceGroups(ctx context.Context, tenant, device uuid.UUID) ([]uuid.UUID, error) {
	if s.d.Directory == nil {
		return []uuid.UUID{}, nil
	}
	info, err := s.d.Directory.Get(ctx, tenant, device)
	if err != nil {
		if isNotFound(err) {
			return nil, httpx.NotFound("device")
		}
		return nil, err
	}
	return s.groupChain(ctx, tenant, info.GroupID)
}

func isNotFound(err error) bool {
	return errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err)
}

// authorizeDevice checks read access and tenant existence (404 otherwise).
func (s *Service) authorizeDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if s.d.Devices == nil {
		return httpx.NotFound("device")
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if s.d.Directory != nil {
		if _, err := s.d.Directory.Get(ctx, p.TenantID, id); err != nil {
			if isNotFound(err) {
				return httpx.NotFound("device")
			}
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- CRUD

// List returns a page of visible geofences, optionally only those assigned
// to a device (directly or via its group hierarchy).
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Geofence, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var groups []uuid.UUID
	if f.DeviceID != nil {
		if err := s.authorizeDevice(ctx, p, *f.DeviceID); err != nil {
			return nil, "", err
		}
		if groups, err = s.deviceGroups(ctx, p.TenantID, *f.DeviceID); err != nil {
			return nil, "", err
		}
	}
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjGeofence)
	if err != nil {
		return nil, "", err
	}
	var visible []uuid.UUID
	if !all {
		visible = ids
		if visible == nil {
			visible = []uuid.UUID{}
		}
	}
	var out []*Geofence
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, visible, f, f.DeviceID, groups)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, f.Page), f.Page.Next(len(out)), nil
}

// Get returns one visible geofence.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Geofence, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjGeofence, id); err != nil {
		return nil, notVisible(err)
	}
	var g *Geofence
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		g, err = s.repo.get(ctx, tx, p.TenantID, id, false)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("geofence")
	}
	return g, err
}

func notVisible(err error) error {
	if errors.Is(err, httpx.ErrNotFound) {
		return httpx.NotFound("geofence")
	}
	return err
}

func (s *Service) checkCalendar(ctx context.Context, p *auth.Principal, in *Input) error {
	if !in.CalendarID.Set || in.CalendarID.Value == nil {
		return nil
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjCalendar, *in.CalendarID.Value); err != nil {
		if errors.Is(err, httpx.ErrNotFound) || errors.Is(err, httpx.ErrForbidden) {
			return httpx.Invalid("calendarId", "calendar not found")
		}
		return err
	}
	return nil
}

func apply(g *Geofence, in *Input) {
	if in.Name.Set {
		g.Name = str(in.Name)
	}
	if in.Description.Set {
		g.Description = str(in.Description)
	}
	if in.CalendarID.Set {
		g.CalendarID = in.CalendarID.Value
	}
	if in.SpeedLimit.Set {
		g.SpeedLimit = in.SpeedLimit.Value
	}
	if in.Attributes.Set {
		g.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			for k, v := range *in.Attributes.Value {
				g.Attributes[k] = v
			}
		}
	}
	// speedLimit is a first-class column (m/s); never duplicated in attributes.
	delete(g.Attributes, "speedLimit")
}

func (s *Service) checkValid(ctx context.Context, tx pgx.Tx, sh Shape) error {
	ok, reason, err := s.repo.validity(ctx, tx, sh.PostGISWKT())
	if err != nil {
		return err
	}
	if !ok {
		return httpx.Invalid("geometry", "invalid geometry: "+reason)
	}
	return nil
}

// Create validates and stores a geofence, linking it to its creator.
func (s *Service) Create(ctx context.Context, in Input) (*Geofence, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	sh, err := in.buildShape(nil)
	if err != nil {
		return nil, err
	}
	if err := s.checkCalendar(ctx, p, &in); err != nil {
		return nil, err
	}
	g := &Geofence{TenantID: p.TenantID, Attributes: map[string]any{}}
	apply(g, &in)
	var created *Geofence
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.checkValid(ctx, tx, sh); err != nil {
			return err
		}
		var err error
		if created, err = s.repo.insert(ctx, tx, g, sh); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjGeofence, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "geofence.create", "geofence", created.ID.String())
		e.Details = map[string]any{"name": created.Name, "type": created.Type}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// storedShape reconstructs the shape of a stored geofence.
func storedShape(g *Geofence) (Shape, error) {
	sh, err := ParseUpstreamWKT(g.Area)
	if err != nil {
		return Shape{}, fmt.Errorf("geofences: stored area unparsable: %w", err)
	}
	sh.Kind = g.Type
	if g.Radius != nil {
		sh.Radius = *g.Radius
	}
	if g.Width != nil {
		sh.Width = *g.Width
	}
	return sh, nil
}

// Update applies present fields; geometry fields replace the shape (full
// geometry update for map editing).
func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input) (*Geofence, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjGeofence, id); err != nil {
		return nil, notVisible(err)
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	if err := s.checkCalendar(ctx, p, &in); err != nil {
		return nil, err
	}
	var updated *Geofence
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		g, err := s.repo.get(ctx, tx, p.TenantID, id, true)
		if err != nil {
			return err
		}
		sh, err := storedShape(g)
		if err != nil {
			return err
		}
		if in.touchesGeometry() {
			if sh, err = in.buildShape(&sh); err != nil {
				return err
			}
			if err := s.checkValid(ctx, tx, sh); err != nil {
				return err
			}
		}
		apply(g, &in)
		if updated, err = s.repo.update(ctx, tx, g, sh); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "geofence.update", "geofence", id.String())
		e.Details = map[string]any{"geometry": in.touchesGeometry()}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("geofence")
	}
	return updated, err
}

// Delete removes a geofence; links, state and visits cascade.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjGeofence, id); err != nil {
		return notVisible(err)
	}
	defer s.invalidateAssignments() // after commit: drop the deleted id from cached sets
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("geofence")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjGeofence, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "geofence.delete", "geofence", id.String()))
	})
}

// ---------------------------------------------------------------- links

func mapLinkErr(err error) error {
	if database.IsForeignKeyViolation(err) {
		return httpx.NotFound("object")
	}
	return err
}

// Links implements module.LinkProvider: device→geofence and group→geofence.
// The generic permissions API authorizes the caller and supplies the tx.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	return map[auth.LinkKey]auth.LinkHandler{
		{Owner: auth.ObjDevice, Property: auth.ObjGeofence}: {
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidateAssignments()
				return mapLinkErr(s.repo.linkDevice(ctx, tx, tenant, owner, property))
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidateAssignments()
				return s.repo.unlinkDevice(ctx, tx, tenant, owner, property)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.listDevice(ctx, tx, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.deviceOwners(ctx, tx, tenant, property)
			},
		},
		{Owner: auth.ObjGroup, Property: auth.ObjGeofence}: {
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidateAssignments()
				return mapLinkErr(s.repo.linkGroup(ctx, tx, tenant, owner, property))
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidateAssignments()
				return s.repo.unlinkGroup(ctx, tx, tenant, owner, property)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.listGroup(ctx, tx, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.groupOwners(ctx, tx, tenant, property)
			},
		},
	}
}

// AssignedTo returns geofence ids assigned to the device directly or through
// its group and every ancestor group (tenant scoped, no principal check).
func (s *Service) AssignedTo(ctx context.Context, tenant, device uuid.UUID) ([]uuid.UUID, error) {
	groups, err := s.deviceGroups(ctx, tenant, device)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	err = s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		out, err = s.repo.assignedIDs(ctx, tx, tenant, device, groups)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------- GeofenceReader

// GetMany implements contracts.GeofenceReader.
func (s *Service) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.GeofenceInfo, error) {
	if len(ids) == 0 {
		return []contracts.GeofenceInfo{}, nil
	}
	var gs []*Geofence
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		gs, err = s.repo.getMany(ctx, tx, tenant, ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]contracts.GeofenceInfo, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.Info())
	}
	return out, nil
}

// calendarActive evaluates a geofence calendar (nil evaluator/calendar = active).
func (s *Service) calendarActive(ctx context.Context, tenant uuid.UUID, cal *uuid.UUID, at time.Time) (bool, error) {
	if cal == nil || *cal == uuid.Nil || s.d.Calendars == nil {
		return true, nil
	}
	return s.d.Calendars.Active(ctx, tenant, cal, at)
}

// Containing implements contracts.GeofenceReader: assigned geofences whose
// area covers the point and whose calendar is active at `at`.
func (s *Service) Containing(ctx context.Context, tenant, deviceID uuid.UUID, lat, lon float64, at time.Time) ([]uuid.UUID, error) {
	groups, err := s.deviceGroups(ctx, tenant, deviceID)
	if err != nil {
		return nil, err
	}
	var rows []containRow
	err = s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		rows, err = s.repo.containing(ctx, tx, tenant, deviceID, groups, lat, lon)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := []uuid.UUID{}
	for _, r := range rows {
		ok, err := s.calendarActive(ctx, tenant, r.CalendarID, at)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r.ID)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- visits

// VisitsFor lists visits within a tenant without principal checks (reports).
func (s *Service) VisitsFor(ctx context.Context, tenant uuid.UUID, f VisitFilter) ([]Visit, error) {
	if f.Limit <= 0 {
		f.Limit = 1000
	}
	var out []Visit
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.visits(ctx, tx, tenant, f)
		return err
	})
	return out, err
}

// Visits lists visits of visible devices to visible geofences overlapping [from, to).
func (s *Service) Visits(ctx context.Context, f VisitFilter, page httpx.Page) ([]Visit, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if f.From.IsZero() || f.To.IsZero() {
		return nil, "", httpx.Invalid("from", "from and to are required")
	}
	if !f.To.After(f.From) {
		return nil, "", httpx.Invalid("to", "must be after from")
	}
	if f.To.Sub(f.From) > s.d.MaxRange {
		return nil, "", httpx.Invalid("to", fmt.Sprintf("range exceeds maximum of %s", s.d.MaxRange))
	}
	if len(f.DeviceIDs) > 0 {
		for _, id := range f.DeviceIDs {
			if err := s.authorizeDevice(ctx, p, id); err != nil {
				return nil, "", err
			}
		}
	} else {
		if s.d.Devices == nil {
			return nil, "", httpx.NotFound("device")
		}
		ids, all, err := s.d.Devices.VisibleDevices(ctx, p)
		if err != nil {
			return nil, "", err
		}
		if all {
			f.DeviceIDs = nil
		} else {
			f.DeviceIDs = append([]uuid.UUID{}, ids...)
		}
	}
	if len(f.GeofenceIDs) > 0 {
		for _, id := range f.GeofenceIDs {
			if err := s.d.Access.CanRead(ctx, p, auth.ObjGeofence, id); err != nil {
				return nil, "", notVisible(err)
			}
		}
	} else {
		ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjGeofence)
		if err != nil {
			return nil, "", err
		}
		if !all {
			f.GeofenceIDs = append([]uuid.UUID{}, ids...)
		} else {
			f.GeofenceIDs = nil
		}
	}
	f.Limit, f.Offset = page.Limit+1, page.Offset
	var out []Visit
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.visits(ctx, tx, p.TenantID, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

// ---------------------------------------------------------------- consumer

// Result reports what processing one position did.
type Result struct {
	Skipped string      `json:"skipped,omitempty"` // late|duplicate|invalid
	Entered []uuid.UUID `json:"entered"`
	Exited  []uuid.UUID `json:"exited"`
	Dwelled []uuid.UUID `json:"dwelled"`
	Crossed []uuid.UUID `json:"crossed"`
	Emitted int         `json:"emitted"`
}

// HandlePositionCreated is the outbox handler for position.created.
func (s *Service) HandlePositionCreated(ctx context.Context, e eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := e.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("geofences: decode position.created: %w", err))
	}
	tenant := e.Tenant()
	if tenant == uuid.Nil || pc.Position.TenantID != tenant || pc.Position.DeviceID == uuid.Nil {
		return outbox.Permanent(errors.New("geofences: position.created tenant/device mismatch"))
	}
	res, err := s.Process(ctx, pc)
	if err != nil {
		// Only a vanished *device* is acknowledged. A geofence deleted
		// concurrently (FK on geofence_id while CRUD commits between evaluate
		// and the state insert) is retried: the next attempt no longer sees it.
		if deviceFKViolation(err) || isNotFound(err) {
			s.d.Log.Debug("geofences: device vanished; skipping position", "device", pc.Position.DeviceID)
			return nil
		}
		return err
	}
	if res.Emitted > 0 && s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return nil
}

// deviceFKViolation reports a foreign-key violation against devices (the
// device was deleted while its position was processed). PostgreSQL default
// constraint names end in "_tenant_id_device_id_fkey" for those FKs (own
// tables and the events table written through EventEmitter).
func deviceFKViolation(err error) bool {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23503" {
		return false
	}
	return strings.HasSuffix(pe.ConstraintName, "_device_id_fkey")
}

func posAfter(fix time.Time, id int64, lastFix time.Time, lastID int64) bool {
	if fix.After(lastFix) {
		return true
	}
	return fix.Equal(lastFix) && id > lastID
}

// Process evaluates containment for one position: entry/exit with hysteresis,
// dwell, visits and events. Late or replayed positions (fix,id) <= the device
// cursor never rewind state and emit nothing.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.handler.events.GeofenceEventHandler
// and org.traccar.model.Geofence#containsPosition @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviations: state is persisted per device instead of diffing the previous
// position's geofenceIds; exits require leaving area+hysteresis; dwell events
// are a TrackCore extension. Segment crossing (geofenceCrossed) follows the
// upstream segmentCrossingEnabled branch: the previous processed position is
// taken from the device cursor (invalid/outdated positions never advance it).
func (s *Service) Process(ctx context.Context, pc contracts.PositionCreated) (Result, error) {
	pos := pc.Position
	tenant, device := pos.TenantID, pos.DeviceID
	res := Result{Entered: []uuid.UUID{}, Exited: []uuid.UUID{}, Dwelled: []uuid.UUID{}, Crossed: []uuid.UUID{}}
	if !pos.Valid || pos.Outdated {
		res.Skipped = "invalid"
		return res, nil
	}
	if pos.Latitude < -90 || pos.Latitude > 90 || pos.Longitude < -180 || pos.Longitude > 180 {
		res.Skipped = "invalid"
		return res, nil
	}
	var groups []uuid.UUID
	var err error
	if pc.Device.DeviceID == device && pc.Device.TenantID == tenant {
		groups, err = s.groupChain(ctx, tenant, pc.Device.GroupID)
	} else {
		groups, err = s.deviceGroups(ctx, tenant, device)
	}
	if err != nil {
		return res, err
	}
	fix := pos.FixTime.UTC()
	pid := pos.ID
	emitted := 0
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		emitted = 0
		res.Entered, res.Exited, res.Dwelled, res.Crossed, res.Skipped = []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, ""
		cur, ok, err := s.repo.cursor(ctx, tx, tenant, device)
		if err != nil {
			return err
		}
		if ok && !posAfter(fix, pid, cur.Fix, cur.ID) {
			if pid == cur.ID {
				res.Skipped = "duplicate"
			} else {
				res.Skipped = "late"
			}
			return nil
		}
		rows, err := s.repo.evaluate(ctx, tx, tenant, device, groups, pos.Latitude, pos.Longitude, s.d.Hysteresis)
		if err != nil {
			return err
		}
		calCache := map[uuid.UUID]bool{}
		active := func(r evalRow) (bool, error) {
			if r.CalendarID == nil {
				return true, nil
			}
			if v, ok := calCache[*r.CalendarID]; ok {
				return v, nil
			}
			v, err := s.calendarActive(ctx, tenant, r.CalendarID, fix)
			if err != nil {
				return false, err
			}
			calCache[*r.CalendarID] = v
			return v, nil
		}
		emit := func(typ string, r evalRow, key string, attrs map[string]any) error {
			if s.d.Events == nil {
				return nil
			}
			on, err := active(r)
			if err != nil || !on {
				return err
			}
			gid := r.ID
			p := pid
			attrs["geofenceName"] = r.Name
			created, err := s.d.Events.Emit(ctx, tx, contracts.NewEvent{TenantID: tenant, DeviceID: device, Type: typ,
				Key: key, EventTime: fix, PositionID: &p, GeofenceID: &gid, Attributes: attrs})
			if err != nil {
				return err
			}
			if created {
				emitted++
			}
			return nil
		}
		// geofences in the old (before) or new (after) containment set never
		// produce geofenceCrossed (upstream GeofenceEventHandler).
		involved := map[uuid.UUID]bool{}
		for _, r := range rows {
			inside, near := r.Inside, r.WithinHyst
			if r.Assigned {
				// upstream Geofence#containsPosition floor/ceiling altitude bounds
				if fl := numAttr(r.Attributes, "floor"); fl != 0 && pos.Altitude < fl {
					inside, near = false, false
				}
				if ce := numAttr(r.Attributes, "ceiling"); ce != 0 && pos.Altitude > ce {
					inside, near = false, false
				}
			} else {
				inside, near = false, false // unassigned while inside → exit
			}
			was := r.HasState && r.StateInside
			now := inside
			if was {
				now = near // hysteresis: stay inside until beyond area + hysteresis
			}
			if was || now {
				involved[r.ID] = true
			}
			switch {
			case !was && now:
				if err := s.repo.enter(ctx, tx, tenant, device, r.ID, fix, pid); err != nil {
					return err
				}
				res.Entered = append(res.Entered, r.ID)
				if err := emit(contracts.EventGeofenceEnter, r, fmt.Sprintf("geofenceEnter:%s:%s:%d", device, r.ID, pid), map[string]any{}); err != nil {
					return err
				}
			case was && !now:
				if err := s.repo.exit(ctx, tx, tenant, device, r.ID, r.EnterPosID, fix, pid); err != nil {
					return err
				}
				res.Exited = append(res.Exited, r.ID)
				dur := int64(fix.Sub(r.EnteredAt) / time.Second)
				if dur < 0 {
					dur = 0
				}
				if err := emit(contracts.EventGeofenceExit, r, fmt.Sprintf("geofenceExit:%s:%s:%d", device, r.ID, pid),
					map[string]any{"enterTime": r.EnteredAt.Format(time.RFC3339Nano), "duration": dur}); err != nil {
					return err
				}
			case was && now:
				done := r.DwellDone
				dw := numAttr(r.Attributes, "dwellSeconds")
				if !done && dw > 0 && fix.Sub(r.EnteredAt).Seconds() >= dw {
					on, err := active(r)
					if err != nil {
						return err
					}
					if on {
						done = true
						res.Dwelled = append(res.Dwelled, r.ID)
						if err := emit(contracts.EventGeofenceDwell, r, fmt.Sprintf("geofenceDwell:%s:%s:%d", device, r.ID, r.EnterPosID),
							map[string]any{"dwellSeconds": dw, "enterTime": r.EnteredAt.Format(time.RFC3339Nano),
								"duration": int64(fix.Sub(r.EnteredAt) / time.Second)}); err != nil {
							return err
						}
					}
				}
				if err := s.repo.touch(ctx, tx, tenant, device, r.ID, fix, pid, done); err != nil {
					return err
				}
			}
		}
		if ok && cur.Lat != nil && cur.Lon != nil {
			crossed, err := s.repo.crossed(ctx, tx, tenant, device, groups, *cur.Lat, *cur.Lon, pos.Latitude, pos.Longitude, s.d.SegmentCrossing)
			if err != nil {
				return err
			}
			prevAlt := pos.Altitude
			if cur.Alt != nil {
				prevAlt = *cur.Alt
			}
			for _, c := range crossed {
				if involved[c.ID] {
					continue
				}
				// upstream Geofence#containsSegment floor/ceiling: both ends below/above
				if fl := numAttr(c.Attributes, "floor"); fl != 0 && prevAlt < fl && pos.Altitude < fl {
					continue
				}
				if ce := numAttr(c.Attributes, "ceiling"); ce != 0 && prevAlt > ce && pos.Altitude > ce {
					continue
				}
				r := evalRow{ID: c.ID, Name: c.Name, CalendarID: c.CalendarID, Attributes: c.Attributes}
				on, err := active(r)
				if err != nil {
					return err
				}
				if !on {
					continue
				}
				res.Crossed = append(res.Crossed, c.ID)
				if err := emit(contracts.EventGeofenceCrossed, r, fmt.Sprintf("geofenceCrossed:%s:%s:%d", device, c.ID, pid),
					map[string]any{"previousPositionId": cur.ID}); err != nil {
					return err
				}
			}
		}
		return s.repo.setCursor(ctx, tx, tenant, device, fix, pid, pos.Latitude, pos.Longitude, pos.Altitude)
	})
	res.Emitted = emitted
	return res, err
}
