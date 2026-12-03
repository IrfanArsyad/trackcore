# Licensing, dependencies and upstream provenance (TC-00-005)

TrackCore is licensed under the **Apache License 2.0**. This file records
every third-party dependency with its license, the policy for adding new
ones and the provenance rules for code ported from Traccar.

`internal/modules/operations` has a test (`TestLicensesInventoryComplete`)
that fails when a module in `go.mod` or a package in `web/package.json` is
missing from this file, so the inventory cannot drift. CI also produces
CycloneDX SBOMs (`make sbom`, workflow job `sbom`) with the exact transitive
dependency graph and license data for every build.

## Policy

* Allowed without review: MIT, BSD-2-Clause, BSD-3-Clause, ISC, Apache-2.0,
  Zlib, Unlicense, OFL-1.1 (fonts), CC0-1.0.
* Allowed with review and a note below: MPL-2.0 (file-level copyleft —
  allowed only unmodified; modifications to MPL files must be published).
* Not allowed in the server binary or the shipped UI: GPL, LGPL (static
  linking), AGPL, SSPL, BUSL/Commons Clause and any "non-commercial" terms.
* Adding a Go dependency: add it to `internal/deps/deps.go` (pinning), run
  the license review, add a row here in the same change, regenerate SBOMs.
* Container images: base images are Debian (`debian:trixie-slim`, DFSG
  licenses) with `postgresql-client-17` (PostgreSQL License), `curl` (curl
  license), `ca-certificates` (MPL-2.0 data) and `tzdata` (public domain);
  the database image `postgis/postgis` is PostgreSQL License + GPL-2.0
  PostGIS, used as a separate, unmodified service (no linking).

## Go modules (`go.mod`)

| Module | Version | Use | License |
|---|---|---|---|
| cel.dev/cel-go | v0.33.4 | computed attributes (CEL expressions) | Apache-2.0 |
| github.com/SherClockHolmes/webpush-go | v1.4.0 | Web Push notifications | MIT |
| github.com/anthropics/anthropic-sdk-go/v2 | v2.15.0 | optional AI assistant, Anthropic provider (ADR-015) | Apache-2.0 |
| github.com/arran4/golang-ical | v0.3.8 | calendars (iCalendar) | Apache-2.0 |
| github.com/coder/websocket | v1.8.15 | WebSocket live tracking | ISC |
| github.com/coreos/go-oidc/v3 | v3.21.0 | OpenID Connect login | Apache-2.0 |
| github.com/go-chi/chi/v5 | v5.5.0 | HTTP router | MIT |
| github.com/go-sql-driver/mysql | v1.10.2 | upstream (Traccar MySQL) migration import | MPL-2.0 (unmodified) |
| github.com/google/uuid | v1.6.0 | identifiers | BSD-3-Clause |
| github.com/jackc/pgx/v5 | v5.13.0 | PostgreSQL driver/pool | MIT |
| github.com/minio/minio-go/v7 | v7.4.1 | S3 media storage | Apache-2.0 |
| github.com/pquerna/otp | v1.5.0 | TOTP two-factor | Apache-2.0 |
| github.com/pressly/goose/v3 | v3.30.2 | schema migrations | MIT |
| github.com/prometheus/client_golang | v1.25.0 | metrics | Apache-2.0 |
| github.com/teambition/rrule-go | v1.8.2 | calendar recurrence | MIT |
| github.com/xuri/excelize/v2 | v2.11.1 | XLSX report export | BSD-3-Clause |
| golang.org/x/crypto | v0.59.0 | Argon2id (passwords, backup KDF), PBKDF2 (legacy hashes) | BSD-3-Clause |
| golang.org/x/oauth2 | v0.38.0 | OIDC token exchange | BSD-3-Clause |
| golang.org/x/time | v0.16.0 | rate limiting | BSD-3-Clause |
| gopkg.in/yaml.v3 | v3.0.1 | configuration | MIT AND Apache-2.0 |

Indirect (transitive) modules:

