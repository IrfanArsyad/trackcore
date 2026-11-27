# identity — wiring notes (TC-02)

Module id `identity`, version 1.0.0, `Required: true`, dependencies `[]`
(platform is core). Migration `migrations/00100_identity.sql`.

## Constructor

```go
links := auth.NewLinks()                       // shared permissions registry
id := identity.New(identity.Deps{
    DB:         db,                            // *database.DB (required)
    Config:     cfg,                           // config.Config (required)
    Bus:        bus,                           // *eventbus.Bus (optional; live events)
    Links:      links,                         // *auth.Links (required for /permissions)
    Mailer:     notifications.Mailer(),        // contracts.Mailer (optional; nil = no reset mails)
    HTTPClient: nil,                           // optional OIDC client; default egress.Policy{cfg.Egress}.Client()
    Version:    buildVersion,                  // GET /server/info
    Log:        log,                           // *slog.Logger (optional)
    Now:        nil,                           // func() time.Time (optional, tests)
})
svc := id.Service                              // *identity.Service
```

### Late-binding setters (devices depends on identity)

```go
dev := devices.New(devices.Deps{Access: id.Service, ...})
id.Service.SetDeviceAccess(dev.Service)              // auth.DeviceAccess
id.Service.SetDeviceDirectory(dev.Service.Directory()) // contracts.DeviceDirectory
```

Without them identity still works, but group-derived device visibility in
`Access.CanRead(device)`, group ancestry for `CanRead(group)`, device/group
existence checks in `/permissions` and group inheritance in
`UserDirectory.UsersForDevice` are unavailable.

## Contracts implemented

| Interface | Implementation |
|---|---|
| `auth.Access` | `id.Service` (permission graph on `user_links`) |
| `auth.Authenticator` | `id.Service` (sessions, API tokens, CSRF, Revalidate) |
| `contracts.UserDirectory` | `id.Service.Directory()` |
| `module.Router` / `module.PublicRouter` | `id` |
| `module.LinkProvider` | `id.Links()` — user→X for every `auth.AllObjectTypes` (user→user = manager link), with `Link`, `Unlink`, `List` and `ListOwners` |
| `module.JobProvider` | `id.Jobs()` |

Extra exported API: `Service.BootstrapAdmin(ctx, email, name, password, tenantName) error`
(CLI subcommand; 409 once any user exists), `Service.CSRFToken(ctx, p)` (for
adapters rendering their own session responses), `Service.SetupRequired(ctx)`,
`Service.Cleanup(ctx)`, `IsWebSocketUpgrade(r)`, constants `CookieName`
(`tc_session`), `CSRFHeader` (`X-CSRF-Token`), `APITokenPrefix` (`tct_`),
`LegacyHash`/`LegacySHA1Hash` (upstream PBKDF2 format, for migration tooling).

## Contracts consumed

`contracts.Mailer` (optional), `auth.DeviceAccess` and
`contracts.DeviceDirectory` (setters), `*auth.Links` (all modules' link
handlers), `*eventbus.Bus`.

## Wiring requirements

