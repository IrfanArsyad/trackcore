# Import differential report — Traccar 6.17.0 (MYSQL) → TrackCore

Generated 2026-12-02T05:49:31Z. The reference database was populated through the reference API and Traccar Client positions, imported with the importer (`run`), and both servers were queried through the upstream API with the imported credentials.

Differences: map[accepted:9]

| class | exchange | path | reference | trackcore | reason |
|---|---|---|---|---|---|
| accepted | GET /api/attributes/computed/14 | `.expression` | `"speed \u003e 50"` | `"knots(speed) \u003e 50.0"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/15 | `.expression` | `"ignition ? 1 : 0"` | `"(has(attributes.ignition) \u0026\u0026 attributes.ignition) ? 1.0 : 0.0"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/16 | `.expression` | `"batteryLevel * 2 + 1"` | `"(attributes.batteryLevel * 2.0) + 1.0"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/17 | `.expression` | `"motion \u0026\u0026 speed \u003e= 10"` | `"attributes.motion \u0026\u0026 (knots(speed) \u003e= 10.0)"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/19 | `.expression` | `"speed \u003e 9 \u0026\u0026 speed \u003c 10"` | `"(knots(speed) \u003e 9.0) \u0026\u0026 (knots(speed) \u003c 10.0)"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/20 | `.expression` | `"speed * 2"` | `"knots(speed) * 2.0"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | GET /api/attributes/computed/21 | `.expression` | `"speed \u003e 9.6"` | `"knots(speed) \u003e 9.6"` | TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges |
| accepted | EVAL empty(missingAttr) ? 1 : 0 | `status` | `400` | `200` | empty() of a missing attribute is true in TrackCore; upstream JEXL strict mode fails (JEXL-COMPAT.md) |
| accepted | GET /api/devices/3 | `.status` | `"online"` | `"unknown"` | imported devices have not reported to TrackCore yet (status unknown) |

## Import report

# Traccar import report (run)

- dry run: false
- batch: `ab97f3e7-aefe-45a6-a3d3-1c2ee70d7585`
- tenant: `38844d67-7d7d-4f4f-87c9-37da7c132c88`
- source: `traccar:REDACTED@tcp(127.0.0.1:23306)/traccar` (mysql, last changeset `changelog-6.17.0`, pinned true)
- target schema: 2700
- started 2026-12-02T05:49:29Z, finished 2026-12-02T05:49:30Z

## Entities

| entity | source | imported | skipped | remapped ids |
|---|---|---|---|---|
| attribute | 21 | 21 | 0 | 0 |
| calendar | 3 | 3 | 0 | 0 |
| command | 3 | 3 | 0 | 0 |
| device | 3 | 3 | 0 | 0 |
| driver | 3 | 3 | 0 | 0 |
| geofence | 3 | 3 | 0 | 0 |
| group | 6 | 6 | 0 | 0 |
| maintenance | 3 | 3 | 0 | 0 |
| notification | 6 | 6 | 0 | 0 |
| order | 3 | 3 | 0 | 0 |
| server | 1 | 6 | 0 | 0 |
| user | 4 | 4 | 0 | 1 |

## Permission links

| table | source | imported | skipped |
|---|---|---|---|
| tc_device_attribute | 21 | 21 | 0 |
| tc_device_command | 3 | 3 | 0 |
| tc_device_driver | 3 | 3 | 0 |
| tc_device_geofence | 3 | 3 | 0 |
| tc_device_maintenance | 3 | 3 | 0 |
| tc_device_notification | 3 | 3 | 0 |
| tc_device_order | 0 | 0 | 0 |
| tc_group_attribute | 0 | 0 | 0 |
| tc_group_command | 0 | 0 | 0 |
| tc_group_driver | 0 | 0 | 0 |
| tc_group_geofence | 0 | 0 | 0 |
| tc_group_maintenance | 0 | 0 | 0 |
| tc_group_notification | 3 | 3 | 0 |
| tc_group_order | 0 | 0 | 0 |
| tc_user_attribute | 21 | 21 | 0 |
| tc_user_calendar | 3 | 3 | 0 |
| tc_user_command | 3 | 3 | 0 |
| tc_user_device | 6 | 6 | 0 |
| tc_user_driver | 3 | 3 | 0 |
| tc_user_geofence | 3 | 3 | 0 |
| tc_user_group | 6 | 6 | 0 |
| tc_user_maintenance | 3 | 3 | 0 |
| tc_user_notification | 9 | 9 | 0 |
| tc_user_order | 3 | 3 | 0 |
| tc_user_user | 0 | 0 | 0 |

## History

| stream | source | imported | skipped |
|---|---|---|---|
| events | 18 | 18 | 0 |
| positions | 36 | 36 | 0 |

## Not imported (unsupported)

| table | rows | reason |
|---|---|---|
| tc_actions | 164 | upstream audit log is not imported (kept in the old database) |
| tc_protocols | 268 | protocol/port overrides: configure protocols.<name> (convert-config) |
| tc_statistics | 1 | upstream statistics are not imported |

## Credentials

- preserved: 4

## Field mappings

