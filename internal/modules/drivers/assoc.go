package drivers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
)

// KeyDriverUniqueID is the normalized position attribute (upstream
// Position.KEY_DRIVER_UNIQUE_ID).
const KeyDriverUniqueID = "driverUniqueId"

// normalizeIdentifier converts an attribute value into an identifier string.
// Numbers are rendered without exponent/fraction when integral; values that
// are empty, too long or contain whitespace/control characters are rejected.
func normalizeIdentifier(v any) (string, bool) {
	var s string
	switch x := v.(type) {
	case string:
		s = strings.TrimSpace(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", false
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e18 {
			s = strconv.FormatInt(int64(x), 10)
		} else {
			s = strconv.FormatFloat(x, 'f', -1, 64)
		}
	case int:
		s = strconv.Itoa(x)
	case int64:
		s = strconv.FormatInt(x, 10)
	case uint64:
		s = strconv.FormatUint(x, 10)
	case json.Number:
		s = x.String()
	default:
		return "", false
	}
	if !validIdentifier(s) {
		return "", false
	}
	return s, true
}

// rawIdentifier returns the first identifier found in the attributes.
func (s *Service) rawIdentifier(attrs map[string]any) (string, bool) {
	for _, k := range s.d.IdentifierKeys {
		if v, ok := attrs[k]; ok {
			if id, ok := normalizeIdentifier(v); ok {
				return id, true
			}
		}
	}
	return "", false
}

// resolve maps an identifier (uniqueId or alias) to the canonical driver
// uniqueId, cached briefly; unknown identifiers resolve to themselves.
func (s *Service) resolve(ctx context.Context, tenant uuid.UUID, ident string) (string, *uuid.UUID, error) {
	k := cacheKey{tenant, strings.ToLower(ident)}
	now := s.d.Now()
	s.cacheMu.Lock()
	if e, ok := s.cache[k]; ok && now.Before(e.exp) {
		s.cacheMu.Unlock()
		if e.uniqueID == "" {
			return ident, nil, nil
		}
		id := e.driverID
		return e.uniqueID, &id, nil
	}
	s.cacheMu.Unlock()
	var d *Driver
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		d, err = s.repo.byIdentifier(ctx, tx, tenant, ident)
		return err
	})
	if err != nil && !database.IsNoRows(err) {
		return "", nil, err
	}
	e := cacheEntry{exp: now.Add(cacheTTL)}
	if d != nil {
		e.uniqueID, e.driverID = d.UniqueID, d.ID
	}
	s.cacheMu.Lock()
	if len(s.cache) >= cacheMax {
		s.cache = map[cacheKey]cacheEntry{}
	}
	s.cache[k] = e
	s.cacheMu.Unlock()
	if d == nil {
		return ident, nil, nil
	}
	return d.UniqueID, &d.ID, nil
}

// enricher is the driver-assignment PositionEnricher (Order 300).
type enricher struct{ s *Service }

// Enricher returns the position enricher.
func (s *Service) Enricher() contracts.PositionEnricher { return enricher{s} }

func (enricher) Name() string { return "drivers" }
func (enricher) Order() int   { return 300 }

// Enrich normalizes the driver identifier into attributes.driverUniqueId:
// RFID / iButton / card values are mapped to the canonical uniqueId of the
// driver owning that identifier; unknown identifiers are kept verbatim
// (upstream behaviour: driverUniqueId carries the raw reported id).
func (e enricher) Enrich(ctx context.Context, dev contracts.DeviceRef, _ *contracts.Position, pos *contracts.Position) error {
	if pos == nil || len(pos.Attributes) == 0 {
		return nil
	}
	raw, ok := e.s.rawIdentifier(pos.Attributes)
	if !ok {
		return nil
	}
	uid, _, err := e.s.resolve(ctx, dev.TenantID, raw)
	if err != nil {
		// never block ingestion on lookup failure; keep the raw identifier
		e.s.d.Log.Warn("driver identifier lookup failed", "err", err)
		uid = raw
	}
	pos.Attributes[KeyDriverUniqueID] = uid
	return nil
}

// ConsumerName is the durable consumer maintaining driver associations.
const ConsumerName = "drivers.associations"

// Consumer returns the position.created consumer.
func (s *Service) Consumer() outbox.Consumer {
	return outbox.Consumer{Name: ConsumerName, Topics: []string{contracts.TopicPositionCreated}, Handler: s.handlePosition, Concurrency: 4}
}

// handlePosition maintains the historical association (device, driver,
// from, to) and emits driverChanged when the reported driver changes
// (port of handler/events/DriverEventHandler with association-based
// comparison, see WIRING.md). Idempotent: a replayed position finds the
// association already open for the same driver; late positions (older than
// the open association) never rewrite history.
func (s *Service) handlePosition(ctx context.Context, env eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := env.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("decode position.created: %w", err))
	}
	pos := pc.Position
	if pos.TenantID == uuid.Nil {
		pos.TenantID = pc.Device.TenantID
	}
	if pos.DeviceID == uuid.Nil {
		pos.DeviceID = pc.Device.DeviceID
	}
	// driverUniqueId is normally set by the enricher; raw RFID/iButton keys
	// are honoured too so the history is correct even without the enricher.
	uid, ok := normalizeIdentifier(pos.Attributes[KeyDriverUniqueID])
	if !ok {
		uid, ok = s.rawIdentifier(pos.Attributes)
	}
	if !ok || pos.TenantID == uuid.Nil || pos.DeviceID == uuid.Nil {
		return nil
	}
	canonical, driverID, err := s.resolve(ctx, pos.TenantID, uid)
	if err != nil {
		return err
	}
	at := pos.FixTime.UTC()
	emitted := false
	err = s.d.DB.Tx(ctx, database.Tenant(pos.TenantID), func(tx pgx.Tx) error {
		open, err := s.repo.openAssociation(ctx, tx, pos.TenantID, pos.DeviceID)
		if err != nil && !database.IsNoRows(err) {
			return err
		}
		if open != nil {
			if strings.EqualFold(open.DriverUniqueID, canonical) {
				return nil // unchanged (or replay)
			}
			if at.Before(open.From) {
				return nil // late position: never rewrite history
			}
			if err := s.repo.closeAssociation(ctx, tx, pos.TenantID, open.ID, at, pos.ID); err != nil {
				return err
			}
		}
		if err := s.repo.openNew(ctx, tx, pos.TenantID, pos.DeviceID, driverID, canonical, at, pos.ID); err != nil {
			return err
		}
		if s.d.Events == nil {
			return nil
		}
		attrs := map[string]any{KeyDriverUniqueID: canonical}
		if open != nil {
			attrs["previousDriverUniqueId"] = open.DriverUniqueID
		}
		if driverID != nil {
			attrs["driverId"] = driverID.String()
		}
		pid := pos.ID
		created, err := s.d.Events.Emit(ctx, tx, contracts.NewEvent{TenantID: pos.TenantID, DeviceID: pos.DeviceID,
			Type: contracts.EventDriverChanged, Key: fmt.Sprintf("driverChanged:%s:%d", pos.DeviceID, pos.ID),
			EventTime: at, PositionID: &pid, Attributes: attrs})
		emitted = created
		return err
	})
	if err != nil {
		return err
	}
	if emitted && s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return nil
}
