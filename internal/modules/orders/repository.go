package orders

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL for orders. Every statement filters tenant_id
// explicitly in addition to RLS (defense in depth).
type repo struct{}

const orderCols = `id, legacy_id, tenant_id, unique_id, description, from_address, to_address,
	from_latitude, from_longitude, to_latitude, to_longitude, device_id, status, attributes, created_by, created_at, updated_at`

func scanOrder(row pgx.Row) (*Order, error) {
	var o Order
	var attrs []byte
	if err := row.Scan(&o.ID, &o.LegacyID, &o.TenantID, &o.UniqueID, &o.Description, &o.FromAddress, &o.ToAddress,
		&o.FromLatitude, &o.FromLongitude, &o.ToLatitude, &o.ToLongitude, &o.DeviceID, &o.Status, &attrs,
		&o.CreatedBy, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, err
	}
	o.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &o.Attributes)
	}
	return &o, nil
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, forUpdate bool) (*Order, error) {
	q := `SELECT ` + orderCols + ` FROM orders WHERE tenant_id=$1 AND id=$2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	return scanOrder(tx.QueryRow(ctx, q, tenant, id))
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// list returns a page; visible == nil means unrestricted.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f ListFilter) ([]*Order, error) {
	where := []string{"tenant_id = $1"}
	args := []any{tenant}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if visible != nil {
		add("id = ANY($%d)", visible)
	}
	if f.Status != "" {
		add("status = $%d", f.Status)
	}
	if f.DeviceID != nil {
		add("device_id = $%d", *f.DeviceID)
	}
	if f.Query != "" {
		add(`(unique_id ILIKE '%%' || $%[1]d || '%%' OR description ILIKE '%%' || $%[1]d || '%%')`, likeEscape(f.Query))
	}
	args = append(args, f.Page.Limit+1, f.Page.Offset)
	q := `SELECT ` + orderCols + ` FROM orders WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY created_at DESC, id LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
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

func (repo) insert(ctx context.Context, tx pgx.Tx, o *Order) (*Order, error) {
	return scanOrder(tx.QueryRow(ctx, `INSERT INTO orders (tenant_id, unique_id, description, from_address, to_address,
		from_latitude, from_longitude, to_latitude, to_longitude, device_id, status, attributes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+orderCols,
		o.TenantID, o.UniqueID, o.Description, o.FromAddress, o.ToAddress, o.FromLatitude, o.FromLongitude,
		o.ToLatitude, o.ToLongitude, o.DeviceID, o.Status, attrsJSON(o.Attributes), o.CreatedBy))
}

func (repo) update(ctx context.Context, tx pgx.Tx, o *Order) (*Order, error) {
	return scanOrder(tx.QueryRow(ctx, `UPDATE orders SET unique_id=$3, description=$4, from_address=$5, to_address=$6,
		from_latitude=$7, from_longitude=$8, to_latitude=$9, to_longitude=$10, device_id=$11, status=$12,
		attributes=$13, updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+orderCols,
		o.TenantID, o.ID, o.UniqueID, o.Description, o.FromAddress, o.ToAddress, o.FromLatitude, o.FromLongitude,
		o.ToLatitude, o.ToLongitude, o.DeviceID, o.Status, attrsJSON(o.Attributes)))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM orders WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

func (repo) addHistory(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, h HistoryEntry) error {
	_, err := tx.Exec(ctx, `INSERT INTO order_history (tenant_id, order_id, actor_id, action, from_status, to_status, device_id, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, tenant, h.OrderID, h.ActorID, h.Action, h.FromStatus, h.ToStatus, h.DeviceID, h.Note)
	return err
}

func (repo) history(ctx context.Context, tx pgx.Tx, tenant, orderID uuid.UUID, limit, offset int) ([]HistoryEntry, error) {
	rows, err := tx.Query(ctx, `SELECT id, order_id, occurred_at, actor_id, action, from_status, to_status, device_id, note
		FROM order_history WHERE tenant_id=$1 AND order_id=$2 ORDER BY occurred_at, id LIMIT $3 OFFSET $4`,
		tenant, orderID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryEntry
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.ID, &h.OrderID, &h.OccurredAt, &h.ActorID, &h.Action, &h.FromStatus, &h.ToStatus, &h.DeviceID, &h.Note); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
