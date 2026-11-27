# Secure setup wizard and first administrator (TC-30-003)

TrackCore has two setup steps; both avoid default credentials.

## Step 1 — configuration wizard (`scripts/setup`)

```sh
go run ./scripts/setup -public-url https://track.example.com \
  [-http-port 8082] [-protocols gt06:5023,teltonika:5027,osmand:5055] \
  [-behind-proxy] [-language en|id] [-out .] [-force] [-i]
```

What it does (`internal/modules/operations/wizard.go`):

* Validates answers: absolute http(s) public URL without credentials,
  ports 1–65535 without collisions (web and protocol ports), protocol and
  role names, map coordinates, language.
* Generates five independent 256-bit secrets from `crypto/rand`
  (URL-safe base64): PostgreSQL superuser password, schema owner password,
  runtime role password, the one-time **setup token** and the **backup
  passphrase**.
* Writes `config.yaml` (0640) that references secrets only by environment
  variable (`database.dsnEnv`, `database.migrateDsnEnv`,
  `security.setupToken.env`, `backup.passphrase.env`) — safe to keep in
  version control — and `.env` (0600) with the secrets and the composed
  DSNs. Both are written atomically (temp file + fsync + rename). The
  optional integration secrets listed empty in `.env`
  (`TRACKCORE_SMTP_PASSWORD`, `TRACKCORE_METRICS_TOKEN`, …) need no
  `config.yaml` block: every built-in secret defaults to its standard
  `TRACKCORE_*` variable. Only assistant provider keys (`ANTHROPIC_API_KEY`,
  `OPENAI_API_KEY`) also need a provider entry under `assistant.providers`.
* Parses and validates the generated config with the real loader before
  writing anything; refuses to overwrite existing files without `-force`.
* `https://` public URLs set `security.secureCookies: true`; `-behind-proxy`
  trusts private proxy ranges for `X-Forwarded-For` and binds the published
  web port to 127.0.0.1 (`TRACKCORE_HTTP_BIND`).
* Secrets are never printed to stdout.

`-i` asks interactively for public URL, protocols and proxy mode.

### Manual alternative

Copy `config/config.example.yaml` (complete reference of every key) to
`config.yaml`, copy `deploy/compose.env.example` to `.env`, replace every
`CHANGE_ME` with `openssl rand -base64 32 | tr '+/' '-_' | tr -d '='`, and
`chmod 600 .env`. Secrets can also come from files
(`setupToken: {file: /run/secrets/setup_token}`) when you use Docker/Kubernetes
secrets; the DSNs currently must come from environment variables.

## Step 2 — first administrator (in the browser)

1. While no user exists, `GET /api/v1/server/info` returns
   `setupRequired: true` and the UI shows the setup page.
2. Enter the setup token (`TRACKCORE_SETUP_TOKEN` from `.env`). If no
   token is configured, the server writes a random one to
   `<server.dataDir>/setup-token` (mode 0600). The token value is never
   logged: at the first start without users the server writes one WARN
   line ("initial setup required") that only names where the token is —
   `setupTokenFile=<path>` for a generated token, or `setupTokenEnv=<VAR>`
   (`setupTokenFile` for a `file:` SecretRef) for a configured
   `security.setupToken`. Read the token with e.g.
   `docker compose exec trackcore cat /var/lib/trackcore/setup-token`. The file is deleted once setup
   completes. The setup page shows "already set up" as soon as
   `server/info` reports `setupRequired: false`.
3. Provide e-mail, name, password (≥ `security.passwordMinLength`, Argon2id
   hashed) and the first tenant name. `POST /api/v1/setup` creates the
   tenant and a **server administrator**, then returns 409 for every later
   call; the endpoint is strictly rate limited.
4. Recommended next steps: enable TOTP for the administrator
   (Account → Security), create tenant admins instead of using the server
   administrator daily, and review Admin → Settings.

## Hardening checklist

- [ ] `.env` is 0600, owned by the deploy user, excluded from VCS and from
      the Docker build context (`.dockerignore`).
- [ ] The backup passphrase is stored offline (password manager / vault).
- [ ] `security.secureCookies: true` and TLS in front ([tls-and-ports.md](tls-and-ports.md)).
- [ ] `security.registration: false` unless self-registration is wanted.
- [ ] Only the needed device ports are published.
- [ ] `/metrics` reachable only from the monitoring network.
- [ ] `egress.allowPrivate: false` unless forwarders must reach internal hosts
      (then prefer `egress.allowHosts`).
