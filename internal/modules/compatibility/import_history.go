package compatibility

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
)

// History import (ADR-013): positions and events are written directly into
// the positions/events tables with the migration (owner) credentials, in
// tenant-scoped transactions of --batch-size rows, each committing its
// checkpoint atomically. Rationale: the ingest contract would re-run
// filters/retention (dropping history), re-detect events (duplicating the
// imported ones) and fire notifications for historical data.

type checkpoint struct {
	last, imported, skipped int64
	done                    bool
}

func (imp *importer) loadCheckpoint(ctx context.Context, stream string) (checkpoint, error) {
	var cp checkpoint
	err := imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT last_source_id, rows_imported, rows_skipped, done FROM import_checkpoints
			WHERE tenant_id=$1 AND batch_id=$2 AND stream=$3`, imp.tenant, imp.batch, stream).Scan(&cp.last, &cp.imported, &cp.skipped, &cp.done)
	})
	if database.IsNoRows(err) {
		return checkpoint{}, nil
	}
	return cp, err
}

func saveCheckpoint(ctx context.Context, tx pgx.Tx, tenant, batch uuid.UUID, stream string, cp checkpoint) error {
	_, err := tx.Exec(ctx, `INSERT INTO import_checkpoints (tenant_id, batch_id, stream, last_source_id, rows_imported, rows_skipped, done, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (tenant_id, batch_id, stream) DO UPDATE SET last_source_id=EXCLUDED.last_source_id,
		rows_imported=EXCLUDED.rows_imported, rows_skipped=EXCLUDED.rows_skipped, done=EXCLUDED.done, updated_at=now()`,
		tenant, batch, stream, cp.last, cp.imported, cp.skipped, cp.done)
	return err
}

func (imp *importer) importHistory(ctx context.Context) error {
	if err := imp.importPositions(ctx); err != nil {
		return err
	}
	if err := imp.importEvents(ctx); err != nil {
		return err
	}
	return imp.updateLatest(ctx)
}

var positionCols = []string{"tenant_id", "id", "device_id", "protocol", "server_time", "device_time", "fix_time", "valid",
	"outdated", "latitude", "longitude", "altitude", "speed", "course", "accuracy", "address", "network", "attributes",
	"distance", "total_distance", "geofence_ids", "message_key"}

func (imp *importer) messageKey(src int64) string {
	return "imp:" + imp.batch.String() + ":" + strconv.FormatInt(src, 10)
}

// convertPosition maps one tc_positions row (knots → m/s, attributes
// distance/totalDistance → columns, geofence ids → UUIDs, UTC times).
func (imp *importer) convertPosition(r SrcRow, dev uuid.UUID) ([]any, error) {
	lat, lon := r.f64("latitude"), r.f64("longitude")
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return nil, fmt.Errorf("coordinates out of range (%v, %v)", lat, lon)
	}
	fix, dt, st := r.tm("fixtime"), r.tm("devicetime"), r.tm("servertime")
	if fix == nil {
		return nil, fmt.Errorf("missing fixTime")
	}
	if dt == nil {
		dt = fix
	}
	if st == nil {
		st = fix
	}
	speed := Mps(r.f64("speed"))
	if speed < 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		speed = 0
	}
	course := math.Mod(r.f64("course"), 360)
	if course < 0 {
		course += 360
	}
	if math.IsNaN(course) {
		course = 0
	}
	acc := r.f64("accuracy")
	if acc < 0 || math.IsNaN(acc) {
		acc = 0
	}
	attrs := map[string]any{}
	for k, v := range r.Attrs {
		attrs[k] = v
	}
	dist := numOr(attrs["distance"], 0)
	total := numOr(attrs["totalDistance"], 0)
	delete(attrs, "distance")
	delete(attrs, "totalDistance")
	var network any
	if s := strings.TrimSpace(r.str("network")); s != "" && s != "null" {
		var nw map[string]any
		if err := json.Unmarshal([]byte(s), &nw); err == nil && len(nw) > 0 {
			network = nw
		}
	}
	var geofences []uuid.UUID
	if s := strings.Trim(strings.TrimSpace(r.str("geofenceids")), "[]"); s != "" {
		for _, p := range strings.Split(s, ",") {
			if g, ok := imp.maps["geofence"][int64Of(strings.TrimSpace(p))]; ok {
				geofences = append(geofences, g)
			}
		}
	}
	var address any
	if a := r.str("address"); a != "" {
		address = a
	}
	var gf any
	if len(geofences) > 0 {
		gf = geofences
	}
	return []any{imp.tenant, r.ID, dev, r.str("protocol"), *st, *dt, *fix, r.boolean("valid"), false, lat, lon,
		r.f64("altitude"), speed, course, acc, address, network, attrs, dist, total, gf, imp.messageKey(r.ID)}, nil
}

func (imp *importer) importPositions(ctx context.Context) error {
	hr := imp.rep.History["positions"]
	if hr == nil {
		hr = &EntityReport{}
		imp.rep.History["positions"] = hr
	}
	cp, err := imp.loadCheckpoint(ctx, "positions")
	if err != nil {
		return err
	}
	if cp.done {
		hr.Imported, hr.Skipped = cp.imported, cp.skipped
		return nil
	}
	months := map[string]bool{}
	var cutoff time.Time
	if imp.deps.RetentionDays > 0 {
		cutoff = imp.deps.Now().AddDate(0, 0, -imp.deps.RetentionDays)
	}
	expired := int64(0)
	defer func() {
		if expired > 0 {
			imp.rep.issue("position", 0, "warning", "%d positions older than tracking.retentionDays=%d skipped (the retention job would purge them)",
				expired, imp.deps.RetentionDays)
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows, err := imp.src.ReadAfter(ctx, "position", cp.last, imp.opt.BatchSize)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		var recs [][]any
		var srcIDs []int64
		skipped := int64(0)
		for _, r := range rows {
			dev, ok := imp.maps["device"][r.i64("deviceid")]
			if !ok {
				skipped++
				continue
			}
			rec, err := imp.convertPosition(r, dev)
			if err != nil {
				skipped++
				imp.rep.issue("position", r.ID, "warning", "skipped: %v", err)
				continue
			}
			if !cutoff.IsZero() && rec[6].(time.Time).Before(cutoff) {
				skipped++
				expired++
				continue
			}
			recs = append(recs, rec)
			srcIDs = append(srcIDs, r.ID)
		}
		last := rows[len(rows)-1].ID
		err = imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			// partitions for every month touched
			for _, rec := range recs {
				fix := rec[6].(time.Time)
				key := fix.Format("200601")
				if !months[key] {
					if _, err := tx.Exec(ctx, `SELECT ensure_positions_partition($1)`, fix); err != nil {
						return err
					}
					months[key] = true
				}
			}
			// id preservation: remap ids already used in the target
			taken := map[int64]bool{}
			if imp.opt.LegacyIDs == "preserve" && len(srcIDs) > 0 {
				rws, err := tx.Query(ctx, `SELECT id FROM positions WHERE id = ANY($1)`, srcIDs)
				if err != nil {
					return err
				}
				for rws.Next() {
					var id int64
					if err := rws.Scan(&id); err != nil {
						rws.Close()
						return err
					}
					taken[id] = true
				}
				rws.Close()
			}
			for i, rec := range recs {
				src := srcIDs[i]
				if imp.opt.LegacyIDs == "preserve" && !taken[src] {
					continue
				}
				var nid int64
				if err := tx.QueryRow(ctx, `SELECT nextval('positions_id_seq')`).Scan(&nid); err != nil {
					return err
				}
				rec[1] = nid
				if _, err := tx.Exec(ctx, `INSERT INTO import_id_map (tenant_id, batch_id, entity, source_id, target_num)
					VALUES ($1,$2,'position',$3,$4) ON CONFLICT DO NOTHING`, imp.tenant, imp.batch, src, nid); err != nil {
					return err
				}
			}
			if len(recs) > 0 {
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{"positions"}, positionCols, pgx.CopyFromRows(recs)); err != nil {
					return fmt.Errorf("copy positions: %w", err)
				}
			}
			next := checkpoint{last: last, imported: cp.imported + int64(len(recs)), skipped: cp.skipped + skipped}
			return saveCheckpoint(ctx, tx, imp.tenant, imp.batch, "positions", next)
		})
		if err != nil {
			return fmt.Errorf("import positions after id %d: %w", cp.last, err)
		}
		cp = checkpoint{last: last, imported: cp.imported + int64(len(recs)), skipped: cp.skipped + skipped}
		imp.deps.Log.Info("import: positions", "lastSourceId", last, "imported", cp.imported, "skipped", cp.skipped)
	}
	cp.done = true
	if err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return saveCheckpoint(ctx, tx, imp.tenant, imp.batch, "positions", cp)
	}); err != nil {
		return err
	}
	hr.Imported, hr.Skipped = cp.imported, cp.skipped
	return nil
}

// positionTargets maps source position ids to target ids (identity unless remapped).
func (imp *importer) positionTargets(ctx context.Context, tx pgx.Tx, src []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	for _, s := range src {
		out[s] = s
	}
	if len(src) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT source_id, target_num FROM import_id_map WHERE tenant_id=$1 AND batch_id=$2
		AND entity='position' AND source_id = ANY($3)`, imp.tenant, imp.batch, src)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s, t int64
		if err := rows.Scan(&s, &t); err != nil {
			return nil, err
		}
		out[s] = t
	}
	return out, rows.Err()
}