| Module | Version | License |
|---|---|---|
| cel.dev/expr | v0.25.1 | Apache-2.0 |
| filippo.io/edwards25519 | v1.2.0 | BSD-3-Clause |
| github.com/antlr4-go/antlr/v4 | v4.13.1 | BSD-3-Clause |
| github.com/bahlo/generic-list-go | v0.2.0 | BSD-3-Clause |
| github.com/beorn7/perks | v1.0.1 | MIT |
| github.com/boombuler/barcode | v1.0.1-0.20190219062509-6c824513bacc | MIT |
| github.com/buger/jsonparser | v1.1.2 | MIT |
| github.com/cespare/xxhash/v2 | v2.3.0 | MIT |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/go-jose/go-jose/v4 | v4.1.4 | Apache-2.0 |
| github.com/go-logr/logr | v1.4.4 | Apache-2.0 |
| github.com/go-logr/stdr | v1.2.2 | Apache-2.0 |
| github.com/golang-jwt/jwt/v5 | v5.3.1 | MIT |
| github.com/invopop/jsonschema | v0.14.0 | MIT |
| github.com/jackc/pgpassfile | v1.0.0 | MIT |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT |
| github.com/jackc/puddle/v2 | v2.2.3 | MIT |
| github.com/klauspost/compress | v1.20.4 | Apache-2.0 (with BSD-3-Clause/MIT parts) |
| github.com/klauspost/cpuid/v2 | v2.4.0 | MIT |
| github.com/klauspost/crc32 | v1.3.0 | BSD-3-Clause |
| github.com/mfridman/interpolate | v0.2.0 | MIT |
| github.com/minio/crc64nvme | v1.1.1 | Apache-2.0 |
| github.com/minio/md5-simd | v1.1.2 | Apache-2.0 |
| github.com/munnerz/goautoneg | v0.0.0-20191010083416-a7dc8b61c822 | BSD-3-Clause |
| github.com/pb33f/ordered-map/v2 | v2.3.1 | Apache-2.0 |
| github.com/philhofer/fwd | v1.2.0 | MIT |
| github.com/prometheus/client_model | v0.6.3 | Apache-2.0 |
| github.com/prometheus/common | v0.72.0 | Apache-2.0 |
| github.com/prometheus/procfs | v0.23.0 | Apache-2.0 |
| github.com/richardlehane/mscfb | v1.0.9 | Apache-2.0 |
| github.com/richardlehane/msoleps | v1.0.6 | Apache-2.0 |
| github.com/rs/xid | v1.6.0 | MIT |
| github.com/standard-webhooks/standard-webhooks/libraries | v0.0.1 | MIT |
| github.com/tidwall/gjson | v1.18.0 | MIT |
| github.com/tidwall/match | v1.1.1 | MIT |
| github.com/tidwall/pretty | v1.2.1 | MIT |
| github.com/tidwall/sjson | v1.2.5 | MIT |
| github.com/tiendc/go-deepcopy | v1.7.2 | MIT |
| github.com/tinylib/msgp | v1.6.4 | MIT |
| github.com/xuri/efp | v0.0.3-0.20260924042702-217b81952dec | BSD-3-Clause |
| github.com/xuri/nfp | v0.0.2-0.20250530014748-2ddeb826f9a9 | BSD-3-Clause |
| github.com/zeebo/xxh3 | v1.1.0 | BSD-2-Clause |
| go.opentelemetry.io/auto/sdk | v1.2.1 | Apache-2.0 |
| go.opentelemetry.io/otel | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/log | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/metric | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/trace | v1.47.0 | Apache-2.0 |
| go.uber.org/multierr | v1.11.0 | MIT |
| go.yaml.in/yaml/v3 | v3.0.6 | MIT AND Apache-2.0 |
| go.yaml.in/yaml/v4 | v4.0.0-rc.2 | MIT AND Apache-2.0 |
| golang.org/x/exp | v0.0.0-20261109185158-a52e3aef5920 | BSD-3-Clause |
| golang.org/x/net | v0.62.0 | BSD-3-Clause |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause |
| golang.org/x/sys | v0.50.0 | BSD-3-Clause |
| golang.org/x/text | v0.44.0 | BSD-3-Clause |
| google.golang.org/genproto/googleapis/api | v0.0.0-20261110000943-09e21b237f2c | Apache-2.0 |
| google.golang.org/genproto/googleapis/rpc | v0.0.0-20261110000943-09e21b237f2c | Apache-2.0 |
| google.golang.org/protobuf | v1.36.12 | BSD-3-Clause |
| gopkg.in/ini.v1 | v1.67.3 | Apache-2.0 |

The Go standard library and toolchain are BSD-3-Clause.

## Web UI (`web/package.json`)

Runtime packages are bundled into the embedded UI (`internal/webassets/dist`):

| Package | Version | Category | License |
|---|---|---|---|
| vue | 3.5.46 | framework | MIT |
| vue-router | 4.6.5 | routing | MIT |
| pinia | 3.0.4 | state | MIT |
| vue-i18n | 11.4.24 | i18n (en/id) | MIT |
| reka-ui | 2.11.0 | accessible UI primitives | MIT |
| @internationalized/date | 3.12.4 | calendar date math for the date picker (also a reka-ui dependency) | Apache-2.0 |
| @lucide/vue | 1.81.0 | icons | ISC |
| maplibre-gl | 5.24.1 | maps (WebGL) | BSD-3-Clause |
| @maplibre/maplibre-gl-style-spec | 24.10.0 | map style validation (dev/test of `public/map-styles/vivid.json`) | ISC |
| marked | 18.3.0 | Markdown rendering of the in-app user guide (docs/manual) | MIT |
| echarts | 6.1.0 | charts | Apache-2.0 (ships its own NOTICE, reproduced in the bundle notice) |
| @fontsource-variable/inter | 5.3.0 | font (self-hosted, no CDN) | OFL-1.1 |

