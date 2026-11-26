package maintenance

import (
	"context"
	"log/slog"
	"strings"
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

// Deps are the constructor dependencies of the maintenance service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access               // object permission graph (ObjMaintenance)
	Devices   auth.DeviceAccess         // device visibility
	Directory contracts.DeviceDirectory // group ancestry / group membership
	Events    contracts.EventEmitter    // maintenance events (required for detection)
	// Positions (optional) seeds the current value in status views for
	// items without tracking state yet (latest stored position).
	Positions contracts.PositionReader
	Outbox    *outbox.Outbox // optional: wake workers after emitting events
	Log       *slog.Logger
	Now       func() time.Time
}

// Service implements maintenance CRUD, assignment, threshold detection,
// completion history and contracts.MaintenanceReader (TC-18).
type Service struct {
	d    Deps
	repo repo
}

var _ contracts.MaintenanceReader = (*Service)(nil)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{d: d}
}

func (s *Service) visible(ctx context.Context, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjMaintenance)
	if err != nil || all {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func apply(m *Maintenance, in *MaintenanceInput) {
	if in.Name.Set {
		m.Name = str(in.Name)
	}
	if in.Type.Set {
		m.Type = str(in.Type)
	}
	if in.Start.Set && in.Start.Value != nil {
		m.Start = *in.Start.Value
	}
	if in.Period.Set && in.Period.Value != nil {
		m.Period = *in.Period.Value
	}
	if in.Attributes.Set {
		m.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			m.Attributes = *in.Attributes.Value
		}
	}
}

// List returns visible maintenance items (or those applying to a visible device).
func (s *Service) List(ctx context.Context, deviceID *uuid.UUID, page httpx.Page) ([]*Maintenance, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, "", err
	}
	if deviceID != nil {
		if err := s.d.Devices.CanReadDevice(ctx, p, *deviceID); err != nil {
			return nil, "", err
		}
		items, err := s.forDevice(ctx, p.TenantID, *deviceID)
		if err != nil {
			return nil, "", err
		}
		out := items[:0]
		for _, m := range items {
			if vis == nil || contains(vis, m.ID) {
				out = append(out, m)
			}
		}
		return out, "", nil
	}
	var out []*Maintenance
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Get returns one visible maintenance item.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Maintenance, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjMaintenance, id); err != nil {
		return nil, err
	}
	var m *Maintenance
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		m, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("maintenance")
	}
	return m, err
}

// Create stores a maintenance item and links it to its creator.
func (s *Service) Create(ctx context.Context, in MaintenanceInput) (*Maintenance, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	m := &Maintenance{TenantID: p.TenantID, Attributes: map[string]any{}}
	apply(m, &in)
	var created *Maintenance
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, m); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjMaintenance, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "maintenance.create", "maintenance", created.ID.String())
		e.Details = map[string]any{"type": created.Type, "start": created.Start, "period": created.Period}
		return audit.Record(ctx, tx, e)
	})
	return created, err
}

// Update applies present fields; schedule changes reset tracking state so
// thresholds are evaluated against the new schedule from the next value.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in MaintenanceInput) (*Maintenance, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjMaintenance, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *Maintenance
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		m, err := s.repo.get(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		before := *m
		apply(m, &in)
		if updated, err = s.repo.update(ctx, tx, m); err != nil {
			return err
		}
		if before.Type != m.Type || before.Start != m.Start || before.Period != m.Period {
			if err := s.repo.resetState(ctx, tx, p.TenantID, id); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "maintenance.update", "maintenance", id.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("maintenance")
	}
	return updated, err
}

// Delete removes a maintenance item with its links, state and history.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjMaintenance, id); err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("maintenance")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjMaintenance, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "maintenance.delete", "maintenance", id.String()))
	})
}

// ------------------------------------------------------------ device scope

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

