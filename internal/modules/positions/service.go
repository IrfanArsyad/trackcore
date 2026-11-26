package positions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the positions service.
type Deps struct {
	DB           *database.DB
	Devices      contracts.DeviceDirectory
	DeviceAccess auth.DeviceAccess
	Outbox       *outbox.Outbox
	Bus          *eventbus.Bus // optional (position.live after commit)
	// Enrichers run in ascending Order(); more may be added with AddEnrichers.
	Enrichers      []contracts.PositionEnricher
	CommandResults contracts.CommandResultSink // optional
	Media          contracts.MediaStore        // optional
	Tracking       config.TrackingConfig
	Filter         config.FilterConfig
	// Coordinates is upstream coordinates.filter/minError/maxError.
	Coordinates config.CoordinatesConfig
	// Calendars evaluates device calendars for filter.calendar (optional;
	// without it the calendar filter is inactive).
	Calendars contracts.CalendarEvaluator
	// LatitudeHemisphere (N|S) / LongitudeHemisphere (E|W) force the sign of
	// coordinates (upstream location.latitudeHemisphere/longitudeHemisphere).
	// Empty fields fall back to Location (config.Location).
	LatitudeHemisphere  string
	LongitudeHemisphere string
	Location            config.LocationConfig
	// MotionSpeedThreshold (m/s) for the "motion" attribute (events.motionSpeedThreshold).
	MotionSpeedThreshold float64
	// EnricherTimeout bounds each enricher call (default 3s).
	EnricherTimeout time.Duration
	Metrics         *metrics.Metrics // optional
	Log             *slog.Logger
	Now             func() time.Time
}

// Service implements the ingest pipeline (contracts.Ingestor), the read
// model (contracts.PositionReader), position queries and partition
// maintenance.
type Service struct {
	d    Deps
	repo repo

	enrichers atomic.Pointer[[]contracts.PositionEnricher]
	daily     dailyCounter

	attrMu    sync.Mutex
	attrCache map[uuid.UUID]attrEntry

	partMu sync.Mutex
	parts  map[string]bool // months known to have a partition ("2006-01")
}

type attrEntry struct {
	attrs     map[string]any
	exp       time.Time
	calLoaded bool
	calendar  *uuid.UUID
}

const attrCacheTTL = 30 * time.Second

var (
	_ contracts.Ingestor       = (*Service)(nil)
	_ contracts.PositionReader = (*Service)(nil)
)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.EnricherTimeout <= 0 {
		d.EnricherTimeout = 3 * time.Second
	}
	if d.LatitudeHemisphere == "" {
		d.LatitudeHemisphere = d.Location.LatitudeHemisphere
	}
	if d.LongitudeHemisphere == "" {
		d.LongitudeHemisphere = d.Location.LongitudeHemisphere
	}
	if d.Tracking.InvalidFixPolicy == "" {
		d.Tracking.InvalidFixPolicy = "store"
	}
	s := &Service{d: d, attrCache: map[uuid.UUID]attrEntry{}, parts: map[string]bool{}}
	s.setEnrichers(d.Enrichers)
	return s
}

// AddEnrichers appends pipeline enrichers (wiring collects them from
// module.EnricherProvider implementations). Safe for concurrent use.
func (s *Service) AddEnrichers(es ...contracts.PositionEnricher) {
	cur := s.enrichers.Load()
	var all []contracts.PositionEnricher
	if cur != nil {
		all = append(all, *cur...)
	}
	s.setEnrichers(append(all, es...))
}

func (s *Service) setEnrichers(es []contracts.PositionEnricher) {
	out := make([]contracts.PositionEnricher, 0, len(es))
	for _, e := range es {
		if e != nil {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Order() < out[j].Order() })
	s.enrichers.Store(&out)
}

func (s *Service) count(outcome string, n int) {
	if s.d.Metrics != nil && n > 0 {
		s.d.Metrics.Positions.WithLabelValues(outcome).Add(float64(n))
	}
}

// ---------------------------------------------------------------- ingest

// deviceBatch groups the positions of one device inside an ingest batch.
type deviceBatch struct {
	ref        contracts.DeviceRef
	candidates []*candidate
	live       *contracts.Position // final live state after commit (published)
}

