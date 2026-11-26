# telemetry module — wiring (TC-11)

## Construction (cmd/trackcore)
```go
tel := telemetry.New(telemetry.Deps{
    DB:        db,
    Devices:   devicesModule.Service,             // auth.DeviceAccess
    Directory: devicesModule.Service.Directory(), // optional: tenant existence check (404)
    Positions: positionsModule.Reader(),          // contracts.PositionReader
    Tracking:  cfg.Tracking,                      // maxQueryRange, maxPageSize
    Log:       log,
})
registry.MustRegister(tel)
```
Optional tuning in `Deps`: `CacheTTL` (enricher calibration cache, default 30s),
`EnrichTimeout` (DB lookup in the enricher, default 2s), `PageSize` (positions per
`Range` page, default 1000, capped by `tracking.maxPageSize`), `MaxPositions`
(positions scanned per series request, default 200000 → `truncated: true`).

## Manifest
id `telemetry`, deps `positions`, optional. Owned table: `telemetry_calibrations`
(migration `migrations/00900_telemetry.sql`, FK → `devices(tenant_id,id)` ON DELETE CASCADE, RLS).

## Capabilities
* `module.Router` — routes below (authenticated, `/api/v1`).
* `module.EnricherProvider` — `telemetry.calibration`, Order **100** (`contracts.PositionEnricher`).
  Applies enabled per-device calibrations: source attribute (numeric or numeric string) →
  `targetKey` via linear `x*factor+offset` or lookup-table interpolation (clamp or extrapolate).
  Raw values are never modified: `targetKey != sourceKey`, target may not be a core position
  field, and a target that collides with another calibration's raw source is skipped. Sources
  are read from the raw snapshot, so calibrations never chain. Bad calibrations and DB errors
  are logged and skipped; ingestion never fails because of telemetry.
* No consumers, no jobs, no link handlers.

## Routes (add to contracts/openapi.json — outside this module's paths)
| Method | Path | Auth |
|---|---|---|
| GET | /telemetry/sensors | authenticated; registry `{sensors, families, units, categories}` |
| GET | /telemetry/series?deviceId=&keys=a,b&from=&to=&bucket= | device read; `bucket` = Go duration (`60s`,`5m`,`1h`) or seconds, omitted = raw points |
| GET | /telemetry/calibrations?deviceId=&limit=&cursor= | device read (without deviceId: all visible devices) |
| POST | /telemetry/calibrations | write + device write |
| GET | /telemetry/calibrations/{id} | device read (extra, not in API-ROUTES plan) |
| PUT | /telemetry/calibrations/{id} | write + device write (full replacement, deviceId immutable) |
| DELETE | /telemetry/calibrations/{id} | write + device write |

Calibration body: `{deviceId, sourceKey, targetKey, method: linear|table, factor?, offset?,
points?: [[x,y],...] (2..256, strictly increasing x), clamp? (default true), unit, description,
enabled? (default true)}`. Writes are audited (`telemetry.calibration.create|update|delete`).

Series response: `{deviceId, from, to, bucket (seconds|null), positions, truncated,
series:[{key, unit, valueType, category, known, points:[{t, value, min, max, avg, count}]}]}`.
Bucket mode emits every bucket in `[from,to)`; empty buckets have `value/min/max/avg = null,
count = 0`. Numbers → avg/min/max; booleans → ratio of true (min/max 0|1); strings/objects →
last value. Raw mode emits one point per position with `value: null` when the key is absent.
Keys may be attributes, core fields (`speed`, `altitude`, `course`, `accuracy`, `latitude`,
`longitude`, `valid`) or `in1..8`/`out1..8` derived from the `input`/`output` bit masks.
Limits: ≤10 keys, bucket ≥1s whole seconds, ≤10000 buckets, range ≤ `tracking.maxQueryRange`.

## Authorization
`auth.Require` / `auth.RequireWrite` (viewer, readonly → 403), then
`DeviceAccess.CanReadDevice`/`CanWriteDevice` (unlinked → 404, deviceReadonly → 403), then
`DeviceDirectory.Get(principal tenant, device)` when wired (cross-tenant → 404).

## Package API used by other modules / UI
`Lookup`, `Sensors`, `Families`, `Decode`, `Readings`, `DigitalLines`, `Identification`,
`DoorState`, `Convert`, `CanonicalUnit`, `Units` are pure functions (no DB) and may be reused
by reports/attributes through a contract if needed (other modules must not import this package).

## Known gaps
* Unit conversion is a server helper; the API returns SI values and the UI converts using
  user preferences (no `?units=` parameter on series).
* Series reads positions through `PositionReader.Range` only (no SQL-side aggregation); very
  large ranges are capped by `MaxPositions` with `truncated: true`.
* Upstream Traccar uses rounded conversion ratios (knots 1.94384, mile 1609.34 m); TrackCore
  uses exact definitions — sub-0.01% numeric differences from upstream reports.
