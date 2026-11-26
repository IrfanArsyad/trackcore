package reports

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// fakeAccess is an in-memory permission graph (pattern from devices/service_test.go).
type fakeAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func newFakeAccess() *fakeAccess {
	return &fakeAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}}
}

func (f *fakeAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}

func (f *fakeAccess) Visible(_ context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}
func (f *fakeAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	ids, all, _ := f.Visible(ctx, p, t)
	if all || slices.Contains(ids, id) {
		return nil
	}
	return httpx.ErrNotFound
}
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *fakeAccess) RevokeObject(_ context.Context, _ pgx.Tx, _ uuid.UUID, t auth.ObjectType, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.links {
		m[t] = slices.DeleteFunc(m[t], func(x uuid.UUID) bool { return x == id })
	}
	return nil
}

// fakeDevices implements contracts.DeviceDirectory and auth.DeviceAccess.
type fakeDevices struct {
	acc     *fakeAccess
	devices map[uuid.UUID]contracts.DeviceInfo
	parents map[uuid.UUID]uuid.UUID // group → parent
}

func (f *fakeDevices) add(tenant uuid.UUID, name string, group *uuid.UUID) contracts.DeviceInfo {
	d := contracts.DeviceInfo{ID: uuid.New(), TenantID: tenant, Name: name, UniqueID: name, GroupID: group, Attributes: map[string]any{}}
	f.devices[d.ID] = d
	return d
}

