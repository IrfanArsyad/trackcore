package positions

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// repo holds the SQL of the positions module. Every statement filters
// tenant_id explicitly in addition to RLS.
type repo struct{}

const posCols = `id, tenant_id, device_id, protocol, server_time, device_time, fix_time, valid, outdated,
	latitude, longitude, altitude, speed, course, accuracy, address, network, attributes,
	distance, total_distance, geofence_ids`

func scanPosition(row pgx.Row) (contracts.Position, error) {
	var p contracts.Position
	var network, attrs []byte
	var geofences []uuid.UUID
	err := row.Scan(&p.ID, &p.TenantID, &p.DeviceID, &p.Protocol, &p.ServerTime, &p.DeviceTime, &p.FixTime,
		&p.Valid, &p.Outdated, &p.Latitude, &p.Longitude, &p.Altitude, &p.Speed, &p.Course, &p.Accuracy,
		&p.Address, &network, &attrs, &p.Distance, &p.TotalDistance, &geofences)
	if err != nil {
		return p, err
	}
	if len(network) > 0 && string(network) != "null" {
		var n protocol.Network
		if err := json.Unmarshal(network, &n); err == nil {
			p.Network = &n
		}
	}
	p.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &p.Attributes)
	}
	if len(geofences) > 0 {
		p.GeofenceIDs = geofences
	}
	p.ServerTime, p.DeviceTime, p.FixTime = p.ServerTime.UTC(), p.DeviceTime.UTC(), p.FixTime.UTC()
	return p, nil
}

