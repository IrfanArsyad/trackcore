package compatibility

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"

	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// reconcile compares source and target: entity counts, references (device
// groups/calendars, geofence calendars, notification calendars/commands),
// permission links (native permissions API), per-device position and event
// counts, and a sample of converted positions (time, coordinates, knots →
// m/s, course, altitude) read back through the native API.
func (imp *importer) reconcile(ctx context.Context) error {
	add := func(name string, ok bool, format string, args ...any) {
		imp.rep.Reconcile = append(imp.rep.Reconcile, Check{Name: name, OK: ok, Detail: fmt.Sprintf(format, args...)})
	}
	// entity counts
	for _, e := range importOrder {
		src := int64(len(imp.rows[e]))
		got := int64(len(imp.maps[e]))
		skipped := imp.rep.ent(e).Skipped
		add("count:"+e, got+skipped == src && (skipped == 0 || got == src-skipped), "source %d, imported %d, skipped (reported) %d", src, got, skipped)
	}
	// device references via native API
	devices, err := imp.m.listAll(imp.ctx(ctx), nil, "/devices", nil)
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]obj{}
	for _, d := range devices {
		byID[uuidOf(d["id"])] = d
	}
	bad := 0
	for _, r := range imp.rows["device"] {
		id, ok := imp.maps["device"][r.ID]
		if !ok {
			continue
		}
		d := byID[id]
		wantG, wantC := imp.maps["group"][r.i64("groupid")], imp.maps["calendar"][r.i64("calendarid")]
		if uuidOf(d["groupId"]) != wantG || uuidOf(d["calendarId"]) != wantC || strOf(d["uniqueId"]) != r.str("uniqueid") {
			bad++
			imp.rep.issue("device", r.ID, "error", "reference mismatch after import (group/calendar/uniqueId)")
		}
	}
	add("references:device.group/calendar", bad == 0, "%d mismatching devices of %d", bad, len(imp.maps["device"]))
	groups, err := imp.m.listAll(imp.ctx(ctx), nil, "/groups", nil)
	if err != nil {
		return err
	}
	gby := map[uuid.UUID]obj{}
	for _, g := range groups {
		gby[uuidOf(g["id"])] = g
	}
	bad = 0
	for _, r := range imp.rows["group"] {
		id, ok := imp.maps["group"][r.ID]
		if !ok {
			continue
		}
		if uuidOf(gby[id]["parentId"]) != imp.maps["group"][r.i64("groupid")] {
			bad++
			imp.rep.issue("group", r.ID, "error", "parent group mismatch after import")
		}
	}
	add("references:group.parent", bad == 0, "%d mismatching groups of %d", bad, len(imp.maps["group"]))
	// permissions: every imported user link must be present natively
	expected := map[uuid.UUID]map[string]bool{}
	for _, lt := range LinkTables {
		if lt.Owner != "user" {
			continue
		}
		pairs, err := imp.src.ReadLinks(ctx, lt.Table, lt.OwnerCol, lt.PropCol)
		if err != nil {
			return err
		}
		for _, pr := range pairs {
			o, ok1 := imp.maps["user"][pr[0]]
			p, ok2 := imp.maps[lt.Prop][pr[1]]
			if !ok1 || !ok2 {
				continue
			}
			if expected[o] == nil {
				expected[o] = map[string]bool{}
			}
			expected[o][string(entityKinds[lt.Prop])+":"+p.String()] = true
		}
	}
	missing, total := 0, 0
	for owner, want := range expected {
		items, err := imp.m.listAll(imp.ctx(ctx), nil, "/permissions", q("ownerType", "user", "ownerId", owner.String()))
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, it := range items {
			have[strOf(it["propertyType"])+":"+strOf(it["propertyId"])] = true
		}
		for k := range want {
			total++
			if !have[k] {
				missing++
			}
		}
	}
	add("permissions:user-links", missing == 0, "%d of %d expected user links missing", missing, total)
	if !imp.opt.History {
		return nil
	}
	// per-device history counts
	posMismatch, evMismatch := 0, 0
	for src, dev := range imp.maps["device"] {
		sp, err := imp.src.countDevice(ctx, "tc_positions", src)
		if err != nil {
			return err
		}
		se, err := imp.src.countDevice(ctx, "tc_events", src)
		if err != nil {
			return err
		}
		var tp, te int64
		err = imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM positions WHERE tenant_id=$1 AND device_id=$2 AND message_key LIKE $3`,
				imp.tenant, dev, "imp:"+imp.batch.String()+":%").Scan(&tp); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT count(*) FROM events WHERE tenant_id=$1 AND device_id=$2 AND dedupe_key LIKE $3`,
				imp.tenant, dev, "import:"+imp.batch.String()+":%").Scan(&te)
		})
		if err != nil {
			return err
		}
		if sp != tp {
			posMismatch++
			imp.rep.issue("position", src, "warning", "device %d: %d source positions, %d imported", src, sp, tp)
		}
		if se != te {
			evMismatch++
			imp.rep.issue("event", src, "warning", "device %d: %d source events, %d imported", src, se, te)
		}
	}
	add("history:positions-per-device", posMismatch == 0, "%d devices with differing position counts", posMismatch)
	add("history:events-per-device", evMismatch == 0, "%d devices with differing event counts", evMismatch)
	// sampled conversion validation through the native positions API
	checked, wrong, err := imp.samplePositions(ctx)
	if err != nil {
		return err
	}
	add("conversion:position-sample", wrong == 0, "%d sampled positions, %d mismatches (time, lat/lon, speed knots→m/s, course, altitude)", checked, wrong)
	return nil
}

