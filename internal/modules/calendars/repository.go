package calendars

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo contains the calendars SQL. Every statement filters tenant_id
// explicitly in addition to RLS (defense in depth).
type repo struct{}

const calCols = `id, legacy_id, tenant_id, name, data, attributes, created_at, updated_at`

func scanCalendar(row pgx.Row) (*Calendar, error) {
	var c Calendar
	var attrs []byte
	if err := row.Scan(&c.ID, &c.LegacyID, &c.TenantID, &c.Name, &c.Data, &attrs, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &c.Attributes)
	}
	c.CreatedAt, c.UpdatedAt = c.CreatedAt.UTC(), c.UpdatedAt.UTC()
	return &c, nil
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Calendar, error) {
	return scanCalendar(tx.QueryRow(ctx, `SELECT `+calCols+` FROM calendars WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) getForUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Calendar, error) {
	return scanCalendar(tx.QueryRow(ctx, `SELECT `+calCols+` FROM calendars WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
}

// list returns up to limit rows after offset; visible == nil means all.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, limit, offset int) ([]*Calendar, error) {
	var rows pgx.Rows
	var err error
	if visible == nil {
		rows, err = tx.Query(ctx, `SELECT `+calCols+` FROM calendars WHERE tenant_id=$1
			ORDER BY lower(name), id LIMIT $2 OFFSET $3`, tenant, limit, offset)
	} else {
		rows, err = tx.Query(ctx, `SELECT `+calCols+` FROM calendars WHERE tenant_id=$1 AND id = ANY($2)
			ORDER BY lower(name), id LIMIT $3 OFFSET $4`, tenant, visible, limit, offset)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Calendar
	for rows.Next() {
		c, err := scanCalendar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (repo) insert(ctx context.Context, tx pgx.Tx, c *Calendar) (*Calendar, error) {
	attrs, err := json.Marshal(c.Attributes)
	if err != nil {
		return nil, err
	}
	return scanCalendar(tx.QueryRow(ctx, `INSERT INTO calendars (tenant_id, name, data, attributes)
		VALUES ($1,$2,$3,$4) RETURNING `+calCols, c.TenantID, c.Name, c.Data, attrs))
}

func (repo) update(ctx context.Context, tx pgx.Tx, c *Calendar) (*Calendar, error) {
	attrs, err := json.Marshal(c.Attributes)
	if err != nil {
		return nil, err
	}
	return scanCalendar(tx.QueryRow(ctx, `UPDATE calendars SET name=$3, data=$4, attributes=$5,
		updated_at=greatest(now(), updated_at + interval '1 microsecond')
		WHERE tenant_id=$1 AND id=$2 RETURNING `+calCols, c.TenantID, c.ID, c.Name, c.Data, attrs))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM calendars WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected(), err
}
