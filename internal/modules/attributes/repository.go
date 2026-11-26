package attributes

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds SQL for computed attributes and their links. Every statement
// filters tenant_id explicitly in addition to RLS (defense in depth).
type repo struct{}

const attrCols = `id, legacy_id, tenant_id, description, attribute, expression, type, priority, created_at, updated_at`

func scanAttr(row pgx.Row) (*Attribute, error) {
	var a Attribute
	if err := row.Scan(&a.ID, &a.LegacyID, &a.TenantID, &a.Description, &a.Attribute, &a.Expression, &a.Type,
		&a.Priority, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	return &a, nil
}

func collectAttrs(rows pgx.Rows, err error) ([]*Attribute, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Attribute
	for rows.Next() {
		a, err := scanAttr(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Attribute, error) {
	return scanAttr(tx.QueryRow(ctx, `SELECT `+attrCols+` FROM computed_attributes WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) getForUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Attribute, error) {
	return scanAttr(tx.QueryRow(ctx, `SELECT `+attrCols+` FROM computed_attributes WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
}

// list returns a page; visible == nil means unrestricted. linkedTo (when not
// nil) restricts to attributes linked to the device or group.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f ListFilter) ([]*Attribute, error) {
	q := `SELECT ` + attrCols + ` FROM computed_attributes a WHERE a.tenant_id=$1
		AND ($2::uuid[] IS NULL OR a.id = ANY($2))
		AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM attribute_device_links l WHERE l.tenant_id=a.tenant_id AND l.attribute_id=a.id AND l.device_id=$3))
		AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM attribute_group_links l WHERE l.tenant_id=a.tenant_id AND l.attribute_id=a.id AND l.group_id=$4))
		ORDER BY a.priority DESC, a.attribute, a.id LIMIT $5 OFFSET $6`
	return collectAttrs(tx.Query(ctx, q, tenant, visible, f.DeviceID, f.GroupID, f.Page.Limit+1, f.Page.Offset))
}

func (repo) insert(ctx context.Context, tx pgx.Tx, a *Attribute) (*Attribute, error) {
	return scanAttr(tx.QueryRow(ctx, `INSERT INTO computed_attributes (tenant_id, description, attribute, expression, type, priority)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+attrCols, a.TenantID, a.Description, a.Attribute, a.Expression, a.Type, a.Priority))
}

func (repo) update(ctx context.Context, tx pgx.Tx, a *Attribute) (*Attribute, error) {
	return scanAttr(tx.QueryRow(ctx, `UPDATE computed_attributes SET description=$3, attribute=$4, expression=$5, type=$6,
		priority=$7, updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+attrCols,
		a.TenantID, a.ID, a.Description, a.Attribute, a.Expression, a.Type, a.Priority))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM computed_attributes WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected(), err
}

// ---------------------------------------------------------------- links

func (repo) linkDevice(ctx context.Context, tx pgx.Tx, tenant, device, attr uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO attribute_device_links (tenant_id, device_id, attribute_id) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, tenant, device, attr)
	return err
}

func (repo) unlinkDevice(ctx context.Context, tx pgx.Tx, tenant, device, attr uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM attribute_device_links WHERE tenant_id=$1 AND device_id=$2 AND attribute_id=$3`, tenant, device, attr)
	return err
}

func (repo) linkGroup(ctx context.Context, tx pgx.Tx, tenant, group, attr uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO attribute_group_links (tenant_id, group_id, attribute_id) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, tenant, group, attr)
	return err
}

func (repo) unlinkGroup(ctx context.Context, tx pgx.Tx, tenant, group, attr uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM attribute_group_links WHERE tenant_id=$1 AND group_id=$2 AND attribute_id=$3`, tenant, group, attr)
	return err
}

func collectIDs(rows pgx.Rows, err error) ([]uuid.UUID, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (repo) deviceLinks(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT attribute_id FROM attribute_device_links WHERE tenant_id=$1 AND device_id=$2 ORDER BY attribute_id`, tenant, device))
}

func (repo) groupLinks(ctx context.Context, tx pgx.Tx, tenant, group uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT attribute_id FROM attribute_group_links WHERE tenant_id=$1 AND group_id=$2 ORDER BY attribute_id`, tenant, group))
}

// deviceOwners returns devices directly linked to the computed attribute.
func (repo) deviceOwners(ctx context.Context, tx pgx.Tx, tenant, attribute uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT device_id FROM attribute_device_links WHERE tenant_id=$1 AND attribute_id=$2 ORDER BY device_id`, tenant, attribute))
}

// groupOwners returns groups directly linked to the computed attribute.
func (repo) groupOwners(ctx context.Context, tx pgx.Tx, tenant, attribute uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT group_id FROM attribute_group_links WHERE tenant_id=$1 AND attribute_id=$2 ORDER BY group_id`, tenant, attribute))
}

// assigned returns attributes linked to the device (level 0) and to each
// group of the ancestry chain (level i+1, nearest first).
func (repo) assigned(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID) ([]assignment, error) {
	if groups == nil {
		groups = []uuid.UUID{}
	}
	rows, err := tx.Query(ctx, `
		SELECT 0 AS lvl, `+prefixed("a")+` FROM computed_attributes a
		  JOIN attribute_device_links l ON l.tenant_id=a.tenant_id AND l.attribute_id=a.id
		  WHERE a.tenant_id=$1 AND l.device_id=$2
		UNION ALL
		SELECT g.ord::int AS lvl, `+prefixed("a")+` FROM computed_attributes a
		  JOIN attribute_group_links l ON l.tenant_id=a.tenant_id AND l.attribute_id=a.id
		  JOIN unnest($3::uuid[]) WITH ORDINALITY AS g(id, ord) ON g.id = l.group_id
		  WHERE a.tenant_id=$1`, tenant, device, groups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []assignment
	for rows.Next() {
		var a Attribute
		var lvl int
		if err := rows.Scan(&lvl, &a.ID, &a.LegacyID, &a.TenantID, &a.Description, &a.Attribute, &a.Expression, &a.Type,
			&a.Priority, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, assignment{Attr: &a, Level: lvl})
	}
	return out, rows.Err()
}

func prefixed(alias string) string {
	return alias + `.id, ` + alias + `.legacy_id, ` + alias + `.tenant_id, ` + alias + `.description, ` + alias + `.attribute, ` +
		alias + `.expression, ` + alias + `.type, ` + alias + `.priority, ` + alias + `.created_at, ` + alias + `.updated_at`
}
