# trips — wiring (TC-09)

## Constructor
```go
tripsMod := trips.New(trips.Deps{
    DB:        db,
    Devices:   devicesMod.Service,             // auth.DeviceAccess
    Directory: devicesMod.Service.Directory(), // optional: per-device overrides, tenant existence (404 cross-tenant)
    Positions: positionsMod.Reader,            // contracts.PositionReader (Range paging)
    Drivers:   driversMod.Reader,              // optional contracts.DriverReader (driverName in API output)
    Bus:       bus,                            // optional: trips.updated after commit
    Config:    cfg.Trips,
    // Segmentation algorithm: trips.newLogic (upstream report.trip.newLogic, default true = new logic);
    // legacy only when trips.newLogic: false.
    LegacyMotionLogic: !cfg.Trips.NewLogic,
    // New-logic server defaults trips.minDistance/minDuration/stopGap (upstream
    // report.trip.minDistance/minDuration/stopGap, config defaults 200 m / 180 s / 1 h);
    // zero falls back to the same upstream defaults.
    MinDistance: cfg.Trips.MinDistance, MinDuration: cfg.Trips.MinDuration.Duration, StopGap: cfg.Trips.StopGap.Duration,
    MaxRange:  cfg.Tracking.MaxQueryRange.Duration,
    PageSize:  1000,                           // positions per Range page (default 1000)
    Log:       log,
})
registry.MustRegister(tripsMod)
// tripsMod.Service implements contracts.TripReader → inject into reports, history, events.
```
Manifest: id `trips`, deps `positions`, optional (`Required: false`).

## Capabilities
* `Routes(chi.Router)` (authenticated `/api/v1`):
  * The ongoing (trailing, not yet closed) trip or stop is returned with `open: true` (contracts.Trip/Stop `Open`); materialized closed segments always have `open` omitted/false. The same holds for `contracts.TripReader` and the pure `Segment` output.
  * `GET /trips?deviceId=&from=&to=` — trips overlapping `[from,to)` incl. the ongoing trip; `deviceId` repeatable/comma separated (≤100); range ≤ `tracking.maxQueryRange`.
  * `GET /stops?deviceId=&from=&to=` — stops incl. idle flag/engine hours and the ongoing stop.
  * `GET /trips/summary?deviceId=&from=&to=` — per device: distance, averageSpeed, maxSpeed, engineHours, spentFuel, start/endOdometer, trips, stops, drivingDuration, stopDuration, idleDuration, version.
  * `POST /trips/recalculate {deviceId,from,to}` — tenant admin (`auth.RequireAdmin`), audited (`trips.recalculate`); recomputes `[from, to]` starting at the segment preceding `from`. New logic (default): after `to` the replay stops at the first closed segment whose recomputed checkpoint equals the stored one (same deterministic id) and keeps the stored rows from that checkpoint's anchor on plus the device state (exact: the stored output after that point was computed from the same state), so trips after the range are not rewritten. Legacy logic, or when the output never rejoins (e.g. after a threshold change), continues through the newest position to keep the output continuous. Returns `{deviceId,changed,version,from,to,trips,stops}` (`from`/`to` = the span actually recomputed).
  * Authorization: `auth.DeviceAccess.CanReadDevice` per device (404) + `DeviceDirectory.Get` tenant check (404 for cross-tenant admins).
