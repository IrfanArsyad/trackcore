# Native API route plan (`/api/v1`, `/ws/v1`)

> **Authoritative contract:** the route surface is `contracts/openapi.json`,
> generated from the mounted router (`trackcore openapi`; CI fails when it
> drifts). Request/response bodies are specified per module in
> `internal/modules/<m>/WIRING.md`. This file was the original plan; the
> "Implementation notes" section at the end records where the implementation
> refined it (verified against the live server by the UI's live E2E suite).

Binding route plan shared by backend modules and the Vue UI. Conventions:
JSON camelCase, UUID ids, ISO-8601 UTC, SI units, errors
`{"error":{"code","message","requestId","details"}}`, lists `{"items":[],"nextCursor"}`
with `?limit=&cursor=`. Cookie sessions require header `X-CSRF-Token` on
POST/PUT/PATCH/DELETE (token returned by `GET /session`). `A` = tenant admin,
`SA` = server admin, `W` = write-capable user. Owners in brackets.

## Public (no session) [identity, sharing, tracking]
| Method | Path | Notes |
|---|---|---|
| GET | /api/v1/server/info | `{version, setupRequired, registration, oidcEnabled, oidcForce, map:{...}, languages}` |
| POST | /api/v1/setup | first admin `{setupToken,email,name,password,tenantName}`; 409 once done |
| POST | /api/v1/session | login `{email,password,totp?}` → principal + csrfToken |
| GET | /api/v1/session/oidc/login | redirect to IdP (state, nonce, PKCE) |
| GET | /api/v1/session/oidc/callback | IdP callback |
| POST | /api/v1/password/reset | `{email}` always 202 |
| POST | /api/v1/password/update | `{token,password}` |
| POST | /api/v1/register | when `security.registration` |
| GET | /api/v1/public/share/{token} | minimal live data `[{name,latitude,longitude,speed,course,fixTime,status}]` |

## Session & account [identity]
GET /session · DELETE /session · GET/PUT /account (name, phone, preferences: language, timezone, speedUnit, distanceUnit, volumeUnit, coordinateFormat, mapLayer, theme) · PUT /account/password · POST /account/totp (generate → `{secret,url,qrCode}`, qrCode = PNG data URI) · PUT /account/totp (enable `{code}`) · DELETE /account/totp
GET/POST /tokens · DELETE /tokens/{id} — API tokens `{name, expiresAt}` → token shown once
GET /sessions · DELETE /sessions/{id}

## Users & tenants [identity]
GET/POST /users · GET /users/defaults (A: `{deviceLimit,userLimit}` = settings `limits.deviceLimit`/`limits.userLimit`, applied when a create omits the quota) · GET/PUT/DELETE /users/{id} (A or managing manager) fields: email,name,phone,role,readonly,deviceReadonly,limitCommands,disabled,expirationTime,deviceLimit,userLimit,attributes · DELETE /users/{id}/totp (reset another user's 2FA: A or managing manager, not self, server admins only by server admins; revokes the user's sessions; audited `user.totp_reset`; 409 when 2FA is not enabled)
GET/POST /tenants · GET/PUT/DELETE /tenants/{id} (SA)
GET /permissions?ownerType=&ownerId= · POST /permissions · DELETE /permissions — body `{ownerType,ownerId,propertyType,propertyId}`; POST/DELETE /permissions/bulk `[...]`

## Devices & groups [devices]
GET/POST /devices · GET/PUT/PATCH/DELETE /devices/{id} · GET /devices/{id}/effective-attributes · POST /devices/import?dryRun= (text/csv) · GET /devices/export
GET/POST /groups · GET/PUT/PATCH/DELETE /groups/{id}
Device read model includes `protocol` (last protocol the gateway decoded for it; null until the first connection).
Import (`writeDevices`): CSV header `uniqueId,name,groupId,phone,model,contact,category,disabled,expirationTime,attributes` (same as the export);
report `{dryRun,created,updated,unchanged,errors,rows:[{row,uniqueId,status:created|updated|unchanged|error,message,code?,fields?,details?,deviceId}]}`;
failed rows carry the API error `code` (`validation_failed`, `conflict`, `bad_request` for a malformed CSV row, `quota_exceeded`, …),
`fields` `[{field,message}]` for validation (field = CSV column) and other `details` (e.g. `{deviceLimit}`), so clients localise them; `message` stays the English text.
Rows equal to the existing device are `unchanged` (not written); identifiers registered outside the caller's visible devices
(another user or another tenant) are row errors `a device with this identifier is already registered` in dry runs too, without
owner details; `groupId` = visible group id (export format) or exact group name (case-insensitive, ambiguous → row error); the
export's formula guard (`'` before `= + - @` TAB CR) is removed on import.
Device read model includes  (last protocol the gateway decoded for it; null until the first connection).
Import (): CSV header  (same as the export);
report .
Rows equal to the existing device are  (not written); identifiers registered outside the caller's visible devices
(other user or other tenant) are row errors  in dry runs too, without owner
details;  = visible group id (export format) or exact group name (case-insensitive, ambiguous → row error); the export's
formula guard ( before  TAB CR) is removed on import.

## Positions, tracking, history [positions, tracking, history]
GET /positions?deviceId=&from=&to=&limit=&cursor= · GET /positions/{id}?fixTime= · DELETE /positions?deviceId=&from=&to= (A)
PUT /devices/{id}/accumulators `{totalDistance, hours}` [positions]
GET /tracking/snapshot → `{devices:[TrackedDevice], positions:[Position], serverTime, staleAfter}` (`staleAfter` = seconds, `tracking.offlineTimeout`)
GET/PUT /tracking/favorites `{deviceIds:[]}` · GET /tracking/map-config (layers, attribution, defaults)
WS /ws/v1/tracking — server→client `{"type":"snapshot","seq",devices,positions}` then `{"type":"delta","seq",positions?,devices?,events?,commands?,notifications?}`; client may send `{"type":"resync"}`; gaps → client requests resync.
GET /history/route?deviceId=&from=&to=&simplify=&tolerance= → `{points:[{id,t,lat,lon,speed,course,stop?,event?}], segments:[{fromIndex,toIndex,speedBand}], stops:[], events:[], stats}`
GET /history/export?deviceId=&from=&to=&format=gpx|kml|csv|geojson

## Trips, geofences, telemetry, attributes, events, calendars
GET /trips?deviceId=&from=&to= · GET /stops?deviceId=&from=&to= · GET /trips/summary?deviceId=&from=&to= · POST /trips/recalculate `{deviceId,from,to}` (A; recomputes `[from,to]`, continuing past `to` only until the output rejoins the stored trips — legacy logic: through the newest position; response `to` = end of the recomputed span) [trips]
GET/POST /geofences · GET/PUT/DELETE /geofences/{id} — `{name,description,type:circle|polygon|polyline|corridor,geometry:GeoJSON,radius,width,calendarId,speedLimit,attributes}`; `area` also accepted in upstream WKT [geofences]
GET /geofences/visits?deviceId=&geofenceId=&from=&to= [geofences]
GET /telemetry/sensors (registry) · GET /telemetry/series?deviceId=&keys=&from=&to=&bucket= · GET/POST /telemetry/calibrations · PUT/DELETE /telemetry/calibrations/{id} [telemetry]
GET/POST /attributes/computed · GET/PUT/DELETE /attributes/computed/{id} · POST /attributes/computed/test `{deviceId, expression, type}` · POST /attributes/computed/convert-jexl `{expression}` [attributes]
GET /events?deviceId=&type=&from=&to= · GET /events/{id} [events]
GET/POST /calendars · GET/PUT/DELETE /calendars/{id} (`data` = iCalendar text) · POST /calendars/{id}/check `{time}` [calendars]

## Notifications, commands, drivers, maintenance, orders, POI
GET/POST /notifications · GET/PUT/DELETE /notifications/{id} · GET /notifications/types · GET /notifications/channels · POST /notifications/test `{channel?}` · GET /notifications/deliveries (items incl. `userName`, `userEmail` of the recipient user) · GET/PUT /notifications/templates[/{type}/{lang}] · POST /notifications/push/subscribe [notifications]
GET /commands/types?deviceId= · GET/POST /commands/saved · GET/PUT/DELETE /commands/saved/{id} · POST /commands/send (header `Idempotency-Key`) `{deviceId, type, attributes, savedCommandId?, channel: auto|tcp|sms}` · GET /commands?deviceId=&state= · GET /commands/{id} · POST /commands/{id}/approve · POST /commands/{id}/cancel [commands]
GET/POST /drivers · GET/PUT/DELETE /drivers/{id} · GET /drivers/{id}/history?from=&to= [drivers]
GET/POST /maintenance · GET/PUT/DELETE /maintenance/{id} · POST /maintenance/{id}/complete `{deviceId, notes, odometer?, hours?}` · GET /maintenance/{id}/history · GET /maintenance/status?deviceId= [maintenance]
GET/POST /orders · GET/PUT/DELETE /orders/{id} · POST /orders/{id}/transition `{status, note}` · GET /orders/{id}/history [orders]
GET/POST /poi · GET/PUT/DELETE /poi/{id} · GET /poi/search?q=&bbox= · POST /poi/import (GeoJSON) · GET /poi/export · GET/PUT /map/layers (external overlay layers, A) [poi]

## Reports [reports]
GET /reports/{kind}?deviceId=&groupId=&from=&to=&timezone=&format=json|csv|xlsx where kind ∈ combined, route, positions, events, trips, stops, summary, geofences, chart (`&keys=`), statistics, drivers, maintenance (`deviceId`/`groupId` repeat or comma; over `reports.syncRowLimit` → `413 report_too_large` `details:{limit, hint}`)
POST /reports/jobs `{kind, filters, format: xlsx|csv|json}` → job · GET /reports/jobs · GET /reports/jobs/{id} (failed: `error` text, row limit as "report exceeds the row limit (limit N rows)") · GET /reports/jobs/{id}/download
GET/POST /reports/schedules · GET/PUT/DELETE /reports/schedules/{id} — `{kind, filters{deviceIds[], groupIds[], types?, keys?, daily?, geofenceIds?, timezone}, format: xlsx|csv, calendarId?, every: daily|weekly|monthly, recipients:[]}`

## Location, forwarding, sharing, media
GET /location/geocode?lat=&lon=&lang= [location]
GET/POST /forwarders · GET/PUT/PATCH/DELETE /forwarders/{id} (write-only secrets: absent = keep, `""`/null = clear, audited `signingSecretCleared`/`authSecretCleared`) · POST /forwarders/{id}/test · GET /forwarders/{id}/deliveries (`status: success|failure|dead`) (A) [forwarding]
GET/POST /shares · DELETE /shares/{id} · GET /shares/{id}/access-log [sharing]
GET /media?deviceId=&from=&to= · POST /media (multipart) · GET /media/{id} · GET /media/{id}/content (Range) · DELETE /media/{id} · GET /media/usage [media]

## Admin [admin, gateway] (SA unless noted)
GET/PUT /admin/settings · GET /admin/settings/schema
GET /admin/protocols · PUT /admin/protocols/{id} `{enabled, port, transports}` (listener restart) [gateway]
GET /admin/connections · GET /admin/packets?protocol=&uniqueId=&limit= · POST /admin/packets/replay `{protocol, hex}` (isolated decode, no persistence) [gateway]
GET /admin/unknown-devices · POST /admin/unknown-devices/{uniqueId}/register `{tenantId,name}` · DELETE /admin/unknown-devices/{uniqueId} [gateway]
GET /admin/modules · PUT /admin/modules/{id} `{enabled}` (dependency validated; restart required)
GET /admin/audit?from=&to=&action=&actorId= (A: own tenant, SA: all)
GET /admin/statistics · GET /admin/health · GET /admin/jobs · POST /admin/jobs/{name}/run · GET /admin/outbox · POST /admin/outbox/{consumer}/requeue
GET /admin/backups · POST /admin/backups · POST /admin/backups/{name}/restore · DELETE /admin/backups/{name} · GET /admin/backups/{name}/download

## AI assistant [assistant] (optional, ADR-015)
GET /assistant/info → `{enabled, providers:[{id,name,type,model}], defaultProvider, dataNotice, maxToolCalls}` · GET /assistant/conversations · GET/DELETE /assistant/conversations/{id}
POST /assistant/chat `{conversationId?, providerId?, message, language?}` → `text/event-stream`: `conversation {id,title}`, `text {delta}`, `tool {id,name,status,summary}`, `done {usage,stopReason}` or a final `error {code,message}`; `: ping` heartbeat comments every 15 s. Chat returns 503 when disabled; conversation list/read/delete keep working.

## Operations [platform]
GET /healthz (liveness) · GET /readyz (DB + migrations + listeners) · GET /metrics (Prometheus; open by default, optional `metrics.token` bearer token → 401 and `metrics.allowedCidrs` allowlist → 403)

## Implementation notes (refinements of the plan above)

* **Session:** `POST/GET /session` → `{user:{…principal…}, csrfToken, method, expiresAt}`. Password/TOTP changes rotate the session and return a new `{user, csrfToken}`. `PUT /account/password {currentPassword, newPassword}`; `DELETE /account/totp {code}`.
* **WebSocket `/ws/v1/tracking`:** every server frame (`snapshot`, `delta`, `pong`, `resync-required`) consumes one `seq`; a gap means resync. Deltas may carry `positions`, `devices`, `removedDevices`, `events`, `commands`, `notifications`, `trips`. Client frames: `{"type":"resync"}`, `{"type":"ping"}`. Device entries carry `connection` (online/offline/unknown), `motion` (moving/idle/stopped/unknown) and `stale`: an offline device or a fix older than `tracking.offlineTimeout` is `stale: true` with `motion: unknown` (speed/course are the last known values); clients re-evaluate staleness against `serverTime` + `staleAfter` between deltas.
* **Map:** `GET /tracking/map-config` → `{defaults, tileUrl, attribution, layers:[…], clustering:{enabled,maxZoom,radius}}`; admin setting `map.layers` (string list of basemap ids, first = default, empty = all) narrows/orders the base layers, `map.clustering` (bool, config `map.clustering`) toggles marker clustering including tenant overlays from `GET/PUT /map/layers {layers:[{id, name, urlTemplate, type: xyz|wms, attribution, opacity, enabled, position, …}]}`. The public share page uses the `map` block of `GET /server/info`.
* **Accumulators:** `PUT /positions/accumulators/{deviceId} {totalDistance (m), hours (ms)}`; the upstream-compatible `/api/devices/{id}/accumulators` maps here.
* **History:** `GET /history/route` → `{points[{id,t,lat,lon,speed,course,band,stop?,event?}], bands[{index,label,min,max}], segments, stops, events, timeline, stats, nextCursor}`; range limited by `tracking.maxQueryRange`.
* **Trips/stops:** the ongoing segment has `open: true`.
* **Reports:** filters `{deviceIds[], groupIds[], from, to, timezone, format}`; responses `{kind, from, to, timezone, items}`; schedules require `name`.
* **Orders:** lifecycle `pending → assigned → in_progress → completed`, plus `cancelled`; invalid transitions → 409 with details.
* **Commands:** states `queued, pending_approval, authorized, dispatched, acknowledged, result, timeout, expired, failed, cancelled`; risky-command safe-state refusal → **409 `unsafe_state`** with `details.reasons[]` (English) and `details.reasonCodes[]` (`{code, message, params}` for localisation, see commands WIRING); self-approval is forbidden.
* **Shares:** `POST /shares {deviceIds[], groupIds[], expiresAt}`; the token is returned only at creation.
* **Notifications:** rules use `channels[]`; templates at `/notifications/templates/{type}/{lang}` with `{subject, body}`.
* **Admin:** backup restore requires `{"confirm":"RESTORE <name>"}`; tenants use `status: active|suspended`.
* **Permissions:** `GET /permissions?propertyType=&propertyId=` lists owners of a property (in addition to `?ownerType=&ownerId=`).
* **Units:** SI everywhere, with one upstream-compatible exception: the position attribute `hours` (engine hours) and maintenance type `hours` are **milliseconds** (upstream `Position.KEY_HOURS`); trip/stop/summary `engineHours` are **seconds**.
* **Timestamps:** always UTC (`Z`); the database driver scans `timestamptz` as UTC centrally.
