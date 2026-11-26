# history — wiring (TC-08)

No tables (reads through `contracts.PositionReader`, `TripReader`, `EventReader`).

```go
histMod := history.New(history.Deps{
    DeviceAccess: devMod.Service,
    Devices:      devMod.Service.Directory(),
    Positions:    posMod.Service,
    Trips:        tripsMod.Service,   // optional contracts.TripReader (stop markers); nil → local detection
    Events:       eventsMod.Service,  // optional contracts.EventReader (event markers)
    Matcher:      locMod.Matcher,     // optional; *location.OSRMMatcher satisfies history.Matcher
                                      // (pass nil interface when locMod.Matcher == nil)
    Tracking:     cfg.Tracking,       // maxQueryRange, maxPageSize
    TripsConfig:  cfg.Trips,          // speedThreshold, minimalParkingDuration (fallback stops)
    SpeedBands:   nil,                // default km/h thresholds 20,60,90
})
```
Note: assign the matcher only when non-nil (`if locMod.Matcher != nil { d.Matcher = locMod.Matcher }`) to avoid a typed-nil interface.

## Routes
| Method | Path | Notes |
|---|---|---|
| GET | /history/route?deviceId=&from=&to=&limit=&cursor=&simplify=&tolerance=&bands=&seek=&matched= | `{points:[{id,t,lat,lon,speed,course,stop?,event?,matched?}], segments:[{fromIndex,toIndex,speedBand,band}], bands, stops, events, stats, timeline{start,end,duration,seekIndex}, simplified, tolerance, matched, matchError, nextCursor}` |
| GET | /history/export?deviceId=&from=&to=&format=gpx\|kml\|csv\|geojson | attachment; ≤ `MaxExportPoints` (default 50 000) else 422 (never silently truncated) |

* Range bounded by `tracking.maxQueryRange`; page ≤ `tracking.maxPageSize`; keyset cursor (opaque).
* Speed bands: `bands=` ascending km/h thresholds (≤ 10); edge band = mean speed of both points; consecutive edges merged into segments.
* Simplification: Douglas–Peucker (metres, default 10, max 5000) that always keeps first/last, stop and event points; marker `pointIndex` values are remapped.
* Stops: trips module stops (source `trips`) or local detection (speed ≤ `trips.speedThreshold` for ≥ `trips.minimalParkingDuration`, source `detected`).
* Stats: haversine distance, duration, max/average/moving-average speed of the (unsimplified) page; `partial` when paginated.
* Map matching (`matched=true`): requires a matcher (422 otherwise); provenance `matched:"osrm"` on the route and `matched:true` per snapped point (raw coordinates kept in position attributes by the matcher); matcher failure returns the raw route with `matchError`.
* CSV: formula-injection safe (`= + - @ \t \r` prefixed with `'`); GPX 1.1 (speed/course in `tc:` extensions), KML LineString + gx:Track, GeoJSON FeatureCollection (LineString, `coordTimes`, `speeds`).

## Known gaps
* Export loads the bounded range into memory (≤ MaxExportPoints) to reject oversize exports before streaming.
* Upstream `/api/positions/kmz` (zip) is not provided natively; the compatibility adapter can zip the KML output.
