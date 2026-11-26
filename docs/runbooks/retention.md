# Data retention jobs (TC-30-005)

Retention runs as scheduled jobs (`scheduled_jobs` table, advisory locked
so only one instance runs each job). Admin → Jobs (`GET /api/v1/admin/jobs`)
shows the last run, status, error and duration; `POST
/api/v1/admin/jobs/{name}/run` runs one now. Metrics:
`trackcore_job_last_success{job}`, `trackcore_job_last_run_timestamp_seconds{job}`.

| Data | Setting | Job | Behaviour |
|---|---|---|---|
| Positions | `tracking.retentionDays` (30; 0 = forever) | `positions.partitions` (6 h) | drops whole time partitions older than the retention window; also pre-creates future partitions |
| Outbox (completed rows) | `outbox.retention` (72 h) | `platform.outbox-purge` (1 h) | deletes `done` rows; pending/dead rows are kept |
| Report files | `reports.fileRetention` (7 days) | `reports.retention` (1 h) | deletes expired job files under `<dataDir>/reports` and their job rows |
| Media | `media.retentionDays` (90; 0 = forever) | `media.retention` (1 h) | deletes metadata and blobs in batches (local or S3), audited per tenant; cleans blobs of deleted devices |
| Forwarding delivery log | module setting (see forwarding WIRING.md) | `forwarding.deliveries.purge` (1 h) | deletes old delivery log rows; the queue itself is bounded per forwarder |
| Admin statistics | fixed retention (see admin WIRING.md) | `admin.stats-retention` (24 h) | prunes aggregated position statistics |
| Sessions, tokens, reset tokens | `security.*` TTLs | `identity.cleanup` (10 min) | removes expired sessions/tokens |
| Share links | `sharing.maxTtl` | `sharing.purge` (24 h) | removes expired shares |
| Geocoder cache | `geocoder.cacheTtl` | `location.geocodeCachePurge` (24 h) | removes expired cached addresses |
| Packet inspector | `gateway.captureRetention`, `captureMaxBytes` | gateway (in-memory ring) | bounded, redacted capture |
| Backups | `backup.keep` | `admin.backup` (`backup.schedule`) | keeps the newest N encrypted backups |
| Audit log | – | none (kept) | export/archive manually if required by policy |

## Changing retention

1. Edit `config.yaml` (e.g. `tracking.retentionDays: 90`) and restart.
2. Shortening retention deletes data at the next job run — take a backup
   first if the data may be needed.
3. Lengthening retention applies to data not yet deleted.

## Disk planning

Positions dominate: ≈ 350 bytes/position before indexes (1k devices at
30 s ≈ 1 GB/day). Size the `db-data` volume for `retentionDays` × daily
volume × ~2 (indexes, WAL, bloat) and alert on
`trackcore_disk_free_bytes` ([monitoring.md](monitoring.md)). Media is
bounded per tenant by `media.tenantQuotaBytes`.
