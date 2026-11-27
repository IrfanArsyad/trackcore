# Gateway module wiring (TC-03, TC-26-002..004)

Runtime code lives in `internal/gateway` (`tcp`, `udp`, `http`, `session`);
this module adds persistence, admin routes, the retention job and metrics.

## Constructor

```go
reg, _ := all.NewRegistry()                      // or protocolsdk module's Registry()
gwm, err := gateway.New(gateway.Deps{
    DB:       db,                                // *database.DB (nil = in-memory only)
    Config:   cfg,                               // config.Config (gateway.*, protocols.*, tracking.*, server.*)
    Registry: reg,                               // *registry.Registry
    Ingestor: positionsModule.Service,           // contracts.Ingestor
    Devices:  devicesDirectory,                  // contracts.DeviceDirectory
    Metrics:  m,                                 // *metrics.Metrics (optional)
    Log:      log,
    DeferListeners: true,                        // recommended, see below
})
// err: tracking.registerUnknown without a valid tracking.defaultTenant UUID
registry.MustRegister(gwm)
...
registry.StartAll(ctx)
gwm.StartListeners(ctx)                          // after positions.Start created partitions
commandsDeps.Router = gwm.Router()               // contracts.SessionRouter
readiness: gwm.Ready()                           // error until listeners are bound
```

`Start` binds listeners immediately unless `DeferListeners` is set. Because the
module DAG starts `gateway` before `devices`/`positions` (gateway <- protocolsdk
<- devices <- positions), production wiring should set `DeferListeners: true`
and call `StartListeners` after `StartAll` (requested core change: a post-start
hook in `module.Registry`). A port conflict or bind error fails
`StartListeners` with protocol, transport and address in the message, and no
listener stays bound.

`Stop` stops accepting, drains in-flight frames (ingest + ACK) within
`gateway.drainTimeout`, then closes sessions (devices go offline).

## Manifest

id `gateway`, deps `platform`, required. Owned tables:
`gateway_protocol_overrides`, `unknown_devices`, `packet_captures`
(migration `00300_gateway.sql`; server-level tables, system scope only).

## Contracts

* Implements `contracts.SessionRouter` (`Session`, `SendCommand`, `OnConnect`).
  `SendCommand` encodes via the session adapter (`registry.EncodeBounded`:
  capability check, bounded output) and writes through the session's
  serialized writer; `contracts.ErrDeviceOffline` when no push-capable live
  session exists. HTTP (pull) devices: when the adapter implements
  `protocol.HTTPCommandEncoder` (osmand), the command is encoded
  (`registry.EncodeHTTPBounded`) and queued on the live HTTP session
  (<= 16, `session.ErrReplyQueueFull`), then returned as the 200 body of the
  next accepted request, one per request (upstream OsmAnd
  `readQueuedCommands(deviceId, 1)`); rejected requests do not consume it;
  undelivered commands at session expiry are counted as dropped and logged.
  No live session -> `ErrDeviceOffline` (the commands module keeps it queued
  and flushes on OnConnect). OnConnect callbacks run after the identifying
  frame's responses were written.
* Consumes `contracts.Ingestor` (positions) and `contracts.DeviceDirectory`
  (`ResolveUniqueID`, `Get` for the device model, `SetStatus` online/offline,
  `RegisterUnknown`).
* Implements `session.UnknownStore` / `session.CaptureStore` (repository).

## Processing semantics

* Session states accepted -> identifying -> authenticated -> active -> closing.
* `Result.Identify` (or the first position UniqueID on an unidentified
  session) triggers identification: quarantine check, `ResolveUniqueID`,
  disabled/expired rejection, optional `RegisterUnknown`, status online.
  Unknown/disabled/quarantined close TCP connections without ACK (upstream
  Teltonika answers `00`; documented difference). Lookup failures are
  transient: no ACK, connection kept.
* Data before identification is dropped (no ACK), like upstream's null device
  session. Identifier = IMEI is identification, not strong authentication
  (manifest `Auth` per protocol: gt06 `imei-login`, teltonika `imei-login`
  (TCP) / per-datagram IMEI (UDP), osmand `id-in-every-request`).
