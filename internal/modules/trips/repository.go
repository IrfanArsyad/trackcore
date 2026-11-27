package trips

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
)

// repo holds the SQL of the trips module. Every statement filters
// tenant_id explicitly in addition to RLS.
type repo struct{}

// stateRow is the locked trip_state row of one device.
type stateRow struct {
	State   *State   // nil = never processed
	Open    *segment // trailing open segment
	Version int
}

// boundary is a closed segment start usable as a recompute anchor.
type boundary struct {
	Kind  string
	ID    uuid.UUID
	Start snap
	Ckpt  *State // new logic: segmenter state after the closing position
}

// boundaryDoc is the JSON stored in the trips/stops boundary column.
type boundaryDoc struct {
	Start snap   `json:"start"`
	Ckpt  *State `json:"ckpt,omitempty"`
}

func decodeBoundary(raw []byte, b *boundary) error {
	var d boundaryDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("trips: decode boundary: %w", err)
	}
	b.Start, b.Ckpt = d.Start, d.Ckpt
	return nil
}

func decodeState(stateB, openB []byte, version int) (*stateRow, error) {
	r := &stateRow{Version: version}
	if len(stateB) > 0 {
		var st State
		if err := json.Unmarshal(stateB, &st); err != nil {
			return nil, fmt.Errorf("trips: decode state: %w", err)
		}
		r.State = &st
	}
	if len(openB) > 0 {
		var o segment
		if err := json.Unmarshal(openB, &o); err != nil {
			return nil, fmt.Errorf("trips: decode open segment: %w", err)
		}
		r.Open = &o
	}
	return r, nil
}

