# TrackCore

TrackCore is a self-hosted GPS tracking server: one Go binary with an
embedded Vue 3 web UI and PostgreSQL/PostGIS as its only required
dependency. It is a re-implementation of the behaviour of **Traccar 6.17.0**
(device protocols, upstream-compatible `/api` and `/api/socket`, reports,
events, notifications, commands) with multi-tenant row-level security,
a durable outbox, encrypted backups and a modern UI. No Redis, NATS or
separate frontend server is required.

* Live map over WebSocket (`/ws/v1/tracking`), history, trips/stops,
  geofences, telemetry, computed attributes, events and notifications
  (web, e-mail, SMS, Telegram, webhooks, Web Push), commands with approval
  for risky actions, drivers, maintenance, orders, POI, sharing links.
* Reports (route, events, trips, stops, summary, geofences, chart,
  statistics, drivers, maintenance) as JSON/CSV/XLSX, background jobs and
  scheduled e-mail reports.
* Position/event/raw forwarding with a bounded persistent retry queue,
  HMAC signing and SSRF protection; media ingestion with quotas.
* Admin: settings schema, module enable/disable, audit log, statistics,
  health, jobs, outbox and encrypted backup/restore.

Requirements and design: the planning package in `../../trackcore/`
(`docs/00-architecture.md`, PRD/SRS/TRD, module docs, tasks). Binding
implementation rules: [docs/CONVENTIONS.md](docs/CONVENTIONS.md) and
[docs/API-ROUTES.md](docs/API-ROUTES.md).

## Quick start (Docker Compose)

```sh
go run ./scripts/setup -public-url https://track.example.com -out .   # config.yaml + .env (0600) with fresh secrets
docker compose up -d --build                                          # trackcore + PostGIS (DB not published)
```

Open the public URL and create the first administrator with the setup
token from `.env`. Put Caddy or nginx in front for TLS
(`deploy/caddy`, `deploy/nginx`). Full guide: [docs/runbooks/install.md](docs/runbooks/install.md).

## Development

Prerequisites: Go (version in `go.mod`), Node ≥ 22, Docker (PostGIS).

```sh
docker run -d --name trackcore-testdb -e POSTGRES_USER=trackcore -e POSTGRES_PASSWORD=trackcore \
  -e POSTGRES_DB=trackcore -p 127.0.0.1:55432:5432 postgis/postgis:17-3.5
cp .env.example .env         # optional: local overrides (DB, setup token, keys) read by the Makefile
make dev                     # API on :8082 with config/config.dev.yaml (gt06/teltonika/osmand enabled)
make web-dev                 # Vite dev server with /api and /ws proxied to :8082
TRACKCORE_SEED_ADMIN_PASSWORD='dev-password-123' make seed   # demo tenant, groups, devices, synthetic positions
```

`make help` lists all targets:

| Target | What it does |
|---|---|
| `make build` | `npm run build` in `web/` (output → `internal/webassets/dist`) then a static `-trimpath` Go build with the UI embedded |
| `make test` / `make race` | Go tests / with the race detector |
| `make integration` | all tests against PostGIS (`TEST_DB`, default the container above) |
| `make integration-docker` | Docker-backed checks (compose DB bootstrap, real pg_dump round trip) |
| `make lint` | `go vet`, golangci-lint, web lint + typecheck |
| `make fuzz` | every Go fuzz target for `FUZZTIME` |
| `make web-test` / `make e2e` | Vitest / Playwright |
| `make sbom` | CycloneDX SBOMs for Go and web dependencies |
| `make docker` / `make compose-up` | container image / two-container stack |
| `make migrate` / `make seed` | apply migrations / seed demo data |

Tests that need PostgreSQL read `TRACKCORE_TEST_DATABASE_URL` (e.g.
`postgres://trackcore:trackcore@127.0.0.1:55432/trackcore?sslmode=disable`)
and create one fresh database per test; they are skipped when it is unset.

## Layout

```
cmd/trackcore/            binary: wiring and subcommands
internal/core/            config, database (RLS scopes, migrations), outbox, eventbus, scheduler,
                          module SDK, httpx, auth, audit, egress (SSRF), metrics, contracts
internal/gateway/         TCP/UDP/HTTP device listeners and sessions
internal/protocol/        protocol SDK (framing, binary, checksums, registry)
internal/modules/<name>/  domain modules (devices, positions, reports, forwarding, media, admin, operations, …)
internal/webassets/       go:embed of the Vue build + SPA handler (CSP, caching, precompressed assets)
protocols/<name>/         device protocol adapters with upstream fixtures
migrations/               Goose SQL migrations (number ranges per module)
web/                      Vue 3 + TypeScript UI
config/                   config.example.yaml (every key, commented), config.dev.yaml
deploy/                   PostgreSQL init, Caddy and nginx examples, compose env template
scripts/                  setup wizard, dev seed, parity tooling
docs/                     conventions, API routes, runbooks, licenses
parity/                   pinned upstream inventory (Traccar v6.17.0)
```

## Documentation

* Operations runbooks: [install](docs/runbooks/install.md),
  [setup wizard](docs/runbooks/setup-wizard.md),
  [TLS and ports](docs/runbooks/tls-and-ports.md),
  [backup and restore](docs/runbooks/backup-restore.md),
  [upgrade and rollback](docs/runbooks/upgrade-rollback.md),
  [monitoring (metrics, logs)](docs/runbooks/monitoring.md),
  [offline operation](docs/runbooks/offline-operation.md),
  [retention](docs/runbooks/retention.md)
* Configuration reference: [config/config.example.yaml](config/config.example.yaml)
* Licenses and upstream provenance: [docs/LICENSES.md](docs/LICENSES.md)
* Module wiring notes: `internal/modules/*/WIRING.md`

## License

Apache License 2.0. TrackCore contains code derived from Traccar
(Apache-2.0); see [docs/LICENSES.md](docs/LICENSES.md) for provenance and
NOTICE requirements.
