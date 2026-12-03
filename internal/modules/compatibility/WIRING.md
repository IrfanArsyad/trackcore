# compatibility — wiring (TC-29)

Traccar 6.17.0 (pinned `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`) compatible REST
adapter (`/api/*`), WebSocket adapter (`/api/socket`), `traccar.xml` translator and the
offline Traccar database importer. Module id `compatibility`, version 1.0.0,
`Required: false`, dependencies `["foundation"]`, owned tables `import_batches`,
`import_id_map`, `import_checkpoints` (migration `migrations/02500_compatibility.sql`).

## Constructor

```go
compat := compatibility.New(compatibility.Deps{
    DB:           db,                          // *database.DB — ADR-012 legacy-id lookups + /api/health
    Auth:         idSvc,                       // auth.Authenticator (identity Service)            [required]
    CSRFToken:    idSvc.CSRFToken,             // forwards the session CSRF token to the native API [required with identity Middleware]
    DeviceAccess: devSvc,                      // auth.DeviceAccess — /api/socket filtering
    Bus:          bus,                         // *eventbus.Bus — /api/socket live updates (optional)
    Config:       cfg,                         // server.enableTraccarApi, server.publicUrl, security.allowedOrigins, tracking.wsRevalidateEvery
    Version:      build.Version,               // reported as server.attributes.trackcoreVersion
    NativePrefix: "",                          // "" when SetNative gets the /api/v1 router itself
    Log:          log,
})
registry.MustRegister(compat)                  // module.Module + module.RootRouter
// after buildHTTP (the /api/v1 router exists):
compat.SetNative(app.native)                   // late setter: the chi router mounted at /api/v1
```

`internal/app` already has the hooks: append the module to `a.extras` (optional
modules) and register `afterHTTPHooks = append(afterHTTPHooks, func(a *App) { compat.SetNative(a.native) })`.
`RootRoutes` is called by `Registry.MountRoutes(Mounts{Root: r})` before `/api/v1` is
mounted; the module only registers explicit upstream paths (never `/api/*` wildcards,
never `/api/v1/*`). With `server.enableTraccarApi: false` nothing is mounted.

### The native handler (`SetNative`)
* Must serve the native routes **relative to `/api/v1`** (the `api` chi router of
  `buildHTTP`). The production router with `identity.Service.Middleware` works as is:
  every in-process request carries the caller's original credential (session cookie
  or Bearer token) plus the session CSRF token (`Deps.CSRFToken`), so native
  authentication, CSRF and authorization run exactly as for native clients. The
  principal is also stored with `auth.WithPrincipal` (a context-trusting router works too).
* The upstream request's chi route context is reset before the native call.

## Routes (all under the server root)
Every operation of `parity/upstream/api.csv` (117) is mounted; per-operation status,
test and notes are in `COVERAGE.csv` (**107 SUPPORTED, 10 UNSUPPORTED → 501 text/plain
"Unsupported by TrackCore: <reason>"**). Plus `GET /api/socket` (WebSocket).

