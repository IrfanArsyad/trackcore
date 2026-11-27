# ADR 013 — Traccar history import writes positions/events directly

Status: accepted (TC-29-006/008)

## Context
`trackcore import-traccar` migrates a pinned Traccar 6.17.0 database (docs/08). Configuration
objects (users, groups, devices, geofences, calendars, notifications, computed
attributes, saved commands, drivers, maintenance, orders, permission links) are created
through the native API in-process, so every module validates, authorizes, audits and
links them itself. History is different: a production Traccar database holds millions of
`tc_positions` / `tc_events` rows, and the only position write contract,
`contracts.Ingestor`, is the live ingest pipeline. Replaying history through it would

* re-run filters, `time.override`, retention cut-off and invalid-fix policy, dropping or
  rewriting historical data that upstream already accepted;
* re-run event detection (outbox consumers), duplicating the imported `tc_events` and
  producing different events than the old server did;
* fire notifications, forwarding and web pushes for months-old data;
* rewind or race the live state of devices that are already reporting to TrackCore.

## Decision
The importer writes history rows directly, under these constraints:

1. It is an offline administrator tool (never a runtime path) and runs with the owner /
   migration credentials (`database.migrateDsn`), the same credentials that run Goose.
2. It refuses to run unless the target schema version equals the binary's embedded
   migrations (`goose_db_version`, at least the 02500 compatibility migration) and the
   source Liquibase changelog ends at `changelog-6.17.0` (`--allow-schema` overrides
   the source check only).
3. Writes are limited to: `positions` (COPY, tenant-scoped transaction,
   `ensure_positions_partition` per touched month, `message_key = imp:<batch>:<id>`),
   `latest_positions` (newest imported position per imported device, with the
   positions module's `fix_time` guard so live data is never rewound), `events`
   (deterministic id `UUIDv5(event:<tenant>:import:<batch>:<id>)`,
   `dedupe_key = import:<batch>:<id>`, no outbox rows → no notifications), the
   `legacy_id` column of the ADR-012 whitelisted tables, `users.password_hash/salt`
   (upstream PBKDF2 values that identity verifies and rehashes to Argon2id on first
   login), the identity sequences of `legacy_id` and `positions_id_seq`, and the
   compatibility-owned `import_batches`, `import_id_map`, `import_checkpoints`.
4. Every history batch commits its rows and its checkpoint in one transaction
   (exactly-once resume). Original position ids are preserved when free; colliding ids
   are remapped and recorded in `import_id_map` so imported events keep their
   `positionId`.
5. Units/times are converted exactly as the REST adapter does (knots → m/s with the
   upstream `UnitsConverter` ratio, `attributes.distance/totalDistance` → columns,
   source `timestamp without time zone` interpreted in `--source-tz`, course normalised
   to [0,360)). Positions older than `tracking.retentionDays` are skipped and reported
   (the retention job would purge them).
6. Reconciliation compares per-device counts and reads a sample of converted positions
   back through the native positions API.
7. Rollback deletes by batch id: the batch's tenant when the batch created it,
   otherwise every object through the native API in reverse dependency order (device
   deletion cascades positions, events, links and live state).

## Consequences
History import is fast and side-effect free, at the price of a documented coupling to
the positions/events table layout. That coupling is guarded by the exact
schema-version check; any change to those tables requires updating
`internal/modules/compatibility/import_history.go` and this ADR in the same change.
