# forwarding — wiring (TC-23)

Package `trackcore/internal/modules/forwarding`. Manifest id `forwarding`,
optional (`Required: false`), dependencies `positions`, `events`.

## Construction

```go
fwd := forwarding.New(forwarding.Deps{
    DB:        db,                 // *database.DB (runtime role)
    Access:    identityAccess,     // auth.Access (GrantOwner/RevokeObject for auth.ObjForwarder); optional
    Devices:   devicesModule.Service, // contracts.DeviceDirectory (payload device, group filters); optional
    Positions: positionsReader,    // contracts.PositionReader (event payload position); optional
    Egress: egress.Policy{         // from cfg.Egress
        AllowPrivate: cfg.Egress.AllowPrivate, AllowHosts: cfg.Egress.AllowHosts,
        DenyHosts: cfg.Egress.DenyHosts, Timeout: cfg.Egress.Timeout.Duration,
        MaxResponseBytes: cfg.Egress.MaxResponseBytes},
    Metrics: m,                    // *metrics.Metrics; uses Forwarded{type,status}; optional
    Log:     log,
    // tunables (defaults): QueueMaxPerForwarder 10000, MaxAttempts 10,
    // BackoffBase 2s, BackoffMax 10m, Concurrency 8, BatchSize 100,
    // PollInterval 1s, LeaseTTL 2m, DeliveryRetention 7d
})
registry.MustRegister(fwd)
```

The module implements `module.Module` (Start launches the delivery worker,
Stop drains it; leased items are re-leased after `LeaseTTL`), `module.Router`,
`module.ConsumerProvider`, `module.JobProvider`. There are no config keys of
its own; it relies on `egress.*`.

## Outbox consumers

| Consumer | Topic | Effect |
|---|---|---|
| `forwarding.positions` | `position.created` | enqueue for enabled `positions` and `raw` forwarders (device/group filter) |
| `forwarding.events` | `event.created` | enqueue for enabled `events` forwarders (device/group/type filter) |

Handlers are idempotent (`UNIQUE(forwarder_id, event_id)`); envelopes without
tenant/id are permanent failures.

## Jobs

| Name | Every | Purpose |
|---|---|---|
| `forwarding.deliveries.purge` | 1h | delete delivery-log rows older than `DeliveryRetention` (batches of 5000) |

## Routes (authenticated, under `/api/v1`) — for `contracts/openapi.json`

| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | `/forwarders?limit=&cursor=` | tenant admin | list `View` (secrets masked) |
| POST | `/forwarders` | tenant admin | create, 201 |
| GET | `/forwarders/{id}` | tenant admin | counters: queueDepth, deliveredCount, failedCount, deadCount, droppedCount, skippedCount |
| PUT/PATCH | `/forwarders/{id}` | tenant admin | partial update; absent secret = keep, `""`/null = clear (audited as `*SecretCleared`) |
| DELETE | `/forwarders/{id}` | tenant admin | 204; deletes queue + log (FK cascade) |
| POST | `/forwarders/{id}/test` | tenant admin | synchronous synthetic delivery → `{success, httpStatus, latencyMs, error}` (logged with `test: true`, audited) |
| GET | `/forwarders/{id}/deliveries?limit=&cursor=` | tenant admin | newest first |

Body (`Input`): `name, type (json|url|tcp|udp), data (positions|events|raw), url, address (host:port),
enabled, deviceIds[], groupIds[], eventTypes[], authType (none|header|basic|bearer), authUsername,
authSecret (write-only), signingSecret (write-only, ≥16 chars), timeoutMs (100..60000), maxQueue (1..1e6), attributes`.

Valid combinations: `json`+`positions|events`, `url`+`positions`, `tcp|udp`+`raw`.

## Authorization matrix

| Actor | Result |
|---|---|
| unauthenticated | 401 |
| non-admin role (manager/operator/viewer) | 403 |
| read-only admin | 403 |
| admin of another tenant | 404 (no existence leak) |
| tenant admin | full access to own tenant's forwarders |

## Security

* SSRF: http(s) URLs validated with `egress.Policy.ValidateURL` at create/update
  and before each request; requests use `Policy.Client()` (dial-time IP check,
  redirect re-validation). Raw TCP/UDP addresses are validated with the same
  policy and dialled through `Policy.Dialer()`. Blocked destinations are
  permanent failures.
* Secrets (`authSecret`, `signingSecret`) are stored in `forwarders` and never
  serialised (`json:"-"`; API exposes `authSecretSet` / `signingSecretSet`).
  They are stored in plaintext in the database (protect DB backups; backups are
  encrypted by the admin module).
* Audit: `forwarder.create|update|delete|test` (destination without query string).
  `forwarder.update` details carry `authSecretChanged` / `signingSecretChanged`
  (field present) and `authSecretCleared` / `signingSecretCleared` (a stored
  secret was removed by sending `""`/null — the UI's explicit "Remove signing
  secret" switch); secret values are never audited.

## Web UI contract

* The event-type filter is `web/src/modules/events/eventTypes.ts` `EVENT_TYPES`,
  the UI copy of `contracts.EventTypes`; delivery statuses (`success|failure|dead`)
  and kinds (`position|event|raw`) are localised by value
  (`web/src/modules/forwarders/forwarder.ts`). `weblists_test.go` fails when
  either drifts from the Go constants.

## Owned tables / migration

`migrations/02100_forwarding.sql`: `forwarders`, `forwarding_queue`,
`forwarding_deliveries` (all tenant RLS, FK to `tenants`).

See `FORMATS.md` for the upstream format inventory and payloads.
