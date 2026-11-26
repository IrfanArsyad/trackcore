# Forwarding format inventory (TC-23-002)

Baseline: Traccar v6.17.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`
(`src/main/java/org/traccar/forward/*`, `MainModule.providePositionForwarder` /
`provideEventForwarder`, `config/Keys.java` `forward.*`, `event.forward.*`,
`server.forward*`).

Upstream configures **one global** forwarder per kind in `traccar.xml`
(plus a per-device `forward.url` attribute for the json type). TrackCore
replaces that with **per-tenant forwarder objects** managed by tenant
administrators through `/api/v1/forwarders`; any number per tenant, each with
its own filters, authentication, signing, timeout and queue bound.

## Inventory

| Upstream | Key / class | TrackCore | Notes |
|---|---|---|---|
| Position `url` (default) | `forward.type=url`, `PositionForwarderUrl` | **supported** — `type: url`, `data: positions` | HTTP GET of the expanded template. All upstream placeholders ported (see below). |
| Position `json` | `forward.type=json`, `PositionForwarderJson` | **supported** — `type: json`, `data: positions` | HTTP POST `{position, device}`. TrackCore native JSON (camelCase, SI units, UUID ids) — not the upstream Jackson model. |
| Position `amqp` | `PositionForwarderAmqp` | unsupported | No broker dependencies (docs/00-architecture.md: no mandatory brokers). Use `json` → broker HTTP bridge. |
| Position `kafka` | `PositionForwarderKafka` | unsupported | Same rationale; Kafka REST proxy works with `json`. |
| Position `mqtt` | `PositionForwarderMqtt` | planned | Candidate for a future `mqtt` type (needs dependency review). |
| Position `redis` | `PositionForwarderRedis` | unsupported | Redis is not a TrackCore dependency. |
| Position `wialon` | `PositionForwarderWialon` | planned | Wialon IPS over TCP; can be built on the raw TCP transport. |
| Event `json` (default) | `event.forward.type=json`, `EventForwarderJson` | **supported** — `type: json`, `data: events` | HTTP POST `{event, position, device}`; optional `eventTypes` filter. |
| Event `amqp` / `kafka` / `mqtt` | `EventForwarder*` | unsupported / planned (mqtt) | As above. |
| Raw network forward | `server.forward`, `NetworkForwarder` | **supported** — `type: tcp` or `udp`, `data: raw` | See *Raw forwarding*. |
| `forward.header` | header lines | **supported** — `authType: header` | Same `Name: value` per line syntax. |
| `forward.retry.*` | in-memory retry | **supported, persistent** | Durable queue, survives restarts; see *Queue*. |

## Placeholders (`type: url`)

Ported from `PositionForwarderUrl.formatRequest` with identical encoding rules
(`java.net.URLEncoder` form encoding for `{name}`, `{address}`, `{attributes}`;
Java `Double.toString` number formatting):

| Placeholder | Value |
|---|---|
| `{name}` | device name (URL-encoded) |
| `{uniqueId}` | device identifier |
| `{status}` | device status `online`/`offline`/`unknown` |
| `{deviceId}` | numeric legacy device id (upstream-compatible); UUID when unknown |
| `{deviceUuid}` | *TrackCore extension* — native device UUID |
| `{protocol}` | protocol name |
| `{deviceTime}`, `{fixTime}` | epoch milliseconds |
| `{serverTime}` | *TrackCore extension* — epoch milliseconds |
| `{valid}` | `true`/`false` |
| `{latitude}`, `{longitude}`, `{altitude}`, `{course}`, `{accuracy}` | decimal |
| `{speed}` | **knots** (as upstream; TrackCore stores m/s internally) |
| `{statusCode}` | OpenGTS code: `0xF841` alarm, `0xF020` speed < 1 kn, `0xF11C` moving |
| `{address}` | URL-encoded address; left untouched when the position has none (upstream behaviour) |
| `{attributes}` | URL-encoded JSON object of position attributes |
| `{gprmc}` | NMEA `$GPRMC` sentence with checksum |

Golden test: `TestFormatURLUpstreamVector` reproduces the upstream
`PositionForwarderUrlTest` expectation byte for byte.

## Payload examples

Position (`type: json`, `data: positions`):

```json
{"position":{"id":7,"tenantId":"…","deviceId":"…","protocol":"osmand","serverTime":"2025-03-04T05:06:07Z",
  "deviceTime":"2025-03-04T05:06:07Z","fixTime":"2025-03-04T05:06:07Z","valid":true,"outdated":false,
  "latitude":-6.3,"longitude":106.7,"altitude":0,"speed":5,"course":0,"accuracy":0,
  "attributes":{"ignition":true},"distance":0,"totalDistance":0},
 "device":{"id":"…","legacyId":42,"tenantId":"…","uniqueId":"fwd-a-1","name":"Truck A","status":"online",
  "disabled":false,"attributes":{},"createdAt":"…","updatedAt":"…"}}
```

Event (`type: json`, `data: events`): `{"event":{…contracts.Event…},"position":{…}|absent,"device":{…}}`.
Geofence and maintenance objects are referenced by `event.geofenceId` /
`event.maintenanceId` (upstream embeds the objects).

URL (`type: url`): `https://example.com/gps?id={uniqueId}&lat={latitude}&lon={longitude}&t={fixTime}`
→ `GET https://example.com/gps?id=fwd-a-1&lat=-6.3&lon=106.7&t=1741064767000`.

## HTTP request headers

* `User-Agent: TrackCore-Forwarder/1.0`
* `X-TrackCore-Event-Id: <uuid>` — the outbox envelope id; stable across
  retries, use it to deduplicate (delivery is at-least-once).
* `Content-Type: application/json` (POST; overridable through header auth like upstream).
* Authentication: `authType` `header` (static lines), `basic` (`authUsername` +
  `authSecret`), `bearer` (`Authorization: Bearer <authSecret>`).
* `X-TrackCore-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256(signingSecret, t + "." + payload)>`
  when `signingSecret` is set. Payload is the request body for POST and the
  full request URL for GET (`type: url`). Receivers should reject timestamps
  older than ~5 minutes (`forwarding.Verify` implements the check).

Any non-2xx response fails the attempt (upstream: `"HTTP code N"`); 4xx other
than 408/429 is permanent (dead-lettered immediately).

## Raw forwarding (`type: tcp|udp`, `data: raw`)

Upstream `server.forward` relays the exact bytes received on a protocol port to
`<host>:<same port>`. TrackCore forwards the original frame that decoders keep
in the position attribute **`raw`** (hex string, upstream `Position.KEY_ORIGINAL`,
populated when the protocol adapter stores originals):

* only positions carrying a valid even-length hex `raw` attribute (≤ 64 KiB) are
  forwarded; others are **skipped** and counted in `skippedCount`;
* the decoded bytes are written as one TCP write (new connection per frame,
  bounded by `timeoutMs`) or as one UDP datagram to `address` (`host:port`);
* frames that produced several positions are forwarded once per position that
  carries `raw`; frames without positions (heartbeats, login) are not forwarded;
* destinations pass the same SSRF IP policy as HTTP: statically at create/update
  and again on every resolved address at dial time.

## Queue and delivery semantics

* Outbox consumers `forwarding.positions` / `forwarding.events` enqueue into
  `forwarding_queue` (idempotent on `(forwarder, event id)`).
* Per-forwarder bound `maxQueue` (default 10000): when exceeded the **oldest
  pending** items are dropped and `droppedCount` increments.
* Worker leases with `FOR UPDATE SKIP LOCKED`; retries with exponential backoff
  (`base·2^(attempt-1)` + ≤25 % jitter, capped) up to `MaxAttempts` (default 10,
  upstream `forward.retry.count`), then dead-letters (`deadCount`).
* Ordering is not guaranteed across retries (upstream does not guarantee it either).
* Every attempt is recorded in `forwarding_deliveries` (status, HTTP status,
  latency, attempt, truncated error) and purged after the retention window.
