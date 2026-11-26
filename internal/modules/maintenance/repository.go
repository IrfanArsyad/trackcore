package maintenance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL for maintenance. Every statement filters tenant_id
// explicitly in addition to RLS.
type repo struct{}

const mCols = `id, legacy_id, tenant_id, name, type, start, period, attributes, created_at, updated_at`

func scanM(row pgx.Row) (*Maintenance, error) {
	var m Maintenance
	var attrs []byte
	if err := row.Scan(&m.ID, &m.LegacyID, &m.TenantID, &m.Name, &m.Type, &m.Start, &m.Period, &attrs, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	m.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &m.Attributes)
	}
	return &m, nil
}

func collect(rows pgx.Rows) ([]*Maintenance, error) {
	defer rows.Close()
	var out []*Maintenance
	for rows.Next() {
		m, err := scanM(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func attrsJSON(m map[string]any) []byte {
	if m == nil {
		m = map[string]any{}
	}
	b, _ := json.Marshal(m)
	return b
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Maintenance, error) {
	return scanM(tx.QueryRow(ctx, `SELECT `+mCols+` FROM maintenances WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) getMany(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]*Maintenance, error) {
	rows, err := tx.Query(ctx, `SELECT `+mCols+` FROM maintenances WHERE tenant_id=$1 AND id = ANY($2) ORDER BY name, id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, limit, offset int) ([]*Maintenance, error) {
	q := `SELECT ` + mCols + ` FROM maintenances WHERE tenant_id=$1`
	args := []any{tenant, limit, offset}
	if visible != nil {
		q += ` AND id = ANY($4)`
		args = append(args, visible)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY lower(name), id LIMIT $2 OFFSET $3`, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// forDevice returns maintenance linked to the device or any of the groups.
func (repo) forDevice(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID) ([]*Maintenance, error) {
	rows, err := tx.Query(ctx, `SELECT `+mCols+` FROM maintenances WHERE tenant_id=$1 AND id IN (
		SELECT maintenance_id FROM maintenance_devices WHERE tenant_id=$1 AND device_id=$2
		UNION SELECT maintenance_id FROM maintenance_groups WHERE tenant_id=$1 AND group_id = ANY($3))
		ORDER BY lower(name), id`, tenant, device, groups)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) insert(ctx context.Context, tx pgx.Tx, m *Maintenance) (*Maintenance, error) {
	return scanM(tx.QueryRow(ctx, `INSERT INTO maintenances (tenant_id, name, type, start, period, attributes)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+mCols, m.TenantID, m.Name, m.Type, m.Start, m.Period, attrsJSON(m.Attributes)))
}

func (repo) update(ctx context.Context, tx pgx.Tx, m *Maintenance) (*Maintenance, error) {
	return scanM(tx.QueryRow(ctx, `UPDATE maintenances SET name=$3, type=$4, start=$5, period=$6, attributes=$7, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+mCols, m.TenantID, m.ID, m.Name, m.Type, m.Start, m.Period, attrsJSON(m.Attributes)))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM maintenances WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

// resetState drops tracking state (after type/start/period change).
func (repo) resetState(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM maintenance_state WHERE tenant_id=$1 AND maintenance_id=$2`, tenant, id)
	return err
}

// ------------------------------------------------------------ state

type state struct {
	LastValue      float64
	LastTime       time.Time
	LastPositionID *int64
	LastDueValue   *float64
	LastDueAt      *time.Time
}

func (repo) lockState(ctx context.Context, tx pgx.Tx, tenant, mid, device uuid.UUID) (*state, error) {
	var s state
	err := tx.QueryRow(ctx, `SELECT last_value, last_time, last_position_id, last_due_value, last_due_at FROM maintenance_state
		WHERE tenant_id=$1 AND maintenance_id=$2 AND device_id=$3 FOR UPDATE`, tenant, mid, device).
		Scan(&s.LastValue, &s.LastTime, &s.LastPositionID, &s.LastDueValue, &s.LastDueAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (repo) states(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (map[uuid.UUID]state, error) {
	rows, err := tx.Query(ctx, `SELECT maintenance_id, last_value, last_time, last_position_id, last_due_value, last_due_at
		FROM maintenance_state WHERE tenant_id=$1 AND device_id=$2`, tenant, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]state{}
	for rows.Next() {
		var id uuid.UUID
		var s state
		if err := rows.Scan(&id, &s.LastValue, &s.LastTime, &s.LastPositionID, &s.LastDueValue, &s.LastDueAt); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

func (repo) saveState(ctx context.Context, tx pgx.Tx, tenant, mid, device uuid.UUID, s state) error {
	_, err := tx.Exec(ctx, `INSERT INTO maintenance_state (tenant_id, maintenance_id, device_id, last_value, last_time,
		last_position_id, last_due_value, last_due_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (tenant_id, maintenance_id, device_id) DO UPDATE SET last_value=EXCLUDED.last_value,
		last_time=EXCLUDED.last_time, last_position_id=EXCLUDED.last_position_id, last_due_value=EXCLUDED.last_due_value,
		last_due_at=EXCLUDED.last_due_at, updated_at=now()`,
		tenant, mid, device, s.LastValue, s.LastTime, s.LastPositionID, s.LastDueValue, s.LastDueAt)
	return err
}

// ------------------------------------------------------------ completions

const cCols = `id, maintenance_id, device_id, completed_at, completed_by, value, odometer, hours, notes`

func scanC(row pgx.Row) (*Completion, error) {
	var c Completion
	if err := row.Scan(&c.ID, &c.MaintenanceID, &c.DeviceID, &c.CompletedAt, &c.CompletedBy, &c.Value, &c.Odometer, &c.Hours, &c.Notes); err != nil {
		return nil, err
	}
	return &c, nil
}

func (repo) insertCompletion(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, c *Completion) (*Completion, error) {
	return scanC(tx.QueryRow(ctx, `INSERT INTO maintenance_completions (tenant_id, maintenance_id, device_id, completed_at,
		completed_by, value, odometer, hours, notes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+cCols,
		tenant, c.MaintenanceID, c.DeviceID, c.CompletedAt, c.CompletedBy, c.Value, c.Odometer, c.Hours, c.Notes))
}

func (repo) completions(ctx context.Context, tx pgx.Tx, tenant, mid uuid.UUID, device *uuid.UUID, visible []uuid.UUID, limit, offset int) ([]Completion, error) {
	q := `SELECT ` + cCols + ` FROM maintenance_completions WHERE tenant_id=$1 AND maintenance_id=$2
		AND ($3::uuid IS NULL OR device_id=$3) AND ($4::uuid[] IS NULL OR device_id = ANY($4))
		ORDER BY completed_at DESC, id LIMIT $5 OFFSET $6`
	rows, err := tx.Query(ctx, q, tenant, mid, device, visible, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Completion
	for rows.Next() {
		c, err := scanC(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (repo) lastCompletions(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (map[uuid.UUID]Completion, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (maintenance_id) `+cCols+` FROM maintenance_completions
		WHERE tenant_id=$1 AND device_id=$2 ORDER BY maintenance_id, completed_at DESC, id`, tenant, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]Completion{}
	for rows.Next() {
		c, err := scanC(rows)
		if err != nil {
			return nil, err
		}
		out[c.MaintenanceID] = *c
	}
	return out, rows.Err()
}

// ------------------------------------------------------------ links

func (repo) link(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, mid uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO `+table+` (tenant_id, `+ownerCol+`, maintenance_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		tenant, owner, mid)
	return err
}

func (repo) unlink(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, mid uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 AND maintenance_id=$3`, tenant, owner, mid)
	return err
}

func (repo) linked(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT maintenance_id FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 ORDER BY maintenance_id`, tenant, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// dateSchedules lists date-type maintenance across tenants (system scope)
// together with directly linked devices and linked groups.
type dateSchedule struct {
	Maintenance
	Devices []uuid.UUID
	Groups  []uuid.UUID
}

func (repo) dateSchedules(ctx context.Context, tx pgx.Tx) ([]dateSchedule, error) {
	rows, err := tx.Query(ctx, `SELECT m.tenant_id, m.id, m.name, m.start, m.period, m.created_at,
		coalesce((SELECT array_agg(device_id) FROM maintenance_devices d WHERE d.tenant_id=m.tenant_id AND d.maintenance_id=m.id), '{}'),
		coalesce((SELECT array_agg(group_id) FROM maintenance_groups g WHERE g.tenant_id=m.tenant_id AND g.maintenance_id=m.id), '{}')
		FROM maintenances m WHERE m.type = 'date' ORDER BY m.tenant_id, m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dateSchedule
	for rows.Next() {
		var d dateSchedule
		if err := rows.Scan(&d.TenantID, &d.ID, &d.Name, &d.Start, &d.Period, &d.CreatedAt, &d.Devices, &d.Groups); err != nil {
			return nil, err
		}
		d.Type = TypeDate
		out = append(out, d)
	}
	return out, rows.Err()
}

// owners returns owner IDs (devices or groups) linked to the property.
func (repo) owners(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, property uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT `+ownerCol+` FROM `+table+` WHERE tenant_id=$1 AND maintenance_id=$2 ORDER BY 1`, tenant, property)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