func (imp *importer) importEvents(ctx context.Context) error {
	hr := imp.rep.History["events"]
	if hr == nil {
		hr = &EntityReport{}
		imp.rep.History["events"] = hr
	}
	cp, err := imp.loadCheckpoint(ctx, "events")
	if err != nil {
		return err
	}
	if cp.done {
		hr.Imported, hr.Skipped = cp.imported, cp.skipped
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows, err := imp.src.ReadAfter(ctx, "event", cp.last, imp.opt.BatchSize)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1].ID
		imported, skipped := int64(0), int64(0)
		err = imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			var posIDs, evIDs []int64
			for _, r := range rows {
				if p := r.i64("positionid"); p > 0 {
					posIDs = append(posIDs, p)
				}
				evIDs = append(evIDs, r.ID)
			}
			pmap, err := imp.positionTargets(ctx, tx, posIDs)
			if err != nil {
				return err
			}
			taken := map[int64]bool{}
			if imp.opt.LegacyIDs == "preserve" {
				rws, err := tx.Query(ctx, `SELECT legacy_id FROM events WHERE legacy_id = ANY($1)`, evIDs)
				if err != nil {
					return err
				}
				for rws.Next() {
					var id int64
					if err := rws.Scan(&id); err != nil {
						rws.Close()
						return err
					}
					taken[id] = true
				}
				rws.Close()
			}
			b := &pgx.Batch{}
			for _, r := range rows {
				dev, ok := imp.maps["device"][r.i64("deviceid")]
				if !ok {
					skipped++
					continue
				}
				fix := r.tm("eventtime")
				if fix == nil || strings.TrimSpace(r.str("type")) == "" {
					skipped++
					imp.rep.issue("event", r.ID, "warning", "skipped: missing type or eventTime")
					continue
				}
				var pos, geo, mnt any
				if p := r.i64("positionid"); p > 0 {
					pos = pmap[p]
				}
				if g, ok := imp.maps["geofence"][r.i64("geofenceid")]; ok {
					geo = g
				}
				if m, ok := imp.maps["maintenance"][r.i64("maintenanceid")]; ok {
					mnt = m
				}
				key := "import:" + imp.batch.String() + ":" + strconv.FormatInt(r.ID, 10)
				id := eventbus.KeyID("event:" + imp.tenant.String() + ":" + key)
				attrs := r.Attrs
				if attrs == nil {
					attrs = map[string]any{}
				}
				if imp.opt.LegacyIDs == "preserve" && !taken[r.ID] {
					b.Queue(`INSERT INTO events (tenant_id, id, legacy_id, device_id, type, event_time, position_id, geofence_id,
						maintenance_id, dedupe_key, attributes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING`,
						imp.tenant, id, r.ID, dev, r.str("type"), *fix, pos, geo, mnt, key, attrs)
				} else {
					b.Queue(`INSERT INTO events (tenant_id, id, device_id, type, event_time, position_id, geofence_id,
						maintenance_id, dedupe_key, attributes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`,
						imp.tenant, id, dev, r.str("type"), *fix, pos, geo, mnt, key, attrs)
				}
				imported++
			}
			if b.Len() > 0 {
				if err := tx.SendBatch(ctx, b).Close(); err != nil {
					return fmt.Errorf("insert events: %w", err)
				}
			}
			next := checkpoint{last: last, imported: cp.imported + imported, skipped: cp.skipped + skipped}
			return saveCheckpoint(ctx, tx, imp.tenant, imp.batch, "events", next)
		})
		if err != nil {
			return fmt.Errorf("import events after id %d: %w", cp.last, err)
		}
		cp = checkpoint{last: last, imported: cp.imported + imported, skipped: cp.skipped + skipped}
	}
	cp.done = true
	if err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return saveCheckpoint(ctx, tx, imp.tenant, imp.batch, "events", cp)
	}); err != nil {
		return err
	}
	hr.Imported, hr.Skipped = cp.imported, cp.skipped
	return nil
}