// Ingest runs the position pipeline for one decoded frame:
//
//	validate → normalize → resolve device → outdated/time handling →
//	enrichers → invalid-fix policy → filters → dedupe → [tx: distance,
//	odometer, engine hours → batch insert → latest (never rewound) →
//	device last update → outbox position.created] → commit → notify →
//	position.live → command results / media.
//
// The gateway ACKs only when err == nil. Positions that fail validation or
// are filtered are counted (Filtered) and do not fail the batch, so a
// device is not forced into endless retransmission. Replays of committed
// positions are counted as Duplicates and produce no domain events.
func (s *Service) Ingest(ctx context.Context, b contracts.IngestBatch) (contracts.IngestResult, error) {
	var res contracts.IngestResult
	start := time.Now()
	if b.Result == nil {
		return res, nil
	}
	serverTime := b.ReceivedAt
	if serverTime.IsZero() {
		serverTime = s.d.Now()
	}
	serverTime = utcMicro(serverTime)

	session := b.UniqueID
	if session == "" {
		session = b.Result.Identify
	}
	refs := map[string]contracts.DeviceRef{}
	refErr := map[string]error{}
	resolve := func(uid string) (contracts.DeviceRef, error) {
		if r, ok := refs[uid]; ok {
			return r, nil
		}
		if e, ok := refErr[uid]; ok {
			return contracts.DeviceRef{}, e
		}
		r, err := s.d.Devices.ResolveUniqueID(ctx, uid)
		if err != nil {
			refErr[uid] = err
			return r, err
		}
		refs[uid] = r
		return r, nil
	}
	if session != "" {
		ref, err := resolve(session)
		if err != nil {
			return res, err
		}
		res.Device = ref
	}

	// 1-2: validate + normalize, group by device (arrival order kept)
	groups := map[uuid.UUID]*deviceBatch{}
	var order []uuid.UUID
	for i := range b.Result.Positions {
		dp := b.Result.Positions[i] // copy; never mutate the caller's frame
		dp.Attributes = copyMap(dp.Attributes)
		uid := dp.UniqueID
		if uid == "" {
			uid = session
		}
		if uid == "" {
			return res, contracts.ErrUnknownDevice
		}
		ref, err := resolve(uid)
		if err != nil {
			if errors.Is(err, contracts.ErrUnknownDevice) || errors.Is(err, contracts.ErrDeviceDisabled) {
				// sub-device of a multi-device frame: drop, keep the rest
				res.Filtered++
				s.count("unknown_device", 1)
				continue
			}
			return res, err
		}
		if res.Device.DeviceID == uuid.Nil {
			res.Device = ref
		}
		if err := normalize(&dp, serverTime); err != nil {
			reason, _ := rejectReason(err)
			res.Filtered++
			s.count("rejected_"+reason, 1)
			s.d.Log.Debug("position rejected", "device", ref.DeviceID, "reason", reason)
			continue
		}
		g := groups[ref.DeviceID]
		if g == nil {
			g = &deviceBatch{ref: ref}
			groups[ref.DeviceID] = g
			order = append(order, ref.DeviceID)
		}
		c := &candidate{index: i, messageKey: MessageKey(&dp), pos: contracts.Position{
			TenantID: ref.TenantID, DeviceID: ref.DeviceID, Protocol: b.Protocol, ServerTime: serverTime,
			DeviceTime: dp.DeviceTime, FixTime: dp.FixTime, Valid: dp.Valid, Outdated: dp.Outdated,
			Latitude: dp.Latitude, Longitude: dp.Longitude, Altitude: dp.Altitude, Speed: dp.Speed,
			Course: dp.Course, Accuracy: dp.Accuracy, Network: dp.Network, Attributes: dp.Attributes,
		}}
		if c.pos.Attributes == nil {
			c.pos.Attributes = map[string]any{}
		}
		g.candidates = append(g.candidates, c)
	}

	// 3-6: per-device processing outside the transaction (may call enrichers)
	for _, id := range order {
		g := groups[id]
		kept, filtered, dupes, err := s.prepare(ctx, g)
		if err != nil {
			return res, err
		}
		res.Filtered += filtered
		res.Duplicates += dupes
		g.candidates = kept
	}

	total := 0
	for _, id := range order {
		total += len(groups[id].candidates)
	}
	if total > 0 {
		if err := s.ensurePartitions(ctx, groups); err != nil {
			return res, err
		}
		if err := s.persist(ctx, groups, order, b.Protocol, serverTime, &res); err != nil {
			s.count("error", total)
			return res, err
		}
	} else if res.Device.DeviceID != uuid.Nil && session != "" {
		// identification/heartbeat frame, or every position filtered or
		// rejected: the device still communicated
		if err := s.d.DB.Tx(ctx, database.Tenant(res.Device.TenantID), func(tx pgx.Tx) error {
			return s.d.Devices.MarkUpdate(ctx, tx, res.Device.TenantID, res.Device.DeviceID, b.Protocol, serverTime)
		}); err != nil {
			return res, err
		}
	}
	if s.d.Metrics != nil && total > 0 {
		s.d.Metrics.IngestLatency.Observe(time.Since(start).Seconds())
	}

	// after commit: live fan-out
	if s.d.Outbox != nil && res.Accepted > 0 {
		s.d.Outbox.Notify()
	}
	if s.d.Bus != nil {
		for _, id := range order {
			g := groups[id]
			if g.live == nil {
				continue
			}
			env, err := eventbus.New(contracts.TopicPositionLive, 1, g.ref.TenantID, serverTime,
				contracts.PositionCreated{Position: *g.live, Device: g.ref, Latest: true})
			if err == nil {
				s.d.Bus.Publish(env)
			}
		}
	}

	if err := s.forwardSideData(ctx, b, session, resolve, groups); err != nil {
		return res, err
	}
	return res, nil
}

