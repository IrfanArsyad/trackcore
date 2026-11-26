# operations — wiring notes (TC-30, TC-00-004/005/006)

Module id `operations`, version 1.0.0, **required**, depends on `platform`.
No owned tables, no migrations (range 02600–02699 reserved, unused).

## Constructor

```go
ops := operations.New(operations.Deps{
    Config:    cfg,              // full config.Config (map, media, backup, data dir, providers)
    DB:        db,               // optional: DB pool gauges
    Outbox:    ob,               // optional: queue depth/lag gauges
    Scheduler: sched,            // optional: job health gauges
    Bus:       bus,              // optional: live fan-out gauges
    Metrics:   m,                // optional: collector registered on m.Registry at Start (once)
    UI:        nil,              // default webassets.FS() (embedded Vue build)
    DynamicOrigins: func() []string { /* e.g. admin map.tileUrl/styleUrl origins */ return nil },
    Version:   version,
    Log:       logger,
})
registry.MustRegister(ops)
```

Logger for the whole process (call before anything else logs):

```go
logger, err := operations.NewLogger(cfg.Logging, os.Stdout, version) // JSON|text, level, redaction
slog.SetDefault(logger)
```

## Capabilities

| Capability | What |
|---|---|
| `RootRoutes` | `GET`/`HEAD /*` → embedded SPA (`internal/webassets`). Registered last-resort catch-all at the server root; `/api/*`, `/ws/*`, `/healthz`, `/readyz`, `/metrics` routes of other modules win in chi; unmatched reserved prefixes return the JSON 404 envelope. Alternative: mount `ops.UIHandler()` as the root router's `NotFound` handler. |
| `Jobs` | `operations.provider-probe` (every 5 min, at start): TCP reachability of enabled server-side external providers → `trackcore_external_provider_up{provider}` + transition logs. |
| `Start` | registers the operational Prometheus collector once; logs UI-embedded status, enabled providers and offline-readiness findings. |
| `Prober()` | provider inventory + last probe result (for an admin view). |

Collector metrics (names/labels in docs/runbooks/monitoring.md):
`trackcore_build_info`, `trackcore_ui_embedded`, `trackcore_db_pool_*`,
`trackcore_outbox_rows|lag_seconds|processed_total|failed_total`,
`trackcore_eventbus_*`, `trackcore_job_*`, `trackcore_disk_free_bytes|total_bytes{volume}`,
`trackcore_external_provider_up|probe_seconds{provider}`,
`trackcore_operations_scrape_errors_total`. DB-backed values are cached 10 s,
bounded by a 2 s timeout per scrape.

## internal/webassets

* `webassets.FS()` — `//go:embed all:dist`. The Vite build
  (`web/vite.config.ts` → `../internal/webassets/dist`, `emptyOutDir`)
  replaces the committed placeholder; `dist/.gitkeep` keeps the embed
  pattern valid on a fresh clone (Makefile `web` re-creates it). Without
  `dist/index.html` the handler serves a built-in placeholder page.
* `webassets.Handler(fs, Options)` — SPA serving: ServeContent (Range,
  ETag/304), `immutable` caching for content-hashed files (`assets/` or
  `name-<hash>.ext`), `no-cache` for index/other files, precompressed
  `.br`/`.gz` siblings with `Vary: Accept-Encoding`, index.html fallback for
  extension-less client routes, plain 404 for missing assets, JSON 404 for
  `/api`, `/ws`, `/metrics`, `/healthz`, `/readyz`, hidden files never
  served, GET/HEAD only. HTML gets a CSP: `script-src 'self'`,
  `worker-src 'self' blob:` (MapLibre), `connect-src`/`img-src` with the
  configured tile/style origins (`operations.MapOrigins(cfg.Map)` +
  `DynamicOrigins`, sanitised), `frame-ancestors 'none'`, `object-src 'none'`.
* `webassets.Status(fs)` — present/placeholder/file count.

## Setup wizard (`scripts/setup`)

`operations.Generate(WizardInput, rand)` + `operations.WriteFiles(dir, out, force)`:
validated answers → `config.yaml` (env references only) and `.env` (0600,
generated secrets). Docs: docs/runbooks/setup-wizard.md.

## Requirements on `cmd/trackcore` (not owned here)

* Subcommands used by Dockerfile/compose/Makefile: `trackcore serve -config <path>`
  and `trackcore migrate -config <path>`.
* Build metadata via `-ldflags "-X main.version=… -X main.commit=… -X main.date=…"`
  (Makefile `LDFLAGS`, Dockerfile build args) → foundation.Build / ops Version.
* `POST /api/v1/media` needs a larger body limit than `server.maxBodyBytes`
  (media WIRING.md).

## Deployment artefacts validated by tests in this package

| File | Test |
|---|---|
| `config/config.example.yaml`, `config/config.dev.yaml` | `TestConfigExampleLoads`, `TestConfigExampleIsComplete` (every `config.Config` key), `TestConfigExampleSupersetOfPlanning`, `TestConfigExampleHasNoInlineSecrets` |
| `Dockerfile`, `.dockerignore` | `TestDockerfileMultiStageSecure` |
| `compose.yaml`, `deploy/postgres/initdb/10-trackcore.sh`, `deploy/compose.env.example` | `TestComposeTwoContainerTopology`, `TestComposeEnvTemplateMatchesWizard`, `TestComposeDatabaseBootstrap` (Docker, opt-in `TRACKCORE_TEST_DOCKER=1`: owner applies all migrations, runtime role RLS-enforced, pg_dump as owner) |
| `deploy/caddy/*`, `deploy/nginx/*` | `TestReverseProxyExamplesSupportWebSockets` (+ validated manually with `caddy validate` and `nginx -t`) |
| `Makefile`, `.github/workflows/ci.yml`, `.golangci.yml` | `TestMakefileTargets`, `TestCIWorkflow` |
| `docs/runbooks/*`, `README.md` | `TestRunbooksPresent` |
| `docs/LICENSES.md` | `TestLicensesInventoryComplete` (every go.mod module and web package) |
