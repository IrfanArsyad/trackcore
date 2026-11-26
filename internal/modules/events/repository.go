package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
)

// repo holds the module SQL. Every statement filters tenant_id explicitly
// in addition to RLS (defense in depth).
type repo struct{}

const eventCols = `id, legacy_id, tenant_id, device_id, type, event_time, position_id, geofence_id, maintenance_id, attributes`

func scanEvent(row pgx.Row) (contracts.Event, error) {
	var e contracts.Event
	var attrs []byte
	if err := row.Scan(&e.ID, &e.LegacyID, &e.TenantID, &e.DeviceID, &e.Type, &e.EventTime, &e.PositionID,
		&e.GeofenceID, &e.MaintenanceID, &attrs); err != nil {
		return e, err
	}
	e.EventTime = e.EventTime.UTC()
	e.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &e.Attributes)
	}
	return e, nil
}

// insertEvent inserts e unless an event with the same dedupe key exists.
//
// The conflict target is deliberately omitted: the id is derived from the
// dedupe key (EventID), so a concurrent insert of the same logical event
// collides on both the primary key and the dedupe key. With a single arbiter
// index PostgreSQL may detect the non-arbiter (primary key) conflict first
// and raise 23505 instead of skipping; with all unique indexes as arbiters
// the losing transaction waits for the winner and then does nothing.
func (repo) insertEvent(ctx context.Context, tx pgx.Tx, e *contracts.Event, key string) (bool, error) {
	attrs, err := json.Marshal(e.Attributes)
	if err != nil {
		return false, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO events (tenant_id, id, device_id, type, event_time, position_id, geofence_id,
			maintenance_id, dedupe_key, attributes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT DO NOTHING
		RETURNING legacy_id`,
		e.TenantID, e.ID, e.DeviceID, e.Type, e.EventTime, e.PositionID, e.GeofenceID, e.MaintenanceID, key, attrs).
		Scan(&e.LegacyID)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (repo) getEvent(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (contracts.Event, error) {
	return scanEvent(tx.QueryRow(ctx, `SELECT `+eventCols+` FROM events WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

// rangeEvents lists events with event_time in [from,to) ordered by
// (event_time, legacy_id). nil devices/types mean "no filter"; an empty
// non-nil slice matches nothing and must be handled by the caller.
func (repo) rangeEvents(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, devices []uuid.UUID, types []string,
	from, to time.Time, limit, offset int) ([]contracts.Event, error) {
	where := []string{"tenant_id = $1", "event_time >= $2", "event_time < $3"}
	args := []any{tenant, from, to}
	if devices != nil {
		args = append(args, devices)
		where = append(where, fmt.Sprintf("device_id = ANY($%d)", len(args)))
	}
	if types != nil {
		args = append(args, types)
		where = append(where, fmt.Sprintf("type = ANY($%d)", len(args)))
	}
	args = append(args, limit, offset)
	q := `SELECT ` + eventCols + ` FROM events WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY event_time, legacy_id LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contracts.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- device state

const stateCols = `tenant_id, device_id, last_fix_time, last_position_id, state, last_seen_at, last_status, inactive_key`

func scanState(row pgx.Row) (*stateRow, error) {
	var s stateRow
	var raw []byte
	if err := row.Scan(&s.TenantID, &s.DeviceID, &s.LastFix, &s.LastPosID, &raw, &s.LastSeenAt, &s.LastStatus, &s.InactiveKey); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.State); err != nil {
			s.State = deviceState{} // corrupt state is reset rather than blocking the device
		}
	}
	if s.LastFix != nil {
		t := s.LastFix.UTC()
		s.LastFix = &t
	}
	return &s, nil
}

// lockState returns the device state row locked FOR UPDATE, creating it
// when missing. A missing device surfaces as a foreign key violation.
func (repo) lockState(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*stateRow, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO event_device_state (tenant_id, device_id) VALUES ($1,$2)
		ON CONFLICT (tenant_id, device_id) DO NOTHING`, tenant, device); err != nil {
		return nil, err
	}
	return scanState(tx.QueryRow(ctx, `SELECT `+stateCols+` FROM event_device_state
		WHERE tenant_id=$1 AND device_id=$2 FOR UPDATE`, tenant, device))
}

func (repo) getState(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*stateRow, error) {
	return scanState(tx.QueryRow(ctx, `SELECT `+stateCols+` FROM event_device_state WHERE tenant_id=$1 AND device_id=$2`, tenant, device))
}

func (repo) saveState(ctx context.Context, tx pgx.Tx, s *stateRow) error {
	raw, err := json.Marshal(s.State)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE event_device_state SET last_fix_time=$3, last_position_id=$4, state=$5,
		last_seen_at=$6, last_status=$7, inactive_key=$8, updated_at=now() WHERE tenant_id=$1 AND device_id=$2`,
		s.TenantID, s.DeviceID, s.LastFix, s.LastPosID, raw, s.LastSeenAt, s.LastStatus, s.InactiveKey)
	return err
}

// candidate is a (tenant, device) pair selected by a job.
type candidate struct {
	TenantID uuid.UUID
	DeviceID uuid.UUID
	LastSeen time.Time
	Key      *string
}

// staleOnline returns devices recorded online whose last activity is older
// than cutoff (system scope: internal cross-tenant worker).
func (repo) staleOnline(ctx context.Context, tx pgx.Tx, cutoff time.Time, limit int) ([]candidate, error) {
	return collectCandidates(tx.Query(ctx, `SELECT tenant_id, device_id, last_seen_at, inactive_key FROM event_device_state
		WHERE last_status = 'online' AND last_seen_at IS NOT NULL AND last_seen_at < $1
		ORDER BY last_seen_at, device_id LIMIT $2`, cutoff, limit))
}

// inactiveCandidates returns devices whose last activity is older than cutoff.
func (repo) inactiveCandidates(ctx context.Context, tx pgx.Tx, cutoff time.Time, limit int) ([]candidate, error) {
	return collectCandidates(tx.Query(ctx, `SELECT tenant_id, device_id, last_seen_at, inactive_key FROM event_device_state
		WHERE last_seen_at IS NOT NULL AND last_seen_at < $1
		ORDER BY last_seen_at, device_id LIMIT $2`, cutoff, limit))
}

func collectCandidates(rows pgx.Rows, err error) ([]candidate, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.TenantID, &c.DeviceID, &c.LastSeen, &c.Key); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