func (s *Service) forDevice(ctx context.Context, tenant, device uuid.UUID) ([]*Maintenance, error) {
	groups, err := s.groupsOf(ctx, tenant, device)
	if err != nil {
		return nil, err
	}
	var out []*Maintenance
	err = s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		out, err = s.repo.forDevice(ctx, tx, tenant, device, groups)
		return err
	})
	return out, err
}

// ForDevice implements contracts.MaintenanceReader.
func (s *Service) ForDevice(ctx context.Context, tenant, deviceID uuid.UUID) ([]contracts.MaintenanceInfo, error) {
	ms, err := s.forDevice(ctx, tenant, deviceID)
	if err != nil {
		return nil, err
	}
	out := make([]contracts.MaintenanceInfo, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Info())
	}
	return out, nil
}

// GetMany implements contracts.MaintenanceReader.
func (s *Service) GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.MaintenanceInfo, error) {
	var ms []*Maintenance
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		ms, err = s.repo.getMany(ctx, tx, tenant, ids)
		return err
	})
	out := make([]contracts.MaintenanceInfo, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Info())
	}
	return out, err
}

// ------------------------------------------------------------ completion / status

// Complete records performed maintenance for a device the item applies to.
func (s *Service) Complete(ctx context.Context, id uuid.UUID, in CompleteInput) (*Completion, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjMaintenance, id); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		_, err := s.repo.get(ctx, tx, p.TenantID, id)
		return err
	}); err != nil {
		if database.IsNoRows(err) {
			return nil, httpx.NotFound("maintenance")
		}
		return nil, err
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, in.DeviceID); err != nil {
		if auth.IsDenied(err) {
			return nil, httpx.Invalid("deviceId", "device not found")
		}
		return nil, err
	}
	applies, err := s.forDevice(ctx, p.TenantID, in.DeviceID)
	if err != nil {
		return nil, err
	}
	var m *Maintenance
	for _, x := range applies {
		if x.ID == id {
			m = x
		}
	}
	if m == nil {
		return nil, httpx.Invalid("deviceId", "maintenance is not assigned to this device")
	}
	now := s.d.Now()
	c := &Completion{MaintenanceID: id, DeviceID: in.DeviceID, CompletedAt: now, Odometer: in.Odometer, Hours: in.Hours,
		Notes: strings.TrimSpace(in.Notes)}
	if p.UserID != uuid.Nil {
		uid := p.UserID
		c.CompletedBy = &uid
	}
	var created *Completion
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		st, err := s.repo.lockState(ctx, tx, p.TenantID, id, in.DeviceID)
		if err != nil && !database.IsNoRows(err) {
			return err
		}
		c.Value = completionValue(m, st, in, now)
		if created, err = s.repo.insertCompletion(ctx, tx, p.TenantID, c); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "maintenance.complete", "maintenance", id.String())
		e.Details = map[string]any{"deviceId": in.DeviceID.String(), "value": c.Value}
		return audit.Record(ctx, tx, e)
	})
	return created, err
}

// completionValue is the schedule value the completion covers: explicit
// odometer/hours readings win, date schedules use the completion time,
// otherwise the last observed value.
func completionValue(m *Maintenance, st *state, in CompleteInput, now time.Time) *float64 {
	f := func(v float64) *float64 { return &v }
	switch {
	case m.Type == TypeTotalDistance && in.Odometer != nil:
		return f(*in.Odometer)
	case m.Type == TypeHours && in.Hours != nil:
		return f(*in.Hours)
	case m.Type == TypeDate:
		return f(float64(now.Unix()))
	case st != nil:
		return f(st.LastValue)
	}
	return nil
}