* **Link registry:** wiring must register every `LinkProvider` (including
  identity's own `id.Links()`) into the same `*auth.Links` passed as
  `Deps.Links`. Identity does not self-register (duplicates panic).
* **Routes:** `PublicRoutes` and `Routes` both register `/session` (POST is
  public, GET/DELETE authenticated). Mount them as `Group`s of the same
  `/api/v1` router (`module.Mounts.Public` / `.Authed` built with `r.Group`),
  not as two separate `Mount`s. Routes are registered flat for this reason.
  The authenticated group must use `id.Service.Middleware`; the WS group too.
* `httpx.ClientIPMiddleware` must run before identity routes (brute-force
  counters, rate limits, audit IP, session IP).
* `Module.Start` announces the setup token while no user exists.

## Routes (`/api/v1`)

Public (each rate limited per IP with `httpx.KeyedLimiter`):
`GET /server/info`, `POST /setup`, `POST /session`, `GET /session/oidc/login`,
`GET /session/oidc/callback`, `POST /password/reset` (always 202),
`POST /password/update`, `POST /register`.

Authenticated: `GET|DELETE /session`, `GET|PUT /account`,
`PUT /account/password`, `POST|PUT|DELETE /account/totp`, `GET|POST /tokens`,
`DELETE /tokens/{id}`, `GET /sessions`, `DELETE /sessions/{id}`,
`GET|POST /users`, `GET /users/defaults` (A), `GET|PUT|DELETE /users/{id}`, `DELETE /users/{id}/totp`, `GET|POST /tenants`,
`GET|PUT|DELETE /tenants/{id}` (server admin), `GET|POST|DELETE /permissions`,
`POST|DELETE /permissions/bulk` (≤ 1000 entries, atomic).

`GET /permissions` has two modes: `?ownerType=&ownerId=[&propertyType=]` lists
an owner's links (handlers with `List`); `?propertyType=&propertyId=[&ownerType=]`
lists every owner of one property across all registered link kinds that
provide `ListOwners` (kinds without it are skipped). The property must be
readable by the caller; non-admins only see owners they can read (users:
themselves and users they manage).

Login (`POST /session`) and password/TOTP changes return
`{user, csrfToken, method, expiresAt, totpSetupRequired?}`; cookie sessions
must send `X-CSRF-Token: <csrfToken>` on POST/PUT/PATCH/DELETE. Bearer API
tokens are exempt. `?token=<api token>` is accepted only on WebSocket
upgrade requests. Cookie WebSocket handshakes with a foreign `Origin` are
rejected (allowed: request host, `server.publicUrl`, `security.allowedOrigins`).

## Events (live bus, published after commit)

| Topic | Payload | When |
|---|---|---|
| `permissions.changed` | `PermissionsChanged{UserIDs, All}` | permission link changes (owner user + its managers; `All` for non-user owners, tenant suspension), role changes, manager creates a user, user deleted (its managers) |
| `session.revoked` | `SessionRevoked{UserID, SessionID, TokenID}` | logout / session revoke (`SessionID` = session UUID = `Principal.SessionID`), every session of the user, revalidate all its connections (`SessionID` empty, `TokenID` nil: password change/reset, TOTP enable, disable, role/serverAdmin change, delete, tenant suspend/delete), API token revoked (`TokenID` set, `SessionID` empty; compare with `Principal.TokenID`) |
| `user.changed` | `UserChanged{UserID, Op}` | create / update (incl. flags, preferences) / delete |

No durable outbox consumers; no consumers registered by identity.

### WebSocket revalidation (TC-02-012) — how tracking consumes this

1. Authenticate the upgrade with `Authenticator.Middleware` (cookie or
   `?token=`); keep the `*auth.Principal` per connection.
2. Subscribe to `session.revoked`, `user.changed`, `permissions.changed`.
   For every connection of an affected user (or of the whole tenant when
   `All`), call `Authenticator.Revalidate(ctx, p)`:
   * error → close the connection (user disabled/expired/deleted, tenant
     suspended, session or token revoked/expired, TOTP restriction);
   * success → replace the principal (fresh role/flags/quotas) and
     recompute visible devices (`DeviceAccess.VisibleDevices`), sending a new
     snapshot when the visible set changed.
3. Additionally revalidate every `tracking.wsRevalidateEvery` (events are
   best effort; the bus drops on overflow).

## Jobs

`identity.cleanup` every 10 min (RunAtStart): deletes expired/idle sessions,
API tokens 30 days after expiry, used/expired reset tokens, expired OIDC
states and stale brute-force counters.

## Config keys

`security.sessionTtl`, `sessionIdle`, `secureCookies`, `cookieDomain`,
`argon2MemoryKiB`, `argon2Iterations`, `argon2Threads`, `loginMaxAttempts`,
`loginLockout` (lock duration and counting window; per-IP threshold is
3 × `loginMaxAttempts`), `tokenMaxTtl`, `passwordMinLength`, `resetTokenTtl`,
`registration`, `registrationTenant`, `setupToken`, `allowedOrigins`, `totpEnforce`;
`oidc.enabled`, `issuer`, `clientId`, `clientSecret`, `redirectUrl`, `scopes`,
`force`, `autoRegister`, `linkByEmail`, `adminGroup`, `allowGroup`,
`groupsClaim` (default `groups`; also requested as scope when a group policy is set),
`defaultTenant` (UUID or name); `server.dataDir` (setup-token file),
`server.publicUrl` (reset links, WS origin); `egress.*` (OIDC HTTP client);
`map.*` (server info); `tracking.defaultTenant` (registration fallback).

## Behaviour notes

* Default tenant for self-registration: admin setting `registration.tenantId`, then
  `security.registrationTenant`, then `oidc.defaultTenant`, then `tracking.defaultTenant`,
  then the single existing tenant; otherwise 503.
  Self-registered users get the admin setting `registration.defaultRole` (default
  `operator`; `admin` is never granted) and no linked objects.
* Admin settings (`Deps.Settings`, optional, see `policy.go`) override static
  config: `registration` (on/off, still off under `oidc.force`),
  `registration.defaultRole`, `registration.tenantId`, `limits.deviceLimit`
  (device quota of new accounts) and `limits.userLimit` (user quota of new
  managers). Defaults apply to self-registration, OIDC auto-registration and
  admin-created accounts without explicit quotas; manager-created users still
  inherit the manager's device quota and get userLimit 0. `GET /users/defaults`
  (tenant admins only) returns `{deviceLimit, userLimit}` = the two settings so the
  web user form can prefill them; the form omits unchanged values on create so
  the role-aware server default (`quotasFor`) applies.
* `security.totpEnforce`: users without TOTP get a restricted session usable
  only for `/session` and `/account/totp`; enabling TOTP rotates it into a
  normal session. Every other authenticated request answers 403 with the
  stable code `totp_setup_required`; the web UI routes such sessions to its
  enrolment page (`/setup-2fa`). `DELETE /account/totp` is refused while
  enforced. `POST /account/totp` returns `{secret, url, qrCode}` (qrCode is a
  PNG data URI rendered with the QR encoder bundled by pquerna/otp).
* `DELETE /users/{id}/totp` (lost authenticator): same authorization as
  updating that user (tenant admin, or the managing manager; never above the
  caller's role; server administrators only by server administrators; not
  for oneself), 404 outside the caller's tenant/managed set, 409 when no
  second factor exists. Clears secret and pending enrolment, revokes all the
  user's sessions, audits `user.totp_reset`. OIDC logins are not subject to TOTP (IdP handles MFA).
* OIDC admin-group sync applies only to accounts provisioned by OIDC
  (upstream "fixedEmail" semantics); the last active admin is never demoted.
* TOTP secrets are stored unencrypted in `users.totp_secret` (no key
  management facility in core yet).
