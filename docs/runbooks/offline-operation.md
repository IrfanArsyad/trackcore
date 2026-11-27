# Offline operation and external-provider failures (TC-30-008)

TrackCore needs **only PostgreSQL/PostGIS** to track devices. Every
external provider is optional, and its failure degrades one feature
without blocking ingestion, live tracking, history, reports or alerts.

## Provider inventory

`internal/modules/operations/providers.go` (`Inventory`) lists every
external dependency, whether the configuration enables it, where it is
contacted from, what happens when it fails and how to run without it. At
start the server logs `external providers enabled=… offlineReady=…` and
one `offline readiness` line per provider that needs a host outside the
local network (`OfflineFindings`). Server-side providers are probed every
5 minutes (`operations.provider-probe`, TCP connect only — no request, no
credentials) and exported as `trackcore_external_provider_up{provider}`;
transitions are logged (`external provider unreachable` at WARN,
`reachable again` at INFO).

| Provider | Side | Failure behaviour | Offline alternative |
|---|---|---|---|
| geocoder | server | positions stored without address; lookups return empty/503; cached + rate-limited; never blocks ingest | `geocoder.enabled: false` or self-hosted Nominatim |
| geolocation (LBS/Wi-Fi) | server | LBS-only fixes stay without coordinates (`tracking.invalidFixPolicy`) | `geolocation.enabled: false` |
| mapMatching (OSRM) | server | history shows raw points | disable or local OSRM |
| smtp | server | mail notifications/password reset/scheduled reports retried with backoff, then failed; web notifications unaffected | internal relay |
| telegram, sms | server | deliveries retried then failed; SMS commands rejected | on-premise SMS gateway |
| webPush | browser vendor | push fails; in-app notifications unaffected | not available offline |
| oidc | server | SSO login fails; password login keeps working unless `oidc.force` | self-hosted IdP; keep a local admin |
| s3 | server | media uploads/ingest fail, positions unaffected | `media.storage: local` or MinIO |
| mapTiles / mapStyle | browser | blank basemap; markers/history/reports work | local tile server, set `map.tileUrl` |
| basemap:&lt;id&gt; (catalogue `map.basemaps`) | browser | that basemap is blank; users can switch styles | `map.basemaps: []` (or `disabled: true` per entry) plus a local `map.tileUrl` |
| forwarders/webhooks | server (tenant-defined) | bounded persistent retry queue with backoff; drop-oldest beyond the per-forwarder limit; delivery log | internal targets via `egress.allowHosts` |

Failure handling is bounded everywhere: outbound HTTP uses
`egress.timeout` and `egress.maxResponseBytes`; probes use a 5 s timeout;
durable work (notifications, forwarding, geocoding) runs from the outbox or
module queues with exponential backoff and dead-lettering, so a provider
outage never stalls ingestion and recovers automatically.

## Air-gapped deployment

1. Build or mirror images inside the network (`make docker`, or
   `docker save trackcore:X | ssh host docker load`; mirror
   `postgis/postgis:17-3.5`). The UI is embedded — no CDN, fonts are
   self-hosted.
2. Configuration:

   ```yaml
   geocoder: {enabled: false}
   geolocation: {enabled: false}
   mapMatching: {enabled: false}
   map:
     tileUrl: http://tiles.lan/{z}/{x}/{y}.png   # local tile server
     attribution: "© OpenStreetMap contributors"
     basemaps: []                                # drop the built-in internet catalogue
     # or keep your own self-hosted entries, e.g.
     # basemaps:
     #   - {id: local, name: Local, type: raster, url: "http://tiles.lan/{z}/{x}/{y}.png", attribution: "© OpenStreetMap contributors", maxZoom: 19}
     #   - {id: localvec, name: Local vector, type: vector, url: "http://tiles.lan/styles/liberty.json", origins: ["http://tiles.lan"]}
   notifications:
     smtp: {host: mail.lan, port: 25, startTls: false}
   ```

3. Start and confirm the log line `offlineReady=true` (every catalogue
   basemap that still points at the internet is reported as an `offline
   readiness` finding `basemap:<id>`). Omitting `map.basemaps` keeps the
   built-in catalogue (OpenStreetMap, Esri, OpenFreeMap, OpenTopoMap — all
   loaded by the browser from the internet), so set it to `[]` or mark entries
   `disabled: true`. The shipped `vivid` style is same-origin JSON but loads
   OpenFreeMap tiles, so it needs internet too. Admin map settings
   (`map.tileUrl`, `map.styleUrl`) override the URLs at runtime and the UI
   Content-Security-Policy follows them (re-evaluated every minute);
   `map.layers` narrows or reorders the offered basemap ids. With no usable
   basemap at all the UI falls back to tile.openstreetmap.org, which the CSP
   blocks on such sites — always configure at least `map.tileUrl`.
4. Time: devices send their own timestamps; keep the host clock in sync
   with an internal NTP server (`filter.future` rejects far-future fixes).

## Network partitions

* Database unavailable: `/readyz` turns 503; device frames are not ACKed
  (protocols that permit it make devices retransmit), HTTP returns 503;
  everything resumes when the database returns — the outbox guarantees
  no committed event is lost.
* Internet down, LAN up: tracking continues; providers degrade as above
  and recover by themselves.
