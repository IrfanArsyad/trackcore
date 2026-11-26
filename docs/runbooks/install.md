# Install (Docker Compose, two containers)

Audience: operators installing TrackCore on one Linux host. Result: the
`trackcore` container (Go binary with embedded UI) and the `db` container
(PostgreSQL 17 + PostGIS 3.5) with persistent volumes, the database
reachable only on an internal network.

## Requirements

* Linux x86-64 or arm64, Docker Engine ≥ 25 with the compose plugin.
* Sizing (initial lab, not a guarantee — docs/06-testing-benchmark.md):
  1k devices at 30 s ≈ 2.9 M positions/day ≈ 1 GB/day before indexes/WAL;
  start with 4 vCPU / 8 GB RAM / 60 GB SSD and monitor disk
  (docs/runbooks/monitoring.md).
* A DNS name for the web UI if you want TLS (recommended).
* Firewall: inbound 80/443 (proxy) or 8082 (direct), plus the device ports
  of the protocols you enable. Never expose 5432.

## 1. Get the release

```sh
git clone <your TrackCore repository> trackcore && cd trackcore
```

## 2. Generate configuration and secrets

The setup wizard writes `config.yaml` (no secrets) and `.env` (mode 0600:
database passwords, one-time setup token, backup passphrase):

```sh
go run ./scripts/setup -public-url https://track.example.com \
  -protocols gt06:5023,teltonika:5027,osmand:5055 -behind-proxy -out .
# or without Go installed:
docker run --rm -v "$PWD:/src" -w /src golang:1.27.4 go run ./scripts/setup -public-url https://track.example.com -out .
```

Details and the manual alternative: [setup-wizard.md](setup-wizard.md).
Store `TRACKCORE_BACKUP_PASSPHRASE` in your password manager now — backups
cannot be restored without it.

## 3. Match published ports to enabled protocols

`compose.yaml` publishes 8082 and the default device ports (GT06 5023/tcp,
Teltonika 5027/tcp+udp, OsmAnd 5055/tcp). Edit the `ports:` list so it
matches exactly the protocols enabled in `config.yaml` (see
[tls-and-ports.md](tls-and-ports.md)). Unpublished protocols are unreachable;
published but disabled ports are refused by the kernel.

## 4. Start

```sh
docker compose up -d --build        # or: make compose-up
docker compose ps                   # both services "healthy"
docker compose logs -f trackcore    # JSON logs; look for "migration applied" and readiness
```

On the first start the database container runs
`deploy/postgres/initdb/10-trackcore.sh`: it creates the schema owner
`trackcore_owner` (migrations, backups; BYPASSRLS because every tenant
table forces row-level security) and the runtime role `trackcore_app`
(NOSUPERUSER, NOBYPASSRLS — RLS enforced for all requests). TrackCore then
migrates as the owner (advisory locked) and grants DML to the runtime role.

## 5. Create the first administrator

Open the public URL. While no account exists the UI shows the setup
screen; enter the setup token from `.env` (`TRACKCORE_SETUP_TOKEN`), your
e-mail, name, a strong password and the first tenant name. The token is
single-use; afterwards remove it from `.env` (or leave it — setup returns
409 once done). See [setup-wizard.md](setup-wizard.md).

## 6. Put TLS in front

Use Caddy (automatic certificates) or nginx: [tls-and-ports.md](tls-and-ports.md).

## 7. Verify

| Check | Command / expectation |
|---|---|
| liveness | `curl -fsS http://127.0.0.1:8082/healthz` → 200 |
| readiness | `curl -fsS http://127.0.0.1:8082/readyz` → 200 (DB, migrations, listeners) |
| DB not exposed | `nc -vz <host> 5432` fails from outside |
| device port | `nc -vz <host> 5023` succeeds |
| metrics | scrape `/metrics` from the monitoring network ([monitoring.md](monitoring.md)) |
| backup | Admin → Backups → "Create backup" succeeds ([backup-restore.md](backup-restore.md)) |

## Development seed (non-production)

`make dev` runs the server against the local PostGIS test container with
`config/config.dev.yaml`; then

```sh
TRACKCORE_SEED_ADMIN_PASSWORD='choose-a-dev-password' make seed
```

creates a demo tenant, nested groups, six demo devices and a day of
synthetic GT06 positions around Tangerang Selatan (no real data).