Development/test tooling (not shipped):

| Package | Version | Category | License |
|---|---|---|---|
| vite | 7.3.8 | build | MIT |
| @vitejs/plugin-vue | 6.0.11 | build | MIT |
| tailwindcss | 4.3.5 | CSS build | MIT |
| @tailwindcss/vite | 4.3.5 | CSS build | MIT |
| typescript | 5.9.3 | type checking | Apache-2.0 |
| vue-tsc | 3.3.14 | type checking | MIT |
| eslint | 10.15.0 | lint | MIT |
| @eslint/js | 10.0.1 | lint | MIT |
| eslint-plugin-vue | 10.12.1 | lint | MIT |
| vue-eslint-parser | 10.4.2 | lint | MIT |
| typescript-eslint | 8.74.0 | lint | MIT |
| @vue/eslint-config-typescript | 14.9.0 | lint | MIT |
| globals | 17.14.0 | lint | MIT |
| vitest | 4.1.12 | unit tests | MIT |
| @vue/test-utils | 2.6.0 | unit tests | MIT |
| jsdom | 27.4.0 | unit tests | MIT |
| @playwright/test | 1.65.1 | end-to-end tests | Apache-2.0 |
| @axe-core/playwright | 4.14.1 | accessibility tests | MPL-2.0 (test only, unmodified) |
| @types/node | 24.19.4 | types | MIT |
| @types/geojson | 7946.0.16 | types | MIT |

Transitive npm packages are covered by `web/package-lock.json` and the web
SBOM (`dist/sbom-web.cdx.json`); the policy above applies to them as well.

Map data: OpenStreetMap tiles/data are © OpenStreetMap contributors under
ODbL; the UI always shows the configured attribution (`map.attribution`).
The public OSM tile servers have a usage policy — production deployments
should use their own or a commercial tile service (docs/runbooks/offline-operation.md).

## Upstream provenance (Traccar)

TrackCore re-implements the behaviour of **Traccar server v6.17.0**
(Apache-2.0), pinned at commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`
(`parity/upstream/PIN.txt`), and the bundled Traccar web release
(traccar-web submodule `09c926c245bb3e30d0f70f9541da4637e15496ee`).

Rules for ported code (protocol decoders, report algorithms, forwarder
formats, filters, event handlers, test vectors):

1. Port only from the pinned commit. Each ported Go file or function carries
   a provenance comment:
   `// Ported from Traccar v6.17.0 (Apache-2.0) <upstream path>@45ae7321`
   naming the upstream class, and states material modifications
   ("TrackCore addition: …") — Apache-2.0 §4(b) requires modified files to
   carry prominent notices that they were changed.
2. Keep upstream copyright notices that appear in ported files (Apache-2.0
   §4(c)). Upstream source headers name "Anton Tananaev (anton@traccar.org)"
   and other contributors; quote them in the provenance comment of the
   ported file when a substantial part of a file is translated.
3. Test fixtures copied from upstream tests (hex frames, expected values)
   carry a header naming the upstream test class and commit
   (`tests/fixtures/protocols/<name>/`), and contain no real customer
   payloads.
4. The distribution must include the Apache-2.0 license text and a `NOTICE`
   file. Traccar's repository has no NOTICE file at the pinned commit; the
   TrackCore NOTICE therefore contains:

   ```
   TrackCore
   Copyright TrackCore contributors

   This product includes software derived from Traccar
   (https://github.com/traccar/traccar), Copyright Anton Tananaev and
   contributors, licensed under the Apache License, Version 2.0.
   ```

   plus the NOTICE content of bundled Apache-2.0 dependencies that ship one
   (e.g. echarts in the UI bundle).
5. Do not copy upstream web UI (traccar-web) code or assets; the TrackCore
   UI is an independent Vue implementation following `design/`.
6. Trademarks: "Traccar" is used only to describe compatibility.

Modules that currently contain ported upstream code (see the provenance
comments for exact classes): protocols/*, internal/modules/reports (report
providers, summary/trips/stops semantics), internal/modules/forwarding (URL
placeholders, GPRMC/OpenGTS status code, JSON payload shapes),
internal/modules/admin (statistics model), internal/modules/media (media
path rules), and the parity inventory under `parity/`.
