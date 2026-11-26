package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the telemetry service.
type Deps struct {
	DB        *database.DB
	Devices   auth.DeviceAccess         // device authorization for API calls
	Directory contracts.DeviceDirectory // optional: tenant existence checks
	Positions contracts.PositionReader  // bounded position paging for series
	Tracking  config.TrackingConfig     // maxQueryRange, maxPageSize
	Log       *slog.Logger
	Now       func() time.Time

	// CacheTTL bounds staleness of the enricher calibration cache (default 30s).
	CacheTTL time.Duration
	// EnrichTimeout bounds the enricher's database lookup (default 2s).
	EnrichTimeout time.Duration
	// PageSize is the positions page size for series (default 1000).
	PageSize int
	// MaxPositions caps positions scanned per series request (default 200000).
	MaxPositions int
}

// Service implements the sensor registry, calibrations, the calibration
// enricher and historical series queries.
type Service struct {
	d    Deps
	repo repo

	mu    sync.Mutex
	cache map[cacheKey]cacheEntry
}

type cacheKey struct{ tenant, device uuid.UUID }

type cacheEntry struct {
	cals []*Calibration
	exp  time.Time
}

const maxCacheEntries = 100000

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.CacheTTL <= 0 {
		d.CacheTTL = 30 * time.Second
	}
	if d.EnrichTimeout <= 0 {
		d.EnrichTimeout = 2 * time.Second
	}
	if d.PageSize <= 0 {
		d.PageSize = seriesPageSize
	}
	if d.MaxPositions <= 0 {
		d.MaxPositions = MaxSeriesPositions
	}
	if d.Tracking.MaxQueryRange.Duration <= 0 {
		d.Tracking.MaxQueryRange.Duration = 31 * 24 * time.Hour
	}
	return &Service{d: d, cache: map[cacheKey]cacheEntry{}}
}

// ---------------------------------------------------------------- authorization

// checkDevice authorizes device access (404 when not visible) and confirms
// the device exists in the principal's tenant.
func (s *Service) checkDevice(ctx context.Context, p *auth.Principal, device uuid.UUID, write bool) error {
	var err error
	if write {
		err = s.d.Devices.CanWriteDevice(ctx, p, device)
	} else {
		err = s.d.Devices.CanReadDevice(ctx, p, device)
	}
	if err != nil {
		return err
	}
	if s.d.Directory != nil {
		if _, err := s.d.Directory.Get(ctx, p.TenantID, device); err != nil {
			if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
				return httpx.NotFound("device")
			}
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- registry

// Registry is the GET /telemetry/sensors response.
type Registry struct {
	Sensors    []Sensor   `json:"sensors"`
	Families   []Family   `json:"families"`
	Units      []UnitInfo `json:"units"`
	Categories []string   `json:"categories"`
}

// SensorRegistry returns the typed sensor registry (authenticated).
func (s *Service) SensorRegistry(ctx context.Context) (Registry, error) {
	if _, err := auth.Require(ctx); err != nil {
		return Registry{}, err
	}
	seen := map[string]bool{}
	var cats []string
	for _, x := range Sensors() {
		if !seen[x.Category] {
			seen[x.Category] = true
			cats = append(cats, x.Category)
		}
	}
	for _, f := range families {
		if !seen[f.Category] {
			seen[f.Category] = true
			cats = append(cats, f.Category)
		}
	}
	cats = append(cats, CatUnknown)
	return Registry{Sensors: Sensors(), Families: Families(), Units: Units(), Categories: cats}, nil
}

// ---------------------------------------------------------------- calibrations

// ListCalibrations lists calibrations of one device or of all visible devices.
func (s *Service) ListCalibrations(ctx context.Context, device *uuid.UUID, page httpx.Page) ([]*Calibration, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var devices []uuid.UUID
	if device != nil {
		if err := s.checkDevice(ctx, p, *device, false); err != nil {
			return nil, "", err
		}
		devices = []uuid.UUID{*device}
	} else {
		ids, all, err := s.d.Devices.VisibleDevices(ctx, p)
		if err != nil {
			return nil, "", err
		}
		if !all {
			if len(ids) == 0 {
				return []*Calibration{}, "", nil
			}
			devices = ids
		}
	}
	var out []*Calibration
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, devices, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// requireCalibration loads a calibration and authorizes its device.
func (s *Service) requireCalibration(ctx context.Context, p *auth.Principal, id uuid.UUID, write bool) (*Calibration, error) {
	var c *Calibration
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		c, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("calibration")
	}
	if err != nil {
		return nil, err
	}
	if err := s.checkDevice(ctx, p, c.DeviceID, write); err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			return nil, httpx.NotFound("calibration")
		}
		return nil, err
	}
	return c, nil
}

// GetCalibration returns one visible calibration.
func (s *Service) GetCalibration(ctx context.Context, id uuid.UUID) (*Calibration, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return s.requireCalibration(ctx, p, id, false)
}

func mapWriteErr(err error) error {
	switch {
	case database.IsUniqueViolation(err, "telemetry_calibrations_target"):
		return httpx.Conflict("a calibration with this targetKey already exists for the device")
	case database.IsForeignKeyViolation(err):
		return httpx.NotFound("device")
	case database.IsCheckViolation(err):
		return httpx.ErrValidation.WithCause(err)
	}
	return err
}