| Upstream | Native translation |
|---|---|
| `POST /api/session` (form email/password/code) | `Authenticator.Login` (sets `tc_session`), user from `GET /account`; TOTP → 401 `WWW-Authenticate: TOTP` |
| `GET /api/session[?token=]` | `Authenticator.LoginToken` / current session; 404 without session (upstream) |
| `DELETE /api/session` | `Authenticator.Logout` |
| `POST /api/session/token[/revoke]` | `POST /tokens` / `DELETE /tokens/{id}` (TrackCore `tct_` tokens) |
| `GET /api/session/openid/{auth,callback}` | 303 → `/api/v1/session/oidc/{login,callback}` |
| `GET/PUT /api/server`, `/server/geocode`, `/server/timezones` | `/server/info` (+ `/admin/settings` for server admins), `PUT /admin/settings`, `/location/geocode`, tzdata list |
| users, devices, groups, geofences, calendars, computed attributes, drivers, maintenance, orders, notifications, saved commands (`GET`/`POST`/`GET {id}`/`PUT {id}`/`DELETE {id}`) | native collections (`/users`, `/devices`, `/groups`, `/geofences`, `/calendars`, `/attributes/computed`, `/drivers`, `/maintenance`, `/orders`, `/notifications`, `/commands/saved`); lists drained page by page (cap 100 000); `?userId/groupId/deviceId` via `GET /permissions` links; `keyword`, `limit`, `offset`, `excludeAttributes`, devices `id`/`uniqueId` |
| `PUT /api/devices/{id}/accumulators` | `PUT /positions/accumulators/{uuid}` |
| `GET/DELETE /api/positions`, `DELETE /api/positions/{id}`, `/positions/{kml,csv,gpx}` | `/positions`, range delete (single position = `[fix, fix+1µs)`), `/history/export?format=` |
| `GET /api/events/{id}` | `/events/{uuid}` |
| `/api/permissions[/bulk]` | `/permissions[/bulk]` (key order preserved: first key = owner) |
| `/api/commands/send`, `/commands/types` | `/commands/saved?deviceId=`, `POST /commands/send` (random `Idempotency-Key`, 202 when queued offline / pending approval), `/commands/types` |
| `/api/notifications/{types,notificators,test,test/{n}}` | `/notifications/{types,channels,test}` |
| `/api/reports/{combined,route,events,geofences,summary,trips,stops}[/{xlsx}]` | `/reports/{kind}` (`format=xlsx`; `mail` → 501) |
| `POST /api/share/{device,group}` (form `deviceId`/`groupId`, `expiration`) | `POST /shares` → share token as text; the UI routes `/?token=<share token>` to `/share/<token>` (read-only public page instead of upstream's temporary user) |
| `/api/statistics`, `/api/audit`, `/api/health` | `/admin/statistics`, `/admin/audit`, database ping |
| `/api/password/{reset,update}`, anonymous `POST /api/users` | `/password/{reset,update}`, `/register` |

### Authentication (upstream SecurityRequestFilter semantics)
Session cookie, `Authorization: Bearer <tct_ token>`, `Authorization: Basic` on every
request (verified with `Authenticator.Login`; the session is cached in memory under an
HMAC of the credentials for 5 min so Basic clients do not create a session per
request), `?token=` on the socket upgrade. CSRF: upstream clients send no CSRF token,
so for cookie sessions on unsafe methods the adapter rejects cross-site browser
requests (`Origin` not same host/`server.publicUrl`/`security.allowedOrigins`, or
`Sec-Fetch-Site: cross-site`, → 403) and forwards the session CSRF token natively.
Cookie WebSocket handshakes with a foreign `Origin` are rejected (403).

### Errors (ResourceErrorHandler semantics)
401 `HTTP 401 Unauthorized` (+ `WWW-Authenticate: Basic realm="api"` for `Accept: text/html`);
native 404 → admins 404, others 400 `"<Type> access denied"` (no existence leak);
native 403 → 400 with message; 422/409/415 → 400 text with field details;
429/413/5xx passed through; malformed JSON → 400.

### Id mapping (ADR-012 read-only exception, `ids.go`)
Upstream numeric `id` = native `legacyId`. `LegacyTables` is the complete whitelist:
`users, devices, device_groups, geofences, calendars, computed_attributes, drivers,
maintenances, notifications, saved_commands, orders, events, commands` — only
`(tenant_id, id, legacy_id)` are read, always in the principal's tenant scope
(`database.Tenant`), cached per request/socket. Position ids are the native ids.
Unknown or foreign ids behave like missing objects.

### Units and shapes
| Field | Upstream | Native |
|---|---|---|
| `speed` (positions, reports `averageSpeed`/`maxSpeed`) | knots | m/s (`protocol.KnotsFromMps` ratio 1.94384) |
| `attributes.speedLimit` (devices, groups, geofences) | knots | m/s (geofences: `speedLimit` field) |
| `attributes.distance/totalDistance` (positions) | attributes | `distance`/`totalDistance` fields (m) |
| report `duration`, `engineHours`, `startHours`, `endHours` | ms | s |
| times | `2006-01-02T15:04:05.000+00:00` | RFC 3339 UTC |
| geofence `area` | WKT (lat lon) | `area` (+ `width` from `attributes.polylineDistance`) |
| calendar `data` | base64 iCalendar | iCalendar text |
| computed attribute `expression` | JEXL (input) | CEL via `POST /attributes/computed/convert-jexl`; unsupported JEXL → 400 with diagnostics; stored CEL echoed unchanged is kept |
| notification `notificators` | comma list | `channels[]` |
| user `administrator` / `userLimit != 0` | booleans | role `admin` / `manager`; `map`, `coordinateFormat`, `speedUnit`… → preferences; `latitude/longitude/zoom/poiLayer/disableReports/fixedEmail/login` → attributes `traccar.*` |
| missing references | `0` | `null` |

### WebSocket `/api/socket` (AsyncSocket)
Snapshot `{"positions":[latest of visible devices]}` on open, then one message per
update: `{"positions":[..]}` (position.live, latest only), `{"devices":[..]}`
(device.status / device.changed), `{"events":[..]}` (event.created); `{}` keepalive
every `Deps.KeepAlive` (30 s). Filtering: envelope tenant + `DeviceAccess.VisibleDevices`
(refreshed on permissions.changed / user.changed / device.changed and every
`tracking.wsRevalidateEvery`); `session.revoked` closes with 1008, `Revalidate`
failure closes with 1008, `Stop` closes with 1001, a full queue (512) closes the
connection (the client reconnects and gets a new snapshot). `{"logs":true}` is
accepted, log streaming is not offered.

## CLI entry points (cmd/trackcore)

```go
// trackcore convert-config [-out trackcore.yaml] [-report r.md] [-format md|json] [-strict] traccar.xml
err := compatibility.ConvertConfigMain(ctx, args, os.Stdout)

// trackcore import-traccar -config trackcore.yaml plan|run|resume|reconcile|rollback|status [flags]
a, _ := app.Open(ctx, cfgWithOwnerDSN, log, build)        // assemble only, do not Run (no listeners)
native, _ := compatibility.NativeFromRegistry(a.Registry) // context-principal router, in-process only
err := compatibility.ImportMain(ctx, args, os.Stdout, compatibility.ImportDeps{
    DB:            a.DB,                        // MUST be opened with database.migrateDsn (owner credentials, ADR-013)
    Native:        native,
    Devices:       a.Devices.Service.Directory(), // optional: uniqueId conflicts in plans, lastUpdate restore
    Migrations:    migrations.FS,               // target schema check
    RetentionDays: cfg.Tracking.RetentionDays,  // positions older than the window are skipped (reported)
    Log:           log,
})
```

Importer flags: `--source-dsn` (or `TRACCAR_SOURCE_DSN`; PostgreSQL URL/key-value or
MySQL `user:pass@tcp(host:3306)/db`), `--dialect`, `--tenant` (UUID or name; `run`
creates a missing tenant), `--batch`, `--credentials preserve|reissue`,
`--legacy-ids preserve|remap`, `--history`, `--batch-size`, `--source-tz`,
`--server-admins`, `--invalid-email-domain`, `--allow-schema`, `--report`, `--format md|json`,
`--sample`. Semantics: ADR-013 and `import*.go` headers. Source opened read-only
(`default_transaction_read_only` / `SET SESSION TRANSACTION READ ONLY`).

## Config keys
`server.enableTraccarApi` (gate, default true), `server.publicUrl`,
`security.allowedOrigins` (cross-site policy), `tracking.wsRevalidateEvery` (socket),
`tracking.retentionDays` (importer). The translator maps traccar.xml to every config
section (see `configconv.go` `keyRules`; report statuses mapped/converted/secret/
admin-setting/device-attribute/import-source/unsupported/unknown/invalid).

## Task → tests
| Task | Tests |
|---|---|
| TC-29-001 contract tests | `TestUpstreamContract` (one subtest per supported operation), `TestCoverageComplete` (117 ops: mounted, covered, reasons), `TestUnsupportedRoutes` |
| TC-29-002 REST adapter | `TestUpstreamContract`, `TestAuthenticationModes`, `TestErrorMapping`, `TestListFiltersAndPrincipalForwarding`, `TestUnitConversionsAndTimes`; full stack: `tests/compat` `TestManagerLoginFlow`, `TestCrossTenantDenied` |
| TC-29-003 WebSocket | `TestSocketEnvelope`; full stack: `TestManagerLoginFlow`, `TestCrossTenantDenied` |
| TC-29-004 Client & Manager | `tests/compat` `TestTraccarClientOsmAnd` (query GET, form POST, JSON body through `protocols/osmand`), `TestManagerLoginFlow` (login, server, devices, positions, socket, commands, reports, token, Basic, logout) |
| TC-29-005 config translation | `TestConvertConfigStatusesAndUnits`, `TestConfigInventoryClassified`, `TestConvertConfigMain` |
| TC-29-006/007 importer | `tests/compat` `TestImportTraccarDatabase`, `TestImportIntoExistingTenantRollback`, `TestDifferentialImport` (real Traccar PostgreSQL and MySQL databases) |
| TC-29-008 dry run / reconcile / rollback | `TestImportTraccarDatabase` (plan, reconcile checks, resume idempotency, tenant rollback), `TestImportIntoExistingTenantRollback` (object rollback, idempotent), `TestImportFailurePaths` |
| TC-29-009 differential | `tests/compat` `TestDifferentialReference`, `TestDifferentialImport` → `tests/compat/report/*.md|json` |

```
~/.local/bin/tcenv "go test -race ./internal/modules/compatibility/..."
TRACKCORE_TEST_DATABASE_URL=postgres://trackcore:trackcore@127.0.0.1:55432/trackcore?sslmode=disable \
  ~/.local/bin/tcenv "go test -race ./tests/compat/..."
# differential (isolated reference containers, synthetic data only):
docker run -d --name tc-ref-traccar -p 127.0.0.1:18082:8082 -p 127.0.0.1:15055:5055 \
  -v $PWD/traccar.xml:/opt/traccar/conf/traccar.xml:ro traccar/traccar:6.17.0   # geocoder.enable=false
TRACKCORE_TEST_DIFF=1 ... go test -run 'TestDifferential' ./tests/compat/
```

## Known gaps / requested core changes
* Unsupported operations (COVERAGE.csv): admin impersonation, device images, upstream
  share tokens, server file/gc/cache/reboot, notificator free-form send, device list
  report, HLS streaming; e-mailed reports (`/reports/*/mail`).
* `POST /api/session/token` and `POST /api/users/totp` need a cookie session
  (identity `requireSession`); Bearer-token principals get 400.
* Admins list every tenant object (upstream: linked objects unless `all=true`).
* Computed attributes are returned as stored CEL (no JEXL round-trip).
* Differential run (`tests/compat/report/diff-report.md`): no open differences; the
  remaining accepted ones are centimetre-precision distances (and the derived trip
  `averageSpeed`), configuration-driven server defaults and catalogues (event types,
  notification channels), never-connected devices `unknown` vs `offline`, and the 404
  body. The earlier gaps (positions `geofenceIds`, status events, overspeed minimal
  duration, trip start, summary `averageSpeed`, geofence report, OsmAnd `custom`) were
  closed in their modules.
* Requested core/contract changes: (1) a read-only `contracts.LegacyIDs` resolver
  (would replace the ADR-012 direct lookups); (2) `auth.Authenticator` Basic
  verification without creating a session; (3) public admin settings (announcement,
  readonly flags) in `/server/info` for non-server-admins; (4) native multi-device
  latest positions (`GET /positions?deviceId=a&deviceId=b`).
