package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/scheduler"
)

// Job names.
const (
	JobOfflineTimeout = "events.offline-timeout"
	JobInactive       = "events.inactive"
)

const jobBatch = 1000

// Jobs returns the scheduled jobs (TC-13-001).
func (s *Service) Jobs() []scheduler.Job {
	return []scheduler.Job{
		{Name: JobOfflineTimeout, Every: 30 * time.Second, Timeout: 5 * time.Minute,
			Run: func(ctx context.Context) error { _, err := s.RunOfflineCheck(ctx, s.d.Now()); return err }},
		{Name: JobInactive, Every: time.Hour, Timeout: 15 * time.Minute,
			Run: func(ctx context.Context) error { _, err := s.RunInactiveCheck(ctx, s.d.Now()); return err }},
	}
}

func (s *Service) candidates(ctx context.Context, f func(tx pgx.Tx) ([]candidate, error)) ([]candidate, error) {
	var out []candidate
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		out, err = f(tx)
		return err
	})
	return out, err
}

// RunOfflineCheck marks devices offline whose last communication is older
// than tracking.offlineTimeout (upstream status.timeout). The devices module
// records the status and emits device.status, which this module turns into
// a deviceOffline event. It returns the number of devices marked offline.
func (s *Service) RunOfflineCheck(ctx context.Context, now time.Time) (int, error) {
	timeout := s.d.Tracking.OfflineTimeout.Duration
	if timeout <= 0 || s.d.Directory == nil {
		return 0, nil
	}
	cutoff := now.UTC().Add(-timeout)
	cands, err := s.candidates(ctx, func(tx pgx.Tx) ([]candidate, error) { return s.repo.staleOnline(ctx, tx, cutoff, jobBatch) })
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, c := range cands {
		info, err := s.d.Directory.Get(ctx, c.TenantID, c.DeviceID)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if info.Status == contracts.StatusOnline && (info.LastUpdate == nil || info.LastUpdate.Before(cutoff)) {
			if err := s.d.Directory.SetStatus(ctx, c.TenantID, c.DeviceID, contracts.StatusOffline, now.UTC()); err != nil {
				errs = append(errs, err)
				continue
			}
			n++
		}
		// re-synchronise our view (status changed elsewhere, or newer activity)
		if err := s.syncState(ctx, c, info); err != nil {
			errs = append(errs, err)
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) syncState(ctx context.Context, c candidate, info contracts.DeviceInfo) error {
	return s.d.DB.Tx(ctx, database.Tenant(c.TenantID), func(tx pgx.Tx) error {
		st, err := s.repo.lockState(ctx, tx, c.TenantID, c.DeviceID)
		if err != nil {
			if database.IsForeignKeyViolation(err) {
				return nil
			}
			return err
		}
		changed := false
		if info.Status != contracts.StatusOnline && st.LastStatus == contracts.StatusOnline {
			st.LastStatus, changed = info.Status, true
		}
		if info.LastUpdate != nil && (st.LastSeenAt == nil || info.LastUpdate.After(*st.LastSeenAt)) {
			t := info.LastUpdate.UTC()
			st.LastSeenAt, changed = &t, true
		}
		if !changed {
			return nil
		}
		return s.repo.saveState(ctx, tx, st)
	})
}

// RunInactiveCheck emits one deviceInactive event per inactivity period for
// devices without activity for tracking.inactiveTimeout (device effective
// attribute deviceInactivityStart, milliseconds as upstream, overrides).
// It returns the number of events created.
//
// Semantics follow Traccar v6.17.0 (Apache-2.0)
// org.traccar.schedule.TaskDeviceInactivityCheck @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Deviation: repeating notifications (deviceInactivityPeriod) are not
// generated; a new event follows only after the device was active again.
func (s *Service) RunInactiveCheck(ctx context.Context, now time.Time) (int, error) {
	def := s.d.Tracking.InactiveTimeout.Duration
	if def <= 0 {
		return 0, nil
	}
	// candidates use the smallest plausible timeout; per-device overrides
	// are applied below. Overrides shorter than the default are honoured
	// for devices already past the default cutoff only (bounded scan).
	cutoff := now.UTC().Add(-def)
	cands, err := s.candidates(ctx, func(tx pgx.Tx) ([]candidate, error) { return s.repo.inactiveCandidates(ctx, tx, cutoff, jobBatch) })
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, c := range cands {
		created, err := s.inactiveOne(ctx, c, now.UTC(), def)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if created {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) inactiveOne(ctx context.Context, c candidate, now time.Time, def time.Duration) (bool, error) {
	attrs, err := s.deviceAttrs(ctx, c.TenantID, c.DeviceID)
	if isNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	timeout := def
	if ms, ok := numAttr(attrs, "deviceInactivityStart"); ok && ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	last := c.LastSeen.UTC()
	if s.d.Directory != nil {
		info, err := s.d.Directory.Get(ctx, c.TenantID, c.DeviceID)
		if isNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if info.LastUpdate != nil && info.LastUpdate.After(last) {
			last = info.LastUpdate.UTC()
		}
	}
	if now.Sub(last) < timeout {
		return false, nil
	}
	key := fmt.Sprintf("inactive:%s:%d", c.DeviceID, last.Unix())
	if c.Key != nil && *c.Key == key {
		return false, nil
	}
	created := false
	err = s.d.DB.Tx(ctx, database.Tenant(c.TenantID), func(tx pgx.Tx) error {
		st, err := s.repo.lockState(ctx, tx, c.TenantID, c.DeviceID)
		if database.IsForeignKeyViolation(err) {
			return errSkip
		}
		if err != nil {
			return err
		}
		// Re-check under the row lock: the position/status consumers run
		// concurrently with this job and may have recorded newer activity (or
		// another run already recorded this period) since the candidate scan.
		// Newer activity: skip; the next run re-evaluates with the right period key.
		if st.LastSeenAt != nil && st.LastSeenAt.After(last) {
			return errSkip
		}
		if st.InactiveKey != nil && *st.InactiveKey == key {
			return errSkip
		}
		ev := contracts.NewEvent{TenantID: c.TenantID, DeviceID: c.DeviceID, Type: contracts.EventDeviceInactive, Key: key,
			EventTime: last.Add(timeout), Attributes: map[string]any{"lastUpdate": last.Format(time.RFC3339Nano),
				"inactivityStart": timeout.Milliseconds()}}
		if created, err = s.Emit(ctx, tx, ev); err != nil {
			return err
		}
		st.InactiveKey = &key
		return s.repo.saveState(ctx, tx, st)
	})
	if errors.Is(err, errSkip) {
		return false, nil
	}
	return created, err
}