| field | source | target |
|---|---|---|
| position.speed | knots | m/s (÷1.94384, UnitsConverter ratio) |
| position.attributes.distance/totalDistance | attributes (m) | distance/total_distance columns (m) |
| position/event times | timestamp without time zone (--source-tz) | timestamptz UTC |
| device/group/geofence attributes.speedLimit | knots | m/s (geofence: speedLimit field) |
| geofence.area | WKT (lat lon) | area (validated, PostGIS geometry) |
| calendar.data | bytea iCalendar | text iCalendar (validated) |
| attribute.expression | JEXL | CEL via /api/v1/attributes/computed/convert-jexl (unsupported → skipped) |
| user.administrator | boolean | role admin (+serverAdmin with --server-admins) |
| user.userLimit != 0 | manager | role manager |
| user.hashedpassword/salt | PBKDF2 (SHA1 | SHA256$iter) | preserved (identity verifies, rehashes to Argon2id on login) or reissued |
| user.map/latitude/longitude/zoom/poiLayer | columns | preferences.mapLayer / attributes traccar.* |
| notification.notificators | comma list | channels[] |
| ids | integer id | UUID + legacy_id (original id unless conflicting) + import_id_map |

## Reconciliation

| check | ok | detail |
|---|---|---|
| count:user | true | source 4, imported 4, skipped (reported) 0 |
| count:group | true | source 6, imported 6, skipped (reported) 0 |
| count:calendar | true | source 3, imported 3, skipped (reported) 0 |
| count:device | true | source 3, imported 3, skipped (reported) 0 |
| count:geofence | true | source 3, imported 3, skipped (reported) 0 |
| count:attribute | true | source 21, imported 21, skipped (reported) 0 |
| count:driver | true | source 3, imported 3, skipped (reported) 0 |
| count:maintenance | true | source 3, imported 3, skipped (reported) 0 |
| count:command | true | source 3, imported 3, skipped (reported) 0 |
| count:notification | true | source 6, imported 6, skipped (reported) 0 |
| count:order | true | source 3, imported 3, skipped (reported) 0 |
| references:device.group/calendar | true | 0 mismatching devices of 3 |
| references:group.parent | true | 0 mismatching groups of 6 |
| permissions:user-links | true | 0 of 60 expected user links missing |
| history:positions-per-device | true | 0 devices with differing position counts |
| history:events-per-device | true | 0 devices with differing event counts |
| conversion:position-sample | true | 36 sampled positions, 0 mismatches (time, lat/lon, speed knots→m/s, course, altitude) |

## Issues

| entity | source id | severity | message |
|---|---|---|---|
| user | 1 | warning | original id 1 in use; legacy id 5 assigned |
| attribute | 1 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 1 | info | JEXL "speed > 50" converted to CEL "knots(speed) > 50.0" |
| attribute | 2 | info | JEXL "ignition ? 1 : 0" converted to CEL "(has(attributes.ignition) && attributes.ignition) ? 1.0 : 0.0" |
| attribute | 3 | info | JEXL "batteryLevel * 2 + 1" converted to CEL "(attributes.batteryLevel * 2.0) + 1.0" |
| attribute | 4 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 4 | info | JEXL "motion && speed >= 10" converted to CEL "attributes.motion && (knots(speed) >= 10.0)" |
| attribute | 6 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 6 | info | JEXL "speed > 50" converted to CEL "knots(speed) > 50.0" |
| attribute | 7 | info | JEXL "ignition ? 1 : 0" converted to CEL "(has(attributes.ignition) && attributes.ignition) ? 1.0 : 0.0" |
| attribute | 8 | info | JEXL "batteryLevel * 2 + 1" converted to CEL "(attributes.batteryLevel * 2.0) + 1.0" |
| attribute | 9 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 9 | info | JEXL "motion && speed >= 10" converted to CEL "attributes.motion && (knots(speed) >= 10.0)" |
| attribute | 11 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 11 | info | JEXL "speed > 9 && speed < 10" converted to CEL "(knots(speed) > 9.0) && (knots(speed) < 10.0)" |
| attribute | 12 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 12 | info | JEXL "speed * 2" converted to CEL "knots(speed) * 2.0" |
| attribute | 13 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 13 | info | JEXL "speed > 9.6" converted to CEL "knots(speed) > 9.6" |
| attribute | 14 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 14 | info | JEXL "speed > 50" converted to CEL "knots(speed) > 50.0" |
| attribute | 15 | info | JEXL "ignition ? 1 : 0" converted to CEL "(has(attributes.ignition) && attributes.ignition) ? 1.0 : 0.0" |
| attribute | 16 | info | JEXL "batteryLevel * 2 + 1" converted to CEL "(attributes.batteryLevel * 2.0) + 1.0" |
| attribute | 17 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 17 | info | JEXL "motion && speed >= 10" converted to CEL "attributes.motion && (knots(speed) >= 10.0)" |
| attribute | 19 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 19 | info | JEXL "speed > 9 && speed < 10" converted to CEL "(knots(speed) > 9.0) && (knots(speed) < 10.0)" |
| attribute | 20 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 20 | info | JEXL "speed * 2" converted to CEL "knots(speed) * 2.0" |
| attribute | 21 | info | speed is stored in m/s; converted with knots() to keep the upstream values in knots |
| attribute | 21 | info | JEXL "speed > 9.6" converted to CEL "knots(speed) > 9.6" |

## Target

- latestMigration: 2700
- schemaVersion: 2700
- tenantCreated: true

