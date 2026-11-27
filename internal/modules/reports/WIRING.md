# reports — wiring (TC-21-001..010)

Package `trackcore/internal/modules/reports`. Optional module (`Required: false`).

## Manifest
- ID `reports`, version `1.0.0`
- Dependencies: `trips`, `events`, `geofences`, `drivers`, `maintenance`, `calendars`
- Owned tables: `report_jobs`, `report_schedules` (migration `migrations/01900_reports.sql`, both tenant tables with forced RLS)
- Capabilities: `module.Router` (Routes), `module.JobProvider` (Jobs), `Start`/`Stop` (background job worker)
- No outbox consumers, no link handlers (scheduled reports use the generic `auth.ObjReport` links via `Access.GrantOwner` / `RevokeObject`).

## Construction
```go
rep := reports.New(reports.Deps{
    DB:           db,
    DeviceAccess: devicesModule.Service,         // auth.DeviceAccess
    Access:       identityAccess,                // auth.Access (report/geofence/driver/calendar visibility)
    Devices:      devicesDirectory,              // contracts.DeviceDirectory (GetMany, DevicesInGroups)
    Positions:    positionsReader,               // contracts.PositionReader
    Events:       eventsReader,                  // contracts.EventReader
    Trips:        tripsReader,                   // contracts.TripReader
    Geofences:    geofenceReader,                // contracts.GeofenceReader (names only)
    Drivers:      driverReader,                  // contracts.DriverReader
    Maintenance:  maintenanceReader,             // contracts.MaintenanceReader
    Calendars:    calendarEvaluator,             // optional; schedules with calendarId fail without it
    Users:        userDirectory,                 // optional; speed/distance/volume units + language/timezone fallback
    Mailer:       mailer,                        // optional; scheduled reports fail with "mailer not configured"
    Config:       cfg.Reports,                   // maxRange, maxRows, syncRowLimit, fileRetention
    MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold,
    DataDir:      cfg.Server.DataDir,            // files under <dataDir>/reports/<tenant>/<job>.<ext>
    Log:          log,
})
registry.MustRegister(rep)
```
A nil reader makes only the dependent kinds return `503 unavailable` ("<x> module not available").

| Kind | Readers used |
|---|---|
| route, positions, chart | Positions |
| events | Events (+ Geofences/Maintenance for names) |
| trips, stops | Trips |
| summary | Positions (+ Trips for the engine-hours fallback) |
| geofences | Events (+ Geofences for names) |
| statistics | Positions (+ Trips, Events when present) |
| drivers | Trips (+ Drivers for names / driverId filter) |
| maintenance | Maintenance + Positions (+ Events for counts) |
| combined | Positions + Events |

## Routes (mounted under `/api/v1`, authenticated)
| Method | Path | Notes |
|---|---|---|
| GET | `/reports/{kind}` | query `deviceId`, `groupId` (repeat or comma), `from`, `to` (RFC3339 or `YYYY-MM-DD` in report tz; date-only `to` is inclusive), or `period=today|yesterday|thisWeek|previousWeek|thisMonth|previousMonth`, `timezone` (IANA), `format=json|csv|xlsx`, `type`/`alarm` (events), `geofenceId`, `driverId`, `keys` (chart), `daily` (summary). Bounded by `reports.maxRange` and `reports.syncRowLimit` → `413 report_too_large` with hint to use jobs |
| POST | `/reports/jobs` | `{kind, filters, format}` → `202` job. Max 5 queued/running jobs per user (`429`) |
| GET | `/reports/jobs` | `?limit=&cursor=` newest first |
| GET | `/reports/jobs/{id}` | |
| GET | `/reports/jobs/{id}/download` | `409` until done, `404` after expiry; `Range` supported (`http.ServeContent`) |
| GET/POST | `/reports/schedules` | `{name, kind, filters, format, calendarId?, every: daily|weekly|monthly, recipients:[], enabled?}` (filters without from/to) |
| GET/PUT/DELETE | `/reports/schedules/{id}` | PUT replaces the definition |

JSON report envelope: `{kind, from, to, timezone, items}` (SI units, UTC). CSV/XLSX: user units
(`speedUnit` kn|kmh|mph, `distanceUnit` km|mi|nmi, `volumeUnit` ltr|usGal|impGal from
`UserDirectory` preferences; default km/h, km, l), headers localized (`en`, `id`; from
principal language or user preference), timestamps in the report timezone. CSV text cells starting
with `= + - @ TAB CR` are prefixed with `'`; numeric cells are written from numbers and stay numeric
(negative coordinates are not prefixed).

## Authorization matrix
| Action | Rule |
|---|---|
| Sync report / create job | authenticated (viewer and read-only included); every explicit `deviceId` must be visible (`DeviceAccess.VisibleDevices`, else 404); `groupId` devices are intersected with visible devices (nested groups via `DevicesInGroups`); `geofenceId`/`driverId` require `Access.CanRead` (404) |
| List/get job, download | owner, or tenant admin of the job's tenant; everyone else 404 |
| Job execution | runs as the owner's persisted principal snapshot; device visibility re-checked at run time |
| Schedules create/update/delete | `RequireWrite` + `Access.CanWrite(ObjReport)` (update/delete); calendar must be visible |
| Schedules list/get | `Access.Visible/CanRead(ObjReport)` |
| Schedule execution | owner's principal snapshot (refreshed when the owner edits; other editors never escalate it) |

