# geofences — wiring (TC-10)

## Constructor
```go
geo := geofences.New(geofences.Deps{
    DB:         db,
    Access:     identity.Access(),          // auth.Access (ObjGeofence, ObjCalendar checks)
    Devices:    devicesSvc,                 // auth.DeviceAccess
    Directory:  devicesSvc.Directory(),     // contracts.DeviceDirectory (group ancestry, device existence)
    Calendars:  calendarsSvc,               // contracts.CalendarEvaluator (optional; nil = always active)
    Events:     eventsSvc,                  // contracts.EventEmitter (optional; nil = state/visits only)
    Outbox:     ob,                         // optional: Notify() after events were emitted
    Hysteresis: cfg.Events.GeofenceHysteresis,
    SegmentCrossing: cfg.Events.GeofenceSegmentCrossing, // events.geofenceSegmentCrossing (upstream event.geofence.segmentCrossing, default false)
    MaxRange:   cfg.Tracking.MaxQueryRange.Duration,
    Log:        log,
})
registry.MustRegister(geo)
```
`geo.Reader()` / `geo.Service` implement `contracts.GeofenceReader` (inject into events/reports).
`geo.Service.VisitsFor(ctx, tenant, VisitFilter)` and `AssignedTo(ctx, tenant, device)` are
tenant-scoped helpers for the reports module (no principal check). Events is constructed
before geofences (EventEmitter) but the events module depends on geofences (GeofenceReader):
construct the events service first, then geofences, then inject `geo.Reader()` into events
(setter or constructor order in cmd/trackcore).

## Manifest
ID `geofences`, deps `positions`, `devices`, optional (Required=false).

## Capabilities
* Routes (`/api/v1`): `GET/POST /geofences`, `GET/PUT/PATCH/DELETE /geofences/{id}`,
  `GET /geofences/visits?deviceId=&geofenceId=&from=&to=&limit=&cursor=`.
  `GET /geofences` also accepts `?q=` (name search) and `?deviceId=` (assigned to the device
  directly or via its group chain).
* Consumer `geofences.positions` on `position.created` (Concurrency 4, partition = device).
* Enricher (`Enrichers()`): `geofences.containment`, Order 350 (after drivers 300, before
  geolocation 400). Sets `Position.GeofenceIDs` before persistence (positions stores them in
  `geofence_ids`), porting upstream `GeofenceHandler` / `GeofenceUtil#getCurrentGeofences` /
  `Geofence#containsPosition`:
  * candidates = geofences linked to the device directly or through its group chain
    (group taken from the ingest `DeviceRef`, ancestry cached);
  * exact containment of the shape (`ST_DWithin(geom, point, buffer_m)`; no hysteresis) plus
    `floor`/`ceiling` altitude attributes (0 = unset);
  * **not calendar-aware** — verified in v6.17.0: `GeofenceUtil` never reads
    `Geofence.calendarId`; calendars only gate events in `GeofenceEventHandler` (here: the
    consumer). Calendar filtering in the enricher would diverge from upstream;
  * runs for every position reaching the stage (upstream has no validity check there);
  * ids sorted by UUID; `nil` when none (upstream leaves the field null when empty).
  * Bounded: per-device assigned-id cache (30 s TTL, keyed by device and its current group,
    invalidated on link/unlink, geofence delete and `InvalidateGroups()`; a generation counter
    prevents caching a set read before a concurrent invalidation), one indexed query per
    position over the cached ids (skipped when the device has no assignments), 2 s timeout.
    Errors/timeouts are logged and leave the position unchanged — ingestion never fails.
    Geometry/attribute edits are evaluated live (the cache holds ids only).
  * Concurrency: cached slices are copied; safe for parallel ingest workers.
* Link handlers (`Links()`): `device->geofence`, `group->geofence` (idempotent Link/Unlink, List,
  `ListOwners` = devices/groups directly linked to a geofence, for the UI "assigned to" view;
  tenant scoped). FK violations (unknown/cross-tenant ids) map to 404.

