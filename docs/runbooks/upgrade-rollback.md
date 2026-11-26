# Upgrade and rollback (TC-30-006)

TrackCore is one binary/image; the schema is migrated forward by Goose
migrations embedded in the binary (`migrations/`), applied at start when
`database.autoMigrate: true` (default) under a PostgreSQL advisory lock.
Migrations are forward-only in production: the `-- +goose Down` sections
exist for development and are **not** a rollback strategy for data.

## Before every upgrade

1. Read the release notes: note migrations ("schema version N → M"),
   config changes (unknown config keys are rejected at start, so removed
   keys must be deleted) and breaking API changes.
2. Check health: `/readyz` 200, no dead outbox rows
   (`trackcore_outbox_rows{status="dead"}`), enough disk for a backup plus
   migration headroom (≥ 2× the largest table for table rewrites).
3. **Backup**: Admin → Backups → Create (encrypted pg_dump). Copy it
   off-host. Back up `config.yaml` and `.env`.
4. Stage it: restore that backup into an isolated staging instance running
   the **new** version (see [backup-restore.md](backup-restore.md) restore drill),
   confirm migrations succeed, timing is acceptable and the UI works.

## Upgrade (compose)

```sh
git fetch --tags && git checkout vX.Y.Z      # or set TRACKCORE_IMAGE=registry/trackcore:X.Y.Z
docker compose build trackcore               # skip when pulling a published image
docker compose up -d trackcore               # stops old container, starts new one
docker compose logs -f trackcore             # "migration applied" lines, then ready
```

Shutdown is graceful (`server.shutdownTimeout`, `stop_grace_period: 30s`):
listeners stop accepting, in-flight work drains, durable outbox rows and
scheduled jobs resume after start. Devices reconnect automatically;
positions buffered on devices are delivered after reconnect.

Expected downtime: container restart + migration time (seconds for most
releases; release notes flag long migrations).

Verify: `/readyz` 200, Admin → Health (DB, outbox lag back to ~0, jobs
running), live map updates, one report.

## Rollback

Choose by whether the release changed the schema (release notes, or
`SELECT max(version_id) FROM goose_db_version` before/after).

### A. No schema change (or only additive, backward-compatible changes)

```sh
git checkout vPREVIOUS   # or TRACKCORE_IMAGE=registry/trackcore:PREVIOUS
docker compose up -d --build trackcore
```

An older binary starting on a newer schema finds nothing to migrate and
runs against tables it may not know; this is only safe for additive
migrations (new tables, nullable/defaulted columns, new indexes) that older
code ignores. Release notes state "rollback-safe: yes/no" per release —
verify it on the staging copy before relying on path A.

### B. Schema changed incompatibly → restore the pre-upgrade snapshot

1. While the **new** version still runs, restore the backup taken in
   "Before every upgrade" (Admin → Backups → Restore). The restore replaces
   the whole schema, including `goose_db_version`, with the pre-upgrade
   state.
2. Immediately stop it (`docker compose stop trackcore`) so it does not
   migrate the restored database forward again on restart.
3. Switch to the previous image/tag and start it:
   `docker compose up -d trackcore`.
4. If the new version cannot run at all, restore into a fresh database
   with the previous version instead (disaster recovery in
   [backup-restore.md](backup-restore.md)).

**Data loss window:** everything written between the pre-upgrade backup
and the rollback (positions, events, user changes) is lost. To keep it,
export positions for the window before restoring (`GET /api/v1/history/export`
or the reports background jobs) and re-import/replay if needed.

## Configuration rollback

Keep `config.yaml` in version control (it contains no secrets). Roll back
with the binary. A config that fails validation stops the process at start
with an explicit list of problems (`invalid configuration: …`), never with
partial operation.

## Checklist

- [ ] release notes read, config keys updated
- [ ] backup taken, verified (`sha256sum -c`), copied off-host
- [ ] staged on a restored copy
- [ ] maintenance window announced (device traffic tolerates short outages)
- [ ] upgraded, `/readyz` green, outbox lag normal, audit log shows no errors
- [ ] rollback decision documented (A or B) with data-loss window
