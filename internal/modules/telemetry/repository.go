package telemetry

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the telemetry SQL. Every statement filters tenant_id
// explicitly in addition to RLS (defense in depth).
type repo struct{}

const calCols = `id, tenant_id, device_id, source_key, target_key, method, factor, "offset", points, clamp, unit,
	description, enabled, created_at, updated_at`

func scanCalibration(row pgx.Row) (*Calibration, error) {
	var c Calibration
	var pts []byte
	if err := row.Scan(&c.ID, &c.TenantID, &c.DeviceID, &c.SourceKey, &c.TargetKey, &c.Method, &c.Factor, &c.Offset,
		&pts, &c.Clamp, &c.Unit, &c.Description, &c.Enabled, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Points = []Point{}
	if len(pts) > 0 {
		// a malformed table (manual edit) yields no points; Apply then skips it
		if err := json.Unmarshal(pts, &c.Points); err != nil {
			c.Points = []Point{}
		}
	}
	return &c, nil
}

func collect(rows pgx.Rows, err error) ([]*Calibration, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Calibration
	for rows.Next() {
		c, err := scanCalibration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Calibration, error) {
	return scanCalibration(tx.QueryRow(ctx, `SELECT `+calCols+` FROM telemetry_calibrations WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) getForUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Calibration, error) {
	return scanCalibration(tx.QueryRow(ctx, `SELECT `+calCols+` FROM telemetry_calibrations WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
}

// list returns calibrations; devices == nil means all devices of the tenant.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, devices []uuid.UUID, limit, offset int) ([]*Calibration, error) {
	if devices == nil {
		return collect(tx.Query(ctx, `SELECT `+calCols+` FROM telemetry_calibrations WHERE tenant_id=$1
			ORDER BY device_id, target_key, id LIMIT $2 OFFSET $3`, tenant, limit, offset))
	}
	return collect(tx.Query(ctx, `SELECT `+calCols+` FROM telemetry_calibrations WHERE tenant_id=$1 AND device_id = ANY($2)
		ORDER BY device_id, target_key, id LIMIT $3 OFFSET $4`, tenant, devices, limit, offset))
}

func (repo) enabledForDevice(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) ([]*Calibration, error) {
	return collect(tx.Query(ctx, `SELECT `+calCols+` FROM telemetry_calibrations WHERE tenant_id=$1 AND device_id=$2 AND enabled
		ORDER BY target_key, id`, tenant, device))
}

func (repo) insert(ctx context.Context, tx pgx.Tx, c *Calibration) (*Calibration, error) {
	pts, err := json.Marshal(c.Points)
	if err != nil {
		return nil, err
	}
	return scanCalibration(tx.QueryRow(ctx, `INSERT INTO telemetry_calibrations
		(tenant_id, device_id, source_key, target_key, method, factor, "offset", points, clamp, unit, description, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+calCols,
		c.TenantID, c.DeviceID, c.SourceKey, c.TargetKey, c.Method, c.Factor, c.Offset, pts, c.Clamp, c.Unit, c.Description, c.Enabled))
}

func (repo) update(ctx context.Context, tx pgx.Tx, c *Calibration) (*Calibration, error) {
	pts, err := json.Marshal(c.Points)
	if err != nil {
		return nil, err
	}
	return scanCalibration(tx.QueryRow(ctx, `UPDATE telemetry_calibrations SET source_key=$3, target_key=$4, method=$5,
		factor=$6, "offset"=$7, points=$8, clamp=$9, unit=$10, description=$11, enabled=$12, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+calCols,
		c.TenantID, c.ID, c.SourceKey, c.TargetKey, c.Method, c.Factor, c.Offset, pts, c.Clamp, c.Unit, c.Description, c.Enabled))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM telemetry_calibrations WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected(), err
}