// prepare applies outdated/time handling, enrichers, invalid-fix policy,
// retention cut-off and filters. It returns the candidates to persist.
func (s *Service) prepare(ctx context.Context, g *deviceBatch) (kept []*candidate, filtered, dupes int, err error) {
	attrs := s.effectiveAttributes(ctx, g.ref)
	fs := resolveFilter(s.d.Filter, attrs)
	override, _ := attrs["time.override"].(string)
	last, err := s.latestFor(ctx, g.ref.TenantID, g.ref.DeviceID)
	if err != nil {
		return nil, 0, 0, err
	}
	enrichers := *s.enrichers.Load()
	now := s.d.Now()
	stored := s.daily.get(g.ref.DeviceID, now)
	storedTotal := s.daily.getTotal(now)
	seen := map[fixKey]bool{}
	for _, c := range g.candidates {
		p := &c.pos
		// upstream OutdatedHandler: reuse the last fix for outdated reports
		if p.Outdated {
			if last != nil {
				p.FixTime, p.Valid = last.FixTime, last.Valid
				p.Latitude, p.Longitude, p.Altitude = last.Latitude, last.Longitude, last.Altitude
				p.Speed, p.Course, p.Accuracy = last.Speed, last.Course, last.Accuracy
			} else {
				p.FixTime = gpsEpoch
			}
		}
		p.DeviceTime, p.FixTime = timeOverride(override, p.DeviceTime, p.FixTime, p.ServerTime)
		s.enrich(ctx, enrichers, g.ref, last, p)
		p.Course = NormalizeCourse(p.Course)
		applyHemisphere(p, s.d.LatitudeHemisphere, s.d.LongitudeHemisphere)
		applyCoordinatesFilter(p, last, s.d.Coordinates)
		if !ValidCoordinates(p.Latitude, p.Longitude) {
			filtered++
			s.count("rejected_"+reasonInvalidCoordinates, 1)
			continue
		}
		// invalid-fix policy (tracking.invalidFixPolicy)
		if !p.Valid {
			switch s.d.Tracking.InvalidFixPolicy {
			case "reject":
				filtered++
				s.count("filtered_invalid_fix", 1)
				continue
			case "useLast":
				if last != nil {
					p.Latitude, p.Longitude, p.Altitude = last.Latitude, last.Longitude, last.Altitude
					p.Course, p.Accuracy, p.Speed = last.Course, last.Accuracy, 0
					p.Attributes[attrInvalidFix] = "useLast"
				}
			}
		}
		if days := s.d.Tracking.RetentionDays; days > 0 && p.FixTime.Before(now.AddDate(0, 0, -days)) {
			filtered++
			s.count("filtered_retention", 1)
			continue
		}
		reasons := fs.evaluate(filterInput{pos: p, last: last, now: now, storedToday: stored, storedTotal: storedTotal})
		if fs.Enable && fs.Calendar && len(reasons) == 0 && !s.calendarActive(ctx, g.ref, p.FixTime) {
			reasons = append(reasons, "Calendar")
		}
		if len(reasons) > 0 {
			filtered++
			s.count("filtered", 1)
			s.d.Log.Debug("position filtered", "device", g.ref.DeviceID, "filters", reasons)
			continue
		}
		k := fixKey{p.FixTime.UnixMicro(), c.messageKey}
		if seen[k] {
			dupes++ // exact duplicate inside one frame
			continue
		}
		seen[k] = true
		kept = append(kept, c)
		stored++
		storedTotal++
		if last == nil || !p.FixTime.Before(last.FixTime) {
			cp := *p
			last = &cp
		}
	}
	return kept, filtered, dupes, nil
}

