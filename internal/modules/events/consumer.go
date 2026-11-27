package events

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
)

// Consumer names (durable outbox subscribers).
const (
	ConsumerPositions = "events.positions"
	ConsumerStatus    = "events.device-status"
	ConsumerLive      = "events.live"
)

// errSkip aborts a transaction for a device that no longer exists.
var errSkip = errors.New("events: device gone")

// settings are the resolved per-device detector thresholds.
type settings struct {
	motion              motionConfig
	newMotion           newMotionConfig
	ignoreDuplicates    bool
	accelThreshold      float64
	brakeThreshold      float64
	fuelDrop            float64
	fuelIncrease        float64
	deviceSpeedLimit    float64
	preferLowest        bool
	overspeed           overspeedConfig
	proximity           proximityConfig
	proximityDevices    []uuid.UUID // explicit linked devices (device attribute proximityDevices)
	hasProximityDevices bool
	customKeys          []string
}

// positionMotion is the upstream KEY_MOTION flag: attributes.motion when
// boolean (set by the protocol or the positions pipeline), else speed above
// event.motion.speedThreshold (what upstream MotionHandler computes).
func positionMotion(p contracts.Position, speedThreshold float64) bool {
	if v, ok := p.Attributes["motion"].(bool); ok {
		return v
	}
	return p.Speed > speedThreshold
}

func durAttr(attrs map[string]any, key string, def time.Duration) time.Duration {
	if v, ok := numAttr(attrs, key); ok && v >= 0 {
		return time.Duration(v * float64(time.Second))
	}
	return def
}

func numOr(attrs map[string]any, key string, def float64) float64 {
	if v, ok := numAttr(attrs, key); ok && v >= 0 {
		return v
	}
	return def
}

func positiveOr(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}