* `Consumers()`: `trips.positions` on `position.created` (Concurrency 0 = `outbox.workers` partitions in parallel, partition = device id).
  * Concurrency model: the outbox preserves per-device order; distinct devices run in parallel.
    The Service holds no mutable shared state (no caches; config/attribute maps are read-only;
    Segmenter is per call). Each device's `trip_state` row is the lock (`INSERT … ON CONFLICT DO
    NOTHING` + `SELECT … FOR UPDATE`). Duplicates and in-order positions are O(1) under that lock.
    Rebuilds (first event, late data, `POST /trips/recalculate`) are optimistic: they snapshot the
    state, replay positions with **no lock or open transaction** (so parallel partitions cannot
    exhaust the pool while `PositionReader` needs its own connections), then re-lock and commit only
    if version and last processed key are unchanged; otherwise they re-plan (≤5 attempts, then a
    retryable error / 409 for recalculate). This is how recalculate and the consumer serialize on a device.
    Covered by `TestConsumerConcurrentDevicesViaOutbox` and `TestOptimisticRebuildDetectsStaleSnapshot`.
  * in-order position → O(1) streaming push; closed segments inserted, version +1, `trips.updated` published.
  * exact duplicate of newest → no-op; replayed older position → recompute yields identical output → no version bump, no publish.
  * late position → recompute up to the newest processed position (bounded `Range` pages) → diff by fingerprint → delete+insert, version +1.
    New logic: every closed row stores a **checkpoint** (full segmenter state right after its closing
    position: motion deque, streak, event position, running maxSpeed, pass starts) in its `boundary`
    document; the latest checkpoint strictly before the late fix time is restored and positions after it
    are replayed; rows from the checkpoint anchor (start of the following segment) on are recomputed.
    Exact by construction (`TestNewLogicCheckpointResume`, `TestConsumerLateDataUsesCheckpoint`); no
    usable checkpoint among the 32 latest-ending rows → full replay. Legacy logic: resume at the boundary
    preceding the containing segment (as before).
  * first event of a device → replays stored history up to and including that position. Replay
    upper bounds are `until` truncated to µs + 1 µs (PostgreSQL/pgx timestamptz precision; a +1 ns
    bound collapsed to `until` and dropped the position — TC-29-009 differential: trip started at P1
    instead of P0; regression `TestConsumerDifferentialScenarioStartsAtFirstPosition`).
  * undecodable/invalid payload → `outbox.Permanent`; reader/directory errors → retry; deleted device → ack.
* No jobs, links or enrichers.

## Segmentation (upstream 6.17.0 attribution)
* **New logic (default, upstream `report.trip.newLogic=true`)** — port of `NewMotionProcessor` +
  `ReportUtils.slowTripsAndStops` new-logic branch + `CacheManager.appendPosition`:
  * first position: motion streak = `ignition` (when `useIgnition` and reported) else `motion`
    attribute (else speed > `speedThreshold`, MotionHandler); the matching pass starts there.
  * `useIgnition` + ignition reported: deviceMoving/deviceStopped at the position where ignition changes.
  * stop-gap: gap > `stopGap` with `distance` (Position.Distance) ≥ `minDistance` and average speed >
    minDistance/minDuration → [stopped at previous, if moving], moving at previous, stopped at current
    (yields upstream's zero-length stop at the gap start when moving).
  * moving streak: stopped **at the current position** once every deque position is within
    `minDistance` and the oldest is ≥ `minDuration` old (trip end / stop start = detection position).
  * stopped streak: moving once ≥ `minDistance` from the last event position; the start is
    **backtracked** through the deque while legs are faster than minDistance/minDuration and after the
    last event (the first leg is never checked, so the start is at least the previous position).
  * trips = [moving event position, stopped event position], stops = [stopped, next moving]; trip
    maxSpeed = upstream event maxSpeed (running max since the previous event); trailing segment
    included (also when zero-length) with `open: true`. No minimalTrip*/minimalParking filtering.
  * deque = positions with fix ≥ last − minDuration plus one older; equal fix time replaces the tail.
* **Legacy logic (`LegacyMotionLogic: true`, upstream `report.trip.newLogic=false`)** — `MotionProcessor`
  driven by `minimalTripDuration/Distance`, `minimalParkingDuration`, `minimalNoDataDuration`; motion =
  `motion` attribute / speed (MotionHandler); ignition off only confirms a stop; after a no-data gap
  the current position is not evaluated (as upstream).
* Regression evidence (`upstream_test.go`): all 11 `NewMotionProcessorTest` cases and all 13 trip/stop
  cases of `ReportUtilsTest` (12 run upstream with a mocked Config, i.e. legacy logic; one with the new
  logic), plus `calculateDistance`/`calculateFuel` cases.
* Changing the algorithm for existing data requires `POST /trips/recalculate` (state layouts differ).

## Config keys
Server (`trips.*`): `minimalTripDuration`, `minimalTripDistance`, `minimalParkingDuration`, `minimalNoDataDuration` (legacy only), `speedThreshold` (m/s, motion fallback), `useIgnition`, `processInvalidPositions`; new-logic defaults via Deps (`MinDistance`, `MinDuration`, `StopGap`).
Per device/group/server-default effective attributes (override): `report.trip.minDistance` (m), `report.trip.minDuration` (s), `report.trip.stopGap` (s), `report.trip.useIgnition` (new logic); `report.trip.minimalTripDuration` (s), `report.trip.minimalTripDistance` (m), `report.trip.minimalParkingDuration` (s), `report.trip.minimalNoDataDuration` (s) (legacy); `report.ignoreOdometer`, `report.trip.speedThreshold` (m/s, TrackCore extension), `fuelCapacity` (litres).
Position attributes read: `ignition`, `motion`, `odometer` (m), `hours` (ms, upstream convention), `fuelUsed`, `fuel`, `fuelLevel` (%), `driverUniqueId`; plus `totalDistance`, `distance` (stop-gap rule), `latitude`/`longitude` (new logic), `speed`, `address`, `valid`, `outdated`.

## Tables (migration `00700_trips.sql`)
`trips`, `stops` (closed segments; deterministic ids, `version`, `fingerprint`, `boundary` document `{start, ckpt}` = start snapshot (legacy anchor) + new-logic checkpoint state; FK `devices(tenant_id,id)` cascade; index `(tenant_id, device_id, start_time)`; RLS) and `trip_state` (segmenter state, open segment, last processed position, device version; RLS).

## OpenAPI (to add to contracts/openapi.json by the owner of that file)
`GET /api/v1/trips`, `GET /api/v1/stops`, `GET /api/v1/trips/summary`, `POST /api/v1/trips/recalculate` (schemas: contracts.Trip, contracts.Stop, trips.Summary, trips.RecalculateInput, trips.Result).

## Known gaps / deviations (documented in code)
* Materialization is equivalent to an upstream report over the device's whole history; an upstream report
  over a sub-range initializes its state at the range start, so trips cut by the range edge can differ there.
* Invalid/outdated positions are skipped (unless `processInvalidPositions`); upstream reports use all stored positions.
* Engine hours without an `hours` attribute come from accumulated ignition-on time (TrackCore fallback; new logic
  excludes gaps > stopGap). Legacy-logic maxSpeed is the true segment maximum (upstream: event maxSpeed).
* `fastTripsAndStops` (upstream `report.fastThreshold`, event-based path for long ranges) is not needed: rows are materialized.
* Spent fuel from `fuel`/`fuelLevel` deltas does not net refuel/drain events (events depends on trips; cannot read events without a cycle).
* Trips with `hours` attribute assume milliseconds (upstream); without it engine hours = accumulated ignition-on time.
* Lists are bounded (≤10000 rows per device per request) rather than cursor paginated; ranges are bounded by `tracking.maxQueryRange`.
* Recalculate with the legacy logic (no checkpoints) replays to the newest position; with the new logic it
  stops right after `to` once the recomputed output rejoins the stored one (`TestRecalculateHonoursRangeEnd`).
* Device deletion relies on FK cascade; positions retention does not delete materialized trips.
