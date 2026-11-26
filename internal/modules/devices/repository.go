package devices

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo contains SQL for devices and groups. Every statement filters by
// tenant_id explicitly in addition to RLS (defense in depth).
type repo struct{}

const deviceCols = `id, legacy_id, tenant_id, unique_id, name, group_id, calendar_id, protocol, phone, model, contact,
	category, disabled, expiration_time, status, last_update, attributes, created_at, updated_at`

func scanDevice(row pgx.Row) (*Device, error) {
	var d Device
	var attrs []byte
	err := row.Scan(&d.ID, &d.LegacyID, &d.TenantID, &d.UniqueID, &d.Name, &d.GroupID, &d.CalendarID, &d.Protocol,
		&d.Phone, &d.Model, &d.Contact, &d.Category, &d.Disabled, &d.ExpirationTime, &d.Status, &d.LastUpdate,
		&attrs, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	d.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &d.Attributes)
	}
	return &d, nil
}

func collectDevices(rows pgx.Rows) ([]*Device, error) {
	defer rows.Close()
	var out []*Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (repo) getDevice(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Device, error) {
	return scanDevice(tx.QueryRow(ctx, `SELECT `+deviceCols+` FROM devices WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) getDeviceForUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Device, error) {
	return scanDevice(tx.QueryRow(ctx, `SELECT `+deviceCols+` FROM devices WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
}

func (repo) byUniqueID(ctx context.Context, tx pgx.Tx, uniqueID string) (*Device, error) {
	return scanDevice(tx.QueryRow(ctx, `SELECT `+deviceCols+` FROM devices WHERE unique_id=$1`, uniqueID))
}

func (repo) getMany(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]*Device, error) {
	rows, err := tx.Query(ctx, `SELECT `+deviceCols+` FROM devices WHERE tenant_id=$1 AND id = ANY($2) ORDER BY name, id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collectDevices(rows)
}

func (repo) listAll(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]*Device, error) {
	rows, err := tx.Query(ctx, `SELECT `+deviceCols+` FROM devices WHERE tenant_id=$1 ORDER BY name, id`, tenant)
	if err != nil {
		return nil, err
	}
	return collectDevices(rows)
}

// list returns a page; visible == nil means unrestricted (tenant admin).
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f ListFilter, groupDevices []uuid.UUID) ([]*Device, error) {
	var where []string
	args := []any{tenant}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	where = append(where, "tenant_id=$1")
	if visible != nil {
		add("id = ANY($%d)", visible)
	}
	if f.GroupID != nil {
		add("id = ANY($%d)", groupDevices)
	}
	if f.Status != "" {
		add("status = $%d", f.Status)
	}
	if f.UniqueID != "" {
		add("unique_id = $%d", f.UniqueID)
	}
	if len(f.IDs) > 0 {
		add("id = ANY($%d)", f.IDs)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+escapeLike(strings.ToLower(q))+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(lower(name) LIKE $%d OR lower(unique_id) LIKE $%d OR lower(phone) LIKE $%d OR lower(model) LIKE $%d OR lower(contact) LIKE $%d)", n, n, n, n, n))
	}
	args = append(args, f.Page.Limit+1, f.Page.Offset)
	sql := `SELECT ` + deviceCols + ` FROM devices WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY lower(name), id LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return collectDevices(rows)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func attrsJSON(m map[string]any) []byte {
	if m == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func (repo) insertDevice(ctx context.Context, tx pgx.Tx, d *Device) (*Device, error) {
	return scanDevice(tx.QueryRow(ctx, `INSERT INTO devices (tenant_id, unique_id, name, group_id, calendar_id, phone, model, contact,
		category, disabled, expiration_time, attributes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+deviceCols,
		d.TenantID, d.UniqueID, d.Name, d.GroupID, d.CalendarID, d.Phone, d.Model, d.Contact, d.Category, d.Disabled,
		d.ExpirationTime, attrsJSON(d.Attributes)))
}

func (repo) updateDevice(ctx context.Context, tx pgx.Tx, d *Device) (*Device, error) {
	return scanDevice(tx.QueryRow(ctx, `UPDATE devices SET unique_id=$3, name=$4, group_id=$5, calendar_id=$6, phone=$7, model=$8,
		contact=$9, category=$10, disabled=$11, expiration_time=$12, attributes=$13, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+deviceCols,
		d.TenantID, d.ID, d.UniqueID, d.Name, d.GroupID, d.CalendarID, d.Phone, d.Model, d.Contact, d.Category, d.Disabled,
		d.ExpirationTime, attrsJSON(d.Attributes)))
}

func (repo) deleteDevice(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM devices WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() == 1, err
}

func (repo) countDevices(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) (int, error) {
	var n int
	var err error
	if ids == nil {
		err = tx.QueryRow(ctx, `SELECT count(*) FROM devices WHERE tenant_id=$1`, tenant).Scan(&n)
	} else {
		err = tx.QueryRow(ctx, `SELECT count(*) FROM devices WHERE tenant_id=$1 AND id = ANY($2)`, tenant, ids).Scan(&n)
	}
	return n, err
}

// setStatus updates status and returns the previous value; changed=false
// when the status was already equal.
// An "offline" transition as of `at` never overrides communication that
// happened after `at` (closes the race between the offline-timeout job's
// scan and new traffic).
func (repo) setStatus(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, status string, at time.Time) (prev string, changed bool, err error) {
	err = tx.QueryRow(ctx, `WITH old AS (SELECT status, last_update FROM devices WHERE tenant_id=$1 AND id=$2 FOR UPDATE)
		UPDATE devices d SET status=$3 FROM old WHERE d.tenant_id=$1 AND d.id=$2 AND old.status <> $3
		  AND ($3 <> 'offline' OR old.last_update IS NULL OR old.last_update <= $4)
		RETURNING old.status`, tenant, id, status, at).Scan(&prev)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	return prev, err == nil, err
}

func (repo) markUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, protocol string, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE devices SET last_update = greatest(coalesce(last_update, $3), $3),
		protocol = coalesce(nullif($4,''), protocol) WHERE tenant_id=$1 AND id=$2`, tenant, id, at, protocol)
	return err
}

// ---- groups

const groupCols = `id, legacy_id, tenant_id, name, parent_id, attributes, created_at, updated_at`

func scanGroup(row pgx.Row) (*Group, error) {
	var g Group
	var attrs []byte
	if err := row.Scan(&g.ID, &g.LegacyID, &g.TenantID, &g.Name, &g.ParentID, &attrs, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, err
	}
	g.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &g.Attributes)
	}
	return &g, nil
}

func collectGroups(rows pgx.Rows) ([]*Group, error) {
	defer rows.Close()
	var out []*Group
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (repo) getGroup(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Group, error) {
	return scanGroup(tx.QueryRow(ctx, `SELECT `+groupCols+` FROM device_groups WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) listGroups(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID) ([]*Group, error) {
	var rows pgx.Rows
	var err error
	if visible == nil {
		rows, err = tx.Query(ctx, `SELECT `+groupCols+` FROM device_groups WHERE tenant_id=$1 ORDER BY lower(name), id`, tenant)
	} else {
		rows, err = tx.Query(ctx, `SELECT `+groupCols+` FROM device_groups WHERE tenant_id=$1 AND id = ANY($2) ORDER BY lower(name), id`, tenant, visible)
	}
	if err != nil {
		return nil, err
	}
	return collectGroups(rows)
}

func (repo) insertGroup(ctx context.Context, tx pgx.Tx, g *Group) (*Group, error) {
	return scanGroup(tx.QueryRow(ctx, `INSERT INTO device_groups (tenant_id, name, parent_id, attributes) VALUES ($1,$2,$3,$4) RETURNING `+groupCols,
		g.TenantID, g.Name, g.ParentID, attrsJSON(g.Attributes)))
}

func (repo) updateGroup(ctx context.Context, tx pgx.Tx, g *Group) (*Group, error) {
	return scanGroup(tx.QueryRow(ctx, `UPDATE device_groups SET name=$3, parent_id=$4, attributes=$5, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+groupCols, g.TenantID, g.ID, g.Name, g.ParentID, attrsJSON(g.Attributes)))
}

// deleteGroup re-parents children and devices to the deleted group's parent.
func (repo) deleteGroup(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	var parent *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT parent_id FROM device_groups WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&parent); err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE device_groups SET parent_id=$3, updated_at=now() WHERE tenant_id=$1 AND parent_id=$2`, tenant, id, parent); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices SET group_id=$3, updated_at=now() WHERE tenant_id=$1 AND group_id=$2`, tenant, id, parent); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM device_groups WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() == 1, err
}

// ancestors returns id and its ancestors nearest-first (cycle-safe).
func (repo) ancestors(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE up(id, parent_id, depth, path) AS (
			SELECT id, parent_id, 0, ARRAY[id] FROM device_groups WHERE tenant_id=$1 AND id=$2
			UNION ALL
			SELECT g.id, g.parent_id, up.depth+1, up.path || g.id FROM device_groups g JOIN up ON g.id = up.parent_id
			WHERE g.tenant_id=$1 AND NOT g.id = ANY(up.path) AND up.depth < 64)
		SELECT id FROM up ORDER BY depth`, tenant, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// descendants returns the groups and all nested subgroups (cycle-safe).
func (repo) descendants(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE down(id, depth, path) AS (
			SELECT id, 0, ARRAY[id] FROM device_groups WHERE tenant_id=$1 AND id = ANY($2)
			UNION ALL
			SELECT g.id, down.depth+1, down.path || g.id FROM device_groups g JOIN down ON g.parent_id = down.id
			WHERE g.tenant_id=$1 AND NOT g.id = ANY(down.path) AND down.depth < 64)
		SELECT DISTINCT id FROM down`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (repo) devicesInGroups(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM devices WHERE tenant_id=$1 AND group_id = ANY($2)`, tenant, groups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (repo) groupAttributes(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT id, attributes FROM device_groups WHERE tenant_id=$1 AND id = ANY($2)`, tenant, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var b []byte
		if err := rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		m := map[string]any{}
		_ = json.Unmarshal(b, &m)
		out[id] = m
	}
	return out, rows.Err()
}
