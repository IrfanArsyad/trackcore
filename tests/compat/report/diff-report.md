# Differential report — TrackCore adapter vs Traccar 6.17.0

Generated 2026-12-02T06:04:01Z against `traccar/traccar:6.17.0` (http://127.0.0.1:18092, isolated container, synthetic data).

Exchanges: 30. Differences: 50 (accepted 50).

Classes: **bug** = must be fixed (fails the test); **open** = open gap; **accepted** = accepted difference with reason; **check** = processing-dependent value to review.

## Status codes

| exchange | reference | trackcore |
|---|---|---|
| POST /api/session | 200 | 200 |
| GET /api/server | 200 | 200 |
| POST /api/groups | 200 | 200 |
| POST /api/devices | 200 | 200 |
| POST /api/geofences | 200 | 200 |
| POST /api/permissions | 204 | 204 |
| POST /api/calendars | 200 | 200 |
| POST /api/drivers | 200 | 200 |
| POST /api/maintenance | 200 | 200 |
| GET /api/positions | 200 | 200 |
| GET /api/devices/{id} | 200 | 200 |
| GET /api/devices | 200 | 200 |
| GET /api/groups | 200 | 200 |
| GET /api/geofences | 200 | 200 |
| GET /api/calendars | 200 | 200 |
| GET /api/drivers | 200 | 200 |
| GET /api/maintenance | 200 | 200 |
| GET /api/notifications/types | 200 | 200 |
| GET /api/notifications/notificators | 200 | 200 |
| GET /api/commands/types | 200 | 200 |
| GET /api/reports/route | 200 | 200 |
| GET /api/reports/events | 200 | 200 |
| GET /api/reports/summary | 200 | 200 |
| GET /api/reports/trips | 200 | 200 |
| GET /api/reports/stops | 200 | 200 |
| GET /api/reports/geofences | 200 | 200 |
| GET /api/devices/{unknown} | 404 | 404 |
| POST /api/devices (invalid) | 400 | 400 |
| GET /api/devices (no session) | 401 | 401 |
| GET /api/session (no session) | 404 | 404 |

## Differences

| class | exchange | path | reference | trackcore | reason |
|---|---|---|---|---|---|
| accepted | GET /api/server | `.attributes.distanceUnit` | `"\u003cabsent\u003e"` | `"km"` | server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured |
| accepted | GET /api/server | `.attributes.language` | `"\u003cabsent\u003e"` | `"en"` | server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured |
| accepted | GET /api/server | `.attributes.speedUnit` | `"\u003cabsent\u003e"` | `"kmh"` | server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured |
| accepted | GET /api/server | `.attributes.timezone` | `"\u003cabsent\u003e"` | `"UTC"` | server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured |
| accepted | GET /api/server | `.attributes.trackcoreVersion` | `"\u003cabsent\u003e"` | `"\u003cvolatile\u003e"` | TrackCore reports its build version in server.attributes.trackcoreVersion (version stays 6.17.0) |
| accepted | GET /api/server | `.attributes.volumeUnit` | `"\u003cabsent\u003e"` | `"ltr"` | server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured |
| accepted | GET /api/server | `.coordinateFormat` | `null` | `"dd"` | server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests) |
| accepted | GET /api/server | `.latitude` | `0` | `-6.2` | server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests) |
| accepted | GET /api/server | `.longitude` | `0` | `106.8167` | server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests) |
| accepted | GET /api/server | `.mapUrl` | `null` | `"https://tile.openstreetmap.org/{z}/{x}/{y}.png"` | server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests) |
| accepted | GET /api/server | `.zoom` | `0` | `11` | server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests) |
| accepted | POST /api/devices | `.status` | `"offline"` | `"unknown"` | never-connected device: TrackCore status 'unknown' (devices module), upstream 'offline' |
| accepted | GET /api/positions | `[1].attributes.distance` | `666.26301` | `666.26` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[1].attributes.totalDistance` | `666.26301` | `666.26` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[2].attributes.distance` | `652.95725` | `652.96` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[2].attributes.totalDistance` | `1319.22026` | `1319.22` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[3].attributes.distance` | `13.32586` | `13.33` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[3].attributes.totalDistance` | `1332.54612` | `1332.55` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[4].attributes.distance` | `666.30322` | `666.3` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[4].attributes.totalDistance` | `1998.84933` | `1998.85` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[5].attributes.distance` | `666.32332` | `666.32` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[5].attributes.totalDistance` | `2665.17265` | `2665.17` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[6].attributes.distance` | `666.34342` | `666.34` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[6].attributes.totalDistance` | `3331.51608` | `3331.51` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[7].attributes.distance` | `666.36353` | `666.36` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[7].attributes.totalDistance` | `3997.87961` | `3997.87` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/positions | `[8].attributes.totalDistance` | `3997.87961` | `3997.87` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/notifications/types | `.extraInTrackCore` | `""` | `"custom, geofenceDwell, textMessage"` | TrackCore adds event types (geofenceDwell, textMessage, custom) |
| accepted | GET /api/notifications/notificators | `.extraInTrackCore` | `""` | `"firebase, push, pushover, sms, telegram, traccar, webhook, whatsapp"` | channels depend on configuration (TrackCore test stack configures SMTP and offers web/push/webhook/telegram/sms…) |
| accepted | GET /api/reports/route | `[1].attributes.distance` | `666.26301` | `666.26` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[1].attributes.totalDistance` | `666.26301` | `666.26` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[2].attributes.distance` | `652.95725` | `652.96` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[2].attributes.totalDistance` | `1319.22026` | `1319.22` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[3].attributes.distance` | `13.32586` | `13.33` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[3].attributes.totalDistance` | `1332.54612` | `1332.55` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[4].attributes.distance` | `666.30322` | `666.3` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[4].attributes.totalDistance` | `1998.84933` | `1998.85` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[5].attributes.distance` | `666.32332` | `666.32` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[5].attributes.totalDistance` | `2665.17265` | `2665.17` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[6].attributes.distance` | `666.34342` | `666.34` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[6].attributes.totalDistance` | `3331.51608` | `3331.51` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[7].attributes.distance` | `666.36353` | `666.36` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[7].attributes.totalDistance` | `3997.87961` | `3997.87` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/route | `[8].attributes.totalDistance` | `3997.87961` | `3997.87` | TrackCore stores distances with centimetre precision (differences < 0.01 m) |
| accepted | GET /api/reports/summary | `[0].distance` | `3997.87961` | `3997.87` | centimetre precision of TrackCore distances |
| accepted | GET /api/reports/summary | `[0].endOdometer` | `3997.87961` | `3997.87` | centimetre precision of TrackCore distances |
| accepted | GET /api/reports/trips | `[0].averageSpeed` | `16.19008` | `16.19004` | centimetre precision of TrackCore distances: averageSpeed = distance / duration (e.g. 3997.87961 m vs 3997.87 m over 480 s → 16.19008 vs 16.19004 kn) |
| accepted | GET /api/reports/trips | `[0].distance` | `3997.87961` | `3997.87` | centimetre precision of TrackCore distances |
| accepted | GET /api/reports/trips | `[0].endOdometer` | `3997.87961` | `3997.87` | centimetre precision of TrackCore distances |
| accepted | GET /api/devices/{unknown} | `` | `{"message":"Not Found","status":"404","url":"http://127.0.0.1:18092/api/devices/987654"}` | `null` | both 404; upstream body is the Jetty error page, TrackCore sends an empty body |