// lockState creates (if needed) and locks the device state row. A missing
// device surfaces as a foreign key violation.
func (repo) lockState(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*stateRow, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO trip_state (tenant_id, device_id) VALUES ($1, $2)
		ON CONFLICT (tenant_id, device_id) DO NOTHING`, tenant, device); err != nil {
		return nil, err
	}
	var stateB, openB []byte
	var version int
	err := tx.QueryRow(ctx, `SELECT state, open_segment, version FROM trip_state
		WHERE tenant_id=$1 AND device_id=$2 FOR UPDATE`, tenant, device).Scan(&stateB, &openB, &version)
	if err != nil {
		return nil, err
	}
	return decodeState(stateB, openB, version)
}

// getState reads the state without locking (nil when absent).
func (repo) getState(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*stateRow, error) {
	var stateB, openB []byte
	var version int
	err := tx.QueryRow(ctx, `SELECT state, open_segment, version FROM trip_state
		WHERE tenant_id=$1 AND device_id=$2`, tenant, device).Scan(&stateB, &openB, &version)
	if database.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeState(stateB, openB, version)
}

func (repo) saveState(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, st State, open *segment, version int) error {
	stateB, err := json.Marshal(st)
	if err != nil {
		return err
	}
	var openB []byte
	if open != nil {
		if openB, err = json.Marshal(open); err != nil {
			return err
		}
	}
	var lastFix *time.Time
	var lastID *int64
	if st.Last != nil {
		lastFix, lastID = &st.Last.Fix, &st.Last.ID
	}
	_, err = tx.Exec(ctx, `UPDATE trip_state SET state=$3, open_segment=$4, last_fix_time=$5, last_position_id=$6,
		version=$7, updated_at=now() WHERE tenant_id=$1 AND device_id=$2`,
		tenant, device, stateB, openB, lastFix, lastID, version)
	return err
}

// boundariesBefore returns up to n closed segment starts strictly before t,
// newest first.
func (repo) boundariesBefore(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, t time.Time, n int) ([]boundary, error) {
	rows, err := tx.Query(ctx, `SELECT kind, id, boundary FROM (
		  SELECT 'trip' AS kind, id, start_time, start_position_id AS pid, boundary FROM trips
		   WHERE tenant_id=$1 AND device_id=$2 AND start_time < $3
		  UNION ALL
		  SELECT 'stop', id, start_time, position_id, boundary FROM stops
		   WHERE tenant_id=$1 AND device_id=$2 AND start_time < $3) b
		ORDER BY start_time DESC, pid DESC LIMIT $4`, tenant, device, t, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []boundary
	for rows.Next() {
		var b boundary
		var raw []byte
		if err := rows.Scan(&b.Kind, &b.ID, &raw); err != nil {
			return nil, err
		}
		if err := decodeBoundary(raw, &b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// checkpointsBefore returns up to n closed segments ending at or before t,
// latest end first, with their checkpoints (new logic). A segment's closing
// position is never before its end, so callers filter by the checkpoint's
// last position.
func (repo) checkpointsBefore(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, t time.Time, n int) ([]boundary, error) {
	rows, err := tx.Query(ctx, `SELECT kind, id, boundary FROM (
		  SELECT 'trip' AS kind, id, end_time, end_position_id AS pid, boundary FROM trips
		   WHERE tenant_id=$1 AND device_id=$2 AND end_time <= $3
		  UNION ALL
		  SELECT 'stop', id, end_time, end_position_id, boundary FROM stops
		   WHERE tenant_id=$1 AND device_id=$2 AND end_time <= $3) b
		ORDER BY end_time DESC, pid DESC LIMIT $4`, tenant, device, t, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []boundary
	for rows.Next() {
		var b boundary
		var raw []byte
		if err := rows.Scan(&b.Kind, &b.ID, &raw); err != nil {
			return nil, err
		}
		if err := decodeBoundary(raw, &b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// fingerprintsFrom returns id → fingerprint of closed segments starting at
// or after from (all when from is nil).
func (repo) fingerprintsFrom(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from *time.Time) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `SELECT id, fingerprint FROM trips WHERE tenant_id=$1 AND device_id=$2 AND ($3::timestamptz IS NULL OR start_time >= $3)
		UNION ALL
		SELECT id, fingerprint FROM stops WHERE tenant_id=$1 AND device_id=$2 AND ($3::timestamptz IS NULL OR start_time >= $3)`,
		tenant, device, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var fp string
		if err := rows.Scan(&id, &fp); err != nil {
			return nil, err
		}
		out[id] = fp
	}
	return out, rows.Err()
}

// checkpointOf returns the stored checkpoint of a closed segment (nil when
// the row does not exist or carries none).
func (repo) checkpointOf(ctx context.Context, tx pgx.Tx, tenant, device, id uuid.UUID) (*State, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT boundary FROM trips WHERE tenant_id=$1 AND device_id=$2 AND id=$3
		UNION ALL
		SELECT boundary FROM stops WHERE tenant_id=$1 AND device_id=$2 AND id=$3 LIMIT 1`, tenant, device, id).Scan(&raw)
	if database.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b boundary
	if err := decodeBoundary(raw, &b); err != nil {
		return nil, err
	}
	return b.Ckpt, nil
}

// fingerprintsBetween returns id -> fingerprint of closed segments starting
// at or after from (nil = beginning) and before cut, in (fix time, position
// id) order.
func (repo) fingerprintsBetween(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from *time.Time, cut snap) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `SELECT id, fingerprint FROM trips WHERE tenant_id=$1 AND device_id=$2
		  AND ($3::timestamptz IS NULL OR start_time >= $3) AND (start_time, start_position_id) < ($4, $5)
		UNION ALL
		SELECT id, fingerprint FROM stops WHERE tenant_id=$1 AND device_id=$2
		  AND ($3::timestamptz IS NULL OR start_time >= $3) AND (start_time, position_id) < ($4, $5)`,
		tenant, device, from, cut.Fix, cut.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var fp string
		if err := rows.Scan(&id, &fp); err != nil {
			return nil, err
		}
		out[id] = fp
	}
	return out, rows.Err()
}

