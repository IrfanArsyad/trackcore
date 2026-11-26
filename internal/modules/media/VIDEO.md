# Media and video device compatibility inventory (TC-25-004)

Baseline: Traccar v6.17.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`.
Sources: `model/Position.java` (`KEY_IMAGE`, `KEY_VIDEO`, `KEY_AUDIO`),
`BaseProtocolDecoder.writeMediaFile`, `database/MediaManager.java`,
`api/MediaFilter.java`, `api/resource/DeviceResource.java` (`POST /devices/{id}/image`),
`api/resource/VideoStreamResource.java`, `media/VideoStreamManager.java`,
`media/VideoStreamWriter.java`, `protocol/Jt1078ProtocolDecoder.java`.

## How upstream stores media

Decoders call `writeMediaFile(uniqueId, buf, ext)`; `MediaManager` writes
`<media.path>/<uniqueId>/<yyyyMMddHHmmss>.<ext>` and the decoder sets the file
name on the position attribute `image`/`video`/`audio`. `MediaFilter` serves
`/api/media/<uniqueId>/<file>` after a device permission check, with
`Content-Security-Policy: sandbox`.

## How TrackCore stores media

Protocol adapters return `protocol.Media` in the decode result; the pipeline
calls `contracts.MediaStore.Ingest` (this module). Content is sniffed against a
whitelist, size- and quota-checked, stored by SHA-256-verified atomic write in
local sharded storage or S3, and described by a `media` metadata row linked to
the device and (optionally) the position. It is served by
`GET /api/v1/media/{id}/content` (device permission, Range, `CSP: sandbox`,
`nosniff`) and announced on the durable `media.created` topic.

Whitelisted types: `image/jpeg`, `image/png`, `image/gif`, `image/webp`,
`video/mp4`, `video/quicktime`, `video/3gpp`, `video/webm`, `audio/mpeg`,
`audio/wav`, `audio/ogg`, `audio/aac` (ADTS), `audio/amr`.

## Device / protocol inventory

| Upstream decoder | Media emitted upstream | TrackCore status |
|---|---|---|
| `AtrackProtocolDecoder` | photo (`image`, JPEG) | **supported** via `Ingest` once the atrack adapter emits `protocol.Media` |
| `DualcamProtocolDecoder` (Teltonika DualCam) | photo JPEG (`image`) and video **raw H.265** (`video`, `.h265`) | photos **supported**; raw H.265 elementary streams **unsupported** (not a container, cannot be sniffed or played in browsers) unless the adapter remuxes to MP4 |
| `FifotrackProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `GalileoProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `Gps103ProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `Gt06ProtocolDecoder` | photo JPEG (two message variants) | **supported** (adapter dependent) |
| `JimiPhotoProtocolDecoder` | photo JPEG and video clip | photos **supported**; video **supported when the clip is MP4/QuickTime/3GPP**, otherwise rejected (415) |
| `MeiligaoProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `MeitrackProtocolDecoder` | photo JPEG (two paths) | **supported** (adapter dependent) |
| `Pt502ProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `RuptelaProtocolDecoder` | photo JPEG | **supported** (adapter dependent) |
| `TeltonikaProtocolDecoder` | camera photo (`image`) | **supported** (adapter dependent) |
| `WatchProtocolDecoder` | photo JPEG, voice messages AMR (`audio`) | **supported** (JPEG, AMR) |
| `Jt1078ProtocolDecoder` (JT/T 1078 live video) | RTP-like H.264/H.265 frames → `VideoStreamManager` HLS segments | **unsupported** — see below |

"Adapter dependent" means the TrackCore storage/API path is complete and
tested; whether a given protocol produces media depends on its adapter
(`protocols/<name>`) emitting `protocol.Media`, tracked by the protocol work
packages (`trackcore/tasks/protocols/PR-*.md`).

## Upstream API surface

| Upstream endpoint | TrackCore equivalent | Status |
|---|---|---|
| `GET /api/media/{uniqueId}/{file}` (MediaFilter) | `GET /api/v1/media/{id}/content` (+ `GET /api/v1/media`, `GET /api/v1/media/{id}`) | **supported** (native API; the compatibility adapter may map the upstream path) |
| `POST /api/devices/{id}/image` (`image/*` body, jpeg/png/gif/webp) | `POST /api/v1/media` multipart (`deviceId`, `file`) | **supported** (broader whitelist, same device permission) |
| `GET /api/stream/{deviceId}/{channel}/live.m3u8` | — | **unsupported** |
| `GET /api/stream/{deviceId}/{channel}/{index}.ts` | — | **unsupported** |

## Live video streaming (JT/T 1078) — explicitly unsupported

Upstream keeps the last 5 MPEG-TS segments per device channel in memory
(`VideoStreamManager.MAX_SEGMENTS = 5`), built from JT1078 frames, and serves an
HLS playlist. TrackCore does **not** implement live streaming in this release:

* no JT1078 adapter, no in-memory segmenter, no `/stream` routes;
* recorded clips uploaded by devices as files are stored like any other media;
* requirement for a future work package: bounded per-session segment buffers,
  authorization per request (share-token aware), CPU/memory limits, and a
  security review of the TS muxer. Until then, use the device vendor's video
  platform for live video.
