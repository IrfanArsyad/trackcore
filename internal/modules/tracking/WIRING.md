# tracking — wiring (TC-07)

Migration: `migrations/00500_tracking.sql` (`tracking_favorites`, RLS, FK to devices).

```go
trkMod := tracking.New(tracking.Deps{
    DB:                   db,
    DeviceAccess:         devMod.Service,
    Devices:              devMod.Service.Directory(),
    Positions:            posMod.Service,             // contracts.PositionReader
    Bus:                  bus,
    Auth:                 identityMod.Authenticator,  // auth.Authenticator (Revalidate)
    Settings:             adminMod.Settings,          // optional contracts.Settings (map.*)
    Overlays:             poiOverlayAdapter,          // optional tracking.OverlaySource (poi /map/layers)
    Tracking:             cfg.Tracking,               // wsBatchInterval, wsRevalidateEvery
    Map:                  cfg.Map,
    AllowedOrigins:       cfg.Security.AllowedOrigins,
    MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold,
    Metrics:              m,                          // trackcore_ws_clients / trackcore_ws_dropped_total
})
```

Capabilities: `Routes` (`/api/v1`), `WSRoutes` (`/ws/v1`, behind the
authentication middleware: the principal must be in the request context;
browsers may authenticate with the session cookie, other clients with
`?token=` as implemented by `Authenticator.Authenticate`). `Stop` closes all
streams with 1001 (going away) and rejects new upgrades with 503.

## Routes
| Method | Path | Notes |
|---|---|---|
| GET | /tracking/snapshot?q=&status=&motion=&favorites=&sort= | `{devices:[TrackedDevice], positions:[Position], serverTime, staleAfter}` (`staleAfter` seconds = `tracking.offlineTimeout`); search/filter/sort (name·lastUpdate·status·motion) |
| GET/PUT | /tracking/favorites | `{deviceIds:[]}` per user; PUT replaces; every id must be visible (404), ≤ 1000. Allowed for viewer/read-only accounts (personal UI state) |
| GET | /tracking/map-config | config.Map + settings `map.defaultLatitude/Longitude/Zoom`, `map.styleUrl`, `map.tileUrl`, `map.attribution`, `map.layers` (string list of basemap ids — catalogue `map.basemaps` ids plus `style`/`tiles` for `map.styleUrl`/`map.tileUrl` — offered in that order, first = default; empty = every enabled basemap; unknown ids ignored, all-unknown keeps the catalogue), `map.clustering` (bool, default config `map.clustering: true`; `clustering:{enabled,maxZoom:12,radius:48}`); invalid values ignored. `map.basemaps: []` removes the internet catalogue (offline sites, see docs/runbooks/offline-operation.md). Tenant overlays from `Deps.Overlays` (`Overlays(ctx, tenant) ([]tracking.Overlay, error)`; Overlay = id, name, urlTemplate, type xyz\|wms, attribution, minZoom, maxZoom, opacity, position) are appended as `{id:"overlay:<id>", type:"raster", source:"xyz"\|"wms", overlay:true, minZoom, maxZoom, opacity, position}` sorted by position; invalid entries (non-http(s) URL, unknown type) are skipped and a source error only drops the overlays |
| WS | /ws/v1/tracking | see protocol below |

`TrackedDevice` = `contracts.DeviceInfo` + `connection` (online/offline/unknown) +
`motion` (moving/idle/stopped/unknown: speed > `events.motionSpeedThreshold` or
`motion` attribute → moving; else ignition on → idle; else stopped) + `stale`
(the device is offline or the fix is older than `tracking.offlineTimeout`: motion
is then `unknown` — a vehicle that stopped reporting at speed is not shown as
moving; speed/course stay the last known values; re-derived on every position,
status and device change) + `favorite`,
`positionId`, `fixTime`, `latitude`, `longitude`, `speed`, `course` (directional
markers), `valid`, `address`, `sensors` (live attributes), `lastUpdate`.

## WebSocket protocol
**Sequence numbers:** every server frame — snapshot, delta, resync-required and pong — consumes the next `seq` of the connection (1, 2, 3, … without gaps). A snapshot sent after `resync` or a permission change continues the sequence; a gap therefore means a lost frame and the client should send `{"type":"resync"}`.

server → `{"type":"snapshot","seq":1,...}` then `{"type":"delta","seq":n,"positions","devices","removedDevices","events","commands","notifications","trips"}`
batched every `tracking.wsBatchInterval` (positions coalesced per device);
`{"type":"resync-required","seq":n,"reason":"overflow"}` when the per-client queue
(`Deps.MaxQueue`, default 2000) overflows or the bus dropped events for the client —
deltas pause until the client sends `{"type":"resync"}`; `{"type":"ping"}` → `pong`.
Topics: position.live, device.status, device.changed, event.created,
command.updated (visible devices, same tenant), notification.web (target user only),
trips.updated; permissions.changed / user.changed → `Authenticator.Revalidate` +
fresh snapshot (close 1008 on failure); session.revoked (user, optionally session)
→ close 1008; periodic revalidation every `tracking.wsRevalidateEvery`.
Origin: same host, entries of `security.allowedOrigins` (full origin
`https://app.example` or host pattern `*.example.com`, `*` = any), or no Origin
header (non-browser clients).

TC-07-009 (location sharing) is implemented by the `sharing` module.
Follow/fit-all/markers/clustering/layers are rendered by the UI from these APIs.

## Known gaps / notes
* `DeviceAccess` from the devices module returns `all=true` for tenant admins without a tenant lookup; tracking always reads through tenant-scoped `DeviceDirectory`/`PositionReader` calls and checks envelope + payload tenant ids.
* User map-layer preference (`preferences.mapLayer`) is applied by the UI (not part of `auth.Principal`).
