# events module — wiring (TC-13)

## Constructor
```go
evm := events.New(events.Deps{
    DB:        db,
    Devices:   devicesModule.Service,             // auth.DeviceAccess
    Directory: devicesModule.Service.Directory(), // contracts.DeviceDirectory
    Positions: positionsReader,                   // contracts.PositionReader
    Geofences: geofencesReader,                   // contracts.GeofenceReader (optional)
    Outbox:    ob,                                // *outbox.Outbox (event.created durable fan-out)
    Bus:       bus,                               // *eventbus.Bus (live)
    Events:    cfg.Events, Trips: cfg.Trips, Tracking: cfg.Tracking,
    // LegacyMotionLogic: !cfg.Trips.NewLogic — false (default trips.newLogic: true) =
    // upstream report.trip.newLogic=true (NewMotionProcessor); true = old MotionProcessor.
    LegacyMotionLogic: !cfg.Trips.NewLogic,
    Log:       log,
})
emitter := evm.Emitter() // contracts.EventEmitter → geofences, maintenance, commands, media...
reader  := evm.Reader()  // contracts.EventReader  → reports, notifications
```
Construct before modules that emit events; inject `evm.Emitter()` into them.
Manifest: id `events`, deps `positions, trips, geofences, telemetry`, optional.

## Capabilities
| Kind | Name | Topic / schedule | Notes |
|---|---|---|---|
| Consumer | `events.positions` | `position.created` | concurrency = outbox default (`outbox.workers`), partition = device; per-device detectors |
| Consumer | `events.device-status` | `device.status` | tracks status/last-seen; deviceOnline / deviceOffline / deviceUnknown only when `events.statusEnable` (upstream `event.status.enable`, default false) and status != previous |
| Consumer | `events.live` | `event.created` | re-publishes committed events on the bus (WebSocket / web notifications) |
| Job | `events.offline-timeout` | every 30 s | `tracking.offlineTimeout`; calls `DeviceDirectory.SetStatus(offline)` |
| Job | `events.inactive` | every 1 h | `tracking.inactiveTimeout` (device attr `deviceInactivityStart` ms overrides) → deviceInactive |
| Routes | `GET /api/v1/events?deviceId=&type=&from=&to=&limit=&cursor=` · `GET /api/v1/events/{id}` | | device authorization, 404 outside permission set |

Routes to add to `contracts/openapi.json` (owner: events): the two GET routes above
(response `{items:[Event], nextCursor}` / `Event`).

## Emit contract (for other modules)
`Emit(ctx, tx, NewEvent)` inserts inside the caller's tenant transaction and enqueues
`event.created` (envelope id = event id = `UUIDv5("event:<tenant>:<key>")`). Duplicate
keys return `created=false`. Helpers with stable keys (TC-13-007):
* `events.MaintenanceEvent(tenant, device, maintenanceID, positionID, period, at, attrs)` — key `maintenance:<device>:<maintenanceId>:<period>`
* `events.CommandResultEvent(tenant, device, commandID, result, positionID, at)` — key `commandResult:<device>:<commandId>`
* `events.QueuedCommandSentEvent(tenant, device, commandID, at)`
Geofence enter/exit/dwell are emitted by the geofences module through Emit; this module does not detect them.
`media` (upstream `MediaEventHandler`) is emitted by the media module when a device's media is ingested
(key `media:<device>:<mediaId>`, see `internal/modules/media/WIRING.md`).

## Dedupe keys
`<type>:<device>:<positionId>[:<subtype>]` for position-derived events (alarm subtype, custom key),
`deviceMoving|deviceStopped:<device>:<attributedPositionId>`, `proximityEnter|proximityExit:<device>:<positionId>:<linkedDevice>`, `unaccompaniedMotion:<device>:<positionId>`,
`status:<device>:<status>:<at RFC3339Nano>`, `inactive:<device>:<lastActivity unix>`. Unique per tenant.

## Late / duplicate data
State row `event_device_state` is locked per position. Positions not newer than the last processed
`(fixTime, id)` run only stateless detectors (alarms, textMessage; late ones get `late=true`);
moving/ignition/overspeed/fuel/driver/behavior/proximity/custom state is never rewound.

