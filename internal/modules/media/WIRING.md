# media — wiring (TC-25)

Package `trackcore/internal/modules/media`. Manifest id `media`, optional
(`Required: false`), dependencies `devices`, `identity`. Implements
`contracts.MediaStore`.

## Construction

```go
med, err := media.New(media.Deps{
    DB:           db,
    DeviceAccess: devicesModule.Service, // auth.DeviceAccess
    Devices:      devicesModule.Service, // contracts.DeviceDirectory; optional (rejects unknown devices early)
    Outbox:       ob,                    // optional: enqueues media.created in the metadata tx
    Events:       evm.Emitter(),         // optional contracts.EventEmitter: device media emits the "media" event
    Config:       cfg.Media,             // storage, path, maxFileBytes, tenantQuotaBytes, retentionDays, s3*
    Log:          log,
})
if err != nil { return err }             // invalid storage configuration
registry.MustRegister(med)
// give the positions/gateway pipeline the store:
positionsDeps.Media = med.Service        // contracts.MediaStore
```

`Storage` may be injected (`Deps.Storage`) to replace the backend.

### Config (`media.*`)

| Key | Default | Meaning |
|---|---|---|
| `storage` | `local` | `local` or `s3` |
| `path` | `./data/media` | local root (created 0750); shards `<tenant>/<id[0:2]>/<id[2:4]>/<id>` |
| `maxFileBytes` | 20 MiB | per file, enforced while streaming (413) |
| `tenantQuotaBytes` | 5 GiB | sum of sizes per tenant, 0 = unlimited (403 `quota_exceeded`) |
| `retentionDays` | 90 | by server receipt time (`created_at`), 0 = keep forever |
| `s3Endpoint`, `s3Bucket`, `s3Region`, `s3AccessKey`, `s3SecretKey`, `s3UseSsl` | — | S3-compatible backend (minio-go); endpoint may include `http(s)://` |

**Wiring requirement:** the server-wide `httpx.MaxBody(server.maxBodyBytes)`
(2 MiB default) must not cap `POST /api/v1/media`; the handler applies its own
`maxFileBytes + 1 MiB` limit. Exempt this route or mount it with a larger cap.

## Jobs

| Name | Every | Purpose |
|---|---|---|
| `media.retention` | 1h | delete media older than `retentionDays` (batches of 500, audited per tenant), then delete every journaled blob in `media_orphans` |

Blob deletion journal: an `AFTER DELETE` trigger on `media` writes the storage
key to `media_orphans`, so blobs of rows removed by explicit delete, retention,
**or the device/tenant `ON DELETE CASCADE`** are always cleaned up (explicit
deletes remove the blob immediately; failures are retried by the job).

## Routes (authenticated, under `/api/v1`) — for `contracts/openapi.json`

| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | `/media?deviceId=&from=&to=&limit=&cursor=` | any user; device must be visible | newest first by `capturedAt` |
| POST | `/media` | write-capable user + device visible | multipart: `deviceId` field (or `?deviceId=`) **before** `file`; 201 `Media`; 415 type not allowed/mismatch; 413 too large; 403 quota |
| GET | `/media/usage` | tenant admin | `{bytes, files, quotaBytes, maxFileBytes, retentionDays}` |
| GET | `/media/limits` | any authenticated user | `{maxFileBytes, contentTypes[], extensions[], retentionDays, quotaLimited}` for client-side upload validation (no usage or quota values); `extensions` lists every accepted extension incl. aliases (`jpg`, `jpeg`, `jpe`, `mov`, `qt`, …) from `AllowedTypes` + `extraExtensions` in `sniff.go` — the single source the UI file picker and pre-check use; `Cache-Control: private, max-age=300` |
| GET | `/media/{id}` | device visible | metadata |
| GET | `/media/{id}/content[?download=1]` | device visible | `http.ServeContent`: Range/206, If-None-Match (ETag = sha256), `Content-Security-Policy: sandbox`, `nosniff`, inline or attachment |
| DELETE | `/media/{id}` | write-capable + device write (not device-readonly) | 204. Device-read-only users may upload (device read) but not delete device evidence, the same rule as position deletion; the UI gates Delete on the `writeDevices` capability |

Upload authorization mirrors upstream `POST /devices/{id}/image` (device
permission + non-readonly user); deleting requires device write permission.

## Authorization matrix

| Actor | list/get/content | upload | delete |
|---|---|---|---|
| unauthenticated | 401 | 401 | 401 |
| user without the device | 404 | 404 | 404 |
| other tenant | 404 / empty list | 404 | 404 |
| viewer / readonly with the device | 200 | 403 | 403 |
| operator with the device | 200 | 201 | 204 (unless deviceReadonly → 403) |
| tenant admin | 200 | 201 | 204 |

## Events

Device ingestion (`Ingest`, source `device`) emits the upstream
`Event.TYPE_MEDIA` event (`MediaEventHandler`) through `Deps.Events.Emit`
in the same transaction as the metadata row: type `media`, key
`media:<device>:<mediaId>` (replays never duplicate), event time =
`capturedAt`, `positionId` when linked, attributes `media`
(`image|video|audio`, `file` for other types), `file` (stored name),
`mediaId`, `contentType`. The events module enqueues `event.created`, so
notifications (rule type `media`), WebSocket and forwarding receive it. A
failing emit rolls the ingestion back (the blob is deleted). User uploads
(`POST /media`) do not emit events, as upstream.

## Audit

`media.ingest` (actor_type `device`, actor = device id), `media.upload`,
`media.download` (full/first-range requests only; ranged continuation and
304 requests are not audited so video seeking does not flood the log),
`media.delete`, `media.retention` (system, per tenant per batch).

## Owned tables / migration

`migrations/02300_media.sql`: `media` (tenant RLS, FK `(tenant_id, device_id)` →
`devices` ON DELETE CASCADE), `media_orphans` (deletion journal, tenant RLS, no
FK by design), trigger `media_journal_delete`.

See `VIDEO.md` for the upstream video/media device compatibility inventory.
