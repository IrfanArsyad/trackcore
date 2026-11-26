package drivers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/httpx"
)

// repo holds the SQL for drivers. Every statement filters tenant_id
// explicitly in addition to RLS.
type repo struct{}

const driverCols = `d.id, d.legacy_id, d.tenant_id, d.name, d.unique_id, d.attributes, d.created_at, d.updated_at,
	coalesce((SELECT array_agg(i.identifier ORDER BY i.identifier) FROM driver_identifiers i
	          WHERE i.tenant_id = d.tenant_id AND i.driver_id = d.id AND i.kind = 'alias'), '{}')`

func scanDriver(row pgx.Row) (*Driver, error) {
	var d Driver
	var attrs []byte
	if err := row.Scan(&d.ID, &d.LegacyID, &d.TenantID, &d.Name, &d.UniqueID, &attrs, &d.CreatedAt, &d.UpdatedAt, &d.Identifiers); err != nil {
		return nil, err
	}
	d.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &d.Attributes)
	}
	if d.Identifiers == nil {
		d.Identifiers = []string{}
	}
	return &d, nil
}

func collect(rows pgx.Rows) ([]*Driver, error) {
	defer rows.Close()
	var out []*Driver
	for rows.Next() {
		d, err := scanDriver(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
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

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Driver, error) {
	return scanDriver(tx.QueryRow(ctx, `SELECT `+driverCols+` FROM drivers d WHERE d.tenant_id=$1 AND d.id=$2`, tenant, id))
}

func (repo) getMany(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]*Driver, error) {
	rows, err := tx.Query(ctx, `SELECT `+driverCols+` FROM drivers d WHERE d.tenant_id=$1 AND d.id = ANY($2) ORDER BY d.name, d.id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// byIdentifier resolves a driver by canonical uniqueId or alias (case-insensitive).
func (repo) byIdentifier(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ident string) (*Driver, error) {
	return scanDriver(tx.QueryRow(ctx, `SELECT `+driverCols+` FROM drivers d
		JOIN driver_identifiers di ON di.tenant_id = d.tenant_id AND di.driver_id = d.id
		WHERE d.tenant_id=$1 AND di.identifier = lower($2)`, tenant, ident))
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// list returns a page. visible == nil means unrestricted; assigned != nil
// restricts to drivers linked to the device or its groups.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, assigned []uuid.UUID, f ListFilter) ([]*Driver, error) {
	where := []string{"d.tenant_id = $1"}
	args := []any{tenant}
	arg := func(v any) int { args = append(args, v); return len(args) }
	if visible != nil {
		where = append(where, fmt.Sprintf("d.id = ANY($%d)", arg(visible)))
	}
	if assigned != nil {
		where = append(where, fmt.Sprintf("d.id = ANY($%d)", arg(assigned)))
	}
	if f.Query != "" {
		n := arg(likeEscape(f.Query))
		where = append(where, fmt.Sprintf(`(d.name ILIKE '%%' || $%[1]d || '%%' OR d.unique_id ILIKE '%%' || $%[1]d || '%%')`, n))
	}
	lim, off := arg(f.Page.Limit+1), arg(f.Page.Offset)
	rows, err := tx.Query(ctx, `SELECT `+driverCols+` FROM drivers d WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY lower(d.name), d.id LIMIT $%d OFFSET $%d`, lim, off), args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// assignedTo returns driver IDs linked to the device or any of the groups.
func (repo) assignedTo(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT driver_id FROM driver_devices WHERE tenant_id=$1 AND device_id=$2
		UNION SELECT driver_id FROM driver_groups WHERE tenant_id=$1 AND group_id = ANY($3)`, tenant, device, groups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (repo) insert(ctx context.Context, tx pgx.Tx, d *Driver) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO drivers (tenant_id, name, unique_id, attributes) VALUES ($1,$2,$3,$4) RETURNING id`,
		d.TenantID, d.Name, d.UniqueID, attrsJSON(d.Attributes)).Scan(&id)
	return id, err
}

func (repo) update(ctx context.Context, tx pgx.Tx, d *Driver) error {
	tag, err := tx.Exec(ctx, `UPDATE drivers SET name=$3, unique_id=$4, attributes=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		d.TenantID, d.ID, d.Name, d.UniqueID, attrsJSON(d.Attributes))
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// setIdentifiers replaces the identifier set of a driver.
func (repo) setIdentifiers(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, uniqueID string, aliases []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM driver_identifiers WHERE tenant_id=$1 AND driver_id=$2`, tenant, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO driver_identifiers (tenant_id, identifier, driver_id, kind) VALUES ($1, lower($2), $3, 'uniqueId')`,
		tenant, uniqueID, id); err != nil {
		return err
	}
	for _, a := range aliases {
		if strings.EqualFold(a, uniqueID) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO driver_identifiers (tenant_id, identifier, driver_id, kind) VALUES ($1, lower($2), $3, 'alias')`,
			tenant, a, id); err != nil {
			return err
		}
	}
	return nil
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM drivers WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

func (repo) exists(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM drivers WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&one)
	if err == pgx.ErrNoRows {
		return httpx.NotFound("driver")
	}
	return err
}

// ------------------------------------------------------------ associations

const assocCols = `id, device_id, driver_id, driver_unique_id, from_time, to_time, from_position_id, to_position_id`

func scanAssoc(row pgx.Row) (*Association, error) {
	var a Association
	if err := row.Scan(&a.ID, &a.DeviceID, &a.DriverID, &a.DriverUniqueID, &a.From, &a.To, &a.FromPositionID, &a.ToPositionID); err != nil {
		return nil, err
	}
	return &a, nil
}

func (repo) openAssociation(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (*Association, error) {
	return scanAssoc(tx.QueryRow(ctx, `SELECT `+assocCols+` FROM driver_history
		WHERE tenant_id=$1 AND device_id=$2 AND to_time IS NULL FOR UPDATE`, tenant, device))
}

func (repo) closeAssociation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id int64, at time.Time, positionID int64) error {
	_, err := tx.Exec(ctx, `UPDATE driver_history SET to_time=$3, to_position_id=$4 WHERE tenant_id=$1 AND id=$2`, tenant, id, at, positionID)
	return err
}

func (repo) openNew(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, driverID *uuid.UUID, uid string, at time.Time, positionID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO driver_history (tenant_id, device_id, driver_id, driver_unique_id, from_time, from_position_id)
		VALUES ($1,$2,$3,$4,$5,$6)`, tenant, device, driverID, uid, at, positionID)
	return err
}

// history returns associations overlapping [from, to) filtered by driver
// (driverID) or device (deviceID), optionally restricted to visible devices.
func (repo) history(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, driverID, deviceID *uuid.UUID, visibleDevices []uuid.UUID,
	from, to time.Time, limit, offset int) ([]Association, error) {
	where := []string{"tenant_id=$1", "from_time < $2", "(to_time IS NULL OR to_time > $3)"}
	args := []any{tenant, to, from}
	arg := func(v any) int { args = append(args, v); return len(args) }
	if driverID != nil {
		where = append(where, fmt.Sprintf("driver_id = $%d", arg(*driverID)))
	}
	if deviceID != nil {
		where = append(where, fmt.Sprintf("device_id = $%d", arg(*deviceID)))
	}
	if visibleDevices != nil {
		where = append(where, fmt.Sprintf("device_id = ANY($%d)", arg(visibleDevices)))
	}
	lim, off := arg(limit), arg(offset)
	rows, err := tx.Query(ctx, `SELECT `+assocCols+` FROM driver_history WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY from_time, id LIMIT $%d OFFSET $%d`, lim, off), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Association
	for rows.Next() {
		a, err := scanAssoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------ links

func (repo) link(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, driver uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO `+table+` (tenant_id, `+ownerCol+`, driver_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		tenant, owner, driver)
	return err
}

func (repo) unlink(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, driver uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 AND driver_id=$3`, tenant, owner, driver)
	return err
}

func (repo) linked(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT driver_id FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 ORDER BY driver_id`, tenant, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// owners returns owner IDs (devices or groups) linked to the property.
func (repo) owners(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, property uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT `+ownerCol+` FROM `+table+` WHERE tenant_id=$1 AND driver_id=$2 ORDER BY 1`, tenant, property)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