* AckAfterCommit: responses written only after `Ingest` succeeded; on failure
  ACKs are withheld so the device retransmits. AckImmediate: written before
  ingest. Frames without data: responses written directly.
* Backpressure: a bounded pool (`ingestWorkers`, `ingestQueue`); a connection
  waiting for queue space stops reading its socket. UDP peers have bounded
  inboxes (overflow counted, never ACKed). HTTP requests block likewise.
* Unknown devices: data from an unregistered identifier is never stored; the
  connection is closed without ACK and the attempt recorded in
  `unknown_devices` (per-IP attempt rate `unknownRateLimit`/s bounds DB work).
  Quarantine is temporary, not "until registered": an identifier (or an IP
  failing with many identifiers) is blocked for `quarantineDuration` after
  `quarantineAfter` attempts; register/delete lifts it immediately.

## Routes (`/api/v1`, server administrator only; 401/403 otherwise)

| Method | Path | Notes |
|---|---|---|
| GET | /admin/protocols?status=&enabled=&q= | 268 upstream manifests + implemented adapters with config (source default/config/override) and runtime (listeners, sessions, error, UDP stats) |
| GET | /admin/protocols/{id} | one entry |
| PUT | /admin/protocols/{id} | `{enabled?, port?, transports?}`; 422 validation, 409 conflict (details list) or bind error; override + audit committed only when the listener (re)binds |
| GET | /admin/connections?protocol=&uniqueId=&deviceId=&limit= | totals, per-protocol counters, ingest pool, limits, quarantine, capture stats, sessions (<= 1000) |
| GET | /admin/packets?protocol=&uniqueId=&limit=&cursor=&source=db\|memory | redacted hex, newest first, keyset cursor (packet id) |
| POST | /admin/packets/replay | `{protocol, hex, transport?, uniqueId?, model?, options?}` or `{protocol, http:{method,url,contentType,body}}`; isolated decode, no persistence, bounded (64 KiB, 256 frames, 5 s); audited |
| GET | /admin/unknown-devices?protocol=&limit=&cursor= | persisted attempts with count/quarantine |
| POST | /admin/unknown-devices/{uniqueId}/register | `{tenantId, name?, protocol?}` -> `DeviceDirectory.RegisterUnknown`; record removed, quarantine lifted, audited. `name` becomes the device name (empty = the identifier); the device is not linked to any user (tenant administrators see it; link it via permissions). `protocol` is recorded in the audit; the device's `protocol` field is set by its first accepted connection |
| DELETE | /admin/unknown-devices/{uniqueId} | discard + lift quarantine, audited |

## Jobs

`gateway.capture-retention` hourly: deletes `packet_captures` older than
`gateway.captureRetention` (batched) and `unknown_devices` not seen for 30 days
(unless still quarantined).

## Config keys

`protocols.<id>.{enabled,port,host,transports,tls,timeout,options}`;
options used by the gateway: `captureMask` (mask identifiers in captures),
`captureDisabled`, `model` (model override); all others go to the adapter
(`protocol.Session.Options`). `gateway.{maxConnections, maxConnectionsPerIp,
maxFrameBytes, readBufferBytes, idleTimeout, writeTimeout, identifyTimeout,
udpPeerTtl, udpMaxPeers, ingestWorkers, ingestQueue, unknownRateLimit,
quarantineAfter, quarantineDuration, capturePackets, captureRetention,
captureMaxBytes, drainTimeout, tlsCertFile, tlsKeyFile}`;
`tracking.{registerUnknown, defaultTenant}`; `server.{host,port}` for conflict
detection. HTTP sessions (OsmAnd) expire after `udpPeerTtl`.

## Metrics

Shared: `trackcore_gateway_connections{protocol,transport}`,
`trackcore_gateway_frames_total{protocol,result}`,
`trackcore_gateway_errors_total{protocol,kind}`,
`trackcore_gateway_bytes_total{protocol,direction}`,
`trackcore_ingest_duration_seconds`. Module gauges:
`trackcore_gateway_sessions`, `trackcore_gateway_devices_online`,
`trackcore_gateway_ingest_queue_depth`, `trackcore_gateway_ingest_inflight`,
`trackcore_gateway_ingest_backpressure_total`, `trackcore_gateway_quarantined`.
