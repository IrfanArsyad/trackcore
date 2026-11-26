# admin module — wiring

Implements TC-26-001 (server settings + `contracts.Settings`), TC-26-005 (module
enable/disable), TC-26-006 (audit log, statistics, health, jobs, outbox) and
TC-26-007 (encrypted backup/restore). TC-26-002/003/004 (protocols, ports,
connections, packet inspector, unknown devices) are owned by the gateway module.

Manifest: `id=admin`, `version=1.0.0`, `required=true`,
`dependencies=[platform, devices, identity]`.

## Construction

```go
adm := admin.New(admin.Deps{
    DB:        db,                 // *database.DB (required)
    Registry:  registry,           // *module.Registry — modules list/toggle, health
    Scheduler: sched,              // *scheduler.Scheduler — jobs list/run, health
    Outbox:    ob,                 // *outbox.Outbox — outbox stats/requeue, health, stats counters
    Devices:   devicesModule.Service, // contracts.DeviceDirectory (optional; device counts)
    Users:     identityUsers,      // contracts.UserDirectory (optional; actor e-mail in audit rows)
    Config:    cfg,                // full config.Config (backup.*, database.migrateDsn, map.*, modules, …)
    Version:   version,
    StartedAt: startTime,
    Log:       logger,
    // Dumper / BackupKDF / StatsRetention / Now: test overrides only
})
```

* `adm.Settings` (`*admin.SettingsStore`) implements `contracts.Settings`. It only
  needs the DB, so construct admin **before** modules that consume settings
  (devices reads `device.defaultAttributes`) and pass `adm.Settings` into their Deps.
  `admin.NewSettings(db, cfg, nil)` builds a standalone store if preferred
  (then use the same instance everywhere: the cache is per instance).
* `adm.PublicSettings(ctx)` returns only public-scope keys (map.*, ui.*,
  registration, server.name/announcement/readonly flags) — safe for the
  unauthenticated `GET /api/v1/server/info` built by identity.
* Startup order for module state (before `Registry.StartAll`):

```go
disabled, err := adm.LoadDisabled(ctx)        // module_state overlaid with config `modules:` pins
if err == nil { err = registry.SetDisabled(disabled) }
if err != nil { log.Error("ignoring persisted module state", "err", err) } // fall back to all enabled
```

  Config `modules: {<id>: true|false}` pins a module; the API returns 409 for pinned modules.

## Settings semantics (`contracts.Settings`)

* `Get(ctx, key, dst)` decodes the stored override, else the schema default
  (defaults derive from config: `map.*`, `geocoder.*`, `security.registration`);
  returns `false` only for keys that are neither stored nor defined with a default.
* `All(ctx)` returns effective values of every schema key plus stored keys outside the schema.
* Notifier settings read by the notifications module (group `notifications`:
  `notificator.types` (comma list), `notificator.pushover.*`, `notificator.firebase.*`,
  `notificator.traccar.*`, `notificator.whatsapp.*`, `notificator.telegram.proxy.url`,
  `sms.aws.*`) mirror `notifications.SettingKeys`. Keys with `secret: true` in the
  schema (pushover.token, firebase.serviceAccount, traccar.key, whatsapp.token,
  telegram.proxy.url, sms.aws.secret) are **write-only**: GET /admin/settings shows
  `"set"` or `""`, PUT of `"set"` keeps the stored value, audit details carry
  `[REDACTED]`. `Get`/`All` (server-side modules) return the real value;
  `PublicSettings` never includes them (admin scope).
* Writes go through `PUT /admin/settings` only; the cache is invalidated on write,
  after a restore, and expires after 30 s (multi-instance safety).

## Routes (mounted by `Routes(chi.Router)` under `/api/v1`)

Full paths are registered (no `r.Route("/admin")`) because gateway also owns
`/admin/*` routes on the same router — mounting a sub-router twice panics in chi.

| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | /admin/settings/schema | SA | `{items:[{key,type,group,description,scope,default,enum?,min?,max?,maxLength?,maxItems?,maxBytes?,format?,secret?}]}` |
| GET | /admin/settings | SA | `{values:{key:value}, overrides:{key:{updatedAt,updatedBy}}}` |
| PUT | /admin/settings | SA | partial map, all-or-nothing validation (422 with per-key details), unknown key → 422, `null` resets to default; one audit row per changed key (`settings.update`, old/new) |
| GET | /admin/modules | SA | `{items:[{id,version,required,dependencies,dependents,enabled,running,startedAt,error,desiredEnabled,pinnedByConfig,restartRequired,…}]}` |
| PUT | /admin/modules/{id} | SA | `{enabled}` → `{id,enabled,restartRequired}`; 404 unknown, 409 required / dependents enabled / dependency disabled / pinned; validated against the desired (persisted) set and `Registry.CanDisable/CanEnable` |
| GET | /admin/audit | A (own tenant), SA (all) | `?from=&to=` (default last 7 days, max 366 d) `&action=` (exact or `prefix*`) `&actorId=&objectType=&objectId=&outcome=&tenantId=` (SA) `&limit=` (≤ 1000) `&cursor=`; newest first by id; keyset pagination (`nextCursor` = opaque "older than id" cursor) so rows inserted while paging never duplicate or skip entries; invalid cursor → 422 |
| GET | /admin/statistics | SA | `?from=&to=&tenantId=` (UTC days, default last 30, max 366) → `{tenants,devices,devicesOnline,messagesStored,days:[{day,activeDevices,messagesStored,protocols}],runtime:{version,goVersion,uptimeSeconds,goroutines,heapAllocBytes,outboxProcessed,outboxFailed,…}}` |
| GET | /admin/health | SA | `{status: ok|degraded|down, problems[], database{ok,latencyMs,maxConns,acquiredConns,idleConns}, outbox[], jobs[], modules[], disks[{purpose,path,freeBytes,totalBytes,freePercent}]}` |
| GET | /admin/jobs | SA | scheduler state |
| POST | /admin/jobs/{name}/run | SA | synchronous run → `{name,ran,status,error?,durationMs}`; 404 unknown, 409 when another instance holds the job lock |
| GET | /admin/outbox | SA | `{consumers:[{consumer,pending,leased,dead,lagSeconds}],processed,failed}` |
| POST | /admin/outbox/{consumer}/requeue | SA | dead → pending; `{consumer,requeued}` |
| GET | /admin/backups | SA | `{items:[{name,size,createdAt,sha256}]}` newest first |
| POST | /admin/backups | SA | 201 BackupInfo; 412 without `backup.passphrase`; 409 when a backup/restore runs |
| GET | /admin/backups/{name}/download | SA | encrypted file, `Range` supported |
| DELETE | /admin/backups/{name} | SA | 204 |
| POST | /admin/backups/{name}/restore | SA | `{confirm:"RESTORE <name>"}` → `{name,restoredAt,durationMs,restartRequired:true}`; 422 wrong phrase / authentication failure |

SA = `Principal.ServerAdmin` (not readonly); A = tenant admin. Unauthenticated → 401,
other roles → 403. Backup names must match `^trackcore-\d{8}T\d{6}Z(-\d{1,3})?\.tcbk$`
(anything else → 404, so no path traversal).

## Outbox consumers

| Name | Topics | Purpose |
|---|---|---|
| `admin.stats` | `position.created` | concurrency 8 (distinct device partitions in parallel). One counter row per (tenant, UTC day, device, protocol) in `admin_device_day_stats` — no hot row: the outbox partitions by device, so no two workers update the same row; `GET /admin/statistics` aggregates at query time (messagesStored = sum, activeDevices = count(DISTINCT device), protocols = sum per protocol; output unchanged). Exactly-once via the `admin_stats_events` ledger (keyed by envelope id) in the same transaction; malformed envelopes → permanent failure. Verified by `TestStatsConsumerParallelNoHotRow` (120 devices × 12 positions of one tenant through the real outbox with `lock_timeout=25ms`, zero failures, exact counts, parallel redelivery). |

## Jobs

| Name | Every | Purpose |
|---|---|---|
| `admin.stats-retention` | 24 h | delete statistics older than 730 days, dedupe ledger older than 14 days |
| `admin.backup` | `backup.schedule` (only when > 0 and `backup.passphrase` set) | encrypted backup, then keep newest `backup.keep` and sweep stale temp files |

## Configuration used

`backup.path`, `backup.passphrase` (secret ref: value/env/file), `backup.schedule`,
`backup.keep`, `backup.pgDumpPath`, `backup.pgRestorePath`, `backup.psqlPath`
(default `psql`; when empty, the psql next to pg_restore), `database.migrateDsn`
(owner DSN; falls back to `database.dsn`), `server.dataDir`, `media.path` (disk health), `modules`, `map.*`,
`geocoder.*`, `security.registration`, `oidc.defaultTenant` (settings defaults).
The runtime image needs `postgresql-client` (pg_dump, pg_restore, psql) matching
the server major version.

## Tables

* Owned (migrations `migrations/02400_admin.sql`, `02401_admin_device_stats.sql`):
  `admin_device_day_stats` (tenant, day, device, protocol, messages; nil device id = device-less
  or pre-02401 aggregate rows), `admin_stats_events` (tenant RLS). 02401 migrates the former
  `admin_position_stats`/`admin_active_devices` rows into `admin_device_day_stats` and drops them.
* Writes platform-owned tables as their designated store: `server_settings`,
  `module_state`; reads `audit_log`, `tenants` (counts) and writes `audit_log`
  through `core/audit` (server-level rows have `tenant_id NULL`).
* No other module's tables are read; device counts come from `contracts.DeviceDirectory`.

## Audit actions

`settings.update`, `module.enable`, `module.disable`, `job.run`, `outbox.requeue`,
`backup.create`, `backup.download`, `backup.delete`, `backup.prune`,
`backup.restore.start`, `backup.restore` — all server-level (visible to server admins only).

## Known limitations

* User counts are not reported (contracts.UserDirectory has no count/list).
* Upstream Statistics fields without a TrackCore source (requests, mailSent,
  smsSent, geocoderRequests, geolocationRequests, activeUsers) are not reported;
  see Prometheus metrics instead.
* Restore replaces schema `public` only (all TrackCore objects live there).