func (imp *importer) samplePositions(ctx context.Context) (checked, wrong int, err error) {
	n := imp.opt.SampleSize
	var rows []SrcRow
	step := int64(1)
	if total := imp.rep.History["positions"]; total != nil && total.Source > int64(n) && n > 0 {
		step = total.Source / int64(n)
	}
	last := int64(0)
	for len(rows) < n {
		batch, err := imp.src.ReadAfter(ctx, "position", last, 1)
		if err != nil {
			return 0, 0, err
		}
		if len(batch) == 0 {
			break
		}
		rows = append(rows, batch[0])
		last = batch[0].ID + step - 1
	}
	var srcIDs []int64
	for _, r := range rows {
		srcIDs = append(srcIDs, r.ID)
	}
	var targets map[int64]int64
	if err := imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		var err error
		targets, err = imp.positionTargets(ctx, tx, srcIDs)
		return err
	}); err != nil {
		return 0, 0, err
	}
	for _, r := range rows {
		if _, ok := imp.maps["device"][r.i64("deviceid")]; !ok {
			continue
		}
		fix := r.tm("fixtime")
		if fix == nil {
			continue
		}
		var p obj
		_, err := imp.native(ctx, http.MethodGet, fmt.Sprintf("/positions/%d", targets[r.ID]), q("fixTime", fix.Format(time.RFC3339Nano)), nil, &p)
		checked++
		if err != nil {
			wrong++
			imp.rep.issue("position", r.ID, "error", "sample not readable natively: %v", err)
			continue
		}
		pf, _ := httpx.ParseTime(strOf(p["fixTime"]))
		var diffs []string
		if !pf.Equal(fix.Truncate(time.Microsecond)) {
			diffs = append(diffs, "fixTime")
		}
		if numOr(p["latitude"], 0) != r.f64("latitude") || numOr(p["longitude"], 0) != r.f64("longitude") {
			diffs = append(diffs, "lat/lon")
		}
		if !approxEqual(Knots(numOr(p["speed"], 0)), math.Max(r.f64("speed"), 0)) {
			diffs = append(diffs, "speed")
		}
		if !approxEqual(numOr(p["altitude"], 0), r.f64("altitude")) {
			diffs = append(diffs, "altitude")
		}
		c := math.Mod(r.f64("course"), 360)
		if c < 0 {
			c += 360
		}
		if !approxEqual(numOr(p["course"], 0), c) {
			diffs = append(diffs, "course")
		}
		if len(diffs) > 0 {
			wrong++
			imp.rep.issue("position", r.ID, "error", "conversion mismatch: %s", strings.Join(diffs, ","))
		}
	}
	return checked, wrong, nil
}

