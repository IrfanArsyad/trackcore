package geofences

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
)

// EnricherName / EnricherOrder place the containment enricher between driver
// assignment (300) and geolocation (400), matching where upstream runs
// GeofenceHandler in the position handler chain (before DatabaseHandler).
const (
	EnricherName  = "geofences.containment"
	EnricherOrder = 350
)

// enrichTimeout bounds the containment lookup per position.
const enrichTimeout = 2 * time.Second

// assignTTL bounds how long a device's assigned-geofence id set is cached.
const assignTTL = 30 * time.Second

type assignKey struct{ tenant, device uuid.UUID }

type assignEntry struct {
	group uuid.UUID // group the entry was resolved for (device moves → miss)
	ids   []uuid.UUID
	exp   time.Time
}

// containmentEnricher implements contracts.PositionEnricher: it sets
// pos.GeofenceIDs to the assigned geofences containing the position.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.handler.GeofenceHandler,
// org.traccar.helper.model.GeofenceUtil#getCurrentGeofences and
// org.traccar.model.Geofence#containsPosition @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Upstream semantics kept:
//   - candidates = geofences linked to the device (directly or via its group chain);
//   - containsPosition = floor/ceiling altitude check (0 = unset) + exact shape
//     containment (no hysteresis — hysteresis only delays exit *events*);
//   - NOT calendar-aware: upstream GeofenceUtil ignores Geofence.calendarId; the
//     calendar is applied only when GeofenceEventHandler emits events;
//   - runs for every position reaching the stage (upstream has no validity check).
//
// Deviations: ids are sorted by UUID (upstream: cache iteration order) and
// GeofenceIDs is reset to nil when nothing contains the point (upstream leaves
// the field untouched, which is null for freshly decoded positions).
type containmentEnricher struct{ s *Service }

// Enricher returns the containment enricher (module.EnricherProvider).
func (s *Service) Enricher() contracts.PositionEnricher { return containmentEnricher{s} }

func (containmentEnricher) Name() string { return EnricherName }
func (containmentEnricher) Order() int   { return EnricherOrder }

// Enrich never fails ingestion: lookup errors and timeouts are logged and the
// position is left unchanged.
func (e containmentEnricher) Enrich(ctx context.Context, dev contracts.DeviceRef, _ *contracts.Position, pos *contracts.Position) error {
	if pos == nil || dev.TenantID == uuid.Nil || dev.DeviceID == uuid.Nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, enrichTimeout)
	defer cancel()
	ids, err := e.s.containingNow(ctx, dev, pos)
	if err != nil {
		e.s.d.Log.WarnContext(ctx, "geofence containment enrichment skipped", "device", dev.DeviceID, "err", err)
		return nil
	}
	if len(ids) == 0 {
		pos.GeofenceIDs = nil
		return nil
	}
	pos.GeofenceIDs = ids
	return nil
}

// containingNow evaluates exact containment of pos for the device's assigned
// geofences (no calendar filter, see containmentEnricher).
func (s *Service) containingNow(ctx context.Context, dev contracts.DeviceRef, pos *contracts.Position) ([]uuid.UUID, error) {
	assigned, err := s.assignedCached(ctx, dev)
	if err != nil || len(assigned) == 0 {
		return nil, err
	}
	var ids []uuid.UUID
	var attrs []map[string]any
	err = s.d.DB.ReadTx(ctx, database.Tenant(dev.TenantID), func(tx pgx.Tx) error {
		var err error
		ids, attrs, err = s.repo.covering(ctx, tx, dev.TenantID, assigned, pos.Latitude, pos.Longitude)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(ids))
	for i, id := range ids {
		// upstream Geofence#containsPosition floor/ceiling altitude bounds
		if fl := numAttr(attrs[i], "floor"); fl != 0 && pos.Altitude < fl {
			continue
		}
		if ce := numAttr(attrs[i], "ceiling"); ce != 0 && pos.Altitude > ce {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

// assignedCached returns the device's assigned geofence ids (direct links ∪
// links of its group chain), cached per device for assignTTL. The group comes
// from the ingest DeviceRef, so no directory round-trip is needed per position.
// The returned slice is a private copy (enrichers run in parallel workers).
func (s *Service) assignedCached(ctx context.Context, dev contracts.DeviceRef) ([]uuid.UUID, error) {
	var group uuid.UUID
	if dev.GroupID != nil {
		group = *dev.GroupID
	}
	k := assignKey{dev.TenantID, dev.DeviceID}
	now := s.d.Now()
	s.cacheMu.Lock()
	if e, ok := s.assign[k]; ok && e.group == group && now.Before(e.exp) {
		ids := append([]uuid.UUID(nil), e.ids...)
		s.cacheMu.Unlock()
		return ids, nil
	}
	gen := s.assignGen
	s.cacheMu.Unlock()

	groups, err := s.groupChain(ctx, dev.TenantID, dev.GroupID)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	err = s.d.DB.ReadTx(ctx, database.Tenant(dev.TenantID), func(tx pgx.Tx) error {
		var err error
		ids, err = s.repo.assignedIDs(ctx, tx, dev.TenantID, dev.DeviceID, groups)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	// a concurrent invalidation wins: do not cache a set read before it
	if gen == s.assignGen {
		if len(s.assign) > 100000 {
			s.assign = map[assignKey]assignEntry{}
		}
		s.assign[k] = assignEntry{group: group, ids: append([]uuid.UUID(nil), ids...), exp: now.Add(assignTTL)}
	}
	s.cacheMu.Unlock()
	return ids, nil
}

// invalidateAssignments drops cached assignment sets (links changed).
func (s *Service) invalidateAssignments() {
	s.cacheMu.Lock()
	s.assign = map[assignKey]assignEntry{}
	s.assignGen++
	s.cacheMu.Unlock()
}