Audit actions: `report.job.create`, `report.job.download`, `report.schedule.create|update|delete`, `report.schedule.run` (system actor, outcome success/failure).

## Jobs (`Jobs()`)
| Name | Every | Purpose |
|---|---|---|
| `reports.jobs` | 1m | drains queued jobs (safety net for the in-process worker; recovers expired leases) |
| `reports.schedules` | 15m (RunAtStart) | sends the latest completed period of due schedules; `next_run_at` is advanced before sending so a crash never sends twice |
| `reports.retention` | 1h | deletes jobs past `expires_at` (`reports.fileRetention`) and their files, failed jobs older than the retention, stale `.tmp-*` files |

Worker: `Start` launches a poller (5 s + wake on create) leasing up to `Deps.Workers` (default 2) jobs with
`FOR UPDATE SKIP LOCKED` and a 10-minute lease (extended on progress). Files are written atomically
(temp + rename). Jobs abandoned after 3 attempts are marked failed. `Stop` cancels running work; the
lease returns it to the queue.

## Config keys
`reports.maxRange`, `reports.maxRows` (output rows per job/schedule; scanned rows bounded at 4×),
`reports.syncRowLimit`, `reports.fileRetention`, `server.dataDir`, `events.motionSpeedThreshold`.

## Semantics notes
- Summary distance uses the `odometer` attribute when both edges are non-zero, else `totalDistance`;
  engine hours from the upstream `hours` attribute (milliseconds) → seconds, taken from the
  first and last positions of the window that carry it (positions without the accumulator are
  skipped); when no position carries `hours`, engine hours = sum of trips + stops `engineHours`
  from `TripReader` (same figure as `GET /trips/summary`; `startHours`/`endHours` stay 0). Average
  speed = distance / accumulator engine hours, and 0 when no position reports `hours` (exactly upstream
  `SummaryReportProvider`: no mean-speed fallback, also not with the trips engine-hours fallback). Daily split at local
  midnight of the report timezone (upstream `SummaryReportProvider`).
- Geofence report = upstream `GeofenceReportProvider.getObjects` exactly: only geofences named in
  `geofenceId` are reported (**no `geofenceId` → empty list**, as upstream); per device (device order)
  enter/exit events ordered by event time; an enter opens or replaces the visit of that geofence, an
  exit removes it and yields a row only when exit ≥ enter; orphan exits and visits still open at the
  end of the period produce no row; startTime/endTime = enter/exit event times; rows sorted by
  startTime (stable, ties in device order). Items carry the upstream fields (deviceId, deviceName,
  geofenceId, startTime, endTime and the always-0 BaseReportItem numbers distance, averageSpeed,
  maxSpeed, spentFuel, startOdometer, endOdometer) plus TrackCore `geofenceName` and `duration`.
  Deviation kept for security: a `geofenceId` the user cannot see → 404 (upstream does not check).
- Combined report excludes `deviceMoving` and events without a position (upstream `CombinedReportProvider`).
- Drivers report aggregates trips by `driverUniqueId`; trips without a driver are omitted.
- Maintenance report: next due threshold `start + k·period` above the value at the end of the range
  (`totalDistance` field or the attribute named by `type`); `dueSoon` when ≤ 10 % of the period remains.
- Scheduled reports send the report as an attachment (upstream mails a link); attachments over 20 MiB fail
  with a hint to use background jobs. Like upstream scheduled reports (devices and groups linked to the
  report), `filters.deviceIds`/`groupIds` take any number of ids; every kind can be scheduled (chart with
  `keys`, events with `types`, summary with `daily`), format `xlsx` (default) or `csv`. Differences kept:
  the period comes from `every` (upstream: the calendar's finished periods), the calendar only gates
  sending, and deleting a calendar leaves its schedules unrestricted (upstream deletes the report with it;
  the calendar delete dialog lists the schedules that use it).
- Failed job/schedule messages are stored as text; the row limit travels in it
  (`report exceeds the row limit (limit N rows)`) so the UI can localize it (`web/src/modules/reports/errors.ts`).
  Sync errors use the envelope: `413 report_too_large` with `details.limit` (+ `hint`), range errors are
  `validation_failed` on `to` ("range exceeds maximum of <duration>").
- Web UI: exports and job downloads are fetched (`shared/api/download.ts#fetchDownload`), so error
  responses are shown as localized messages instead of being saved as files; the chart report converts the
  SI values to the user's speed/distance/volume units using the telemetry registry units (`chartScale.ts`);
  the combined report shows the routes and event markers per device on a map (`CombinedReportMap.vue`,
  upstream CombinedReportPage) above the event table.
