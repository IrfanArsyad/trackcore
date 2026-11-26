package poi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL for POIs and map layers. Every statement filters
// tenant_id explicitly in addition to RLS.
type repo struct{}

const poiCols = `id, legacy_id, tenant_id, name, category, description, latitude, longitude, attributes, created_at, updated_at`

func scanPOI(row pgx.Row) (*POI, error) {
	var p POI
	var attrs []byte
	if err := row.Scan(&p.ID, &p.LegacyID, &p.TenantID, &p.Name, &p.Category, &p.Description, &p.Latitude, &p.Longitude,
		&attrs, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &p.Attributes)
	}
	return &p, nil
}

func collect(rows pgx.Rows) ([]*POI, error) {
	defer rows.Close()
	var out []*POI
	for rows.Next() {
		p, err := scanPOI(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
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

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*POI, error) {
	return scanPOI(tx.QueryRow(ctx, `SELECT `+poiCols+` FROM pois WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// search returns a page; visible == nil means unrestricted. With a query,
// name prefix matches rank before substring matches.
func (repo) search(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f SearchFilter) ([]*POI, error) {
	where := []string{"tenant_id = $1"}
	args := []any{tenant}
	arg := func(v any) int { args = append(args, v); return len(args) }
	if visible != nil {
		where = append(where, fmt.Sprintf("id = ANY($%d)", arg(visible)))
	}
	if f.Category != "" {
		where = append(where, fmt.Sprintf("category = $%d", arg(f.Category)))
	}
	order := "lower(name), id"
	if f.Query != "" {
		n := arg(likeEscape(f.Query))
		where = append(where, fmt.Sprintf(`(name ILIKE '%%' || $%[1]d || '%%' OR description ILIKE '%%' || $%[1]d || '%%' OR category ILIKE '%%' || $%[1]d || '%%')`, n))
		order = fmt.Sprintf(`(name ILIKE $%d || '%%') DESC, lower(name), id`, n)
	}
	if f.BBox != nil {
		b := f.BBox
		where = append(where, fmt.Sprintf("geom && ST_MakeEnvelope($%d, $%d, $%d, $%d, 4326)",
			arg(b.MinLon), arg(b.MinLat), arg(b.MaxLon), arg(b.MaxLat)))
	}
	lim, off := arg(f.Page.Limit+1), arg(f.Page.Offset)
	rows, err := tx.Query(ctx, `SELECT `+poiCols+` FROM pois WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY %s LIMIT $%d OFFSET $%d`, order, lim, off), args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) all(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, max int) ([]*POI, error) {
	q := `SELECT ` + poiCols + ` FROM pois WHERE tenant_id=$1`
	args := []any{tenant}
	if visible != nil {
		q += ` AND id = ANY($3)`
	}
	q += ` ORDER BY lower(name), id LIMIT $2`
	args = append(args, max)
	if visible != nil {
		args = append(args, visible)
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) insert(ctx context.Context, tx pgx.Tx, p *POI) (*POI, error) {
	return scanPOI(tx.QueryRow(ctx, `INSERT INTO pois (tenant_id, name, category, description, latitude, longitude, attributes)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+poiCols,
		p.TenantID, p.Name, p.Category, p.Description, p.Latitude, p.Longitude, attrsJSON(p.Attributes)))
}

func (repo) update(ctx context.Context, tx pgx.Tx, p *POI) (*POI, error) {
	return scanPOI(tx.QueryRow(ctx, `UPDATE pois SET name=$3, category=$4, description=$5, latitude=$6, longitude=$7,
		attributes=$8, updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+poiCols,
		p.TenantID, p.ID, p.Name, p.Category, p.Description, p.Latitude, p.Longitude, attrsJSON(p.Attributes)))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM pois WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

const layerCols = `id, name, type, url_template, attribution, min_zoom, max_zoom, opacity, enabled, position, updated_at`

func (repo) layers(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Layer, error) {
	rows, err := tx.Query(ctx, `SELECT `+layerCols+` FROM map_layers WHERE tenant_id=$1 ORDER BY position, name`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Layer{}
	for rows.Next() {
		var l Layer
		if err := rows.Scan(&l.ID, &l.Name, &l.Type, &l.URLTemplate, &l.Attribution, &l.MinZoom, &l.MaxZoom, &l.Opacity,
			&l.Enabled, &l.Position, &l.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (repo) replaceLayers(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, ls []Layer) error {
	if _, err := tx.Exec(ctx, `DELETE FROM map_layers WHERE tenant_id=$1`, tenant); err != nil {
		return err
	}
	var by any
	if actor != uuid.Nil {
		by = actor
	}
	for i, l := range ls {
		if _, err := tx.Exec(ctx, `INSERT INTO map_layers (tenant_id, position, name, type, url_template, attribution,
			min_zoom, max_zoom, opacity, enabled, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			tenant, i, l.Name, l.Type, l.URLTemplate, l.Attribution, l.MinZoom, l.MaxZoom, l.Opacity, l.Enabled, by); err != nil {
			return err
		}
	}
	return nil
}