func approxEqual(a, b float64) bool {
	d := math.Abs(a - b)
	return d <= 1e-6 || d <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

// ---------------------------------------------------------------- rollback

// rollbackOrder deletes dependants first; devices cascade their positions,
// events, links and live state.
var rollbackOrder = []string{"notification", "command", "maintenance", "driver", "attribute", "order", "geofence",
	"device", "calendar", "group", "user"}

func (imp *importer) rollback(ctx context.Context) error {
	if err := imp.resolveTenant(ctx, false); err != nil {
		return err
	}
	if imp.tenant == uuid.Nil {
		return fmt.Errorf("import: tenant not found")
	}
	if err := imp.loadBatch(ctx); err != nil {
		return err
	}
	imp.rep.Rollback = map[string]int64{}
	// A tenant created by this batch is removed as a whole (cascades every
	// imported object, history, link and the batch bookkeeping itself).
	var created bool
	if err := imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce((report->'target'->>'tenantCreated')::boolean, false) FROM import_batches
			WHERE tenant_id=$1 AND id=$2`, imp.tenant, imp.batch).Scan(&created)
	}); err != nil {
		return err
	}
	if created {
		counts := map[string]int64{}
		for e, m := range imp.maps {
			counts[e] = int64(len(m))
		}
		sa := &auth.Principal{Role: auth.RoleAdmin, ServerAdmin: true, Method: auth.MethodSystem, Name: "traccar-import", DeviceLimit: -1, UserLimit: -1}
		sctx := withCredential(auth.WithPrincipal(ctx, sa), credential{})
		if _, err := imp.m.jsonCall(sctx, nil, http.MethodDelete, "/tenants/"+imp.tenant.String(), nil, nil, nil); err != nil {
			return fmt.Errorf("import: rollback: delete tenant created by the batch: %w", err)
		}
		imp.rep.Rollback = counts
		imp.rep.Rollback["tenant"] = 1
		imp.rep.Target["batchStatus"] = "rolled_back (tenant deleted)"
		return nil
	}
	type item struct {
		entity string
		src    int64
		id     uuid.UUID
		ord    int64
	}
	var items []item
	err := imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT entity, source_id, target_id, ordinal FROM import_id_map
			WHERE tenant_id=$1 AND batch_id=$2 AND target_id IS NOT NULL`, imp.tenant, imp.batch)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.entity, &it.src, &it.id, &it.ord); err != nil {
				return err
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	rank := map[string]int{}
	for i, e := range rollbackOrder {
		rank[e] = i
	}
	sort.SliceStable(items, func(i, j int) bool {
		if rank[items[i].entity] != rank[items[j].entity] {
			return rank[items[i].entity] < rank[items[j].entity]
		}
		return items[i].ord > items[j].ord // children before parents (groups)
	})
	var failures []string
	for _, it := range items {
		e := entityByName[it.entity]
		if e == nil {
			continue
		}
		_, err := imp.native(ctx, http.MethodDelete, e.native+"/"+it.id.String(), nil, nil, nil)
		var ne *nativeError
		if err != nil && !(asNative(err, &ne) && ne.Status == http.StatusNotFound) {
			failures = append(failures, fmt.Sprintf("%s %d: %v", it.entity, it.src, err))
			continue
		}
		imp.rep.Rollback[it.entity]++
		if err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM import_id_map WHERE tenant_id=$1 AND batch_id=$2 AND entity=$3 AND source_id=$4`,
				imp.tenant, imp.batch, it.entity, it.src)
			return err
		}); err != nil {
			return err
		}
	}
	// leftovers: history rows of devices deleted above are cascaded; remove
	// remaining position mappings and checkpoints.
	if err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM import_id_map WHERE tenant_id=$1 AND batch_id=$2 AND entity='position'`, imp.tenant, imp.batch); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM import_checkpoints WHERE tenant_id=$1 AND batch_id=$2`, imp.tenant, imp.batch)
		return err
	}); err != nil {
		return err
	}
	if len(failures) > 0 {
		for _, f := range failures {
			imp.rep.issue("rollback", 0, "error", "%s", f)
		}
		imp.setStatus(ctx, "failed", fmt.Errorf("rollback incomplete: %d objects", len(failures)))
		return fmt.Errorf("import: rollback incomplete (%d failures; rerun rollback)", len(failures))
	}
	imp.setStatus(ctx, "rolled_back", nil)
	return nil
}

func asNative(err error, target **nativeError) bool {
	ne, ok := err.(*nativeError) //nolint:errorlint // jsonCall returns *nativeError unwrapped
	if ok {
		*target = ne
	}
	return ok
}