func (f *fakeDevices) VisibleDevices(ctx context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	ids, _, _ := f.acc.Visible(ctx, p, auth.ObjDevice)
	groups, _, _ := f.acc.Visible(ctx, p, auth.ObjGroup)
	if len(groups) > 0 {
		in, _ := f.DevicesInGroups(ctx, p.TenantID, groups)
		ids = append(ids, in...)
	}
	return ids, false, nil
}
func (f *fakeDevices) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	ids, all, _ := f.VisibleDevices(ctx, p)
	if all || slices.Contains(ids, id) {
		return nil
	}
	return httpx.ErrNotFound
}
func (f *fakeDevices) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}
func (f *fakeDevices) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, contracts.ErrUnknownDevice
}
func (f *fakeDevices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d, ok := f.devices[id]
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, httpx.ErrNotFound
	}
	return d, nil
}
func (f *fakeDevices) GetMany(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	var out []contracts.DeviceInfo
	for _, id := range ids {
		if d, ok := f.devices[id]; ok && d.TenantID == tenant {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeDevices) ListAll(_ context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	var out []contracts.DeviceInfo
	for _, d := range f.devices {
		if d.TenantID == tenant {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeDevices) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeDevices) GroupAncestors(_ context.Context, _ uuid.UUID, g uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{g}
	for {
		p, ok := f.parents[g]
		if !ok {
			return out, nil
		}
		out, g = append(out, p), p
	}
}
func (f *fakeDevices) DevicesInGroups(ctx context.Context, tenant uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, d := range f.devices {
		if d.TenantID != tenant || d.GroupID == nil {
			continue
		}
		anc, _ := f.GroupAncestors(ctx, tenant, *d.GroupID)
		for _, g := range groups {
			if slices.Contains(anc, g) {
				out = append(out, d.ID)
				break
			}
		}
	}
	return out, nil
}
func (f *fakeDevices) SetStatus(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error {
	return nil
}
func (f *fakeDevices) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return nil
}
func (f *fakeDevices) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errors.New("not supported")
}

// fakePositions implements contracts.PositionReader.
type fakePositions struct {
	mu   sync.Mutex
	pos  []contracts.Position
	next int64
	err  error
}

func (f *fakePositions) add(dev contracts.DeviceInfo, t time.Time, lat, lon, speed float64, attrs map[string]any) contracts.Position {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	if attrs == nil {
		attrs = map[string]any{}
	}
	p := contracts.Position{ID: f.next, TenantID: dev.TenantID, DeviceID: dev.ID, Protocol: "osmand", ServerTime: t, DeviceTime: t,
		FixTime: t, Valid: true, Latitude: lat, Longitude: lon, Speed: speed, Attributes: attrs}
	f.pos = append(f.pos, p)
	return p
}

func (f *fakePositions) Get(_ context.Context, tenant uuid.UUID, id int64) (contracts.Position, error) {
	for _, p := range f.pos {
		if p.ID == id && p.TenantID == tenant {
			return p, nil
		}
	}
	return contracts.Position{}, httpx.ErrNotFound
}
func (f *fakePositions) Latest(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.Position, error) {
	return nil, nil
}
func (f *fakePositions) LatestAll(context.Context, uuid.UUID) ([]contracts.Position, error) {
	return nil, nil
}
func (f *fakePositions) sorted(tenant, dev uuid.UUID) []contracts.Position {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.Position
	for _, p := range f.pos {
		if p.TenantID == tenant && p.DeviceID == dev {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].FixTime.Equal(out[j].FixTime) {
			return out[i].FixTime.Before(out[j].FixTime)
		}
		return out[i].ID < out[j].ID
	})
	return out
}
func (f *fakePositions) Range(_ context.Context, tenant, dev uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []contracts.Position
	for _, p := range f.sorted(tenant, dev) {
		if p.FixTime.Before(from) || !p.FixTime.Before(to) {
			continue
		}
		if after != nil && (p.FixTime.Before(after.FixTime) || (p.FixTime.Equal(after.FixTime) && p.ID <= after.ID)) {
			continue
		}
		out = append(out, p)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
func (f *fakePositions) Previous(_ context.Context, tenant, dev uuid.UUID, t time.Time) (*contracts.Position, error) {
	var last *contracts.Position
	for _, p := range f.sorted(tenant, dev) {
		if p.FixTime.Before(t) {
			pp := p
			last = &pp
		}
	}
	return last, nil
}
func (f *fakePositions) UpdateAddress(context.Context, uuid.UUID, int64, time.Time, string) error {
	return nil
}

// fakeEvents implements contracts.EventReader.
type fakeEvents struct{ evs []contracts.Event }

func (f *fakeEvents) add(dev contracts.DeviceInfo, typ string, t time.Time, mod func(*contracts.Event)) contracts.Event {
	e := contracts.Event{ID: uuid.New(), TenantID: dev.TenantID, DeviceID: dev.ID, Type: typ, EventTime: t, Attributes: map[string]any{}}
	if mod != nil {
		mod(&e)
	}
	f.evs = append(f.evs, e)
	return e
}
func (f *fakeEvents) Get(_ context.Context, tenant, id uuid.UUID) (contracts.Event, error) {
	for _, e := range f.evs {
		if e.ID == id && e.TenantID == tenant {
			return e, nil
		}
	}
	return contracts.Event{}, httpx.ErrNotFound
}
func (f *fakeEvents) Range(_ context.Context, tenant uuid.UUID, devs []uuid.UUID, types []string, from, to time.Time, limit, offset int) ([]contracts.Event, error) {
	var all []contracts.Event
	for _, e := range f.evs {
		if e.TenantID != tenant || !slices.Contains(devs, e.DeviceID) || (len(types) > 0 && !slices.Contains(types, e.Type)) {
			continue
		}
		if e.EventTime.Before(from) || !e.EventTime.Before(to) {
			continue
		}
		all = append(all, e)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].EventTime.Before(all[j].EventTime) })
	if offset >= len(all) {
		return nil, nil
	}
	all = all[offset:]
	if len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// fakeTrips implements contracts.TripReader.
type fakeTrips struct {
	trips []contracts.Trip
	stops []contracts.Stop
}

func (f *fakeTrips) Trips(_ context.Context, _ uuid.UUID, dev uuid.UUID, from, to time.Time) ([]contracts.Trip, error) {
	var out []contracts.Trip
	for _, t := range f.trips {
		if t.DeviceID == dev && !t.StartTime.Before(from) && t.StartTime.Before(to) {
			out = append(out, t)
		}
	}
	return out, nil
}
func (f *fakeTrips) Stops(_ context.Context, _ uuid.UUID, dev uuid.UUID, from, to time.Time) ([]contracts.Stop, error) {
	var out []contracts.Stop
	for _, s := range f.stops {
		if s.DeviceID == dev && !s.StartTime.Before(from) && s.StartTime.Before(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

type fakeGeofences struct{ names map[uuid.UUID]string }

func (f *fakeGeofences) GetMany(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]contracts.GeofenceInfo, error) {
	var out []contracts.GeofenceInfo
	for _, id := range ids {
		if n, ok := f.names[id]; ok {
			out = append(out, contracts.GeofenceInfo{ID: id, Name: n})
		}
	}
	return out, nil
}
func (f *fakeGeofences) Containing(context.Context, uuid.UUID, uuid.UUID, float64, float64, time.Time) ([]uuid.UUID, error) {
	return nil, nil
}

type fakeDrivers struct{ drivers []contracts.DriverInfo }

func (f *fakeDrivers) ByUniqueID(_ context.Context, _ uuid.UUID, u string) (*contracts.DriverInfo, error) {
	for _, d := range f.drivers {
		if d.UniqueID == u {
			dd := d
			return &dd, nil
		}
	}
	return nil, nil
}
func (f *fakeDrivers) GetMany(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]contracts.DriverInfo, error) {
	var out []contracts.DriverInfo
	for _, d := range f.drivers {
		if slices.Contains(ids, d.ID) {
			out = append(out, d)
		}
	}
	return out, nil
}

type fakeMaintenance struct {
	byDevice map[uuid.UUID][]contracts.MaintenanceInfo
}

func (f *fakeMaintenance) ForDevice(_ context.Context, _ uuid.UUID, dev uuid.UUID) ([]contracts.MaintenanceInfo, error) {
	return f.byDevice[dev], nil
}
func (f *fakeMaintenance) GetMany(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]contracts.MaintenanceInfo, error) {
	var out []contracts.MaintenanceInfo
	for _, ms := range f.byDevice {
		for _, m := range ms {
			if slices.Contains(ids, m.ID) {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

type fakeCalendar struct{ active bool }

func (f *fakeCalendar) Active(context.Context, uuid.UUID, *uuid.UUID, time.Time) (bool, error) {
	return f.active, nil
}

type fakeMailer struct {
	mu   sync.Mutex
	sent []contracts.Mail
	err  error
}

func (f *fakeMailer) SendMail(_ context.Context, m contracts.Mail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

type fakeUsers struct{ prefs map[uuid.UUID]map[string]any }

func (f *fakeUsers) GetUser(_ context.Context, tenant, id uuid.UUID) (contracts.UserInfo, error) {
	p, ok := f.prefs[id]
	if !ok {
		return contracts.UserInfo{}, httpx.ErrNotFound
	}
	return contracts.UserInfo{ID: id, TenantID: tenant, Preferences: p}, nil
}
func (f *fakeUsers) UsersForDevice(context.Context, uuid.UUID, uuid.UUID) ([]contracts.UserInfo, error) {
	return nil, nil
}
func (f *fakeUsers) LinkedUsers(context.Context, uuid.UUID, string, uuid.UUID) ([]contracts.UserInfo, error) {
	return nil, nil
}

// env bundles a service with fakes.
type env struct {
	s     *Service
	acc   *fakeAccess
	devs  *fakeDevices
	pos   *fakePositions
	evs   *fakeEvents
	trips *fakeTrips
	geo   *fakeGeofences
	drv   *fakeDrivers
	mnt   *fakeMaintenance
	cal   *fakeCalendar
	mail  *fakeMailer
	users *fakeUsers
	ta    uuid.UUID
	tb    uuid.UUID
}

func newEnv(mod func(*Deps)) *env {
	acc := newFakeAccess()
	e := &env{acc: acc, devs: &fakeDevices{acc: acc, devices: map[uuid.UUID]contracts.DeviceInfo{}, parents: map[uuid.UUID]uuid.UUID{}},
		pos: &fakePositions{}, evs: &fakeEvents{}, trips: &fakeTrips{}, geo: &fakeGeofences{names: map[uuid.UUID]string{}},
		drv: &fakeDrivers{}, mnt: &fakeMaintenance{byDevice: map[uuid.UUID][]contracts.MaintenanceInfo{}},
		cal: &fakeCalendar{active: true}, mail: &fakeMailer{}, users: &fakeUsers{prefs: map[uuid.UUID]map[string]any{}},
		ta: uuid.New(), tb: uuid.New()}
	d := Deps{DeviceAccess: e.devs, Access: acc, Devices: e.devs, Positions: e.pos, Events: e.evs, Trips: e.trips,
		Geofences: e.geo, Drivers: e.drv, Maintenance: e.mnt, Calendars: e.cal, Mailer: e.mail, Users: e.users}
	if mod != nil {
		mod(&d)
	}
	e.s = NewService(d)
	return e
}

func admin(tenant uuid.UUID) *auth.Principal {
	return &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleAdmin, Method: auth.MethodSession, Name: "admin"}
}

func asP(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }
