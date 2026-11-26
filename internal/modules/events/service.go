package events

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the events service.
type Deps struct {
	DB        *database.DB
	Devices   auth.DeviceAccess         // API device authorization
	Directory contracts.DeviceDirectory // effective attributes, groups, status (optional in unit tests)
	Positions contracts.PositionReader  // previous/latest positions (proximity, late alarm dedupe)
	Geofences contracts.GeofenceReader  // optional: geofence speed limits
	Outbox    *outbox.Outbox            // optional: durable event.created fan-out
	Bus       *eventbus.Bus             // optional: live fan-out of committed events
	Events    config.EventsConfig
	Trips     config.TripsConfig
	Tracking  config.TrackingConfig
	// LegacyMotionLogic selects upstream's old MotionProcessor
	// (report.trip.newLogic=false). The default (false) is upstream's
	// default NewMotionProcessor (report.trip.newLogic=true).
	LegacyMotionLogic bool
	Log               *slog.Logger
	Now               func() time.Time
}

// Service implements contracts.EventEmitter, contracts.EventReader, the
// detector consumers, the offline/inactive jobs and the events API.
type Service struct {
	d    Deps
	repo repo

	attrMu sync.Mutex
	attrs  map[[2]uuid.UUID]attrEntry
}

type attrEntry struct {
	v   map[string]any
	exp time.Time
}

// attrCacheTTL bounds staleness of device effective attributes (thresholds).
const attrCacheTTL = 30 * time.Second

// Limits.
const (
	MaxAttributesBytes = 64 << 10
	MaxKeyLength       = 512
	MaxTypeLength      = 64
	DefaultRangeLimit  = 100
	MaxRangeLimit      = 10000
	maxProximityPeers  = 1000
)

var (
	_ contracts.EventEmitter = (*Service)(nil)
	_ contracts.EventReader  = (*Service)(nil)
)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Tracking.MaxQueryRange.Duration <= 0 {
		d.Tracking.MaxQueryRange.Duration = 31 * 24 * time.Hour
	}
	if d.Tracking.MaxPageSize <= 0 {
		d.Tracking.MaxPageSize = 5000
	}
	return &Service{d: d, attrs: map[[2]uuid.UUID]attrEntry{}}
}

// ---------------------------------------------------------------- emitter

func knownType(t string) bool {
	for _, x := range contracts.EventTypes {
		if x == t {
			return true
		}
	}
	return false
}

