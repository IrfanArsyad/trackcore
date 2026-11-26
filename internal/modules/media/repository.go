package media

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
)

type repo struct{}

const mediaCols = `id, tenant_id, device_id, content_type, name, size, sha256, storage, storage_key, source,
	position_id, uploaded_by, captured_at, created_at`

func scanMedia(row pgx.Row) (*Media, error) {
	m := &Media{}
	if err := row.Scan(&m.ID, &m.TenantID, &m.DeviceID, &m.ContentType, &m.Name, &m.Size, &m.SHA256, &m.Storage,
		&m.StorageKey, &m.Source, &m.PositionID, &m.UploadedBy, &m.CapturedAt, &m.CreatedAt); err != nil {
		return nil, err
	}
	m.CapturedAt, m.CreatedAt = m.CapturedAt.UTC(), m.CreatedAt.UTC()
	return m, nil
}

// lockTenant serialises quota checks of one tenant (transaction-scoped
// advisory lock).
func (repo) lockTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, database.AdvisoryKey("media-quota:"+tenant.String()))
	return err
}

func (repo) usage(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (bytes, files int64, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(size),0)::bigint, count(*) FROM media WHERE tenant_id=$1`, tenant).Scan(&bytes, &files)
	return
}

func (repo) insert(ctx context.Context, tx pgx.Tx, m *Media) (*Media, error) {
	return scanMedia(tx.QueryRow(ctx, `INSERT INTO media (tenant_id, id, device_id, content_type, name, size, sha256, storage,
		storage_key, source, position_id, uploaded_by, captured_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING `+mediaCols, m.TenantID, m.ID, m.DeviceID, m.ContentType, m.Name, m.Size, m.SHA256, m.Storage,
		m.StorageKey, m.Source, m.PositionID, m.UploadedBy, m.CapturedAt))
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Media, error) {
	return scanMedia(tx.QueryRow(ctx, `SELECT `+mediaCols+` FROM media WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

// list returns media of visible devices (devices == nil means all).
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, devices []uuid.UUID, f ListFilter) ([]*Media, error) {
	q := `SELECT ` + mediaCols + ` FROM media WHERE tenant_id=$1
		AND ($2::uuid[] IS NULL OR device_id = ANY($2))
		AND ($3::timestamptz IS NULL OR captured_at >= $3)
		AND ($4::timestamptz IS NULL OR captured_at < $4)
		ORDER BY captured_at DESC, id LIMIT $5 OFFSET $6`
	var from, to any
	if !f.From.IsZero() {
		from = f.From
	}
	if !f.To.IsZero() {
		to = f.To
	}
	var devs any
	if devices != nil {
		devs = devices
	}
	rows, err := tx.Query(ctx, q, tenant, devs, from, to, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM media WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() == 1, err
}

// expired deletes up to batch rows older than cutoff (system scope) and
// returns per-tenant counts; the trigger journals their storage keys.
func (repo) deleteExpired(ctx context.Context, tx pgx.Tx, cutoff time.Time, batch int) (map[uuid.UUID]int64, error) {
	rows, err := tx.Query(ctx, `WITH victims AS (
		  SELECT tenant_id, id FROM media WHERE created_at < $1 ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		DELETE FROM media m USING victims v WHERE m.tenant_id = v.tenant_id AND m.id = v.id RETURNING m.tenant_id`, cutoff, batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int64{}
	for rows.Next() {
		var t uuid.UUID
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out[t]++
	}
	return out, rows.Err()
}

type orphan struct {
	Key     string
	Tenant  uuid.UUID
	Storage string
}

// orphans leases journaled blob keys for deletion.
func (repo) orphans(ctx context.Context, tx pgx.Tx, batch int) ([]orphan, error) {
	rows, err := tx.Query(ctx, `UPDATE media_orphans SET attempts = attempts + 1 WHERE storage_key IN (
		SELECT storage_key FROM media_orphans ORDER BY created_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING storage_key, tenant_id, storage`, batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []orphan
	for rows.Next() {
		var o orphan
		if err := rows.Scan(&o.Key, &o.Tenant, &o.Storage); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (repo) forgetOrphan(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, `DELETE FROM media_orphans WHERE storage_key=$1`, key)
	return err
}
