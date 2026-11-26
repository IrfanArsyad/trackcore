package forwarding

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL. Every statement filters tenant_id explicitly in
// addition to RLS.
type repo struct{}

const fwdCols = `id, legacy_id, tenant_id, name, type, data, url, address, enabled, device_ids, group_ids, event_types,
	auth_type, auth_username, auth_secret, signing_secret, timeout_ms, max_queue, queue_depth,
	delivered_count, failed_count, dead_count, dropped_count, skipped_count, last_success_at, last_error, last_error_at,
	attributes, created_at, updated_at`

func scanForwarder(row pgx.Row) (*Forwarder, error) {
	f := &Forwarder{}
	var attrs []byte
	err := row.Scan(&f.ID, &f.LegacyID, &f.TenantID, &f.Name, &f.Type, &f.Data, &f.URL, &f.Address, &f.Enabled,
		&f.DeviceIDs, &f.GroupIDs, &f.EventTypes, &f.AuthType, &f.AuthUsername, &f.AuthSecret, &f.SigningSecret,
		&f.TimeoutMs, &f.MaxQueue, &f.QueueDepth, &f.Delivered, &f.Failed, &f.Dead, &f.Dropped, &f.Skipped,
		&f.LastSuccessAt, &f.LastError, &f.LastErrorAt, &attrs, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return nil, err
	}
	f.Attributes = map[string]any{}
	_ = json.Unmarshal(attrs, &f.Attributes)
	f.CreatedAt, f.UpdatedAt = f.CreatedAt.UTC(), f.UpdatedAt.UTC()
	f.LastSuccessAt, f.LastErrorAt = utcPtr(f.LastSuccessAt), utcPtr(f.LastErrorAt)
	if f.DeviceIDs == nil {
		f.DeviceIDs = []uuid.UUID{}
	}
	if f.GroupIDs == nil {
		f.GroupIDs = []uuid.UUID{}
	}
	if f.EventTypes == nil {
		f.EventTypes = []string{}
	}
	return f, nil
}