// ValidateNewEvent checks an event before persistence.
func ValidateNewEvent(ev contracts.NewEvent) error {
	var v httpx.Validation
	v.Check(ev.TenantID != uuid.Nil, "tenantId", "required")
	v.Check(ev.DeviceID != uuid.Nil, "deviceId", "required")
	t := strings.TrimSpace(ev.Type)
	v.Check(t != "" && len(t) <= MaxTypeLength && t == ev.Type, "type", "required, at most 64 characters, no surrounding whitespace")
	v.Check(ev.Key != "" && len(ev.Key) <= MaxKeyLength, "key", "required, at most 512 characters")
	v.Check(!ev.EventTime.IsZero(), "eventTime", "required")
	if ev.Attributes != nil {
		b, err := json.Marshal(ev.Attributes)
		v.Check(err == nil, "attributes", "must be JSON encodable")
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// EventID returns the deterministic id of the event with dedupe key key, so
// replays of the same logical occurrence always map to the same id.
func EventID(tenant uuid.UUID, key string) uuid.UUID {
	return eventbus.KeyID("event:" + tenant.String() + ":" + key)
}

// Emit implements contracts.EventEmitter: it inserts the event inside the
// caller's transaction (atomic with the caller's state change) and enqueues
// event.created. Duplicates by (tenant, Key) return created=false.
func (s *Service) Emit(ctx context.Context, tx pgx.Tx, ev contracts.NewEvent) (bool, error) {
	if err := ValidateNewEvent(ev); err != nil {
		return false, err
	}
	if !knownType(ev.Type) {
		s.d.Log.Debug("emitting non-standard event type", "type", ev.Type)
	}
	e := contracts.Event{ID: EventID(ev.TenantID, ev.Key), TenantID: ev.TenantID, DeviceID: ev.DeviceID, Type: ev.Type,
		EventTime: ev.EventTime.UTC(), PositionID: ev.PositionID, GeofenceID: ev.GeofenceID,
		MaintenanceID: ev.MaintenanceID, Attributes: ev.Attributes}
	if e.Attributes == nil {
		e.Attributes = map[string]any{}
	}
	created, err := s.repo.insertEvent(ctx, tx, &e, ev.Key)
	if err != nil || !created {
		return false, err
	}
	if s.d.Outbox != nil {
		data, err := json.Marshal(e)
		if err != nil {
			return false, err
		}
		env, err := eventbus.NewWithID(e.ID.String(), contracts.TopicEventCreated, 1, e.TenantID, e.EventTime, data)
		if err != nil {
			return false, err
		}
		if _, err := s.d.Outbox.Enqueue(ctx, tx, env, e.DeviceID.String()); err != nil {
			return false, err
		}
		s.d.Outbox.Notify()
	}
	return true, nil
}

// emitAll emits events in order and returns the number created.
func (s *Service) emitAll(ctx context.Context, tx pgx.Tx, evs []contracts.NewEvent) (int, error) {
	n := 0
	for _, ev := range evs {
		ok, err := s.Emit(ctx, tx, ev)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// ---------------------------------------------------------------- reader (contracts.EventReader)

// Get implements contracts.EventReader (tenant scoped, callers authorize).
func (s *Service) Get(ctx context.Context, tenant, id uuid.UUID) (contracts.Event, error) {
	var e contracts.Event
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		e, err = s.repo.getEvent(ctx, tx, tenant, id)
		return err
	})
	if database.IsNoRows(err) {
		return e, httpx.NotFound("event")
	}
	return e, err
}

// Range implements contracts.EventReader: events with eventTime in
// [from,to) ordered by time. Empty deviceIDs/types mean no filter. limit is
// bounded to MaxRangeLimit (<=0 → DefaultRangeLimit).
func (s *Service) Range(ctx context.Context, tenant uuid.UUID, deviceIDs []uuid.UUID, types []string, from, to time.Time,
	limit, offset int) ([]contracts.Event, error) {
	if len(deviceIDs) == 0 {
		deviceIDs = nil
	}
	if len(types) == 0 {
		types = nil
	}
	return s.rangeTx(ctx, tenant, deviceIDs, types, from, to, limit, offset)
}

func (s *Service) rangeTx(ctx context.Context, tenant uuid.UUID, deviceIDs []uuid.UUID, types []string, from, to time.Time,
	limit, offset int) ([]contracts.Event, error) {
	if limit <= 0 {
		limit = DefaultRangeLimit
	}
	if limit > MaxRangeLimit {
		limit = MaxRangeLimit
	}
	if offset < 0 {
		offset = 0
	}
	if !to.After(from) {
		return nil, nil
	}
	var out []contracts.Event
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.rangeEvents(ctx, tx, tenant, deviceIDs, types, from.UTC(), to.UTC(), limit, offset)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------- API

// ListFilter filters the event history API.
type ListFilter struct {
	DeviceIDs []uuid.UUID
	Types     []string
	From, To  time.Time
	Page      httpx.Page
}

// authorizeDevice checks visibility and tenant membership (404 otherwise).
func (s *Service) authorizeDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if err := s.d.Devices.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if s.d.Directory != nil {
		if _, err := s.d.Directory.Get(ctx, p.TenantID, id); err != nil {
			if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
				return httpx.NotFound("device")
			}
			return err
		}
	}
	return nil
}

// ValidTypes normalizes and validates an event type filter. "allEvents"
// (upstream) means no filter.
func ValidTypes(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		for _, t := range strings.Split(raw, ",") {
			t = strings.TrimSpace(t)
			if t == "" || seen[t] {
				continue
			}
			if t == "allEvents" {
				return nil, nil
			}
			if !knownType(t) {
				return nil, httpx.Invalid("type", "unknown event type "+t)
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// List returns a page of visible events.
func (s *Service) List(ctx context.Context, f ListFilter) ([]contracts.Event, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if !f.To.After(f.From) {
		return nil, "", httpx.Invalid("to", "must be after from")
	}
	if f.To.Sub(f.From) > s.d.Tracking.MaxQueryRange.Duration {
		return nil, "", httpx.Invalid("to", "range exceeds maximum of "+s.d.Tracking.MaxQueryRange.Duration.String())
	}
	devices := f.DeviceIDs
	if len(devices) > 0 {
		for _, id := range devices {
			if err := s.authorizeDevice(ctx, p, id); err != nil {
				return nil, "", err
			}
		}
	} else {
		ids, all, err := s.d.Devices.VisibleDevices(ctx, p)
		if err != nil {
			return nil, "", err
		}
		if !all {
			if len(ids) == 0 {
				return []contracts.Event{}, "", nil
			}
			devices = ids
		} else {
			devices = nil
		}
	}
	types := f.Types
	if len(types) == 0 {
		types = nil
	}
	limit := f.Page.Limit
	if limit <= 0 {
		limit = DefaultRangeLimit
	}
	if limit >= MaxRangeLimit {
		limit = MaxRangeLimit - 1
	}
	f.Page.Limit = limit
	items, err := s.rangeTx(ctx, p.TenantID, devices, types, f.From, f.To, limit+1, f.Page.Offset)
	if err != nil {
		return nil, "", err
	}
	next := f.Page.Next(len(items))
	return httpx.Trim(items, f.Page), next, nil
}

// GetVisible returns one event if its device is visible to the principal.
func (s *Service) GetVisible(ctx context.Context, id uuid.UUID) (contracts.Event, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return contracts.Event{}, err
	}
	e, err := s.Get(ctx, p.TenantID, id)
	if err != nil {
		return e, err
	}
	if err := s.authorizeDevice(ctx, p, e.DeviceID); err != nil {
		return contracts.Event{}, httpx.NotFound("event")
	}
	return e, nil
}

// ---------------------------------------------------------------- effective attributes

// deviceAttrs returns cached effective attributes (empty without Directory).
// A missing device returns (nil, ErrNotFound).
//
// Concurrency: the outbox runs devices in parallel, so one cached map is
// handed to several goroutines. The cache stores a private copy (never the
// directory's map) and callers treat the result as read-only (settingsFor
// and the jobs only read it), which makes concurrent use race free.
func (s *Service) deviceAttrs(ctx context.Context, tenant, device uuid.UUID) (map[string]any, error) {
	if s.d.Directory == nil {
		return map[string]any{}, nil
	}
	k := [2]uuid.UUID{tenant, device}
	now := time.Now()
	s.attrMu.Lock()
	if e, ok := s.attrs[k]; ok && now.Before(e.exp) {
		s.attrMu.Unlock()
		return e.v, nil
	}
	s.attrMu.Unlock()
	v, err := s.d.Directory.EffectiveAttributes(ctx, tenant, device)
	if err != nil {
		return nil, err
	}
	v = maps.Clone(v) // never alias the directory's map
	if v == nil {
		v = map[string]any{}
	}
	s.attrMu.Lock()
	if len(s.attrs) > 100000 {
		s.attrs = map[[2]uuid.UUID]attrEntry{}
	}
	s.attrs[k] = attrEntry{v: v, exp: now.Add(attrCacheTTL)}
	s.attrMu.Unlock()
	return v, nil
}

// InvalidateAttributes drops cached effective attributes (tests, device.changed).
func (s *Service) InvalidateAttributes() {
	s.attrMu.Lock()
	s.attrs = map[[2]uuid.UUID]attrEntry{}
	s.attrMu.Unlock()
}

func isNotFound(err error) bool {
	return errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) || errors.Is(err, contracts.ErrUnknownDevice)
}