// deleteBetween deletes the closed segments fingerprintsBetween returns.
func (repo) deleteBetween(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from *time.Time, cut snap) error {
	for _, t := range [][2]string{{"trips", "start_position_id"}, {"stops", "position_id"}} { // whitelisted identifiers
		if _, err := tx.Exec(ctx, `DELETE FROM `+t[0]+` WHERE tenant_id=$1 AND device_id=$2
			AND ($3::timestamptz IS NULL OR start_time >= $3) AND (start_time, `+t[1]+`) < ($4, $5)`,
			tenant, device, from, cut.Fix, cut.ID); err != nil {
			return err
		}
	}
	return nil
}

// setVersion bumps the output version without touching the streaming state.
func (repo) setVersion(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, version int) error {
	_, err := tx.Exec(ctx, `UPDATE trip_state SET version=$3, updated_at=now() WHERE tenant_id=$1 AND device_id=$2`,
		tenant, device, version)
	return err
}

func (repo) deleteFrom(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from *time.Time) error {
	for _, tbl := range []string{"trips", "stops"} { // whitelisted identifiers
		if _, err := tx.Exec(ctx, `DELETE FROM `+tbl+` WHERE tenant_id=$1 AND device_id=$2 AND ($3::timestamptz IS NULL OR start_time >= $3)`,
			tenant, device, from); err != nil {
			return err
		}
	}
	return nil
}

func (repo) insertSegments(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, segs []segment, version int) error {
	b := &pgx.Batch{}
	for _, s := range segs {
		bnd, err := json.Marshal(boundaryDoc{Start: s.Start, Ckpt: s.Ckpt})
		if err != nil {
			return err
		}
		fp := s.fingerprint()
		if s.Kind == kindTrip {
			b.Queue(`INSERT INTO trips (tenant_id, id, device_id, start_time, end_time, start_position_id, end_position_id,
				start_lat, start_lon, end_lat, end_lon, start_address, end_address, distance, average_speed, max_speed,
				duration, spent_fuel, start_odometer, end_odometer, engine_hours, driver_unique_id, version, fingerprint, boundary)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)
				ON CONFLICT (tenant_id, id) DO UPDATE SET end_time=EXCLUDED.end_time, end_position_id=EXCLUDED.end_position_id,
				end_lat=EXCLUDED.end_lat, end_lon=EXCLUDED.end_lon, end_address=EXCLUDED.end_address, distance=EXCLUDED.distance,
				average_speed=EXCLUDED.average_speed, max_speed=EXCLUDED.max_speed, duration=EXCLUDED.duration,
				spent_fuel=EXCLUDED.spent_fuel, start_odometer=EXCLUDED.start_odometer, end_odometer=EXCLUDED.end_odometer,
				engine_hours=EXCLUDED.engine_hours, driver_unique_id=EXCLUDED.driver_unique_id, version=EXCLUDED.version,
				fingerprint=EXCLUDED.fingerprint, boundary=EXCLUDED.boundary, updated_at=now()`,
				tenant, s.ID, s.DeviceID, s.Start.Fix, s.End.Fix, s.Start.ID, s.End.ID, s.Start.Lat, s.Start.Lon,
				s.End.Lat, s.End.Lon, s.Start.Address, s.End.Address, s.Distance, s.AvgSpeed, s.MaxSpeed, s.Duration,
				s.SpentFuel, s.StartOdo, s.EndOdo, s.EngineHours, s.Driver, version, fp, bnd)
		} else {
			b.Queue(`INSERT INTO stops (tenant_id, id, device_id, start_time, end_time, position_id, end_position_id,
				latitude, longitude, address, duration, engine_hours, idle, spent_fuel, start_odometer, end_odometer,
				version, fingerprint, boundary)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
				ON CONFLICT (tenant_id, id) DO UPDATE SET end_time=EXCLUDED.end_time, end_position_id=EXCLUDED.end_position_id,
				duration=EXCLUDED.duration, engine_hours=EXCLUDED.engine_hours, idle=EXCLUDED.idle, spent_fuel=EXCLUDED.spent_fuel,
				start_odometer=EXCLUDED.start_odometer, end_odometer=EXCLUDED.end_odometer, version=EXCLUDED.version,
				fingerprint=EXCLUDED.fingerprint, boundary=EXCLUDED.boundary, updated_at=now()`,
				tenant, s.ID, s.DeviceID, s.Start.Fix, s.End.Fix, s.Start.ID, s.End.ID, s.Start.Lat, s.Start.Lon,
				s.Start.Address, s.Duration, s.EngineHours, s.Idle, s.SpentFuel, s.StartOdo, s.EndOdo, version, fp, bnd)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	br := tx.SendBatch(ctx, b)
	for i := 0; i < b.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return err
		}
	}
	return br.Close()
}