## Concurrency
All three consumers leave `Concurrency` at 0, so the outbox default applies: distinct devices
(partitions) run in parallel, each device strictly in order. Safety:
* Per-device state: every writer (position consumer, status consumer, offline/inactive jobs)
  takes the `event_device_state` row lock (`INSERT … ON CONFLICT DO NOTHING` + `SELECT … FOR
  UPDATE`, READ COMMITTED re-reads the latest committed row after waiting), so the position
  and status consumers of the same device and the jobs serialize without lost updates.
* The inactive job re-checks activity and the period key under that lock (a position that
  arrived after the candidate scan suppresses the event).
* `Emit` uses `ON CONFLICT DO NOTHING` over all unique indexes (the id is derived from the
  dedupe key, so primary key and dedupe key collide together); concurrent emitters of the
  same key get exactly one row and no error (`TestEmitConcurrentSameKey`).
* In-memory state is only the effective-attribute cache (mutex; stores a private copy;
  callers read only). Proximity reads peers' latest positions from the PositionReader (the
  positions module's committed state), so results do not depend on the order in which the
  outbox processes devices.
* `TestConsumersConcurrentDevicesViaOutbox`: 6 devices (grouped + ungrouped, proximity,
  duplicate and late input, status changes) through the real outbox with 8 workers while the
  offline/inactive jobs run, compared with a sequential baseline (events and detector state
  identical; no retries or dead rows).
* Residual race (outside this module): the offline job reads `DeviceDirectory.Get` and then
  calls `SetStatus(offline)`; traffic arriving in between can be marked offline until the
  next status update from the devices/gateway side.

## Configuration
`events.statusEnable` (default false, upstream `event.status.enable`),
`events.overspeedMinDuration` (default 0 = upstream: event at the first overspeed position),
`events.overspeedHysteresis` (m/s, default 0 = upstream-exact),
`events.overspeedThresholdMultiplier` (default 1; ≤0 treated as 1), `events.overspeedPreferLowest`
(default false), `events.defaultSpeedLimit` (m/s),
`events.motionSpeedThreshold`, `events.fuelDropThreshold`, `events.fuelIncreaseThreshold`,
`events.ignoreDuplicateAlerts`; `trips.minimalTripDuration|Distance|ParkingDuration|NoDataDuration`,
`trips.useIgnition`; `tracking.offlineTimeout`, `tracking.inactiveTimeout`, `tracking.maxQueryRange`,
`tracking.maxPageSize`.
Device effective attributes (upstream names): `speedLimit`, `event.overspeed.minimalDuration` (s),
`event.overspeed.hysteresis`, `event.overspeed.thresholdMultiplier`, `event.overspeed.preferLowest`
(these three override the `events.*` config server defaults per device/group, matching upstream
lookup precedence), `event.motion.speedThreshold`,
`report.trip.minDistance` (m, default 200), `report.trip.minDuration` (s, default 180),
`report.trip.stopGap` (s, default 3600), `report.trip.useIgnition` (new logic; upstream
CONFIG+DEVICE keys, server defaults = upstream defaults because `config.TripsConfig` has no
fields for them), `report.trip.minimal*` (legacy logic), `event.ignoreDuplicateAlerts`, `event.behavior.accelerationThreshold` /
`brakingThreshold` (m/s²), `fuelDropThreshold`, `fuelIncreaseThreshold`, `proximityEnterDistance` /
`proximityExitDistance` / `unaccompaniedDistance` (m, upstream keys; `proximityDistance` is an alias
for enter+exit when the upstream keys are absent), `proximityDevices` (comma list or array of device UUIDs), `customAlarms` (comma list or array of
boolean attribute keys), `deviceInactivityStart` (ms). Geofence attribute `speedLimit` (m/s).

## Tables (migration 01100_events.sql)
`events` (UNIQUE tenant_id+dedupe_key, legacy_id), `event_device_state`; all RLS, FK devices ON DELETE CASCADE.