// enrich runs enrichers with a bounded timeout each; failures are logged
// and never fail ingestion.
func (s *Service) enrich(ctx context.Context, es []contracts.PositionEnricher, ref contracts.DeviceRef, prev, pos *contracts.Position) {
	for _, e := range es {
		func() {
			ectx, cancel := context.WithTimeout(ctx, s.d.EnricherTimeout)
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					s.d.Log.Error("position enricher panic", "enricher", e.Name(), "panic", fmt.Sprint(r))
				}
			}()
			if err := e.Enrich(ectx, ref, prev, pos); err != nil {
				s.d.Log.Warn("position enricher failed", "enricher", e.Name(), "device", ref.DeviceID, "err", err)
			}
		}()
		if pos.Attributes == nil {
			pos.Attributes = map[string]any{}
		}
	}
}

func (s *Service) effectiveAttributes(ctx context.Context, ref contracts.DeviceRef) map[string]any {
	now := time.Now()
	s.attrMu.Lock()
	if e, ok := s.attrCache[ref.DeviceID]; ok && now.Before(e.exp) {
		s.attrMu.Unlock()
		return e.attrs
	}
	s.attrMu.Unlock()
	attrs, err := s.d.Devices.EffectiveAttributes(ctx, ref.TenantID, ref.DeviceID)
	if err != nil {
		s.d.Log.Warn("effective attributes unavailable; using defaults", "device", ref.DeviceID, "err", err)
		return nil
	}
	s.attrMu.Lock()
	if len(s.attrCache) > 100000 {
		s.attrCache = map[uuid.UUID]attrEntry{}
	}
	s.attrCache[ref.DeviceID] = attrEntry{attrs: attrs, exp: now.Add(attrCacheTTL)}
	s.attrMu.Unlock()
	return attrs
}

// calendarActive ports upstream filter.calendar: positions outside the
// device calendar are filtered. Missing evaluator, no calendar or an
// evaluation error keep the position.
func (s *Service) calendarActive(ctx context.Context, ref contracts.DeviceRef, at time.Time) bool {
	if s.d.Calendars == nil {
		return true
	}
	s.attrMu.Lock()
	e, ok := s.attrCache[ref.DeviceID]
	s.attrMu.Unlock()
	var cal *uuid.UUID
	if ok && e.calLoaded && time.Now().Before(e.exp) {
		cal = e.calendar
	} else {
		info, err := s.d.Devices.Get(ctx, ref.TenantID, ref.DeviceID)
		if err != nil {
			s.d.Log.Warn("device unavailable for calendar filter", "device", ref.DeviceID, "err", err)
			return true
		}
		cal = info.CalendarID
		s.attrMu.Lock()
		e = s.attrCache[ref.DeviceID]
		if e.exp.IsZero() {
			e.exp = time.Now().Add(attrCacheTTL)
		}
		e.calLoaded, e.calendar = true, cal
		s.attrCache[ref.DeviceID] = e
		s.attrMu.Unlock()
	}
	if cal == nil || *cal == uuid.Nil {
		return true
	}
	active, err := s.d.Calendars.Active(ctx, ref.TenantID, cal, at)
	if err != nil {
		s.d.Log.Warn("calendar evaluation failed; position kept", "device", ref.DeviceID, "err", err)
		return true
	}
	return active
}

// InvalidateAttributes drops cached effective attributes (device.changed).
func (s *Service) InvalidateAttributes(device uuid.UUID) {
	s.attrMu.Lock()
	delete(s.attrCache, device)
	s.attrMu.Unlock()
}