func positiveDurOr(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

func boolOr(attrs map[string]any, key string, def bool) bool {
	if v, ok := boolAttr(attrs, key); ok {
		return v
	}
	return def
}

// settingsFor resolves thresholds: device effective attributes (server
// defaults < groups < device, resolved by the devices module) override the
// events.* / trips.* configuration. Attribute keys follow upstream names.
func (s *Service) settingsFor(attrs map[string]any) settings {
	ec, tc := s.d.Events, s.d.Trips
	st := settings{
		motion: motionConfig{
			MinTripDuration:    durAttr(attrs, "report.trip.minimalTripDuration", tc.MinimalTripDuration.Duration),
			MinTripDistance:    numOr(attrs, "report.trip.minimalTripDistance", tc.MinimalTripDistance),
			MinParkingDuration: durAttr(attrs, "report.trip.minimalParkingDuration", tc.MinimalParkingDuration.Duration),
			MinNoDataDuration:  durAttr(attrs, "report.trip.minimalNoDataDuration", tc.MinimalNoDataDuration.Duration),
			UseIgnition:        boolOr(attrs, "report.trip.useIgnition", tc.UseIgnition),
			SpeedThreshold:     numOr(attrs, "event.motion.speedThreshold", ec.MotionSpeedThreshold),
		},
		// upstream report.trip.minDistance / minDuration / stopGap / useIgnition
		// (CONFIG+DEVICE keys): device/group attribute > trips.minDistance /
		// minDuration / stopGap (same server defaults as the trips module) >
		// upstream defaults when the config value is zero.
		newMotion: newMotionConfig{
			MinDistance: numOr(attrs, "report.trip.minDistance", positiveOr(tc.MinDistance, defaultTripMinDistance)),
			MinDuration: durAttr(attrs, "report.trip.minDuration", positiveDurOr(tc.MinDuration.Duration, defaultTripMinDuration)),
			StopGap:     durAttr(attrs, "report.trip.stopGap", positiveDurOr(tc.StopGap.Duration, defaultTripStopGap)),
			UseIgnition: boolOr(attrs, "report.trip.useIgnition", tc.UseIgnition),
		},
		ignoreDuplicates: boolOr(attrs, "event.ignoreDuplicateAlerts", ec.IgnoreDuplicateAlerts),
		accelThreshold:   numOr(attrs, "event.behavior.accelerationThreshold", 0),
		brakeThreshold:   numOr(attrs, "event.behavior.brakingThreshold", 0),
		fuelDrop:         numOr(attrs, "fuelDropThreshold", ec.FuelDropThreshold),
		fuelIncrease:     numOr(attrs, "fuelIncreaseThreshold", ec.FuelIncreaseThreshold),
		deviceSpeedLimit: numOr(attrs, "speedLimit", ec.DefaultSpeedLimit),
		// Server defaults from events.* config; device effective attributes override.
		preferLowest: boolOr(attrs, "event.overspeed.preferLowest", ec.OverspeedPreferLowest),
		overspeed: overspeedConfig{
			Multiplier:  numOr(attrs, "event.overspeed.thresholdMultiplier", ec.OverspeedThresholdMultiplier),
			Hysteresis:  numOr(attrs, "event.overspeed.hysteresis", ec.OverspeedHysteresis),
			MinDuration: durAttr(attrs, "event.overspeed.minimalDuration", ec.OverspeedMinDuration.Duration),
		},
		customKeys: listAttr(attrs, "customAlarms"),
	}
	if st.overspeed.Multiplier <= 0 {
		st.overspeed.Multiplier = 1
	}
	// Upstream keys proximityEnterDistance / proximityExitDistance /
	// unaccompaniedDistance; proximityDistance is a TrackCore alias used for
	// enter and exit when the upstream keys are absent.
	if d := numOr(attrs, "proximityDistance", 0); d > 0 {
		st.proximity.Enter, st.proximity.Exit = d, d
	}
	if d, ok := numAttr(attrs, "proximityEnterDistance"); ok && d >= 0 {
		st.proximity.Enter = d
	}
	if d, ok := numAttr(attrs, "proximityExitDistance"); ok && d >= 0 {
		st.proximity.Exit = d
	}
	st.proximity.Unaccompanied = numOr(attrs, "unaccompaniedDistance", 0)
	if _, ok := attrs["proximityDevices"]; ok {
		st.hasProximityDevices = true
		for _, v := range listAttr(attrs, "proximityDevices") {
			if id, err := uuid.Parse(v); err == nil {
				st.proximityDevices = append(st.proximityDevices, id)
			}
		}
	}
	return st
}

// HandlePositionCreated is the position.created consumer (partition = device).
func (s *Service) HandlePositionCreated(ctx context.Context, env eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := env.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("events: decode position.created: %w", err))
	}
	tenant := env.Tenant()
	p := pc.Position
	if p.DeviceID == uuid.Nil {
		p.DeviceID = pc.Device.DeviceID
	}
	if p.TenantID == uuid.Nil {
		p.TenantID = tenant
	}
	switch {
	case tenant == uuid.Nil:
		return outbox.Permanent(errors.New("events: position.created without tenant"))
	case p.TenantID != tenant || (pc.Device.TenantID != uuid.Nil && pc.Device.TenantID != tenant):
		return outbox.Permanent(errors.New("events: position.created tenant mismatch"))
	case p.DeviceID == uuid.Nil || p.FixTime.IsZero():
		return outbox.Permanent(errors.New("events: position.created without device or fix time"))
	}
	p.FixTime = p.FixTime.UTC()
	attrs, err := s.deviceAttrs(ctx, tenant, p.DeviceID)
	if isNotFound(err) {
		return nil // device deleted meanwhile
	}
	if err != nil {
		return err
	}
	cfg := s.settingsFor(attrs)
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		st, err := s.repo.lockState(ctx, tx, tenant, p.DeviceID)
		if database.IsForeignKeyViolation(err) {
			return errSkip
		}
		if err != nil {
			return err
		}
		evs, err := s.detect(ctx, tx, st, pc, p, cfg)
		if err != nil {
			return err
		}
		seen := p.ServerTime.UTC()
		if seen.IsZero() {
			seen = s.d.Now().UTC()
		}
		if st.LastSeenAt == nil || seen.After(*st.LastSeenAt) {
			st.LastSeenAt = &seen
		}
		if _, err := s.emitAll(ctx, tx, evs); err != nil {
			return err
		}
		return s.repo.saveState(ctx, tx, st)
	})
	if errors.Is(err, errSkip) {
		return nil
	}
	return err
}