// History lists completions of a visible maintenance item, restricted to
// devices visible to the caller.
func (s *Service) History(ctx context.Context, id uuid.UUID, deviceID *uuid.UUID, page httpx.Page) ([]Completion, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjMaintenance, id); err != nil {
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
	var out []Completion
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.repo.get(ctx, tx, p.TenantID, id); err != nil {
			if database.IsNoRows(err) {
				return httpx.NotFound("maintenance")
			}
			return err
		}
		out, err = s.repo.completions(ctx, tx, p.TenantID, id, deviceID, devs, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

// Status returns the schedule state of every visible maintenance item
// applying to a visible device.
func (s *Service) Status(ctx context.Context, deviceID uuid.UUID) ([]Status, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, deviceID); err != nil {
		return nil, err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, err
	}
	items, err := s.forDevice(ctx, p.TenantID, deviceID)
	if err != nil {
		return nil, err
	}
	var states map[uuid.UUID]state
	var last map[uuid.UUID]Completion
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if states, err = s.repo.states(ctx, tx, p.TenantID, deviceID); err != nil {
			return err
		}
		last, err = s.repo.lastCompletions(ctx, tx, p.TenantID, deviceID)
		return err
	})
	if err != nil {
		return nil, err
	}
	var latest *contracts.Position
	latestLoaded := false
	latestPos := func() *contracts.Position {
		if latestLoaded || s.d.Positions == nil {
			return latest
		}
		latestLoaded = true
		ps, err := s.d.Positions.Latest(ctx, p.TenantID, []uuid.UUID{deviceID})
		if err != nil {
			s.d.Log.Warn("maintenance status: latest position unavailable", "err", err)
			return nil
		}
		for i := range ps {
			if ps[i].DeviceID == deviceID {
				latest = &ps[i]
			}
		}
		return latest
	}
	now := s.d.Now()
	out := []Status{}
	for _, m := range items {
		if vis != nil && !contains(vis, m.ID) {
			continue
		}
		st := Status{MaintenanceID: m.ID, Name: m.Name, Type: m.Type, Start: m.Start, Period: m.Period}
		if c, ok := last[m.ID]; ok {
			cc := c
			st.LastCompletion = &cc
		}
		var cur *float64
		if m.Type == TypeDate {
			v := float64(now.Unix())
			cur = &v
		} else if ls, ok := states[m.ID]; ok {
			v := ls.LastValue
			cur = &v
		} else if lp := latestPos(); lp != nil {
			if v, ok := value(lp, m.Type); ok && v != 0 {
				cur = &v
			}
		}
		st.CurrentValue = cur
		if cur == nil {
			v := m.Start
			st.NextDue = &v
			out = append(out, st)
			continue
		}
		st.LastDue, st.NextDue = schedule(*cur, m.Start, m.Period)
		if st.LastDue != nil {
			covered := st.LastCompletion != nil && st.LastCompletion.Value != nil && *st.LastCompletion.Value >= *st.LastDue
			if !covered {
				st.Overdue = true
				st.NextDue = st.LastDue
			}
		}
		if st.NextDue != nil {
			r := *st.NextDue - *cur
			st.Remaining = &r
		}
		out = append(out, st)
	}
	return out, nil
}

// ------------------------------------------------------------ links

// Links implements module.LinkProvider: device→maintenance and group→maintenance.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	mk := func(table, col, what string) auth.LinkHandler {
		return auth.LinkHandler{
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, mid uuid.UUID) error {
				if _, err := s.repo.get(ctx, tx, tenant, mid); err != nil {
					if database.IsNoRows(err) {
						return httpx.NotFound("maintenance")
					}
					return err
				}
				err := s.repo.link(ctx, tx, table, col, tenant, owner, mid)
				if database.IsForeignKeyViolation(err) {
					return httpx.NotFound(what)
				}
				return err
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, mid uuid.UUID) error {
				return s.repo.unlink(ctx, tx, table, col, tenant, owner, mid)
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
		{Owner: auth.ObjDevice, Property: auth.ObjMaintenance}: mk("maintenance_devices", "device_id", "device"),
		{Owner: auth.ObjGroup, Property: auth.ObjMaintenance}:  mk("maintenance_groups", "group_id", "group"),
	}
}