// CreateCalibration adds a calibration to a writable device.
func (s *Service) CreateCalibration(ctx context.Context, in CalibrationInput) (*Calibration, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	c, err := in.Validate()
	if err != nil {
		return nil, err
	}
	if err := s.checkDevice(ctx, p, c.DeviceID, true); err != nil {
		return nil, err
	}
	c.TenantID = p.TenantID
	var created *Calibration
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, c); err != nil {
			return mapWriteErr(err)
		}
		e := audit.FromContext(ctx, "telemetry.calibration.create", "calibration", created.ID.String())
		e.Details = map[string]any{"deviceId": created.DeviceID, "sourceKey": created.SourceKey, "targetKey": created.TargetKey, "method": created.Method}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.invalidate(p.TenantID, created.DeviceID)
	return created, nil
}

// UpdateCalibration replaces a calibration (deviceId is immutable).
func (s *Service) UpdateCalibration(ctx context.Context, id uuid.UUID, in CalibrationInput) (*Calibration, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := s.requireCalibration(ctx, p, id, true)
	if err != nil {
		return nil, err
	}
	if in.DeviceID == uuid.Nil {
		in.DeviceID = cur.DeviceID
	}
	c, err := in.Validate()
	if err != nil {
		return nil, err
	}
	if c.DeviceID != cur.DeviceID {
		return nil, httpx.Invalid("deviceId", "cannot be changed; delete and recreate the calibration")
	}
	c.ID, c.TenantID = id, p.TenantID
	var updated *Calibration
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.repo.getForUpdate(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		var err error
		if updated, err = s.repo.update(ctx, tx, c); err != nil {
			return mapWriteErr(err)
		}
		e := audit.FromContext(ctx, "telemetry.calibration.update", "calibration", id.String())
		e.Details = map[string]any{"deviceId": updated.DeviceID, "targetKey": updated.TargetKey}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("calibration")
	}
	if err != nil {
		return nil, err
	}
	s.invalidate(p.TenantID, updated.DeviceID)
	return updated, nil
}

// DeleteCalibration removes a calibration.
func (s *Service) DeleteCalibration(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	cur, err := s.requireCalibration(ctx, p, id, true)
	if err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("calibration")
		}
		e := audit.FromContext(ctx, "telemetry.calibration.delete", "calibration", id.String())
		e.Details = map[string]any{"deviceId": cur.DeviceID, "targetKey": cur.TargetKey}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return err
	}
	s.invalidate(p.TenantID, cur.DeviceID)
	return nil
}

// ---------------------------------------------------------------- enricher cache

func (s *Service) invalidate(tenant, device uuid.UUID) {
	s.mu.Lock()
	delete(s.cache, cacheKey{tenant, device})
	s.mu.Unlock()
}

// deviceCalibrations returns enabled calibrations of a device (cached).
func (s *Service) deviceCalibrations(ctx context.Context, tenant, device uuid.UUID) ([]*Calibration, error) {
	k := cacheKey{tenant, device}
	now := s.d.Now()
	s.mu.Lock()
	if e, ok := s.cache[k]; ok && now.Before(e.exp) {
		s.mu.Unlock()
		return e.cals, nil
	}
	s.mu.Unlock()
	var cals []*Calibration
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		cals, err = s.repo.enabledForDevice(ctx, tx, tenant, device)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if len(s.cache) >= maxCacheEntries {
		s.cache = map[cacheKey]cacheEntry{}
	}
	s.cache[k] = cacheEntry{cals: cals, exp: now.Add(s.d.CacheTTL)}
	s.mu.Unlock()
	return cals, nil
}

// ---------------------------------------------------------------- series

// SeriesFor returns historical sensor series for one visible device.
func (s *Service) SeriesFor(ctx context.Context, q SeriesQuery) (*SeriesResult, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := q.Validate(s.d.Tracking.MaxQueryRange.Duration); err != nil {
		return nil, err
	}
	if err := s.checkDevice(ctx, p, q.DeviceID, false); err != nil {
		return nil, err
	}
	if s.d.Positions == nil {
		return nil, httpx.Unavailable("positions reader not configured")
	}
	q.From, q.To = q.From.UTC(), q.To.UTC()
	b := newSeriesBuilder(q)
	res := &SeriesResult{DeviceID: q.DeviceID, From: q.From, To: q.To}
	if q.Bucket > 0 {
		sec := int64(q.Bucket / time.Second)
		res.Bucket = &sec
	}
	page := s.d.PageSize
	if mp := s.d.Tracking.MaxPageSize; mp > 0 && page > mp {
		page = mp
	}
	var after *contracts.Cursor
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		limit := page
		if rem := s.d.MaxPositions - res.Positions; rem < limit {
			limit = rem
		}
		if limit <= 0 {
			res.Truncated = true
			break
		}
		ps, err := s.d.Positions.Range(ctx, p.TenantID, q.DeviceID, q.From, q.To, limit, after)
		if err != nil {
			return nil, fmt.Errorf("telemetry: read positions: %w", err)
		}
		for i := range ps {
			b.add(&ps[i])
		}
		res.Positions += len(ps)
		if len(ps) < limit {
			break
		}
		last := ps[len(ps)-1]
		after = &contracts.Cursor{FixTime: last.FixTime, ID: last.ID}
		if res.Positions >= s.d.MaxPositions {
			// probe whether more data exists beyond the cap
			more, err := s.d.Positions.Range(ctx, p.TenantID, q.DeviceID, q.From, q.To, 1, after)
			if err != nil {
				return nil, fmt.Errorf("telemetry: read positions: %w", err)
			}
			res.Truncated = len(more) > 0
			break
		}
	}
	res.Series = b.result()
	return res, nil
}