// detect runs the detectors for one position and advances st in place.
// Positions not newer than the last processed one (late or duplicate) only
// run the stateless detectors (alarms, text messages): late data never
// rewinds live state (docs/00 Reliability).
func (s *Service) detect(ctx context.Context, tx pgx.Tx, st *stateRow, pc contracts.PositionCreated, p contracts.Position,
	cfg settings) ([]contracts.NewEvent, error) {
	newer := st.isNewer(p)
	duplicate := st.LastPosID != nil && *st.LastPosID == p.ID
	prevAlarm := ""
	if _, hasAlarm := p.Attributes["alarm"].(string); hasAlarm && cfg.ignoreDuplicates {
		switch {
		case newer:
			if st.State.Last != nil {
				prevAlarm = st.State.Last.Alarm
			}
		case s.d.Positions != nil:
			prev, err := s.d.Positions.Previous(ctx, p.TenantID, p.DeviceID, p.FixTime)
			if err != nil {
				return nil, fmt.Errorf("events: previous position: %w", err)
			}
			if prev != nil {
				prevAlarm, _ = prev.Attributes["alarm"].(string)
			}
		}
	}
	evs := append(detectAlarms(p, prevAlarm, cfg.ignoreDuplicates), detectText(p)...)
	if !newer {
		if !duplicate {
			for i := range evs {
				evs[i].Attributes["late"] = true
			}
		}
		return evs, nil
	}
	prev := st.State.Last
	if s.d.LegacyMotionLogic {
		if ev := updateMotion(&st.State.Motion, prev, p, cfg.motion); ev != nil {
			evs = append(evs, *ev)
		}
	} else {
		evs = append(evs, updateNewMotion(&st.State.NewMotion, p, cfg.newMotion)...)
	}
	evs = append(evs, detectIgnition(p, prev)...)
	limit, geofence := s.speedLimit(ctx, p, cfg)
	if ev := updateOverspeed(&st.State.Overspeed, p, limit, cfg.overspeed, geofence); ev != nil {
		evs = append(evs, *ev)
	}
	evs = append(evs, detectBehavior(p, prev, cfg.accelThreshold, cfg.brakeThreshold)...)
	evs = append(evs, detectFuel(p, prev, cfg.fuelDrop, cfg.fuelIncrease)...)
	evs = append(evs, detectDriver(p, prev)...)
	evs = append(evs, detectCustom(p, prev, cfg.customKeys)...)
	motion := positionMotion(p, cfg.motion.SpeedThreshold)
	prox, err := s.proximity(ctx, pc, p, prev, motion, cfg)
	if err != nil {
		return nil, err
	}
	evs = append(evs, prox...)
	st.State.Last = snapshotOf(p, cfg.customKeys)
	st.State.Last.Motion = motion
	fix, id := p.FixTime, p.ID
	st.LastFix, st.LastPosID = &fix, &id
	return evs, nil
}

// speedLimit resolves the applicable limit: geofence speedLimit (containing
// geofences, calendar-applicable) > position attribute speedLimit > device
// effective attribute speedLimit > events.defaultSpeedLimit.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.handler.events.OverspeedEventHandler @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: a failing geofence lookup degrades to the non-geofence limit
// (logged) instead of blocking the device's event stream.
func (s *Service) speedLimit(ctx context.Context, p contracts.Position, cfg settings) (float64, *uuid.UUID) {
	limit := cfg.deviceSpeedLimit
	if v, ok := numAttr(p.Attributes, "speedLimit"); ok && v > 0 {
		limit = v
	}
	if s.d.Geofences == nil {
		return limit, nil
	}
	ids, err := s.d.Geofences.Containing(ctx, p.TenantID, p.DeviceID, p.Latitude, p.Longitude, p.FixTime)
	if err == nil && len(ids) > 0 {
		var gs []contracts.GeofenceInfo
		if gs, err = s.d.Geofences.GetMany(ctx, p.TenantID, ids); err == nil {
			if gl, gid := geofenceLimit(gs, cfg.preferLowest); gl > 0 {
				return gl, gid
			}
		}
	}
	if err != nil {
		s.d.Log.Warn("events: geofence speed limit lookup failed", "device", p.DeviceID, "err", err)
	}
	return limit, nil
}