## Concurrency (outbox runs distinct device partitions in parallel, default 8)
* Per-device order is guaranteed by the outbox partition (device id) plus a transaction-scoped
  advisory lock on the device cursor, so even an out-of-band `Process` call cannot interleave
  with the consumer for the same device. All state/visit rows are keyed by device, so
  different devices never touch the same rows.
* Shared in-memory state is only the group-ancestry cache (mutex-protected; callers get a
  copy of the cached slice, never the backing array). The calendar cache is per call.
  The EventEmitter is called with the consumer's own transaction (implementations must be
  goroutine-safe — the events module is stateless per call).
* Concurrent CRUD: a geofence deleted between containment evaluation and the state insert
  raises an FK violation on `geofence_id`; it is retried (next attempt no longer sees the
  geofence). Only FK violations on `device_id` (device deleted) are acknowledged and skipped.
  Link changes are read inside the consumer transaction (READ COMMITTED), so they apply from
  the next statement/position on; the 30 s group-ancestry cache only affects group moves.
* Covered by `TestConsumerConcurrentDevicesViaOutbox` (6 devices, Workers 8, duplicates, late
  positions, concurrent cache invalidation and link churn; run with `-race -count=3`).

## API contract
Body: `{name, description, type: circle|polygon|polyline|corridor, geometry: GeoJSON,
area: upstream WKT, radius, width, calendarId, speedLimit (m/s), attributes}`.
* Input: either `geometry` (RFC 7946 lon/lat: Point + `radius` for circle, Polygon with one
  closed exterior ring, LineString) or `area` (upstream `CIRCLE (lat lon, r)`,
  `POLYGON ((lat lon, ...))` — unclosed rings accepted, `LINESTRING (lat lon, ...)`).
  Output always carries both `geometry` and `area`.
* `polyline`: `width` = max distance from the line (upstream `polylineDistance`, default 25 m).
  `corridor`: `width` = total corridor width (containment = width/2 from the line).
* PUT/PATCH are partial; any of `geometry|area|type|radius|width` rebuilds and revalidates
  the shape (full geometry replace for map drawing/editing, TC-10-008). Redrawing a
  corridor line keeps `corridor`.
* Validation: coordinates in range, ≤ 10 000 vertices, polygon ≥ 3 distinct vertices,
  closed GeoJSON rings, no holes, radius 1..100 000 m, width 1..10 000 m, PostGIS
  `ST_IsValid` (self-intersections rejected with `ST_IsValidReason`), name ≤ 200,
  attributes ≤ 64 KiB, `attributes.dwellSeconds` numeric, `calendarId` must be visible
  to the caller (`Access.CanRead(ObjCalendar)`).
* Authorization: reads `Access.CanRead/Visible(ObjGeofence)`; writes `RequireWrite` +
  `CanWrite`; create `GrantOwner`; delete `RevokeObject`; audit `geofence.create|update|delete`.
  Visits: device ids checked with `DeviceAccess.CanReadDevice` + `Directory.Get` (404), geofence
  ids with `CanRead`; without filters the visible device/geofence sets are applied.

## Detection semantics (consumer)
* Assigned geofences = direct device links ∪ links of the device's group and every ancestor.
* Inside = `ST_DWithin(geom, point, buffer_m)` on geography; upstream `floor`/`ceiling`
  altitude attributes honoured. While inside, the device stays inside until it is more
  than `events.geofenceHysteresis` metres outside the area (hysteresis only delays exits).
* Entry → `geofenceEnter` (key `geofenceEnter:<device>:<geofence>:<positionId>`), exit →
  `geofenceExit` (attributes `enterTime`, `duration`), dwell (`attributes.dwellSeconds` > 0)
  → one `geofenceDwell` per visit (key `geofenceDwell:<device>:<geofence>:<enterPositionId>`).
  Events are emitted through `EventEmitter.Emit` inside the state transaction, only while
  the geofence calendar is active at fixTime; state and visits are always tracked.
  Unassigning a geofence while inside yields an exit on the next position.
