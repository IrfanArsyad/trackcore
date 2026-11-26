# positions — wiring (TC-06)

Implements `contracts.Ingestor` and `contracts.PositionReader`.
Migration: `migrations/00400_positions.sql` (tables `positions` (monthly
RANGE partitions on `fix_time`), `latest_positions`; SECURITY DEFINER
functions `ensure_positions_partition(ts)`, `positions_partitions()`,
`drop_positions_partitions_before(cutoff)`).

```go
posMod := positions.New(positions.Deps{
    DB:                   db,
    Devices:              devMod.Service.Directory(),   // contracts.DeviceDirectory
    DeviceAccess:         devMod.Service,               // auth.DeviceAccess
    Outbox:               ob,                           // required in production (position.created)
    Bus:                  bus,                          // position.live after commit
    CommandResults:       commandsMod.Service,          // optional contracts.CommandResultSink
    Media:                mediaMod.Service,             // optional contracts.MediaStore
    Tracking:             cfg.Tracking,
    Filter:               cfg.Filter,
    Coordinates:          cfg.Coordinates,              // coordinates.filter/minError/maxError
    Calendars:            calendarsMod.Service,         // optional contracts.CalendarEvaluator (filter.calendar)
    Location:             cfg.Location,                 // location.latitudeHemisphere/longitudeHemisphere (Deps.*Hemisphere override)
    MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold,
    Metrics:              m,
    Log:                  log,
})
// after all modules are constructed: collect module.EnricherProvider
for _, mod := range registry modules { if ep, ok := mod.(module.EnricherProvider); ok { posMod.Service.AddEnrichers(ep.Enrichers()...) } }
gateway.Ingestor = posMod.Service          // contracts.Ingestor
reader := posMod.Service                   // contracts.PositionReader for tracking/history/sharing/location/...
```

Capabilities: `Routes` (authenticated `/api/v1`), `Jobs` (`positions.partitions`,
every 6 h, run at start). `Start` also ensures the current + next two monthly
partitions before listeners accept data.

## Routes
| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | /positions?deviceId=&from=&to=&limit=&cursor=&id= | read | upstream semantics: ids → those positions; device+range → keyset page in `[from,to)` bounded by `tracking.maxQueryRange`/`maxPageSize`; device only → latest; nothing → latest of visible devices |
| GET | /positions/{id}?fixTime= | read | `fixTime` enables partition pruning |
| DELETE | /positions?deviceId=&from=&to= | tenant admin + device write | `[from,to)`, live state recomputed, audited; `X-Deleted-Count` |
| PUT | /positions/accumulators/{deviceId} | write + device write | `{totalDistance (m), hours (ms)}`; upstream `PUT /api/devices/{id}/accumulators` must be mapped here by the compatibility adapter (chi conflict with the devices subrouter) |

## Pipeline order (documented deviation)
validate → normalize (UTC µs, rollover, SI units, course 0–360) → message key →
resolve device (`ErrUnknownDevice`/`ErrDeviceDisabled` for the session identity;
unknown/disabled sub-devices of multi-device frames are dropped) → outdated
handling (upstream OutdatedHandler) → `time.override` (TimeHandler) →
**enrichers** → hemisphere (HemisphereHandler) → `coordinates.filter`
(DistanceHandler: jumps ≤ minError or ≥ maxError keep the last coordinates
and validity) → invalid-fix policy → retention cut-off → **filters** → in-frame
dedupe → tx [advisory lock per device, DB dedupe, distance/odometer/hours/motion,
pipelined insert, latest upsert (`fix_time >=` guard), `MarkUpdate`, outbox
`position.created` (partition key = device id, deterministic envelope id)] →
commit → `outbox.Notify()` → `position.live` (final live position per device) →
command results / media.

Enrichers run **before** filters (the task text lists them after): this follows
upstream `ProcessingHandler` order (GeolocationHandler and early computed
attributes precede FilterHandler) so LBS-resolved positions are not dropped by
`filter.invalid` / invalid-fix policy. Each enricher has a bounded timeout
(`EnricherTimeout`, default 3 s); errors/panics are logged and non-fatal.

## Config used
`tracking.invalidFixPolicy` (store|reject|useLast), `tracking.retentionDays`
(0 = keep; also refuses positions older than the window), `tracking.maxQueryRange`,
`tracking.maxPageSize`, `tracking.useDeviceOdometer`, `tracking.ignitionHours`,
`filter.*` incl. `filter.calendar` (device calendar via `CalendarEvaluator`;
no evaluator / no calendar / evaluation error → kept) and
`filter.dailyLimitInterval`, `coordinates.*` (device/group attribute overrides with upstream names
`filter.invalid`, `filter.zero`, … ; attribute units follow upstream: seconds,
metres, **knots** for `filter.maxSpeed`; config `filter.maxSpeed` is m/s;
attribute overrides `filter.calendar`, `filter.dailyLimitInterval`), device attribute `time.override`,
`events.motionSpeedThreshold`.

## Semantics notes
* `hours` attribute is engine time in **milliseconds** (upstream unit); `distance`/`totalDistance` are first-class fields (metres).
* Dedupe identity: protocol `MessageKey` (`m:` prefix) or SHA-256 of decoded fix (`h:`), unique `(tenant, device, fix_time, message_key)`.
* Late positions are stored with accumulators from their predecessor by fix time; later rows are not rewritten (as upstream).
* Accumulator reset inserts a copy of the latest position (upstream behaviour) and publishes `position.live`; it does not emit `position.created`.
* Frames spanning several tenants (multi-device gateways) commit one transaction per tenant.
* Media store failures are returned (no ACK → device retransmits; positions dedupe); command-result sink errors are logged only.

## Known gaps
* `filter.dailyLimit` (config, overridable per device/group attribute) is the per-device daily cap, as upstream; `filter.globalDailyLimit` (config only) caps positions stored per UTC day across all devices (in-memory counter per process, as upstream StatisticsManager); both honour `filter.dailyLimitInterval`.
* Daily-limit counters are in-memory per process (as upstream StatisticsManager).
* `contracts/openapi.json` entries not added (file outside owned paths).