// proximity resolves the linked devices and runs detectProximity. The
// linked set is the device attribute proximityDevices (comma list or array
// of device UUIDs) when present, else the devices of the same group (incl.
// nested subgroups), else all enabled devices of the tenant; it is bounded
// by maxProximityPeers.
//
// Deviation from Traccar v6.17.0: upstream uses device->device permission
// links (cacheManager.getDeviceObjects(deviceId, Device.class)); TrackCore
// has no device->device link contract.
func (s *Service) proximity(ctx context.Context, pc contracts.PositionCreated, p contracts.Position, last *snapshot,
	motion bool, cfg settings) ([]contracts.NewEvent, error) {
	if !proximityChecks(last, motion, cfg.proximity) || s.d.Positions == nil {
		return nil, nil
	}
	var peers []uuid.UUID
	switch {
	case cfg.hasProximityDevices:
		peers = append(peers, cfg.proximityDevices...)
	case s.d.Directory == nil:
		return nil, nil
	case pc.Device.GroupID != nil:
		ids, err := s.d.Directory.DevicesInGroups(ctx, p.TenantID, []uuid.UUID{*pc.Device.GroupID})
		if err != nil {
			return nil, fmt.Errorf("events: proximity peers: %w", err)
		}
		peers = ids
	default:
		all, err := s.d.Directory.ListAll(ctx, p.TenantID)
		if err != nil {
			return nil, fmt.Errorf("events: proximity peers: %w", err)
		}
		for _, d := range all {
			if !d.Disabled {
				peers = append(peers, d.ID)
			}
		}
	}
	seen := map[uuid.UUID]bool{p.DeviceID: true}
	out := peers[:0:0]
	for _, id := range peers {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	peers = out
	sort.Slice(peers, func(i, j int) bool { return peers[i].String() < peers[j].String() })
	if len(peers) > maxProximityPeers {
		peers = peers[:maxProximityPeers]
	}
	if len(peers) == 0 {
		return nil, nil
	}
	latest, err := s.d.Positions.Latest(ctx, p.TenantID, peers)
	if err != nil {
		return nil, fmt.Errorf("events: proximity latest positions: %w", err)
	}
	linked := latest[:0:0]
	for _, lp := range latest {
		// PositionReader is tenant scoped; the tenant check is defense in depth
		if lp.DeviceID != p.DeviceID && seen[lp.DeviceID] && (lp.TenantID == uuid.Nil || lp.TenantID == p.TenantID) {
			linked = append(linked, lp)
		}
	}
	sort.Slice(linked, func(i, j int) bool { return linked[i].DeviceID.String() < linked[j].DeviceID.String() })
	return detectProximity(p, last, motion, linked, cfg.proximity), nil
}

// statusEventType maps a connection status to its event type.
func statusEventType(status string) (string, bool) {
	switch status {
	case contracts.StatusOnline:
		return contracts.EventDeviceOnline, true
	case contracts.StatusOffline:
		return contracts.EventDeviceOffline, true
	case contracts.StatusUnknown:
		return contracts.EventDeviceUnknown, true
	}
	return "", false
}

// HandleDeviceStatus is the device.status consumer: it records the
// connection status and, when events.statusEnable, the
// deviceOnline/deviceOffline/deviceUnknown events (TC-13-001).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.session.ConnectionManager#updateDevice @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func (s *Service) HandleDeviceStatus(ctx context.Context, env eventbus.Envelope) error {
	var sc contracts.DeviceStatusChanged
	if err := env.Decode(&sc); err != nil {
		return outbox.Permanent(fmt.Errorf("events: decode device.status: %w", err))
	}
	tenant := env.Tenant()
	typ, ok := statusEventType(sc.Status)
	if tenant == uuid.Nil || sc.DeviceID == uuid.Nil || !ok {
		return outbox.Permanent(fmt.Errorf("events: invalid device.status payload (status %q)", sc.Status))
	}
	at := sc.At.UTC()
	if at.IsZero() {
		at = env.OccurredAt.UTC()
	}
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		st, err := s.repo.lockState(ctx, tx, tenant, sc.DeviceID)
		if database.IsForeignKeyViolation(err) {
			return errSkip
		}
		if err != nil {
			return err
		}
		// Upstream ConnectionManager.updateDevice emits status events only on
		// a change and only when event.status.enable (events.statusEnable,
		// default false); the status itself is always tracked.
		if s.d.Events.StatusEnable && sc.Status != sc.Previous {
			ev := contracts.NewEvent{TenantID: tenant, DeviceID: sc.DeviceID, Type: typ,
				Key:       fmt.Sprintf("status:%s:%s:%s", sc.DeviceID, sc.Status, at.Format(time.RFC3339Nano)),
				EventTime: at, Attributes: map[string]any{"status": sc.Status, "previous": sc.Previous}}
			if _, err := s.Emit(ctx, tx, ev); err != nil {
				return err
			}
		}
		st.LastStatus = sc.Status
		if sc.Status == contracts.StatusOnline && (st.LastSeenAt == nil || at.After(*st.LastSeenAt)) {
			st.LastSeenAt = &at
		}
		return s.repo.saveState(ctx, tx, st)
	})
	if errors.Is(err, errSkip) {
		return nil
	}
	return err
}

// HandleLive re-publishes committed event.created envelopes on the bus.
func (s *Service) HandleLive(_ context.Context, env eventbus.Envelope) error {
	if s.d.Bus != nil {
		s.d.Bus.Publish(env)
	}
	return nil
}