func nonNilIDs(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func nonNilStrs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (repo) insert(ctx context.Context, tx pgx.Tx, f *Forwarder) (*Forwarder, error) {
	attrs, _ := json.Marshal(f.Attributes)
	return scanForwarder(tx.QueryRow(ctx, `INSERT INTO forwarders (tenant_id, name, type, data, url, address, enabled,
		device_ids, group_ids, event_types, auth_type, auth_username, auth_secret, signing_secret, timeout_ms, max_queue, attributes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING `+fwdCols,
		f.TenantID, f.Name, f.Type, f.Data, f.URL, f.Address, f.Enabled, nonNilIDs(f.DeviceIDs), nonNilIDs(f.GroupIDs),
		nonNilStrs(f.EventTypes), f.AuthType, f.AuthUsername, f.AuthSecret, f.SigningSecret, f.TimeoutMs, f.MaxQueue, attrs))
}

func (repo) update(ctx context.Context, tx pgx.Tx, f *Forwarder) (*Forwarder, error) {
	attrs, _ := json.Marshal(f.Attributes)
	return scanForwarder(tx.QueryRow(ctx, `UPDATE forwarders SET name=$3, type=$4, data=$5, url=$6, address=$7, enabled=$8,
		device_ids=$9, group_ids=$10, event_types=$11, auth_type=$12, auth_username=$13, auth_secret=$14, signing_secret=$15,
		timeout_ms=$16, max_queue=$17, attributes=$18, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+fwdCols,
		f.TenantID, f.ID, f.Name, f.Type, f.Data, f.URL, f.Address, f.Enabled, nonNilIDs(f.DeviceIDs), nonNilIDs(f.GroupIDs),
		nonNilStrs(f.EventTypes), f.AuthType, f.AuthUsername, f.AuthSecret, f.SigningSecret, f.TimeoutMs, f.MaxQueue, attrs))
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, lock bool) (*Forwarder, error) {
	q := `SELECT ` + fwdCols + ` FROM forwarders WHERE tenant_id=$1 AND id=$2`
	if lock {
		q += ` FOR UPDATE`
	}
	return scanForwarder(tx.QueryRow(ctx, q, tenant, id))
}

func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, limit, offset int) ([]*Forwarder, error) {
	rows, err := tx.Query(ctx, `SELECT `+fwdCols+` FROM forwarders WHERE tenant_id=$1 ORDER BY lower(name), id LIMIT $2 OFFSET $3`,
		tenant, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Forwarder
	for rows.Next() {
		f, err := scanForwarder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// active returns enabled forwarders of a tenant subscribed to data.
func (repo) active(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, data string) ([]*Forwarder, error) {
	rows, err := tx.Query(ctx, `SELECT `+fwdCols+` FROM forwarders WHERE tenant_id=$1 AND enabled AND data=$2 ORDER BY id`, tenant, data)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Forwarder
	for rows.Next() {
		f, err := scanForwarder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM forwarders WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() == 1, err
}

// enqueue inserts one item (idempotent per forwarder+event) and enforces the
// per-forwarder bound by dropping the oldest pending items. It returns
// whether a row was inserted and how many were dropped.
func (repo) enqueue(ctx context.Context, tx pgx.Tx, f *Forwarder, eventID uuid.UUID, kind string, payload []byte) (bool, int64, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO forwarding_queue (tenant_id, forwarder_id, event_id, kind, payload)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (forwarder_id, event_id) DO NOTHING`, f.TenantID, f.ID, eventID, kind, payload)
	if err != nil || tag.RowsAffected() == 0 {
		return false, 0, err
	}
	var depth, max int
	if err := tx.QueryRow(ctx, `UPDATE forwarders SET queue_depth = queue_depth + 1 WHERE tenant_id=$1 AND id=$2
		RETURNING queue_depth, max_queue`, f.TenantID, f.ID).Scan(&depth, &max); err != nil {
		return false, 0, err
	}
	if depth <= max {
		return true, 0, nil
	}
	tag, err = tx.Exec(ctx, `DELETE FROM forwarding_queue WHERE tenant_id=$1 AND id IN (
		SELECT id FROM forwarding_queue WHERE tenant_id=$1 AND forwarder_id=$2 AND status='pending'
		ORDER BY id LIMIT $3 FOR UPDATE SKIP LOCKED)`, f.TenantID, f.ID, depth-max)
	if err != nil {
		return false, 0, err
	}
	dropped := tag.RowsAffected()
	if dropped > 0 {
		if _, err := tx.Exec(ctx, `UPDATE forwarders SET queue_depth = greatest(queue_depth - $3, 0),
			dropped_count = dropped_count + $3 WHERE tenant_id=$1 AND id=$2`, f.TenantID, f.ID, dropped); err != nil {
			return false, 0, err
		}
	}
	return true, dropped, nil
}

func (repo) addSkipped(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE forwarders SET skipped_count = skipped_count + 1 WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return err
}

func (repo) logDelivery(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, d Delivery) error {
	_, err := tx.Exec(ctx, `INSERT INTO forwarding_deliveries (tenant_id, forwarder_id, event_id, kind, status, test,
		attempt, http_status, latency_ms, error) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		tenant, d.ForwarderID, d.EventID, d.Kind, d.Status, d.Test, d.Attempt, d.HTTPStatus, d.LatencyMs, d.Error)
	return err
}

func (repo) deliveries(ctx context.Context, tx pgx.Tx, tenant, forwarder uuid.UUID, limit, offset int) ([]Delivery, error) {
	rows, err := tx.Query(ctx, `SELECT id, forwarder_id, event_id, kind, status, test, attempt, http_status, latency_ms, error, created_at
		FROM forwarding_deliveries WHERE tenant_id=$1 AND forwarder_id=$2 ORDER BY id DESC LIMIT $3 OFFSET $4`,
		tenant, forwarder, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.ForwarderID, &d.EventID, &d.Kind, &d.Status, &d.Test, &d.Attempt, &d.HTTPStatus,
			&d.LatencyMs, &d.Error, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.CreatedAt = d.CreatedAt.UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// leasedItem is one queue row leased by the delivery worker, joined with
// its forwarder configuration.
type leasedItem struct {
	ID       int64
	TenantID uuid.UUID
	EventID  uuid.UUID
	Kind     string
	Payload  []byte
	Attempts int
	F        *Forwarder
}

// lease leases up to n ready rows across tenants (system scope).
func (repo) lease(ctx context.Context, tx pgx.Tx, n int, ttl time.Duration) ([]leasedItem, error) {
	rows, err := tx.Query(ctx, `
		WITH cand AS (
		  SELECT q.tenant_id, q.id FROM forwarding_queue q
		  WHERE q.available_at <= now() AND (q.status = 'pending' OR q.lease_until < now())
		  ORDER BY q.available_at, q.id
		  LIMIT $1 FOR UPDATE SKIP LOCKED)
		UPDATE forwarding_queue u SET status='leased', lease_until = now() + make_interval(secs => $2::double precision),
		       attempts = u.attempts + 1
		FROM cand WHERE u.tenant_id = cand.tenant_id AND u.id = cand.id
		RETURNING u.id, u.tenant_id, u.forwarder_id, u.event_id, u.kind, u.payload, u.attempts`, n, ttl.Seconds())
	if err != nil {
		return nil, err
	}
	type raw struct {
		leasedItem
		fid uuid.UUID
	}
	var tmp []raw
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.ID, &r.TenantID, &r.fid, &r.EventID, &r.Kind, &r.Payload, &r.Attempts); err != nil {
			rows.Close()
			return nil, err
		}
		tmp = append(tmp, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cache := map[uuid.UUID]*Forwarder{}
	out := make([]leasedItem, 0, len(tmp))
	for _, r := range tmp {
		f, ok := cache[r.fid]
		if !ok {
			var err error
			if f, err = scanForwarder(tx.QueryRow(ctx, `SELECT `+fwdCols+` FROM forwarders WHERE tenant_id=$1 AND id=$2`, r.TenantID, r.fid)); err != nil {
				return nil, err
			}
			cache[r.fid] = f
		}
		r.F = f
		out = append(out, r.leasedItem)
	}
	return out, nil
}

// complete removes a finished item and updates forwarder counters.
func (repo) complete(ctx context.Context, tx pgx.Tx, it leasedItem, status string, errMsg *string, at time.Time) error {
	tag, err := tx.Exec(ctx, `DELETE FROM forwarding_queue WHERE tenant_id=$1 AND id=$2`, it.TenantID, it.ID)
	if err != nil {
		return err
	}
	dec := tag.RowsAffected()
	switch status {
	case StatusSuccess:
		_, err = tx.Exec(ctx, `UPDATE forwarders SET queue_depth = greatest(queue_depth - $3, 0), delivered_count = delivered_count + 1,
			last_success_at = $4 WHERE tenant_id=$1 AND id=$2`, it.TenantID, it.F.ID, dec, at)
	default:
		_, err = tx.Exec(ctx, `UPDATE forwarders SET queue_depth = greatest(queue_depth - $3, 0), failed_count = failed_count + 1,
			dead_count = dead_count + 1, last_error = $4, last_error_at = $5 WHERE tenant_id=$1 AND id=$2`,
			it.TenantID, it.F.ID, dec, errMsg, at)
	}
	return err
}

// retry reschedules a failed item.
func (repo) retry(ctx context.Context, tx pgx.Tx, it leasedItem, backoff time.Duration, errMsg string, at time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE forwarding_queue SET status='pending', lease_until=NULL,
		available_at = now() + make_interval(secs => $3::double precision) WHERE tenant_id=$1 AND id=$2`,
		it.TenantID, it.ID, backoff.Seconds()); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE forwarders SET failed_count = failed_count + 1, last_error = $3, last_error_at = $4
		WHERE tenant_id=$1 AND id=$2`, it.TenantID, it.F.ID, errMsg, at)
	return err
}

// purgeDeliveries deletes log rows older than cutoff in bounded batches.
func (repo) purgeDeliveries(ctx context.Context, tx pgx.Tx, cutoff time.Time, batch int) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM forwarding_deliveries WHERE (tenant_id, id) IN (
		SELECT tenant_id, id FROM forwarding_deliveries WHERE created_at < $1 LIMIT $2)`, cutoff, batch)
	return tag.RowsAffected(), err
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