// updateLatest restores the live state (latest_positions) of imported
// devices from their newest imported position; it never rewinds newer live
// data (same fix_time guard as the positions module).
func (imp *importer) updateLatest(ctx context.Context) error {
	for _, dev := range imp.maps["device"] {
		err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			var p contracts.Position
			var addr *string
			var network, attrs []byte
			var geos []uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id, protocol, server_time, device_time, fix_time, valid, outdated, latitude, longitude,
				altitude, speed, course, accuracy, address, network, attributes, distance, total_distance, geofence_ids
				FROM positions WHERE tenant_id=$1 AND device_id=$2 ORDER BY fix_time DESC, id DESC LIMIT 1`, imp.tenant, dev).
				Scan(&p.ID, &p.Protocol, &p.ServerTime, &p.DeviceTime, &p.FixTime, &p.Valid, &p.Outdated, &p.Latitude, &p.Longitude,
					&p.Altitude, &p.Speed, &p.Course, &p.Accuracy, &addr, &network, &attrs, &p.Distance, &p.TotalDistance, &geos)
			if database.IsNoRows(err) {
				return nil
			}
			if err != nil {
				return err
			}
			p.TenantID, p.DeviceID, p.Address, p.GeofenceIDs = imp.tenant, dev, addr, geos
			p.Attributes = map[string]any{}
			_ = json.Unmarshal(attrs, &p.Attributes)
			if len(network) > 0 && string(network) != "null" {
				_ = json.Unmarshal(network, &p.Network)
			}
			payload, err := json.Marshal(p)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO latest_positions (tenant_id, device_id, position_id, fix_time, server_time, payload, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6, now())
				ON CONFLICT (tenant_id, device_id) DO UPDATE SET position_id=EXCLUDED.position_id, fix_time=EXCLUDED.fix_time,
				server_time=EXCLUDED.server_time, payload=EXCLUDED.payload, updated_at=now()
				WHERE latest_positions.fix_time <= EXCLUDED.fix_time`, imp.tenant, dev, p.ID, p.FixTime, p.ServerTime, payload)
			return err
		})
		if err != nil {
			return fmt.Errorf("restore latest position: %w", err)
		}
	}
	return nil
}
