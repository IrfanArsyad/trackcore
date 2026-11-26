# Import differential report — Traccar 6.17.0 (POSTGRES) → TrackCore

Generated 2026-11-26T15:57:59Z. The reference database was populated through the reference API and Traccar Client positions, imported with the importer (`run`), and both servers were queried through the upstream API with the imported credentials.

Differences: map[accepted:1]

| class | exchange | path | reference | trackcore | reason |
|---|---|---|---|---|---|
| accepted | GET /api/devices/4 | `.status` | `"online"` | `"unknown"` | imported devices have not reported to TrackCore yet (status unknown) |

## Import report

# Traccar import report (run)

- dry run: false
- batch: `9cea64c1-4410-4092-8dff-5deaf705651e`
- tenant: `eaeedd39-b0f6-4df0-beb0-1786e55d7784`
- source: `postgres://traccar@127.0.0.1:55433/traccar?sslmode=disable` (postgres, last changeset `changelog-6.17.0`, pinned true)
- target schema: 2500
- started 2026-11-26T15:57:56Z, finished 2026-11-26T15:57:59Z

## Entities

| entity | source | imported | skipped | remapped ids |
|---|---|---|---|---|
| attribute | 0 | 0 | 0 | 0 |
| calendar | 0 | 0 | 0 | 0 |
| command | 0 | 0 | 0 | 0 |
| device | 4 | 4 | 0 | 0 |
| driver | 4 | 4 | 0 | 0 |
| geofence | 4 | 4 | 0 | 0 |
| group | 4 | 4 | 0 | 0 |
| maintenance | 0 | 0 | 0 | 0 |
| notification | 0 | 0 | 0 | 0 |
| order | 0 | 0 | 0 | 0 |
| server | 1 | 6 | 0 | 0 |
| user | 1 | 1 | 0 | 1 |

## Permission links

| table | source | imported | skipped |
|---|---|---|---|
| tc_device_attribute | 0 | 0 | 0 |
| tc_device_command | 0 | 0 | 0 |
| tc_device_driver | 0 | 0 | 0 |
| tc_device_geofence | 4 | 4 | 0 |
| tc_device_maintenance | 0 | 0 | 0 |
| tc_device_notification | 0 | 0 | 0 |
| tc_device_order | 0 | 0 | 0 |
| tc_group_attribute | 0 | 0 | 0 |
| tc_group_command | 0 | 0 | 0 |
| tc_group_driver | 0 | 0 | 0 |
| tc_group_geofence | 0 | 0 | 0 |
| tc_group_maintenance | 0 | 0 | 0 |
| tc_group_notification | 0 | 0 | 0 |
| tc_group_order | 0 | 0 | 0 |
| tc_user_attribute | 0 | 0 | 0 |
| tc_user_calendar | 0 | 0 | 0 |
| tc_user_command | 0 | 0 | 0 |
| tc_user_device | 4 | 4 | 0 |
| tc_user_driver | 4 | 4 | 0 |
| tc_user_geofence | 4 | 4 | 0 |
| tc_user_group | 4 | 4 | 0 |
| tc_user_maintenance | 0 | 0 | 0 |
| tc_user_notification | 0 | 0 | 0 |
| tc_user_order | 0 | 0 | 0 |
| tc_user_user | 0 | 0 | 0 |

## History

| stream | source | imported | skipped |
|---|---|---|---|
| events | 20 | 20 | 0 |
| positions | 48 | 48 | 0 |

## Not imported (unsupported)

| table | rows | reason |
|---|---|---|
| tc_actions | 44 | upstream audit log is not imported (kept in the old database) |
| tc_protocols | 268 | protocol/port overrides: configure protocols.<name> (convert-config) |

## Credentials

- preserved: 1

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
| count:user | true | source 1, imported 1, skipped (reported) 0 |
| count:group | true | source 4, imported 4, skipped (reported) 0 |
| count:calendar | true | source 0, imported 0, skipped (reported) 0 |
| count:device | true | source 4, imported 4, skipped (reported) 0 |
| count:geofence | true | source 4, imported 4, skipped (reported) 0 |
| count:attribute | true | source 0, imported 0, skipped (reported) 0 |
| count:driver | true | source 4, imported 4, skipped (reported) 0 |
| count:maintenance | true | source 0, imported 0, skipped (reported) 0 |
| count:command | true | source 0, imported 0, skipped (reported) 0 |
| count:notification | true | source 0, imported 0, skipped (reported) 0 |
| count:order | true | source 0, imported 0, skipped (reported) 0 |
| references:device.group/calendar | true | 0 mismatching devices of 4 |
| references:group.parent | true | 0 mismatching groups of 4 |
| permissions:user-links | true | 0 of 16 expected user links missing |
| history:positions-per-device | true | 0 devices with differing position counts |
| history:events-per-device | true | 0 devices with differing event counts |
| conversion:position-sample | true | 48 sampled positions, 0 mismatches (time, lat/lon, speed knots→m/s, course, altitude) |

## Issues

| entity | source id | severity | message |
|---|---|---|---|
| user | 1 | warning | original id 1 in use; legacy id 2 assigned |

## Target

- latestMigration: 2500
- schemaVersion: 2500
- tenantCreated: true

