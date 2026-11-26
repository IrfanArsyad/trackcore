package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// value extracts the tracked quantity of a maintenance type from a
// position (port of MaintenanceEventHandler.getValue). Missing or
// non-numeric values return ok=false.
func value(pos *contracts.Position, typ string) (float64, bool) {
	switch typ {
	case TypeServerTime:
		return float64(pos.ServerTime.UnixMilli()), !pos.ServerTime.IsZero()
	case TypeDeviceTime:
		return float64(pos.DeviceTime.UnixMilli()), !pos.DeviceTime.IsZero()
	case TypeFixTime:
		return float64(pos.FixTime.UnixMilli()), !pos.FixTime.IsZero()
	case TypeTotalDistance:
		if pos.TotalDistance != 0 {
			return pos.TotalDistance, true
		}
	}
	return number(pos.Attributes[typ])
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// ConsumerName is the durable consumer evaluating position-based thresholds.
const ConsumerName = "maintenance.thresholds"

// Consumer returns the position.created consumer.
func (s *Service) Consumer() outbox.Consumer {
	return outbox.Consumer{Name: ConsumerName, Topics: []string{contracts.TopicPositionCreated}, Handler: s.handlePosition, Concurrency: 4}
}

// eventKey is stable per (maintenance, device, threshold index) so replays
// and concurrent instances never emit the same due event twice.
func eventKey(mid, device uuid.UUID, k int64) string {
	return fmt.Sprintf("maintenance:%s:%s:%d", mid, device, k)
}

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
	if pos.TenantID == uuid.Nil || pos.DeviceID == uuid.Nil {
		return outbox.Permanent(errors.New("position without tenant/device"))
	}
	items, err := s.forDevice(ctx, pos.TenantID, pos.DeviceID)
	if err != nil {
		if database.IsNoRows(err) || errors.Is(err, contracts.ErrUnknownDevice) || errors.Is(err, httpx.ErrNotFound) {
			return nil
		}
		return err
	}
	emitted := false
	at := pos.FixTime.UTC()
	err = s.d.DB.Tx(ctx, database.Tenant(pos.TenantID), func(tx pgx.Tx) error {
		for _, m := range items {
			if m.Type == TypeDate {
				continue
			}
			v, ok := value(&pos, m.Type)
			if !ok || v == 0 {
				continue
			}
			pid := pos.ID
			fired, err := s.observe(ctx, tx, m, pos.DeviceID, v, at, &pid)
			if err != nil {
				return err
			}
			emitted = emitted || fired
		}
		return nil
	})
	if err != nil {
		return err
	}
	if emitted && s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return nil
}

// observe applies one new value to the (maintenance, device) state and
// emits a maintenance event on a threshold crossing. The first observation
// only seeds the state (upstream: no previous position → no event); values
// observed out of order (older than the state) are ignored.
func (s *Service) observe(ctx context.Context, tx pgx.Tx, m *Maintenance, device uuid.UUID, v float64, at time.Time, positionID *int64) (bool, error) {
	st, err := s.repo.lockState(ctx, tx, m.TenantID, m.ID, device)
	if err != nil && !database.IsNoRows(err) {
		return false, err
	}
	if st == nil {
		return false, s.repo.saveState(ctx, tx, m.TenantID, m.ID, device, state{LastValue: v, LastTime: at, LastPositionID: positionID})
	}
	if at.Before(st.LastTime) {
		return false, nil
	}
	next := *st
	next.LastValue, next.LastTime, next.LastPositionID = v, at, positionID
	fired := false
	if k, threshold, ok := crossing(st.LastValue, v, m.Start, m.Period); ok {
		if s.d.Events == nil {
			return false, errors.New("maintenance: event emitter not configured")
		}
		mid := m.ID
		attrs := map[string]any{m.Type: v, "threshold": threshold, "index": k, "maintenanceName": m.Name}
		created, err := s.d.Events.Emit(ctx, tx, contracts.NewEvent{TenantID: m.TenantID, DeviceID: device,
			Type: contracts.EventMaintenance, Key: eventKey(m.ID, device, k), EventTime: at,
			PositionID: positionID, MaintenanceID: &mid, Attributes: attrs})
		if err != nil {
			return false, err
		}
		fired = created
		next.LastDueValue, next.LastDueAt = &threshold, &at
	}
	return fired, s.repo.saveState(ctx, tx, m.TenantID, m.ID, device, next)
}

// JobName is the date-schedule job.
const JobName = "maintenance.date"

// Job returns the scheduler job evaluating date-based schedules.
func (s *Service) Job() scheduler.Job {
	return scheduler.Job{Name: JobName, Every: time.Minute, Timeout: 5 * time.Minute, Run: func(ctx context.Context) error {
		_, err := s.RunDateSchedules(ctx)
		return err
	}}
}

// RunDateSchedules evaluates every date-type maintenance for its assigned
// devices: thresholds start + k·period (unix seconds) crossed between the
// last evaluation (or the item's creation) and now emit maintenance events.
// It returns the number of events emitted.
func (s *Service) RunDateSchedules(ctx context.Context) (int, error) {
	var items []dateSchedule
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		items, err = s.repo.dateSchedules(ctx, tx)
		return err
	})
	if err != nil {
		return 0, err
	}
	now := s.d.Now().UTC()
	nowV := float64(now.Unix())
	total := 0
	var errs []error
	for i := range items {
		it := &items[i]
		devices := map[uuid.UUID]bool{}
		for _, d := range it.Devices {
			devices[d] = true
		}
		if len(it.Groups) > 0 && s.d.Directory != nil {
			inGroups, err := s.d.Directory.DevicesInGroups(ctx, it.TenantID, it.Groups)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			for _, d := range inGroups {
				devices[d] = true
			}
		}
		for dev := range devices {
			n := 0
			err := s.d.DB.Tx(ctx, database.Tenant(it.TenantID), func(tx pgx.Tx) error {
				st, err := s.repo.lockState(ctx, tx, it.TenantID, it.ID, dev)
				if err != nil && !database.IsNoRows(err) {
					return err
				}
				if st == nil {
					// baseline: the item's creation time, so thresholds already in
					// the past at creation do not fire retroactively
					if err := s.repo.saveState(ctx, tx, it.TenantID, it.ID, dev,
						state{LastValue: float64(it.CreatedAt.Unix()), LastTime: it.CreatedAt}); err != nil {
						return err
					}
				}
				fired, err := s.observe(ctx, tx, &it.Maintenance, dev, nowV, now, nil)
				if fired {
					n++
				}
				return err
			})
			if err != nil {
				if database.IsForeignKeyViolation(err) {
					continue // device deleted concurrently
				}
				errs = append(errs, err)
				continue
			}
			total += n
		}
	}
	if total > 0 && s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return total, errors.Join(errs...)
}