## Known gaps / deviations
* Motion (default = upstream `report.trip.newLogic=true`): port of `MotionEventHandler.handleNewLogic`
  + `NewMotionProcessor` + the `CacheManager` position deque. State (`event_device_state.state.newMotion`):
  streak, event time/lat/lon (initialised from the first position), and the deque of recent
  in-order positions (excludes the current one; pruned so the oldest kept is the newest
  ≥ minDuration older than the last; equal fix replaces unless older server time; TrackCore cap
  2000 entries). Attribution exactly as upstream: `deviceMoving` at the walked-back trip start
  (the departure = last position before the first moving leg, never at/before the previous
  event), `deviceStopped` at the position where the stop is detected (all deque positions within
  minDistance and ≥ minDuration elapsed); stop gap (> stopGap, ≥ minDistance, fast average) emits
  stopped/moving at the last position before the gap and stopped at the current one; with
  `useIgnition` and an ignition attribute, moving/stopped at the position where ignition changes.
  Ported upstream tests: all 11 `NewMotionProcessorTest` cases (`newmotion_test.go`).
  Deviation: late/duplicate positions do not run motion (upstream runs its handler on every
  position); the old MotionProcessor remains selectable with `Deps.LegacyMotionLogic`.
* Overspeed (OverspeedProcessor port): threshold = limit * multiplier, where multiplier =
  device effective attribute `event.overspeed.thresholdMultiplier`, else `events.overspeedThresholdMultiplier`
  (default 1); preferLowest likewise from `event.overspeed.preferLowest` else `events.overspeedPreferLowest`.
  Limit precedence as upstream: device/server `speedLimit` (else `events.defaultSpeedLimit`), overridden
  by position attribute `speedLimit` > 0, overridden by containing geofence `speedLimit`
  (`event.overspeed.preferLowest` picks min, else max).
  **Mode:** with hysteresis 0 the behaviour is upstream-exact (episode ends as soon as
  speed <= limit*multiplier). With hysteresis > 0 (TrackCore extension) the episode ends only at
  speed <= limit*multiplier - hysteresis. The core default `events.overspeedHysteresis` is 0, so
  **the default deployment is upstream-exact**; set `events.overspeedHysteresis` (or device attribute
  `event.overspeed.hysteresis`) > 0 to opt into the hysteresis extension.
* Proximity (ProximityEventHandler port, stateless: previous vs current position): `proximityEnter`
  when old > enter && new <= enter, `proximityExit` when old <= exit && new > exit, with the upstream
  lat/lon bounding prefilter (`distance` omitted when the prefilter yields +Inf); `unaccompaniedMotion`
  when `unaccompaniedDistance` > 0, the previous position was not moving, the current one is, and no
  linked device is within that distance. Motion flag = attribute `motion` (bool) else
  speed > `event.motion.speedThreshold` (what upstream MotionHandler computes).
  Deviation: upstream links devices through device→device permissions; TrackCore uses device
  attribute `proximityDevices` when present, else devices of the same group (nested), else all enabled
  tenant devices, capped at 1000. As upstream, nothing is emitted without a previous position or
  without linked devices that have a latest position. Late/duplicate positions never run proximity.
* deviceInactive is emitted once per inactivity period (upstream `deviceInactivityPeriod` repeats not implemented).
  Per-device `deviceInactivityStart` shorter than the global timeout only applies once the device is past the global cutoff.
* Geofence crossing (`event.geofence.segmentCrossing`) belongs to the geofences module.
* A failing GeofenceReader degrades overspeed to the non-geofence limit (logged) instead of blocking.
* Effective attributes are cached 30 s (`InvalidateAttributes()` can be wired to device.changed).

## Requested core changes (optional)
* A device->device link contract would allow upstream-exact proximity linking.
* (done) `config.TripsConfig.NewLogic` (default true), `MinDistance` (200 m), `MinDuration` (180 s),
  `StopGap` (1 h) are the server defaults for upstream `report.trip.newLogic|minDistance|minDuration|stopGap`;
  device/group attributes override, zero config values fall back to the upstream defaults
  (`TestNewMotionSettingsFollowTripsConfig`); `Deps.LegacyMotionLogic = !trips.newLogic`.
