# Monitoring: metrics and structured logs (TC-30-007)

## Endpoints

| Path | Purpose | Notes |
|---|---|---|
| `GET /healthz` | liveness | process up; use for container restarts |
| `GET /readyz` | readiness | DB ping, migrations, listeners; 503 while starting/stopping |
| `GET /metrics` | Prometheus text format | expose only to the monitoring network; optional bearer token and address allowlist (`metrics.token`, `metrics.allowedCidrs`, see below) |
| `GET /api/v1/admin/health` | detailed health (server admin) | DB latency, outbox, jobs, modules, disk |

## Metrics

All names start with `trackcore_`. Labels are low-cardinality (route
patterns, protocol, consumer, job, volume, provider) — never device,
user or tenant IDs.

Request/ingest/domain (core `internal/core/metrics`):

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `trackcore_http_requests_total` | counter | method, route, status | API/UI requests |
| `trackcore_http_request_duration_seconds` | histogram | method, route | latency |
| `trackcore_gateway_connections` | gauge | protocol, transport | open device connections |
| `trackcore_gateway_frames_total` | counter | protocol, result | decoded frames |
| `trackcore_gateway_errors_total` | counter | protocol, kind | framing/decoding/limit errors |
| `trackcore_gateway_bytes_total` | counter | protocol, direction | traffic |
| `trackcore_positions_total` | counter | outcome | accepted/duplicate/filtered/… |
| `trackcore_ingest_duration_seconds` | histogram | – | decode-to-commit latency |
| `trackcore_events_total` | counter | type | domain events |
| `trackcore_ws_clients` / `trackcore_ws_dropped_total` | gauge/counter | – | live clients, dropped messages |
| `trackcore_notifications_total` | counter | channel, status | deliveries |
| `trackcore_commands_total` | counter | state | command lifecycle |
| `trackcore_forwarded_total` | counter | type, status | forwarding deliveries |
| `trackcore_job_runs_total` | counter | job, status | scheduled job runs |
| `go_*`, `process_*` | – | – | runtime, RSS, FDs |

Operational, computed on scrape (`internal/modules/operations/collector.go`;
database-backed values are cached 10 s and bounded by a 2 s timeout):

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `trackcore_build_info` | gauge | version, go_version | always 1 |
| `trackcore_ui_embedded` | gauge | – | 0 = binary built without UI |
| `trackcore_db_pool_connections` | gauge | state=acquired/idle/total/max | pool usage |
| `trackcore_db_pool_empty_acquire_total` | counter | – | waits for a free connection |
| `trackcore_db_pool_acquire_wait_seconds_total` | counter | – | time spent waiting |
| `trackcore_outbox_rows` | gauge | consumer, status=pending/leased/dead | durable queue depth |
| `trackcore_outbox_lag_seconds` | gauge | consumer | age of the oldest unprocessed row |
| `trackcore_outbox_processed_total` / `_failed_total` | counter | – | handler outcomes |
| `trackcore_eventbus_sent_total` / `_dropped_total` / `_subscribers` | counter/gauge | – | live fan-out |
| `trackcore_job_last_run_timestamp_seconds` | gauge | job | last run |
| `trackcore_job_last_success` | gauge | job | 1 ok / 0 failed |
| `trackcore_job_last_duration_seconds`, `trackcore_job_runs` | gauge | job | duration, persisted run count |
| `trackcore_disk_free_bytes` / `trackcore_disk_total_bytes` | gauge | volume=data/media/backups/reports | free space |
| `trackcore_external_provider_up` | gauge | provider | last TCP probe (job `operations.provider-probe`, every 5 min) |
| `trackcore_external_provider_probe_seconds` | gauge | provider | probe connect latency |
| `trackcore_operations_scrape_errors_total` | counter | – | failed DB reads while scraping |

### Suggested alerts (Prometheus rules)

