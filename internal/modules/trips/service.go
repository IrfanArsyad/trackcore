package trips

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the trips service.
type Deps struct {
	DB        *database.DB
	Devices   auth.DeviceAccess         // device authorization for API calls
	Directory contracts.DeviceDirectory // optional: per-device overrides + tenant existence checks
	Positions contracts.PositionReader  // bounded position paging
	Drivers   contracts.DriverReader    // optional: driver names in API output
	Bus       *eventbus.Bus             // optional: trips.updated live notifications
	Config    config.TripsConfig        // trips.* defaults
	// LegacyMotionLogic selects the old MotionProcessor segmentation (upstream
	// report.trip.newLogic=false). Default false = upstream 6.17.0 new logic.
	LegacyMotionLogic bool
	// New-logic server defaults (upstream report.trip.minDistance/minDuration/
	// stopGap); zero values use the upstream defaults 200 m / 180 s / 3600 s.
	// Devices override them with the same attribute keys.
	MinDistance float64
	MinDuration time.Duration
	StopGap     time.Duration
	MaxRange    time.Duration // tracking.maxQueryRange (0 = 31 days)
	PageSize    int           // positions per Range page (default 1000)
	Log         *slog.Logger
	Now         func() time.Time
}

// Service implements trips/stops materialization, queries and
// contracts.TripReader.
type Service struct {
	d    Deps
	repo repo
}

var _ contracts.TripReader = (*Service)(nil)

// Limits.
const (
	maxDevicesPerQuery = 100
	maxRowsPerDevice   = 10000
	defaultPageSize    = 1000
)

var (
	epoch       = time.Unix(0, 0).UTC()
	farFuture   = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC)
	errGone     = errors.New("trips: device no longer exists")
	errNoReader = errors.New("trips: positions reader not configured")
)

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
	if d.PageSize <= 0 {
		d.PageSize = defaultPageSize
	}
	return &Service{d: d}
}

// ---------------------------------------------------------------- configuration

// deviceConfig resolves the effective segmentation configuration.
func (s *Service) deviceConfig(ctx context.Context, tenant, device uuid.UUID) (Config, error) {
	cfg := ConfigFrom(s.d.Config)
	cfg.Legacy = s.d.LegacyMotionLogic
	if s.d.MinDistance > 0 {
		cfg.MinDistance = s.d.MinDistance
	}
	if s.d.MinDuration > 0 {
		cfg.MinDuration = s.d.MinDuration
	}
	if s.d.StopGap > 0 {
		cfg.StopGap = s.d.StopGap
	}
	if s.d.Directory == nil {
		return cfg, nil
	}
	attrs, err := s.d.Directory.EffectiveAttributes(ctx, tenant, device)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
			return cfg, errGone
		}
		return cfg, err
	}
	return cfg.WithAttributes(attrs), nil
}

// ---------------------------------------------------------------- materialization