* Segment crossing (`geofenceCrossed`, upstream `event.geofence.segmentCrossing`, default off):
  enabled globally with `events.geofenceSegmentCrossing` (wired into `Deps.SegmentCrossing`) or per geofence with attribute
  `segmentCrossing: true`. For each assigned geofence that is in neither the previous nor
  the new containment set, the geodesic segment previous→current position is tested:
  circle `ST_DWithin(center, segment, radius)` (upstream distanceToLine ≤ radius), polygon
  `ST_Intersects(polygon, segment)` (edge intersection or start inside), polyline **and
  corridor** `ST_Intersects(line, segment)` (the line itself, not the buffer, as upstream
  GeofencePolyline). Upstream floor/ceiling: skipped when both ends are below floor or above
  ceiling. Calendar-checked like enter/exit. Key `geofenceCrossed:<device>:<geofence>:<positionId>`,
  attribute `previousPositionId`. The previous point is the cursor's last processed valid
  position (invalid/outdated positions never become a segment end).
* Per-device cursor (fixTime, positionId, last lat/lon/alt): duplicates, replays and late positions
  (≤ cursor) are skipped — they never rewind containment state (docs/00). Invalid or
  outdated fixes are ignored. Positions for unknown/deleted devices are acknowledged.
* Emitter/calendar/DB errors roll back the transaction and are retried by the outbox;
  undecodable payloads and tenant mismatches are permanent (dead-letter).

## Tables (migrations/00800_geofences.sql)
`geofences` (geography + GIST, `area_wkt`, `buffer_m`, `legacy_id`), `geofence_device_links`,
`geofence_group_links`, `geofence_device_cursor`, `geofence_state`, `geofence_visits`
(unique per enter position). All tenant tables with RLS; FKs only to tenants/devices/
device_groups and own tables (cascade on geofence/device/group delete).

## Config keys
`events.geofenceHysteresis` (m), `tracking.maxQueryRange` (visits range bound),
`events.geofenceSegmentCrossing` (cmd/trackcore sets `Deps.SegmentCrossing` from it; default
false), geofence attributes `segmentCrossing`, `dwellSeconds`, `floor`, `ceiling`.

## OpenAPI routes to add (contracts/openapi.json, owner: geofences)
`GET/POST /api/v1/geofences`, `GET/PUT/PATCH/DELETE /api/v1/geofences/{id}`,
`GET /api/v1/geofences/visits`.

## Known gaps / deviations
* Containment uses spheroidal geography (great-circle edges) instead of upstream planar
  lat/lon math; results match upstream fixtures (tests) but can differ for very large polygons.
* Late positions are not evaluated (no retroactive visits/events); upstream behaves alike
  because it diffs against the latest position only.
* Segment crossing uses geodesic segments (PostGIS geography) instead of upstream planar
  lat/lon intersection; corridors use the polyline rule (line itself). Global switch
  `events.geofenceSegmentCrossing` → `Deps.SegmentCrossing` (default false, as upstream).
* Polygon holes / multi-geometries are rejected (no upstream WKT representation).
* Java `Double.toString` formatting is approximated by Go shortest formatting (identical for
  typical coordinates; last-digit differences possible for 17-digit inputs).
* Map drawing UI lives in `web/src/modules/geofences` (UI work package); the API supports
  full geometry replacement.
* Group ancestry is cached for 30 s (`Service.InvalidateGroups()` can be wired to `device.changed`).
* Containment enricher: link handlers run inside the permissions API transaction, so the
  assignment cache is invalidated just before that commit; an enrichment racing that window can
  cache the pre-change set for up to 30 s. `GeofenceIDs` ordering is by UUID (upstream: cache
  iteration order), and the field is reset to nil when empty (upstream leaves it as decoded).
* The enricher reflects *exact* containment; the consumer's inside/outside state (and events)
  applies `events.geofenceHysteresis` on exit, so near a boundary `geofenceIds` may already omit
  a geofence that the consumer still considers "inside" (same split as upstream, which has no
  hysteresis at all).