```yaml
groups:
- name: trackcore
  rules:
  - alert: TrackCoreDown
    expr: up{job="trackcore"} == 0
    for: 2m
  - alert: TrackCoreOutboxLag
    expr: max(trackcore_outbox_lag_seconds) > 300
    for: 10m
  - alert: TrackCoreOutboxDeadLetters
    expr: sum(trackcore_outbox_rows{status="dead"}) > 0
    for: 15m
  - alert: TrackCoreDiskLow
    expr: trackcore_disk_free_bytes / trackcore_disk_total_bytes < 0.15
    for: 15m
  - alert: TrackCoreJobFailing
    expr: trackcore_job_last_success == 0
    for: 1h
  - alert: TrackCoreBackupStale
    expr: time() - trackcore_job_last_run_timestamp_seconds{job="admin.backup"} > 2 * 86400
  - alert: TrackCoreDBPoolSaturated
    expr: trackcore_db_pool_connections{state="acquired"} / trackcore_db_pool_connections{state="max"} > 0.9
    for: 10m
  - alert: TrackCoreHTTP5xx
    expr: sum(rate(trackcore_http_requests_total{status=~"5.."}[5m])) / sum(rate(trackcore_http_requests_total[5m])) > 0.02
    for: 10m
  - alert: TrackCoreProviderDown
    expr: trackcore_external_provider_up == 0
    for: 30m
  - alert: TrackCoreNoPositions
    expr: sum(rate(trackcore_positions_total{outcome="accepted"}[15m])) == 0
    for: 30m
```

Also monitor the database container: connections vs `max_connections`,
WAL volume, replication/backup age, `db-data` volume usage.

## Structured logs

* One JSON object per line on stdout (`logging.format: json`, default) or
  logfmt text (`text`); level via `logging.level` / `TRACKCORE_LOG_LEVEL`.
* Standard keys: `time` (RFC 3339, UTC), `level`, `msg`, `service`
  (`trackcore`), `version`; components add `component`, `module`, `job`,
  `consumer`, `protocol`; HTTP request logs add `method`, `path` (no query
  string), `status`, `bytes`, `durationMs`, `ip`, `requestId`.
* `X-Request-ID` is returned on every response and appears in error
  envelopes (`error.requestId`) and logs — quote it when reporting issues.
* Redaction (`operations.NewLogger`): values of keys named like
  password/passphrase/secret/token/authorization/cookie/api key/private
  key/dsn/credential/signature/totp are replaced with `[REDACTED]`; URL
  user-info passwords (`postgres://u:…@h`), `password=…`-style pairs and
  `Bearer`/`Basic` credentials inside messages and errors are masked;
  config `Secret` values print as `[REDACTED]`.
* Never logged: raw device payloads beyond the bounded packet inspector,
  full positions at info level, request bodies, tokens.
* Levels: `error` needs action (failed job, dead-lettered event, 5xx),
  `warn` degraded (provider unreachable, retrying delivery, UI missing),
  `info` lifecycle (start, migrations, module states), `debug` per request.

Ship logs with the Docker logging driver (e.g. `json-file` with rotation,
or `journald`/Loki). Example rotation in `/etc/docker/daemon.json`:
`{"log-driver":"json-file","log-opts":{"max-size":"50m","max-file":"5"}}`.

## Protecting /metrics

The endpoint is open by default (backwards compatible). Configure either or
both of:

```yaml
metrics:
  token:
    env: TRACKCORE_METRICS_TOKEN   # or file: /run/secrets/metrics_token
  allowedCidrs: ["10.0.0.0/8", "127.0.0.1"]
```

* `token` — scrapers must send `Authorization: Bearer <token>`; otherwise
  `401` with `WWW-Authenticate: Bearer`. Compared in constant time; never logged.
* `allowedCidrs` — CIDRs or single addresses; other clients get `403`. The
  client address honours `server.trustedProxies` (X-Forwarded-For is only
  believed from trusted proxies), so behind a reverse proxy list the proxy
  in `trustedProxies` and the scraper here.
* Both set → a scrape must satisfy both.

With compose, put `TRACKCORE_METRICS_TOKEN=<random>` into `.env`
(`openssl rand -base64 32`) and run `docker compose up -d`; `compose.yaml`
passes it to the container and `metrics.token` defaults to
`{env: TRACKCORE_METRICS_TOKEN}`, so no `config.yaml` change is needed for
the token (every built-in secret defaults to its standard `TRACKCORE_*`
variable, see `config/config.example.yaml`). A `token:` block written in
`config.yaml` replaces that default (e.g. `file: /run/secrets/metrics`;
`{}` disables it). Add a `metrics:` block only for `allowedCidrs` or
another token source.
The reverse-proxy examples additionally block `/metrics` from the internet.

## Prometheus scrape example

```yaml
scrape_configs:
- job_name: trackcore
  metrics_path: /metrics
  static_configs: [{targets: ["trackcore:8082"]}]
  # with metrics.token set:
  authorization: {type: Bearer, credentials_file: /etc/prometheus/trackcore-metrics-token}
```