// Result describes one materialization step.
type Result struct {
	DeviceID uuid.UUID `json:"deviceId"`
	Changed  bool      `json:"changed"`
	Version  int       `json:"version"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Trips    int       `json:"trips"`
	Stops    int       `json:"stops"`
}

// HandlePositionCreated is the outbox handler for position.created
// (TC-09-006). It is idempotent: duplicates and replays leave the output
// and version unchanged; in-order positions advance the streaming state;
// late positions recompute a bounded window and bump the version.
func (s *Service) HandlePositionCreated(ctx context.Context, e eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := e.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("trips: decode position.created: %w", err))
	}
	p := pc.Position
	tenant := e.Tenant()
	if tenant == uuid.Nil {
		tenant = p.TenantID
	}
	switch {
	case tenant == uuid.Nil:
		return outbox.Permanent(errors.New("trips: position.created without tenant"))
	case p.TenantID != uuid.Nil && p.TenantID != tenant:
		return outbox.Permanent(errors.New("trips: position tenant does not match envelope tenant"))
	case p.DeviceID == uuid.Nil || p.ID == 0 || p.FixTime.IsZero():
		return outbox.Permanent(errors.New("trips: position.created without device, id or fix time"))
	}
	p.TenantID = tenant
	res, err := s.Apply(ctx, tenant, p)
	if errors.Is(err, errGone) {
		return nil // device deleted meanwhile; nothing to materialize
	}
	if err != nil {
		return err
	}
	s.publish(tenant, res)
	return nil
}

// Apply materializes one position for its device.
func (s *Service) Apply(ctx context.Context, tenant uuid.UUID, p contracts.Position) (Result, error) {
	if s.d.Positions == nil {
		return Result{}, errNoReader
	}
	device := p.DeviceID
	cfg, err := s.deviceConfig(ctx, tenant, device)
	if err != nil {
		return Result{}, err
	}
	pk := keyOf(p)
	for attempt := 0; attempt < maxRebuildAttempts; attempt++ {
		res := Result{DeviceID: device}
		var req *rebuildReq
		// Fast path under the per-device row lock: duplicates and in-order
		// positions never read positions, so the lock is held only for O(1) work.
		err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			st, err := s.repo.lockState(ctx, tx, tenant, device)
			if err != nil {
				return err
			}
			res.Version = st.Version
			switch {
			case st.State == nil:
				// first event for this device: replay history up to this position
				req = &rebuildReq{snap: st, until: &pk}
				return errNeedRebuild // roll back: don't persist an empty state row
			case st.State.Last != nil && st.State.Last.ID == p.ID:
				return nil // exact duplicate of the newest processed position
			}
			last, hasLast := st.State.LastKey()
			if !hasLast || pk.after(last) {
				return s.appendInOrder(ctx, tx, tenant, device, cfg, st, p, &res)
			}
			// late (or replayed older) position: recompute up to what was processed
			fix := p.FixTime.UTC()
			req = &rebuildReq{snap: st, from: &fix, until: &last}
			return errNeedRebuild
		})
		if database.IsForeignKeyViolation(err) {
			return res, errGone
		}
		if errors.Is(err, errNeedRebuild) {
			err = nil
		}
		if err != nil || req == nil {
			return res, err
		}
		res, err = s.rebuildOptimistic(ctx, tenant, device, cfg, *req, nil)
		if errors.Is(err, errStale) {
			continue // state advanced meanwhile (concurrent recalculate); re-plan
		}
		if database.IsForeignKeyViolation(err) {
			return res, errGone
		}
		return res, err
	}
	return Result{DeviceID: device}, fmt.Errorf("trips: device %s: %w", device, errContention)
}

// Optimistic rebuild (concurrency): replaying positions can take many
// PositionReader pages. Holding the trip_state row lock (and a pooled
// connection) across those reads would let parallel outbox partitions
// exhaust the pool while waiting for the reader's own connections. The
// replay is therefore planned without any lock from a snapshot of the state
// and committed in a short transaction that re-locks the row and verifies the
// snapshot (version + last processed key) is unchanged; otherwise the plan is
// discarded and recomputed (errStale). Per-device ordering from the outbox
// means only POST /trips/recalculate can race with the consumer.
const maxRebuildAttempts = 5

var (
	errStale       = errors.New("trips: device state changed during rebuild")
	errNeedRebuild = errors.New("trips: rebuild required") // internal: ends the fast-path tx
	errContention  = errors.New("trips: rebuild retried too often (concurrent recalculation)")
)

type rebuildReq struct {
	snap  *stateRow
	from  *time.Time
	until *key
	// rejoin (recalculation, new logic): once the replay has passed this
	// time, it ends at the first checkpoint equal to the stored one (see
	// replayStop) instead of replaying through the newest position.
	rejoin *time.Time
}

type rebuildPlan struct {
	anchorStart *time.Time
	closed      []segment
	state       State
	open        *segment
	// cut is set when the replay rejoined the stored output: only rows
	// starting in [anchorStart, cut) are replaced; rows from cut on and the
	// device state row are kept (they are what the replay would reproduce).
	cut *snap
	// rejoinedAt is the closing position fix time of the rejoining checkpoint.
	rejoinedAt time.Time
}

// sameSnapshot reports whether the locked state still equals the planned one.
func sameSnapshot(a, b *stateRow) bool {
	if a.Version != b.Version || (a.State == nil) != (b.State == nil) {
		return false
	}
	if a.State == nil {
		return true
	}
	ka, oka := a.State.LastKey()
	kb, okb := b.State.LastKey()
	return oka == okb && (!oka || (ka.ID == kb.ID && ka.Fix.Equal(kb.Fix)))
}

// rebuildOptimistic plans outside any lock, then commits after re-validating
// the snapshot. extra runs inside the commit transaction (audit).
func (s *Service) rebuildOptimistic(ctx context.Context, tenant, device uuid.UUID, cfg Config, req rebuildReq,
	extra func(tx pgx.Tx, res *Result) error) (Result, error) {
	plan, err := s.planRebuild(ctx, tenant, device, cfg, req)
	if err != nil {
		return Result{DeviceID: device, Version: req.snap.Version}, err
	}
	var res Result
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		cur, err := s.repo.lockState(ctx, tx, tenant, device)
		if err != nil {
			return err
		}
		if !sameSnapshot(cur, req.snap) {
			return errStale
		}
		if res, err = s.commitRebuild(ctx, tx, tenant, device, cur, plan); err != nil {
			return err
		}
		if extra != nil {
			return extra(tx, &res)
		}
		return nil
	})
	return res, err
}

func (s *Service) appendInOrder(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, cfg Config, st *stateRow, p contracts.Position, res *Result) error {
	g := Restore(cfg, device, *st.State)
	if !g.Push(p) {
		return nil // filtered (invalid/outdated)
	}
	closed := g.Drain()
	version := st.Version
	if len(closed) > 0 {
		version++
		if err := s.repo.insertSegments(ctx, tx, tenant, closed, version); err != nil {
			return err
		}
		res.Changed = true
		res.From, res.To = closed[0].Start.Fix, closed[len(closed)-1].End.Fix
		for _, c := range closed {
			if c.Kind == kindTrip {
				res.Trips++
			} else {
				res.Stops++
			}
		}
	}
	res.Version = version
	return s.repo.saveState(ctx, tx, tenant, device, g.State(), g.Open(), version)
}

// rebuild recomputes the device output from an anchor.
//
// Anchor choice (exactness argument): let C be the segment (closed or the
// trailing open one) containing the earliest changed fix time t, and P the
// closed segment preceding C. P was confirmed at some position Q with
// P.start < Q < C.start < t, so P's boundary and the segmenter state after Q
// depend only on positions older than t. Resuming at P.start with the
// confirmed state = P's kind therefore reproduces the full computation
// exactly. Without such a P (t inside the first segment) or when from is
// nil, the whole history is replayed. Positions are paged through
// PositionReader.Range; positions after `until` are ignored so in-flight
// newer events still take the O(1) in-order path.
//
// planRebuild performs the replay without holding locks (see
// rebuildOptimistic); commitRebuild diffs and writes under the row lock.
func (s *Service) planRebuild(ctx context.Context, tenant, device uuid.UUID, cfg Config, req rebuildReq) (*rebuildPlan, error) {
	st, from, until := req.snap, req.from, req.until
	if !cfg.Legacy {
		return s.planRebuildNew(ctx, tenant, device, cfg, from, until, req.rejoin)
	}
	var anchor *boundary
	if from != nil {
		var bs []boundary
		err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			var err error
			bs, err = s.repo.boundariesBefore(ctx, tx, tenant, device, *from, 2)
			return err
		})
		if err != nil {
			return nil, err
		}
		openContains := st.Open != nil && st.Open.Start.Fix.Before(*from) &&
			(len(bs) == 0 || st.Open.Start.Fix.After(bs[0].Start.Fix) ||
				(st.Open.Start.Fix.Equal(bs[0].Start.Fix) && st.Open.Start.ID > bs[0].Start.ID))
		switch {
		case openContains && len(bs) >= 1:
			anchor = &bs[0]
		case !openContains && len(bs) >= 2:
			anchor = &bs[1]
		}
	}
	g := NewSegmenter(cfg, device)
	rangeFrom := epoch
	var anchorStart *time.Time
	if anchor != nil {
		g.resume(anchor.Kind == kindTrip, anchor.Start)
		rangeFrom = anchor.Start.Fix
		t := anchor.Start.Fix
		anchorStart = &t
	}
	return s.replay(ctx, tenant, device, g, rangeFrom, anchorStart, until, nil)
}

// checkpointWindow bounds how many closed segments (latest end first) are
// inspected for a usable checkpoint before falling back to a full replay.
const checkpointWindow = 32

// planRebuildNew picks the latest checkpoint whose closing position is
// strictly before the earliest changed fix time and resumes from it.
//
// Exactness: a checkpoint is the complete segmenter state (motion deque,
// streak, event position, maxSpeed, pass starts) right after processing the
// closing position Q, computed from positions <= Q only. Since every changed
// position is after Q, restoring it and replaying positions after Q
// reproduces the full computation. Every segment emitted after Q starts at or
// after the checkpoint's anchor (the open pass start), and every segment
// emitted at or before Q starts before it, so rows from the anchor on are
// exactly the ones to recompute. Without a usable checkpoint the whole
// history is replayed.
func (s *Service) planRebuildNew(ctx context.Context, tenant, device uuid.UUID, cfg Config, from *time.Time, until *key, rejoin *time.Time) (*rebuildPlan, error) {
	g := NewSegmenter(cfg, device)
	rangeFrom := epoch
	var anchorStart *time.Time
	if from != nil {
		var cks []boundary
		err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			var err error
			cks, err = s.repo.checkpointsBefore(ctx, tx, tenant, device, *from, checkpointWindow)
			return err
		})
		if err != nil {
			return nil, err
		}
		var best *State
		for _, b := range cks {
			c := b.Ckpt
			if c == nil || c.Last == nil || c.anchor() == nil || !c.Last.Fix.Before(*from) || !c.Started {
				continue
			}
			if best == nil || (key{c.Last.Fix, c.Last.ID}).after(key{best.Last.Fix, best.Last.ID}) {
				best = c
			}
		}
		if best != nil {
			g = Restore(cfg, device, best.clone())
			rangeFrom = best.Last.Fix
			t := best.anchor().Fix
			anchorStart = &t
		}
	}
	var stop *replayStop
	if rejoin != nil {
		stop = &replayStop{after: *rejoin, rejoins: func(c segment) (bool, error) { return s.rejoins(ctx, tenant, c) }}
	}
	return s.replay(ctx, tenant, device, g, rangeFrom, anchorStart, until, stop)
}

// replayStop lets a recalculation replay end early (new logic only).
//
// Exactness: a closed segment's checkpoint is the complete segmenter state
// right after its closing position Q. When the recomputed checkpoint equals
// the one stored with the same (deterministic) segment id, the stored output
// after Q was computed from that very state and the positions after Q, so
// replaying further would only reproduce it. The stored rows starting at or
// after the checkpoint anchor and the device state row are therefore kept;
// the rows starting before the anchor are the ones the replay recomputed.
// Positions after the requested range that changed in storage without
// position events thus stay as they were materialized: the range is
// honoured and the output stays continuous.
type replayStop struct {
	after   time.Time
	rejoins func(segment) (bool, error)
}

// rejoins reports whether the stored row with c's id carries the same
// checkpoint as c (see replayStop).
func (s *Service) rejoins(ctx context.Context, tenant uuid.UUID, c segment) (bool, error) {
	if c.Ckpt == nil || c.Ckpt.anchor() == nil {
		return false, nil
	}
	var stored *State
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		stored, err = s.repo.checkpointOf(ctx, tx, tenant, c.DeviceID, c.ID)
		return err
	})
	if err != nil || stored == nil {
		return false, err
	}
	a, err := json.Marshal(c.Ckpt)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(stored)
	if err != nil {
		return false, err
	}
	return bytes.Equal(a, b), nil
}

// replay streams positions from rangeFrom (bounded pages) into g.
func (s *Service) replay(ctx context.Context, tenant, device uuid.UUID, g *Segmenter, rangeFrom time.Time, anchorStart *time.Time, until *key, stop *replayStop) (*rebuildPlan, error) {
	rangeTo := farFuture
	if until != nil {
		// Range's upper bound is exclusive. PostgreSQL timestamptz (and pgx
		// parameter encoding) has microsecond precision and truncates, so the
		// inclusive bound must be at least one microsecond past until (a +1ns
		// bound collapses to until itself and silently drops the position —
		// e.g. a device's very first position on the first-event replay).
		// Positions after until are skipped below, so overshooting is safe.
		rangeTo = until.Fix.Truncate(time.Microsecond).Add(time.Microsecond)
	}
	var cursor *contracts.Cursor
	for {
		page, err := s.d.Positions.Range(ctx, tenant, device, rangeFrom, rangeTo, s.d.PageSize, cursor)
		if err != nil {
			return nil, fmt.Errorf("trips: read positions: %w", err)
		}
		for _, p := range page {
			if until != nil && keyOf(p).after(*until) {
				continue
			}
			before := len(g.closed)
			g.Push(p)
			if stop == nil || len(g.closed) == before || !p.FixTime.After(stop.after) {
				continue
			}
			c := g.closed[len(g.closed)-1]
			ok, err := stop.rejoins(c)
			if err != nil {
				return nil, err
			}
			if ok {
				cut := *c.Ckpt.anchor()
				return &rebuildPlan{anchorStart: anchorStart, closed: g.Drain(), cut: &cut, rejoinedAt: p.FixTime.UTC()}, nil
			}
		}
		if len(page) < s.d.PageSize {
			break
		}
		lastP := page[len(page)-1]
		next := &contracts.Cursor{FixTime: lastP.FixTime, ID: lastP.ID}
		if cursor != nil && !keyOf(lastP).after(key{cursor.FixTime, cursor.ID}) {
			return nil, errors.New("trips: positions reader cursor did not advance")
		}
		cursor = next
	}
	return &rebuildPlan{anchorStart: anchorStart, closed: g.Drain(), state: g.State(), open: g.Open()}, nil
}

// commitRebuild applies a plan under the locked state row st.
func (s *Service) commitRebuild(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, st *stateRow, plan *rebuildPlan) (Result, error) {
	if plan.cut != nil {
		return s.commitRejoined(ctx, tx, tenant, device, st, plan)
	}
	res := Result{DeviceID: device, Version: st.Version}
	closed, anchorStart := plan.closed, plan.anchorStart
	existing, err := s.repo.fingerprintsFrom(ctx, tx, tenant, device, anchorStart)
	if err != nil {
		return res, err
	}
	changed := len(existing) != len(closed)
	if !changed {
		for _, c := range closed {
			if existing[c.ID] != c.fingerprint() {
				changed = true
				break
			}
		}
	}
	version := st.Version
	if changed {
		version++
		if err := s.repo.deleteFrom(ctx, tx, tenant, device, anchorStart); err != nil {
			return res, err
		}
		if err := s.repo.insertSegments(ctx, tx, tenant, closed, version); err != nil {
			return res, err
		}
	}
	state := plan.state
	if err := s.repo.saveState(ctx, tx, tenant, device, state, plan.open, version); err != nil {
		return res, err
	}
	res.Changed, res.Version = changed, version
	if anchorStart != nil {
		res.From = *anchorStart
	} else if len(closed) > 0 {
		res.From = closed[0].Start.Fix
	}
	if state.Last != nil {
		res.To = state.Last.Fix
	}
	for _, c := range closed {
		if c.Kind == kindTrip {
			res.Trips++
		} else {
			res.Stops++
		}
	}
	return res, nil
}

// commitRejoined applies a plan that rejoined the stored output at plan.cut:
// rows starting in [anchorStart, cut) are replaced; everything else (later
// rows, the streaming state and the open segment) is kept.
func (s *Service) commitRejoined(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, st *stateRow, plan *rebuildPlan) (Result, error) {
	res := Result{DeviceID: device, Version: st.Version}
	existing, err := s.repo.fingerprintsBetween(ctx, tx, tenant, device, plan.anchorStart, *plan.cut)
	if err != nil {
		return res, err
	}
	changed := len(existing) != len(plan.closed)
	for _, c := range plan.closed {
		if changed {
			break
		}
		changed = existing[c.ID] != c.fingerprint()
	}
	if changed {
		res.Version++
		if err := s.repo.deleteBetween(ctx, tx, tenant, device, plan.anchorStart, *plan.cut); err != nil {
			return res, err
		}
		if err := s.repo.insertSegments(ctx, tx, tenant, plan.closed, res.Version); err != nil {
			return res, err
		}
		if err := s.repo.setVersion(ctx, tx, tenant, device, res.Version); err != nil {
			return res, err
		}
	}
	res.Changed = changed
	if plan.anchorStart != nil {
		res.From = *plan.anchorStart
	} else if len(plan.closed) > 0 {
		res.From = plan.closed[0].Start.Fix
	}
	res.To = plan.rejoinedAt
	for _, c := range plan.closed {
		if c.Kind == kindTrip {
			res.Trips++
		} else {
			res.Stops++
		}
	}
	return res, nil
}

func (s *Service) publish(tenant uuid.UUID, res Result) {
	if s.d.Bus == nil || !res.Changed {
		return
	}
	env, err := eventbus.New(contracts.TopicTripsUpdated, 1, tenant, s.d.Now(),
		contracts.TripsUpdated{DeviceID: res.DeviceID, From: res.From, To: res.To, Version: res.Version})
	if err != nil {
		s.d.Log.Warn("trips: build trips.updated", "err", err)
		return
	}
	s.d.Bus.Publish(env)
}

// ---------------------------------------------------------------- TripReader (tenant scoped, callers authorize)

// Trips implements contracts.TripReader, including the ongoing trip.
func (s *Service) Trips(ctx context.Context, tenant, device uuid.UUID, from, to time.Time) ([]contracts.Trip, error) {
	var out []contracts.Trip
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		if out, err = s.repo.listTrips(ctx, tx, tenant, device, from, to, maxRowsPerDevice); err != nil {
			return err
		}
		st, err := s.repo.getState(ctx, tx, tenant, device)
		if err != nil {
			return err
		}
		if st != nil && st.Open != nil && st.Open.Kind == kindTrip && st.Open.overlaps(from, to) {
			out = append(out, st.Open.trip(st.Version))
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out, err
}

// Stops implements contracts.TripReader, including the ongoing stop.
func (s *Service) Stops(ctx context.Context, tenant, device uuid.UUID, from, to time.Time) ([]contracts.Stop, error) {
	var out []contracts.Stop
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		if out, err = s.repo.listStops(ctx, tx, tenant, device, from, to, maxRowsPerDevice); err != nil {
			return err
		}
		st, err := s.repo.getState(ctx, tx, tenant, device)
		if err != nil {
			return err
		}
		if st != nil && st.Open != nil && st.Open.Kind == kindStop && st.Open.overlaps(from, to) {
			out = append(out, st.Open.stop(st.Version))
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out, err
}

// ---------------------------------------------------------------- API (principal checked)

// authorizeDevices checks read access to every device (404 when not visible).
func (s *Service) authorizeDevices(ctx context.Context, p *auth.Principal, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return httpx.Invalid("deviceId", "required")
	}
	if len(ids) > maxDevicesPerQuery {
		return httpx.Invalid("deviceId", fmt.Sprintf("at most %d devices per request", maxDevicesPerQuery))
	}
	for _, id := range ids {
		if s.d.Devices == nil {
			return httpx.NotFound("device")
		}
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
	}
	return nil
}

func (s *Service) checkRange(from, to time.Time) error {
	if from.IsZero() || to.IsZero() {
		return httpx.Invalid("from", "from and to are required")
	}
	if !to.After(from) {
		return httpx.Invalid("to", "must be after from")
	}
	if to.Sub(from) > s.d.MaxRange {
		return httpx.Invalid("to", fmt.Sprintf("range exceeds maximum of %s", s.d.MaxRange))
	}
	return nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ListTrips returns trips of visible devices overlapping [from, to).
func (s *Service) ListTrips(ctx context.Context, deviceIDs []uuid.UUID, from, to time.Time) ([]contracts.Trip, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	deviceIDs = dedupe(deviceIDs)
	if err := s.checkRange(from, to); err != nil {
		return nil, err
	}
	if err := s.authorizeDevices(ctx, p, deviceIDs); err != nil {
		return nil, err
	}
	var out []contracts.Trip
	for _, id := range deviceIDs {
		ts, err := s.Trips(ctx, p.TenantID, id, from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	s.fillDrivers(ctx, p.TenantID, out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out, nil
}

// ListStops returns stops of visible devices overlapping [from, to).
func (s *Service) ListStops(ctx context.Context, deviceIDs []uuid.UUID, from, to time.Time) ([]contracts.Stop, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	deviceIDs = dedupe(deviceIDs)
	if err := s.checkRange(from, to); err != nil {
		return nil, err
	}
	if err := s.authorizeDevices(ctx, p, deviceIDs); err != nil {
		return nil, err
	}
	var out []contracts.Stop
	for _, id := range deviceIDs {
		ss, err := s.Stops(ctx, p.TenantID, id, from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, ss...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out, nil
}

// Summaries aggregates trips and stops per visible device.
func (s *Service) Summaries(ctx context.Context, deviceIDs []uuid.UUID, from, to time.Time) ([]Summary, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	deviceIDs = dedupe(deviceIDs)
	if err := s.checkRange(from, to); err != nil {
		return nil, err
	}
	if err := s.authorizeDevices(ctx, p, deviceIDs); err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(deviceIDs))
	for _, id := range deviceIDs {
		ts, err := s.Trips(ctx, p.TenantID, id, from, to)
		if err != nil {
			return nil, err
		}
		ss, err := s.Stops(ctx, p.TenantID, id, from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, summarize(id, from, to, ts, ss))
	}
	return out, nil
}

func (s *Service) fillDrivers(ctx context.Context, tenant uuid.UUID, trips []contracts.Trip) {
	if s.d.Drivers == nil {
		return
	}
	names := map[string]string{}
	for i := range trips {
		u := trips[i].DriverUniqueID
		if u == "" {
			continue
		}
		name, ok := names[u]
		if !ok {
			if d, err := s.d.Drivers.ByUniqueID(ctx, tenant, u); err == nil && d != nil {
				name = d.Name
			}
			names[u] = name
		}
		trips[i].DriverName = name
	}
}

// Recalculate recomputes a device's trips and stops of [from, to] (tenant
// admin, TC-09-006), starting at the segment containing from. With the new
// trip logic (default) the replay ends at the first checkpoint after to that
// equals the stored one, so trips after the range stay as materialized (see
// replayStop). With the legacy logic, or when the recomputed output never
// rejoins the stored one (e.g. after a configuration change), it continues
// through the newest position so the output stays continuous; Result.To
// reports how far it went.
func (s *Service) Recalculate(ctx context.Context, in RecalculateInput) (Result, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return Result{}, err
	}
	if err := in.Validate(s.d.MaxRange); err != nil {
		return Result{}, err
	}
	if err := s.authorizeDevices(ctx, p, []uuid.UUID{in.DeviceID}); err != nil {
		return Result{}, err
	}
	if s.d.Positions == nil {
		return Result{}, httpx.Unavailable("positions reader unavailable")
	}
	cfg, err := s.deviceConfig(ctx, p.TenantID, in.DeviceID)
	if errors.Is(err, errGone) {
		return Result{}, httpx.NotFound("device")
	}
	if err != nil {
		return Result{}, err
	}
	audited := func(tx pgx.Tx, res *Result) error {
		var err error
		if res.Trips, res.Stops, err = s.repo.counts(ctx, tx, p.TenantID, in.DeviceID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "trips.recalculate", "device", in.DeviceID.String())
		e.Details = map[string]any{"from": in.From, "to": in.To, "changed": res.Changed, "version": res.Version}
		return audit.Record(ctx, tx, e)
	}
	for attempt := 0; attempt < maxRebuildAttempts; attempt++ {
		// snapshot (creates the state row if needed) — short lock, no reads
		var st *stateRow
		err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
			var err error
			st, err = s.repo.lockState(ctx, tx, p.TenantID, in.DeviceID)
			return err
		})
		if database.IsForeignKeyViolation(err) {
			return Result{}, httpx.NotFound("device")
		}
		if err != nil {
			return Result{}, err
		}
		req := rebuildReq{snap: st}
		if st.State != nil {
			f := in.From.UTC()
			req.from = &f
			if last, ok := st.State.LastKey(); ok && in.To.Before(last.Fix) {
				to := in.To.UTC()
				req.rejoin = &to
			}
		}
		res, err := s.rebuildOptimistic(ctx, p.TenantID, in.DeviceID, cfg, req, audited)
		if errors.Is(err, errStale) {
			continue // the consumer advanced the device meanwhile; re-plan
		}
		if database.IsForeignKeyViolation(err) {
			return Result{}, httpx.NotFound("device")
		}
		if err != nil {
			return Result{}, err
		}
		s.publish(p.TenantID, res)
		return res, nil
	}
	return Result{}, httpx.Conflict("device trips are being updated concurrently; retry")
}
