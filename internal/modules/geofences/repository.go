package geofences

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the module SQL. Every statement filters tenant_id explicitly in
// addition to RLS (defense in depth).
type repo struct{}

const geofenceCols = `id, legacy_id, tenant_id, name, description, type, ST_AsGeoJSON(geom, 9), area_wkt,
	radius, width, calendar_id, speed_limit, attributes, created_at, updated_at`

func scanGeofence(row pgx.Row) (*Geofence, error) {
	var g Geofence
	var geo string
	var attrs []byte
	if err := row.Scan(&g.ID, &g.LegacyID, &g.TenantID, &g.Name, &g.Description, &g.Type, &geo, &g.Area,
		&g.Radius, &g.Width, &g.CalendarID, &g.SpeedLimit, &attrs, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, err
	}
	g.Geometry = json.RawMessage(geo)
	g.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &g.Attributes)
	}
	g.CreatedAt, g.UpdatedAt = g.CreatedAt.UTC(), g.UpdatedAt.UTC()
	return &g, nil
}

func collect(rows pgx.Rows) ([]*Geofence, error) {
	defer rows.Close()
	var out []*Geofence
	for rows.Next() {
		g, err := scanGeofence(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// validity runs PostGIS ST_IsValid on the planar form of the geometry.
func (repo) validity(ctx context.Context, tx pgx.Tx, wkt string) (bool, string, error) {
	var ok bool
	var reason string
	err := tx.QueryRow(ctx, `SELECT ST_IsValid(g), ST_IsValidReason(g) FROM (SELECT ST_GeomFromText($1, 4326) AS g) s`, wkt).Scan(&ok, &reason)
	return ok, reason, err
}

func nullable(v float64) *float64 {
	if v == 0 {
		return nil
	}
	return &v
}

func (repo) insert(ctx context.Context, tx pgx.Tx, g *Geofence, s Shape) (*Geofence, error) {
	attrs, _ := json.Marshal(g.Attributes)
	return scanGeofence(tx.QueryRow(ctx, `INSERT INTO geofences (tenant_id, name, description, type, geom, area_wkt,
		radius, width, buffer_m, calendar_id, speed_limit, attributes)
		VALUES ($1,$2,$3,$4, ST_GeogFromText('SRID=4326;' || $5), $6, $7, $8, $9, $10, $11, $12)
		RETURNING `+geofenceCols,
		g.TenantID, g.Name, g.Description, s.Kind, s.PostGISWKT(), s.FormatUpstreamWKT(), nullable(s.Radius),
		nullable(s.Width), s.BufferMeters(), g.CalendarID, g.SpeedLimit, attrs))
}

func (repo) update(ctx context.Context, tx pgx.Tx, g *Geofence, s Shape) (*Geofence, error) {
	attrs, _ := json.Marshal(g.Attributes)
	return scanGeofence(tx.QueryRow(ctx, `UPDATE geofences SET name=$3, description=$4, type=$5,
		geom=ST_GeogFromText('SRID=4326;' || $6), area_wkt=$7, radius=$8, width=$9, buffer_m=$10,
		calendar_id=$11, speed_limit=$12, attributes=$13, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+geofenceCols,
		g.TenantID, g.ID, g.Name, g.Description, s.Kind, s.PostGISWKT(), s.FormatUpstreamWKT(), nullable(s.Radius),
		nullable(s.Width), s.BufferMeters(), g.CalendarID, g.SpeedLimit, attrs))
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, forUpdate bool) (*Geofence, error) {
	q := `SELECT ` + geofenceCols + ` FROM geofences WHERE tenant_id=$1 AND id=$2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	return scanGeofence(tx.QueryRow(ctx, q, tenant, id))
}

func (repo) getMany(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]*Geofence, error) {
	rows, err := tx.Query(ctx, `SELECT `+geofenceCols+` FROM geofences WHERE tenant_id=$1 AND id = ANY($2) ORDER BY name, id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM geofences WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected(), err
}

// assignedClause selects geofences linked to device $2 directly or to any
// group in $3 (the device's group and its ancestors).
const assignedClause = `(g.id IN (SELECT geofence_id FROM geofence_device_links WHERE tenant_id=$1 AND device_id=$2)
	OR g.id IN (SELECT geofence_id FROM geofence_group_links WHERE tenant_id=$1 AND group_id = ANY($3)))`

// list returns a page; visible == nil means unrestricted.
func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f ListFilter, device *uuid.UUID, groups []uuid.UUID) ([]*Geofence, error) {
	args := []any{tenant}
	where := []string{"g.tenant_id=$1"}
	if device != nil {
		if groups == nil {
			groups = []uuid.UUID{}
		}
		args = append(args, *device, groups)
		where = append(where, assignedClause)
	}
	if visible != nil {
		args = append(args, visible)
		where = append(where, "g.id = ANY($"+strconv.Itoa(len(args))+")")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+strings.ToLower(escapeLike(q))+"%")
		where = append(where, "lower(g.name) LIKE $"+strconv.Itoa(len(args)))
	}
	args = append(args, f.Page.Limit+1, f.Page.Offset)
	sql := `SELECT ` + geofenceCols + ` FROM geofences g WHERE ` +
		strings.Join(where, " AND ") + ` ORDER BY g.name, g.id LIMIT $` + strconv.Itoa(len(args)-1) + ` OFFSET $` + strconv.Itoa(len(args))
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// assignedIDs returns assigned geofence ids for a device.
func (repo) assignedIDs(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT g.id FROM geofences g WHERE g.tenant_id=$1 AND `+assignedClause+` ORDER BY g.id`, tenant, device, groups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

type containRow struct {
	ID         uuid.UUID
	CalendarID *uuid.UUID
}

// containing returns assigned geofences whose area covers the point.
func (repo) containing(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID, lat, lon float64) ([]containRow, error) {
	rows, err := tx.Query(ctx, `SELECT g.id, g.calendar_id FROM geofences g
		WHERE g.tenant_id=$1 AND `+assignedClause+`
		  AND ST_DWithin(g.geom, ST_SetSRID(ST_MakePoint($5, $4), 4326)::geography, g.buffer_m)
		ORDER BY g.id`, tenant, device, groups, lat, lon)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []containRow
	for rows.Next() {
		var r containRow
		if err := rows.Scan(&r.ID, &r.CalendarID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// covering returns, among ids, the geofences whose area covers the point
// (exact containment, shape buffer, no hysteresis) with their attributes
// (floor/ceiling are applied by the caller like upstream containsPosition).
func (repo) covering(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID, lat, lon float64) ([]uuid.UUID, []map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT g.id, g.attributes FROM geofences g
		WHERE g.tenant_id=$1 AND g.id = ANY($2)
		  AND ST_DWithin(g.geom, ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, g.buffer_m)
		ORDER BY g.id`, tenant, ids, lat, lon)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	var attrs []map[string]any
	for rows.Next() {
		var id uuid.UUID
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, nil, err
		}
		a := map[string]any{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &a)
		}
		out = append(out, id)
		attrs = append(attrs, a)
	}
	return out, attrs, rows.Err()
}

// ---------------------------------------------------------------- links

func (repo) linkDevice(ctx context.Context, tx pgx.Tx, tenant, device, geofence uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO geofence_device_links (tenant_id, device_id, geofence_id) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, tenant, device, geofence)
	return err
}

func (repo) unlinkDevice(ctx context.Context, tx pgx.Tx, tenant, device, geofence uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM geofence_device_links WHERE tenant_id=$1 AND device_id=$2 AND geofence_id=$3`, tenant, device, geofence)
	return err
}

func (repo) listDevice(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT geofence_id FROM geofence_device_links WHERE tenant_id=$1 AND device_id=$2 ORDER BY geofence_id`, tenant, device)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (repo) linkGroup(ctx context.Context, tx pgx.Tx, tenant, group, geofence uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO geofence_group_links (tenant_id, group_id, geofence_id) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, tenant, group, geofence)
	return err
}

func (repo) unlinkGroup(ctx context.Context, tx pgx.Tx, tenant, group, geofence uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM geofence_group_links WHERE tenant_id=$1 AND group_id=$2 AND geofence_id=$3`, tenant, group, geofence)
	return err
}

func (repo) listGroup(ctx context.Context, tx pgx.Tx, tenant, group uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT geofence_id FROM geofence_group_links WHERE tenant_id=$1 AND group_id=$2 ORDER BY geofence_id`, tenant, group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// deviceOwners returns devices directly linked to the geofence.
func (repo) deviceOwners(ctx context.Context, tx pgx.Tx, tenant, geofence uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT device_id FROM geofence_device_links WHERE tenant_id=$1 AND geofence_id=$2 ORDER BY device_id`, tenant, geofence)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// groupOwners returns groups directly linked to the geofence.
func (repo) groupOwners(ctx context.Context, tx pgx.Tx, tenant, geofence uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT group_id FROM geofence_group_links WHERE tenant_id=$1 AND geofence_id=$2 ORDER BY group_id`, tenant, geofence)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ---------------------------------------------------------------- consumer state

// lockDevice serializes processing per device inside the transaction and
// returns the processing cursor (ok=false when none).
func (repo) cursor(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID) (c cursorRow, ok bool, err error) {
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('trackcore.geofences.' || $1::text, 0))`, device); err != nil {
		return
	}
	err = tx.QueryRow(ctx, `SELECT last_fix_time, last_position_id, last_latitude, last_longitude, last_altitude
		FROM geofence_device_cursor WHERE tenant_id=$1 AND device_id=$2`, tenant, device).
		Scan(&c.Fix, &c.ID, &c.Lat, &c.Lon, &c.Alt)
	if err == pgx.ErrNoRows {
		return c, false, nil
	}
	return c, err == nil, err
}

// cursorRow is the per-device processing cursor with the last processed point.
type cursorRow struct {
	Fix           time.Time
	ID            int64
	Lat, Lon, Alt *float64
}

func (repo) setCursor(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, fix time.Time, id int64, lat, lon, alt float64) error {
	_, err := tx.Exec(ctx, `INSERT INTO geofence_device_cursor (tenant_id, device_id, last_fix_time, last_position_id,
		last_latitude, last_longitude, last_altitude)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id, device_id) DO UPDATE
		SET last_fix_time=EXCLUDED.last_fix_time, last_position_id=EXCLUDED.last_position_id,
		    last_latitude=EXCLUDED.last_latitude, last_longitude=EXCLUDED.last_longitude,
		    last_altitude=EXCLUDED.last_altitude, updated_at=now()`, tenant, device, fix, id, lat, lon, alt)
	return err
}

// crossRow is an assigned geofence intersected by the segment between two
// consecutive positions.
type crossRow struct {
	ID         uuid.UUID
	Name       string
	CalendarID *uuid.UUID
	Attributes map[string]any
}

// crossed returns assigned geofences whose shape intersects the geodesic
// segment prev→cur, restricted to geofences with segment crossing enabled
// (globally via $8 or per geofence attribute segmentCrossing=true).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.geofence.GeofenceGeometry#intersectsSegment
// (+ GeofenceCircle/GeofencePolygon/GeofencePolyline#intersectsSegmentInternal)
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562:
//
//	circle   → distanceToLine(center, segment) <= radius   ≙ ST_DWithin(center, segment, radius)
//	polygon  → segment intersects an edge or starts inside ≙ ST_Intersects(polygon, segment)
//	polyline → segment intersects the line itself (not the polylineDistance buffer)
//	           ≙ ST_Intersects(line, segment); corridors follow the polyline rule.
//
// Geography predicates use geodesic edges instead of upstream planar lat/lon math.
func (repo) crossed(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID,
	prevLat, prevLon, lat, lon float64, global bool) ([]crossRow, error) {
	rows, err := tx.Query(ctx, `WITH seg AS (
			SELECT ST_SetSRID(ST_MakeLine(ST_MakePoint($5, $4), ST_MakePoint($7, $6)), 4326)::geography AS l)
		SELECT g.id, g.name, g.calendar_id, g.attributes
		FROM geofences g CROSS JOIN seg
		WHERE g.tenant_id=$1 AND `+assignedClause+`
		  AND ($8 OR lower(coalesce(g.attributes->>'segmentCrossing', '')) = 'true')
		  AND CASE g.type
		        WHEN 'circle' THEN ST_DWithin(g.geom, seg.l, g.buffer_m)
		        ELSE ST_Intersects(g.geom, seg.l)
		      END
		ORDER BY g.id`, tenant, device, groups, prevLat, prevLon, lat, lon, global)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []crossRow
	for rows.Next() {
		var r crossRow
		var attrs []byte
		if err := rows.Scan(&r.ID, &r.Name, &r.CalendarID, &attrs); err != nil {
			return nil, err
		}
		r.Attributes = map[string]any{}
		if len(attrs) > 0 {
			_ = json.Unmarshal(attrs, &r.Attributes)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// evaluate returns every geofence that is either assigned and near the point
// (within area + hysteresis) or currently holds an inside state for the
// device (possibly no longer assigned), with containment flags.
func (repo) evaluate(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID, lat, lon, hyst float64) ([]evalRow, error) {
	rows, err := tx.Query(ctx, `WITH pt AS (SELECT ST_SetSRID(ST_MakePoint($5, $4), 4326)::geography AS p),
		a AS (SELECT g.id FROM geofences g WHERE g.tenant_id=$1 AND `+assignedClause+`)
		SELECT g.id, g.name, g.calendar_id, g.attributes,
		       ST_DWithin(g.geom, pt.p, g.buffer_m) AS inside,
		       ST_DWithin(g.geom, pt.p, g.buffer_m + $6) AS within_hyst,
		       s.device_id IS NOT NULL, coalesce(s.inside, false), coalesce(s.entered_at, 'epoch'::timestamptz),
		       coalesce(s.enter_position_id, 0), coalesce(s.dwell_emitted, false),
		       g.id IN (SELECT id FROM a)
		FROM geofences g CROSS JOIN pt
		LEFT JOIN geofence_state s ON s.tenant_id = g.tenant_id AND s.geofence_id = g.id AND s.device_id = $2
		WHERE g.tenant_id=$1
		  AND ((g.id IN (SELECT id FROM a) AND ST_DWithin(g.geom, pt.p, g.buffer_m + $6)) OR s.device_id IS NOT NULL)
		ORDER BY g.id`, tenant, device, groups, lat, lon, hyst)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []evalRow
	for rows.Next() {
		var r evalRow
		var attrs []byte
		if err := rows.Scan(&r.ID, &r.Name, &r.CalendarID, &attrs, &r.Inside, &r.WithinHyst, &r.HasState, &r.StateInside,
			&r.EnteredAt, &r.EnterPosID, &r.DwellDone, &r.Assigned); err != nil {
			return nil, err
		}
		r.Attributes = map[string]any{}
		if len(attrs) > 0 {
			_ = json.Unmarshal(attrs, &r.Attributes)
		}
		r.EnteredAt = r.EnteredAt.UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

func (repo) enter(ctx context.Context, tx pgx.Tx, tenant, device, geofence uuid.UUID, fix time.Time, pid int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO geofence_state (tenant_id, device_id, geofence_id, inside, entered_at, enter_position_id,
		dwell_emitted, last_fix_time, last_position_id) VALUES ($1,$2,$3,true,$4,$5,false,$4,$5)
		ON CONFLICT (tenant_id, device_id, geofence_id) DO UPDATE SET inside=true, entered_at=EXCLUDED.entered_at,
		enter_position_id=EXCLUDED.enter_position_id, dwell_emitted=false, last_fix_time=EXCLUDED.last_fix_time,
		last_position_id=EXCLUDED.last_position_id, updated_at=now()`, tenant, device, geofence, fix, pid)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO geofence_visits (tenant_id, device_id, geofence_id, enter_time, enter_position_id)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT ON CONSTRAINT geofence_visits_enter DO NOTHING`, tenant, device, geofence, fix, pid)
	return err
}

func (repo) touch(ctx context.Context, tx pgx.Tx, tenant, device, geofence uuid.UUID, fix time.Time, pid int64, dwellDone bool) error {
	_, err := tx.Exec(ctx, `UPDATE geofence_state SET last_fix_time=$4, last_position_id=$5, dwell_emitted=$6, updated_at=now()
		WHERE tenant_id=$1 AND device_id=$2 AND geofence_id=$3`, tenant, device, geofence, fix, pid, dwellDone)
	return err
}

func (repo) exit(ctx context.Context, tx pgx.Tx, tenant, device, geofence uuid.UUID, enterPID int64, fix time.Time, pid int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM geofence_state WHERE tenant_id=$1 AND device_id=$2 AND geofence_id=$3`, tenant, device, geofence); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE geofence_visits SET exit_time=$5, exit_position_id=$6,
		duration=greatest(0, extract(epoch FROM $5::timestamptz - enter_time))::bigint
		WHERE tenant_id=$1 AND device_id=$2 AND geofence_id=$3 AND enter_position_id=$4 AND exit_time IS NULL`,
		tenant, device, geofence, enterPID, fix, pid)
	return err
}

// ---------------------------------------------------------------- visits

func (repo) visits(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, f VisitFilter) ([]Visit, error) {
	args := []any{tenant, f.DeviceIDs, f.From, f.To}
	where := "v.tenant_id=$1 AND ($2::uuid[] IS NULL OR v.device_id = ANY($2)) AND v.enter_time < $4 AND (v.exit_time IS NULL OR v.exit_time >= $3)"
	if f.GeofenceIDs != nil {
		args = append(args, f.GeofenceIDs)
		where += " AND v.geofence_id = ANY($5)"
	}
	args = append(args, f.Limit, f.Offset)
	n := len(args)
	rows, err := tx.Query(ctx, `SELECT v.id, v.device_id, v.geofence_id, g.name, v.enter_time, v.exit_time,
		v.enter_position_id, v.exit_position_id, v.duration
		FROM geofence_visits v JOIN geofences g ON g.tenant_id = v.tenant_id AND g.id = v.geofence_id
		WHERE `+where+` ORDER BY v.enter_time, v.id LIMIT $`+strconv.Itoa(n-1)+` OFFSET $`+strconv.Itoa(n), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Visit
	for rows.Next() {
		var v Visit
		if err := rows.Scan(&v.ID, &v.DeviceID, &v.GeofenceID, &v.GeofenceName, &v.EnterTime, &v.ExitTime,
			&v.EnterPositionID, &v.ExitPositionID, &v.Duration); err != nil {
			return nil, err
		}
		v.EnterTime = v.EnterTime.UTC()
		if v.ExitTime != nil {
			t := v.ExitTime.UTC()
			v.ExitTime = &t
		}
		v.Open = v.ExitTime == nil
		out = append(out, v)
	}
	return out, rows.Err()
}