func (s *Service) latestFor(ctx context.Context, tenant, device uuid.UUID) (*contracts.Position, error) {
	var out *contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.latestOne(ctx, tx, tenant, device)
		return err
	})
	return out, err
}

func monthKey(t time.Time) string { return t.UTC().Format("2006-01") }

// ensurePartitions creates missing monthly partitions in a short separate
// transaction (DDL locks must not be held by the ingest transaction).
func (s *Service) ensurePartitions(ctx context.Context, groups map[uuid.UUID]*deviceBatch) error {
	need := map[string]time.Time{}
	s.partMu.Lock()
	for _, g := range groups {
		for _, c := range g.candidates {
			k := monthKey(c.pos.FixTime)
			if !s.parts[k] {
				need[k] = c.pos.FixTime
			}
		}
	}
	s.partMu.Unlock()
	if len(need) == 0 {
		return nil
	}
	keys := make([]string, 0, len(need))
	for k := range need {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		for _, k := range keys {
			if _, err := s.repo.ensurePartition(ctx, tx, need[k]); err != nil {
				return fmt.Errorf("positions: ensure partition %s: %w", k, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.partMu.Lock()
	for _, k := range keys {
		s.parts[k] = true
	}
	s.partMu.Unlock()
	return nil
}

func (s *Service) forgetPartitions() {
	s.partMu.Lock()
	s.parts = map[string]bool{}
	s.partMu.Unlock()
}

// persist writes all device batches atomically: positions, latest state,
// device last update and outbox rows commit together or not at all.
func (s *Service) persist(ctx context.Context, groups map[uuid.UUID]*deviceBatch, order []uuid.UUID, proto string,
	serverTime time.Time, res *contracts.IngestResult) error {
	// deterministic lock order prevents deadlocks between concurrent batches
	ids := append([]uuid.UUID(nil), order...)
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	byTenant := map[uuid.UUID][]uuid.UUID{}
	var tenants []uuid.UUID
	for _, id := range ids {
		t := groups[id].ref.TenantID
		if _, ok := byTenant[t]; !ok {
			tenants = append(tenants, t)
		}
		byTenant[t] = append(byTenant[t], id)
	}
	accepted, duplicates := 0, 0
	var positionIDs []int64
	opts := accumulatorOptions{UseDeviceOdometer: s.d.Tracking.UseDeviceOdometer,
		IgnitionHours: s.d.Tracking.IgnitionHours, MotionThreshold: s.d.MotionSpeedThreshold}
	// one transaction per tenant (RLS scope); frames practically never span tenants
	for _, tenant := range tenants {
		err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			accepted, duplicates, positionIDs = 0, 0, positionIDs[:0]
			for _, id := range byTenant[tenant] {
				g := groups[id]
				g.live = nil
				a, d, pids, err := s.persistDevice(ctx, tx, g, proto, serverTime, opts)
				if err != nil {
					return err
				}
				accepted += a
				duplicates += d
				positionIDs = append(positionIDs, pids...)
			}
			return nil
		})
		if err != nil {
			for _, id := range byTenant[tenant] {
				groups[id].live = nil
			}
			return err
		}
		res.Accepted += accepted
		res.Duplicates += duplicates
		res.PositionIDs = append(res.PositionIDs, positionIDs...)
		now := s.d.Now()
		for _, id := range byTenant[tenant] {
			n := 0
			for _, c := range groups[id].candidates {
				if c.inserted {
					n++
				}
			}
			s.daily.add(id, n, now)
		}
	}
	s.count("accepted", res.Accepted)
	s.count("duplicate", res.Duplicates)
	return nil
}

func (s *Service) persistDevice(ctx context.Context, tx pgx.Tx, g *deviceBatch, proto string, serverTime time.Time,
	opts accumulatorOptions) (accepted, duplicates int, ids []int64, err error) {
	tenant, device := g.ref.TenantID, g.ref.DeviceID
	if err = s.repo.lockDevice(ctx, tx, device); err != nil {
		return
	}
	latest, err := s.repo.latestOne(ctx, tx, tenant, device)
	if err != nil {
		return
	}
	existing, err := s.repo.existingKeys(ctx, tx, tenant, device, g.candidates)
	if err != nil {
		return
	}
	var fresh []*candidate
	for _, c := range g.candidates {
		c.inserted, c.latest = false, false
		if existing[fixKey{c.pos.FixTime.UnixMicro(), c.messageKey}] {
			duplicates++
			continue
		}
		fresh = append(fresh, c)
	}
	// accumulators: previous position by fix time (late data uses the
	// stored predecessor, in-order data the live state)
	var batchPrev []*contracts.Position
	for _, c := range fresh {
		p := &c.pos
		var prev *contracts.Position
		if latest == nil || !p.FixTime.Before(latest.FixTime) {
			prev = latest
		} else {
			prev, err = s.repo.previous(ctx, tx, tenant, device, p.FixTime)
			if err != nil {
				return
			}
			for _, bp := range batchPrev {
				if bp.FixTime.Before(p.FixTime) && (prev == nil || !bp.FixTime.Before(prev.FixTime)) {
					prev = bp
				}
			}
		}
		accumulate(p, prev, opts)
		batchPrev = append(batchPrev, p)
		if latest == nil || !p.FixTime.Before(latest.FixTime) {
			c.latest = true
			latest = p
		}
	}
	if err = s.repo.insertBatch(ctx, tx, fresh); err != nil {
		return
	}
	var live *contracts.Position
	for _, c := range fresh {
		if !c.inserted {
			duplicates++ // lost a race despite the lock (defensive)
			continue
		}
		accepted++
		ids = append(ids, c.pos.ID)
		key := "position.created:" + tenant.String() + ":" + device.String() + ":" +
			strconv.FormatInt(c.pos.FixTime.UnixMicro(), 10) + ":" + c.messageKey
		env, eerr := eventbus.NewKeyed(key, contracts.TopicPositionCreated, 1, tenant, serverTime,
			contracts.PositionCreated{Position: c.pos, Device: g.ref, Latest: c.latest})
		if eerr != nil {
			err = eerr
			return
		}
		if s.d.Outbox != nil {
			if _, err = s.d.Outbox.Enqueue(ctx, tx, env, device.String()); err != nil {
				return
			}
		}
		if c.latest {
			cp := c.pos
			live = &cp
		}
	}
	if live != nil {
		if err = s.repo.upsertLatest(ctx, tx, *live, false); err != nil {
			return
		}
	}
	if err = s.d.Devices.MarkUpdate(ctx, tx, tenant, device, proto, serverTime); err != nil {
		return
	}
	g.live = live
	return
}

// forwardSideData hands decoded command results and media to their owners.
// Command result failures are logged; media failures are returned so the
// device retransmits (positions are already committed and dedupe).
func (s *Service) forwardSideData(ctx context.Context, b contracts.IngestBatch, session string,
	resolve func(string) (contracts.DeviceRef, error), groups map[uuid.UUID]*deviceBatch) error {
	refFor := func(uid string) (contracts.DeviceRef, bool) {
		if uid == "" {
			uid = session
		}
		if uid == "" {
			return contracts.DeviceRef{}, false
		}
		r, err := resolve(uid)
		return r, err == nil
	}
	if s.d.CommandResults != nil {
		for _, cr := range b.Result.CommandResults {
			ref, ok := refFor(cr.UniqueID)
			if !ok {
				continue
			}
			if cr.Time.IsZero() {
				cr.Time = s.d.Now()
			}
			if err := s.d.CommandResults.DeviceResult(ctx, ref, cr); err != nil {
				s.d.Log.Warn("command result forwarding failed", "device", ref.DeviceID, "err", err)
			}
		}
	}
	if len(b.Result.Media) == 0 {
		return nil
	}
	if s.d.Media == nil {
		s.d.Log.Debug("media dropped: no media store configured", "count", len(b.Result.Media))
		return nil
	}
	for _, m := range b.Result.Media {
		ref, ok := refFor(m.UniqueID)
		if !ok {
			continue
		}
		var pid *int64
		if g := groups[ref.DeviceID]; g != nil && m.PositionIndex >= 0 {
			for _, c := range g.candidates {
				if c.index == m.PositionIndex && c.inserted {
					id := c.pos.ID
					pid = &id
				}
			}
		}
		at := m.Time
		if at.IsZero() {
			at = s.d.Now()
		}
		if _, err := s.d.Media.Ingest(ctx, ref, m.ContentType, m.Name, bytes.NewReader(m.Data), pid, at); err != nil {
			return fmt.Errorf("positions: media ingest: %w", err)
		}
	}
	return nil
}

func copyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
