# Backup and restore (TC-30-005, TC-26-007)

What must be backed up:

| Data | Where | How |
|---|---|---|
| Database (all tenants, positions, events, settings, audit) | `db-data` volume | encrypted TrackCore backups (below) |
| Media files | `trackcore-media` volume (`media.path`) or S3 bucket | file/volume backup or bucket replication |
| Generated reports | `trackcore-data/reports` | not needed (regenerable, expire after `reports.fileRetention`) |
| Configuration | `config.yaml`, `.env` | keep in your secret store; `.env` holds the backup passphrase |

## Encrypted database backups

TrackCore runs `pg_dump --format=custom` as the schema owner
(`database.migrateDsnEnv`) and streams it through AES-256-GCM with a key
derived by Argon2id from `backup.passphrase` and a random salt. The format
(chunked STREAM construction: tampering, truncation, reordering and a
wrong passphrase are all detected) is specified in
`internal/modules/admin/BACKUP.md`.

* Files: `<backup.path>/trackcore-YYYYMMDDTHHMMSSZ.tcbk` (0600) plus a
  `.sha256` checksum of the encrypted file. Default path in the container:
  `/var/lib/trackcore/backups` (`trackcore-backups` volume).
* Backups are refused while `backup.passphrase` is empty.
* Manual: Admin → Backups → Create, or `POST /api/v1/admin/backups`
  (server administrator; one backup/restore at a time).
* Scheduled: `backup.schedule: 24h` registers job `admin.backup`; after each
  run only the newest `backup.keep` files are kept.
* Download for off-host storage: `GET /api/v1/admin/backups/{name}/download`
  (the file stays encrypted) or copy the volume:

  ```sh
  docker compose cp trackcore:/var/lib/trackcore/backups ./offsite/
  sha256sum -c ./offsite/backups/*.sha256
  ```

* Off-host copies: keep at least one copy outside the host (object storage,
  another site). The passphrase must be stored separately from the files.

## Media backup

Local storage: back up the `trackcore-media` volume while the server runs
(files are written atomically via temp file + rename, so a file copy never
sees partial objects):

```sh
docker run --rm -v trackcore_trackcore-media:/m:ro -v "$PWD":/out debian:trixie-slim \
  tar -C /m -czf /out/media-$(date -u +%Y%m%dT%H%M%SZ).tar.gz .
```

Restore media together with the database backup taken at the closest
time: metadata rows whose blob is missing answer `GET /media/{id}/content`
with 404, and blobs of devices deleted later are journaled and removed by
the `media.retention` job.

## Restore (destructive, needs downtime)

1. Announce maintenance. Optionally block device ports at the firewall —
   devices buffer and resend after the restart.
2. Take a fresh backup of the current state (so the restore can be undone).
3. Restore: Admin → Backups → Restore, type the confirmation phrase
   `RESTORE <name>`, or

   ```sh
   curl -X POST -H "X-CSRF-Token: $CSRF" -b cookies.txt -H 'Content-Type: application/json' \
     -d '{"confirm":"RESTORE trackcore-20261126T020000Z.tcbk"}' \
     https://track.example.com/api/v1/admin/backups/trackcore-20261126T020000Z.tcbk/restore
   ```

   The file is fully decrypted and authenticated before the database is
   touched; the SQL runs in one transaction (all-or-nothing). The response
   says `restartRequired: true`.
4. `docker compose restart trackcore` — migrations bring an older backup
   forward to the current schema.
5. Verify: log in, compare device/position counts with the backup's source
   (Admin → Statistics), check `/readyz`, check the audit log entry
   `backup.restore`.

Expected downtime ≈ decrypt + restore time (minutes for a few GB). Data
written after the backup was taken is lost (see the recovery point below).

### Restore on a new host (disaster recovery)

1. Install as in [install.md](install.md) with the **same**
   `TRACKCORE_BACKUP_PASSPHRASE` in `.env` (other secrets may be new).
2. `docker compose up -d`, wait for healthy.
3. Copy the backup into the volume:
   `docker compose cp ./trackcore-….tcbk trackcore:/var/lib/trackcore/backups/`
4. Complete the first-admin setup (temporary account), restore as above,
   restart. The restored users replace the temporary one.
5. Restore media and re-point DNS.

## Recovery objectives

* RPO = `backup.schedule` (e.g. 24 h). For a smaller RPO use PostgreSQL
  physical backups/WAL archiving (pgBackRest/WAL-G) on the `db` container —
  supported but outside TrackCore's built-in controls.
* RTO ≈ install time + restore time; rehearse it.

## Restore drill (do it regularly)

Restore the latest backup into an isolated instance (separate compose
project name, no published device ports, `egress` blocked) and compare
counts (devices, positions in the last day, users). Record the date and
duration. docs/07-deployment-operations.md requires regular restore tests.

## Data retention

Retention jobs are documented in [retention.md](retention.md).
