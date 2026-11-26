# location — wiring (TC-22)

Migration: `migrations/02000_location.sql` (`geocode_cache`: global cache keyed by
provider|language|rounded coordinates — no tenant, device or time data).

```go
policy := egress.Policy{AllowPrivate: cfg.Egress.AllowPrivate, AllowHosts: cfg.Egress.AllowHosts,
    DenyHosts: cfg.Egress.DenyHosts, Timeout: cfg.Egress.Timeout.Duration, MaxResponseBytes: cfg.Egress.MaxResponseBytes}
locMod := location.New(location.Deps{
    DB:          db,                 // persistent cache (optional)
    Positions:   posMod.Service,     // contracts.PositionReader (Previous, UpdateAddress)
    Egress:      policy,             // ALL outbound HTTP goes through policy.Client()/Do
    Geocoder:    cfg.Geocoder,
    Geolocation: cfg.Geolocation,
    MapMatching: cfg.MapMatching,
})
var geocoder contracts.Geocoder                    // keep a nil interface when disabled (no typed nil)
if locMod.Geocoder != nil { geocoder = locMod.Geocoder }
// history: if locMod.Matcher != nil { historyDeps.Matcher = locMod.Matcher }
```
Capabilities: `Routes` (`GET /location/geocode`), `Consumers`
(`location.geocoder` on `position.created`, concurrency 4 — omitted when
`geocoder.enabled=false`, `ignorePositions` or `onRequest`), `Enrichers`
(`location.geolocation`, Order 400, when `geolocation.enabled`), `Jobs`
(`location.geocodeCachePurge`, daily). `Start` fails on invalid provider config.

## Reverse geocoding (TC-22-001/002/004)
* Providers (ports of upstream `org.traccar.geocoder.*`, all 24 upstream types): nominatim, locationiq, google, opencage, mapquest, here, tomtom, geoapify, geocodejson (Photon), positionstack, bingmaps, mapbox, maptiler, gisgraphy, ban (data.geopf.fr, country FR), geocodefarm, geocodexyz, mapmyindia (`geocoder.url` base + key path), autonavi / baidu / tencent (WGS-84 → GCJ-02 as upstream CoordinateUtil), mygeocode, pluscodes (offline Open Location Code, 10 digits; no HTTP), factual (parity only — the Factual API was discontinued), plus TrackCore `custom` (`geocoder.url` template with `{lat}` `{lon}` `{lang}` `{key}`; accepts Nominatim/GeocodeJSON/flat JSON or plain text). Status per type: `location.UpstreamInventory`.
* `geocoder.format` uses upstream AddressFormat tokens `%p %c %s %d %t %u %r %h %f` (default `%h %r, %t, %s, %c`); language per request (`?lang=`, else user language, else `geocoder.language`) — sent as provider parameter and `Accept-Language`.
* Resilience: token bucket `geocoder.rateLimit` req/s (waits only within `geocoder.timeout`, else `rate_limited`), LRU (`cacheSize`, `cacheTtl`) + DB cache on coordinates rounded to `geocoder.cachePrecision` decimals (default 4 ≈ 11 m, max 8), timeout `geocoder.timeout`, circuit breaker (5 consecutive failures → open 30 s → single half-open probe), API keys redacted from errors.
* Async consumer: latest positions only, skips positions with an address, invalid positions unless `processInvalidPositions`, reuses the previous address when `position.distance <= reuseDistance`; provider failures complete the event (best effort, no backlog while offline).
* `GET /location/geocode?lat&lon&lang` — authenticated; 422 invalid input, 503 disabled/provider unavailable, 429 rate limited, 404 no address.

## LBS / Wi-Fi geolocation (TC-22-003)
Providers: google, universal (Google format at `geolocation.url`), mls (Google format; MLS retired — point `geolocation.url` at a compatible service), unwired, opencellid. Applies to outdated positions and, with `geolocation.processInvalidPositions`, invalid ones carrying `Network`; `geolocation.reuse` reuses previous coordinates for an identical network; `geolocation.requireWifi` skips networks without Wi-Fi access points (upstream); `geolocation.rateLimit` (req/s, non-blocking: over-limit positions are left unresolved so ingestion never waits). Result: `valid=true`, `fixTime=deviceTime`, `approximate=true`, provenance attribute `geolocation=<provider|reuse>`, speed/course/altitude 0 (upstream GeolocationHandler). Own circuit breaker; bounded by `geolocation.timeout` and the pipeline enricher timeout.

## Map matching (TC-22-005)
`mapMatching.enabled` + `mapMatching.url` (OSRM base URL, provider `osrm`). `mapMatching.key` is sent as `key` query parameter (redacted from errors). `OSRMMatcher.MatchPositions` chunks ≤ 100 points, never mutates stored data; snapped points get `matched="osrm"`, `rawLatitude`, `rawLongitude`. Used on request by `GET /history/route?matched=true`.