const tripCols = `id, device_id, start_time, end_time, start_position_id, end_position_id, start_lat, start_lon,
	end_lat, end_lon, start_address, end_address, distance, average_speed, max_speed, duration, spent_fuel,
	start_odometer, end_odometer, engine_hours, driver_unique_id, version`

// listTrips returns closed trips overlapping [from, to) ordered by start.
func (repo) listTrips(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from, to time.Time, limit int) ([]contracts.Trip, error) {
	rows, err := tx.Query(ctx, `SELECT `+tripCols+` FROM trips WHERE tenant_id=$1 AND device_id=$2
		AND start_time < $4 AND end_time >= $3 ORDER BY start_time, start_position_id LIMIT $5`, tenant, device, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contracts.Trip
	for rows.Next() {
		var t contracts.Trip
		if err := rows.Scan(&t.ID, &t.DeviceID, &t.StartTime, &t.EndTime, &t.StartPositionID, &t.EndPositionID,
			&t.StartLat, &t.StartLon, &t.EndLat, &t.EndLon, &t.StartAddress, &t.EndAddress, &t.Distance,
			&t.AverageSpeed, &t.MaxSpeed, &t.Duration, &t.SpentFuel, &t.StartOdometer, &t.EndOdometer,
			&t.EngineHours, &t.DriverUniqueID, &t.Version); err != nil {
			return nil, err
		}
		t.StartTime, t.EndTime = t.StartTime.UTC(), t.EndTime.UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

const stopCols = `id, device_id, start_time, end_time, position_id, latitude, longitude, address, duration,
	engine_hours, idle, spent_fuel, start_odometer, end_odometer, version`

// listStops returns closed stops overlapping [from, to) ordered by start.
func (repo) listStops(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from, to time.Time, limit int) ([]contracts.Stop, error) {
	rows, err := tx.Query(ctx, `SELECT `+stopCols+` FROM stops WHERE tenant_id=$1 AND device_id=$2
		AND start_time < $4 AND end_time >= $3 ORDER BY start_time, position_id LIMIT $5`, tenant, device, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contracts.Stop
	for rows.Next() {
		var s contracts.Stop
		if err := rows.Scan(&s.ID, &s.DeviceID, &s.StartTime, &s.EndTime, &s.PositionID, &s.Latitude, &s.Longitude,
			&s.Address, &s.Duration, &s.EngineHours, &s.Idle, &s.SpentFuel, &s.StartOdometer, &s.EndOdometer,
			&s.Version); err != nil {
			return nil, err
		}
		s.StartTime, s.EndTime = s.StartTime.UTC(), s.EndTime.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

// counts returns the number of closed trips and stops of a device.
func (repo) counts(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (trips, stops int, err error) {
	err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM trips WHERE tenant_id=$1 AND device_id=$2),
		(SELECT count(*) FROM stops WHERE tenant_id=$1 AND device_id=$2)`, tenant, device).Scan(&trips, &stops)
	return
}