func collect(rows pgx.Rows) ([]contracts.Position, error) {
	defer rows.Close()
	var out []contracts.Position
	for rows.Next() {
		p, err := scanPosition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// candidate is a position ready for persistence.
type candidate struct {
	pos        contracts.Position
	messageKey string
	index      int // index in the decoded batch
	latest     bool
	inserted   bool
}

const insertSQL = `INSERT INTO positions (tenant_id, device_id, protocol, server_time, device_time, fix_time,
	valid, outdated, latitude, longitude, altitude, speed, course, accuracy, address, network, attributes,
	distance, total_distance, geofence_ids, message_key)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
	ON CONFLICT (tenant_id, device_id, fix_time, message_key) DO NOTHING
	RETURNING id`

// insertBatch inserts candidates in one pipelined round trip and sets
// pos.ID/inserted for rows that were not duplicates.
func (repo) insertBatch(ctx context.Context, tx pgx.Tx, cs []*candidate) error {
	if len(cs) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, c := range cs {
		p := &c.pos
		attrs, err := json.Marshal(p.Attributes)
		if err != nil {
			return fmt.Errorf("positions: encode attributes: %w", err)
		}
		var network any
		if p.Network != nil {
			nb, err := json.Marshal(p.Network)
			if err != nil {
				return fmt.Errorf("positions: encode network: %w", err)
			}
			network = nb
		}
		var geofences any
		if len(p.GeofenceIDs) > 0 {
			geofences = p.GeofenceIDs
		}
		b.Queue(insertSQL, p.TenantID, p.DeviceID, p.Protocol, p.ServerTime, p.DeviceTime, p.FixTime,
			p.Valid, p.Outdated, p.Latitude, p.Longitude, p.Altitude, p.Speed, p.Course, p.Accuracy,
			p.Address, network, attrs, p.Distance, p.TotalDistance, geofences, c.messageKey)
	}
	br := tx.SendBatch(ctx, b)
	for _, c := range cs {
		var id int64
		err := br.QueryRow().Scan(&id)
		switch {
		case err == nil:
			c.pos.ID, c.inserted = id, true
		case err == pgx.ErrNoRows:
			c.inserted = false
		default:
			_ = br.Close()
			return fmt.Errorf("positions: insert: %w", err)
		}
	}
	return br.Close()
}

type fixKey struct {
	fix int64 // unix micro
	key string
}

// existingKeys returns which (fixTime, messageKey) pairs are already stored.
func (repo) existingKeys(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, cs []*candidate) (map[fixKey]bool, error) {
	out := map[fixKey]bool{}
	if len(cs) == 0 {
		return out, nil
	}
	fixes := make([]time.Time, 0, len(cs))
	keys := make([]string, 0, len(cs))
	for _, c := range cs {
		fixes = append(fixes, c.pos.FixTime)
		keys = append(keys, c.messageKey)
	}
	rows, err := tx.Query(ctx, `SELECT fix_time, message_key FROM positions
		WHERE tenant_id=$1 AND device_id=$2 AND fix_time = ANY($3) AND message_key = ANY($4)`, tenant, device, fixes, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t time.Time
		var k string
		if err := rows.Scan(&t, &k); err != nil {
			return nil, err
		}
		out[fixKey{t.UnixMicro(), k}] = true
	}
	return out, rows.Err()
}

// lockDevice serialises ingestion per device for the transaction.
func (repo) lockDevice(ctx context.Context, tx pgx.Tx, device uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('trackcore.positions.device:' || $1::text, 0))`, device)
	return err
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id int64, fix *time.Time) (contracts.Position, error) {
	if fix != nil {
		return scanPosition(tx.QueryRow(ctx, `SELECT `+posCols+` FROM positions WHERE tenant_id=$1 AND id=$2 AND fix_time=$3`, tenant, id, *fix))
	}
	return scanPosition(tx.QueryRow(ctx, `SELECT `+posCols+` FROM positions WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) previous(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, t time.Time) (*contracts.Position, error) {
	p, err := scanPosition(tx.QueryRow(ctx, `SELECT `+posCols+` FROM positions
		WHERE tenant_id=$1 AND device_id=$2 AND fix_time < $3 ORDER BY fix_time DESC, id DESC LIMIT 1`, tenant, device, t))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (repo) mostRecent(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*contracts.Position, error) {
	p, err := scanPosition(tx.QueryRow(ctx, `SELECT `+posCols+` FROM positions
		WHERE tenant_id=$1 AND device_id=$2 ORDER BY fix_time DESC, id DESC LIMIT 1`, tenant, device))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (repo) rangeQuery(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	if after != nil {
		rows, err := tx.Query(ctx, `SELECT `+posCols+` FROM positions
			WHERE tenant_id=$1 AND device_id=$2 AND fix_time >= $3 AND fix_time < $4 AND (fix_time, id) > ($5, $6)
			ORDER BY fix_time, id LIMIT $7`, tenant, device, from, to, after.FixTime, after.ID, limit)
		if err != nil {
			return nil, err
		}
		return collect(rows)
	}
	rows, err := tx.Query(ctx, `SELECT `+posCols+` FROM positions
		WHERE tenant_id=$1 AND device_id=$2 AND fix_time >= $3 AND fix_time < $4
		ORDER BY fix_time, id LIMIT $5`, tenant, device, from, to, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) byIDs(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []int64) ([]contracts.Position, error) {
	rows, err := tx.Query(ctx, `SELECT `+posCols+` FROM positions WHERE tenant_id=$1 AND id = ANY($2) ORDER BY fix_time, id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// ---- latest_positions

func (repo) latest(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, devices []uuid.UUID) ([]contracts.Position, error) {
	var rows pgx.Rows
	var err error
	if devices == nil {
		rows, err = tx.Query(ctx, `SELECT payload FROM latest_positions WHERE tenant_id=$1 ORDER BY device_id`, tenant)
	} else {
		rows, err = tx.Query(ctx, `SELECT payload FROM latest_positions WHERE tenant_id=$1 AND device_id = ANY($2) ORDER BY device_id`, tenant, devices)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contracts.Position
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		var p contracts.Position
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("positions: decode latest: %w", err)
		}
		if p.Attributes == nil {
			p.Attributes = map[string]any{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r repo) latestOne(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*contracts.Position, error) {
	ps, err := r.latest(ctx, tx, tenant, []uuid.UUID{device})
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	return &ps[0], nil
}

// upsertLatest advances live state; it never rewinds (fix_time guard) unless force.
func (repo) upsertLatest(ctx context.Context, tx pgx.Tx, p contracts.Position, force bool) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	guard := `WHERE latest_positions.fix_time <= EXCLUDED.fix_time`
	if force {
		guard = ``
	}
	_, err = tx.Exec(ctx, `INSERT INTO latest_positions (tenant_id, device_id, position_id, fix_time, server_time, payload, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6, now())
		ON CONFLICT (tenant_id, device_id) DO UPDATE SET position_id=EXCLUDED.position_id, fix_time=EXCLUDED.fix_time,
		server_time=EXCLUDED.server_time, payload=EXCLUDED.payload, updated_at=now() `+guard,
		p.TenantID, p.DeviceID, p.ID, p.FixTime, p.ServerTime, b)
	return err
}

func (repo) deleteLatest(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM latest_positions WHERE tenant_id=$1 AND device_id=$2`, tenant, device)
	return err
}

func (repo) updateAddress(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id int64, fix time.Time, address string) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE positions SET address=$4 WHERE tenant_id=$1 AND id=$2 AND fix_time=$3`, tenant, id, fix, address)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE latest_positions SET payload = jsonb_set(payload, '{address}', to_jsonb($3::text)), updated_at=now()
		WHERE tenant_id=$1 AND position_id=$2`, tenant, id, address); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (repo) deleteRange(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, from, to time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM positions WHERE tenant_id=$1 AND device_id=$2 AND fix_time >= $3 AND fix_time < $4`,
		tenant, device, from, to)
	return tag.RowsAffected(), err
}

// ---- partitions (SECURITY DEFINER functions from migration 00400)

func (repo) ensurePartition(ctx context.Context, tx pgx.Tx, t time.Time) (string, error) {
	var name string
	err := tx.QueryRow(ctx, `SELECT ensure_positions_partition($1)`, t).Scan(&name)
	return name, err
}

// Partition describes one monthly positions partition.
type Partition struct {
	Name  string    `json:"name"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (repo) partitions(ctx context.Context, tx pgx.Tx) ([]Partition, error) {
	rows, err := tx.Query(ctx, `SELECT name, range_start, range_end FROM positions_partitions()`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Partition
	for rows.Next() {
		var p Partition
		if err := rows.Scan(&p.Name, &p.Start, &p.End); err != nil {
			return nil, err
		}
		p.Start, p.End = p.Start.UTC(), p.End.UTC()
		out = append(out, p)
	}
	return out, rows.Err()
}

func (repo) dropBefore(ctx context.Context, tx pgx.Tx, cutoff time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT drop_positions_partitions_before($1)`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
