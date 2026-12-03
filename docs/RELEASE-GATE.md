# Release gate and residual gaps (TC-31-010)

Assessment date: 2026-11-26, updated 2026-12-02 (see "2026-12-02 update") · Baseline: Traccar v6.17.0 @ `45ae7321` (pinned,
`parity/upstream/PIN.txt`). This page states what is proven, with evidence,
and what is **not** — the planning package forbids claiming 100 % parity
without pinned evidence (README, PRD "Release acceptance").

## Gate status

| Gate (docs/01-PRD, DEFINITION-OF-DONE, docs/06) | Status | Evidence |
|---|---|---|
| All 241 planned tasks mapped to implementation + test evidence | ✅ 241/241 rows; every referenced test/file verified to exist by `TestTraceabilityEvidenceExists` | `docs/traceability.csv`, `parity/feature-matrix.csv` |
| Automated tests green (`go test`, `go test -race`, web lint/typecheck/unit/build/E2E) | ✅ 95 Go packages pass with `-race`; web: lint, typecheck, 377 unit, build, 137 mocked E2E, 7 live E2E | CI workflow `.github/workflows/ci.yml` |
| No cross-tenant access | ✅ RLS proven with a non-owner role; 1 449 cross-tenant probes over every `{id}` route; WebSocket isolation | `TestRowLevelSecurityNonOwnerRole`, `TestCrossTenantIDORSweep`, `TestWebSocketTenantIsolation` |
| SQLi / XSS / CSRF / SSRF | ✅ all 103 unsafe operations reject missing CSRF; injection sweep over every GET with no 5xx; SSRF blocked at dial time | `TestCSRFEveryUnsafeOperation`, `TestSQLInjectionXSSAndSSRF`, `internal/core/egress` tests |
| Crash after commit before ACK, duplicate replay | ✅ real binary `SIGKILL`ed mid-ingest, full replay → exactly-once positions, no duplicate events, outbox drained | `tests/integration/crash_replay_test.go` |
| Documented and tested backup/restore | ✅ encrypted pg_dump → restore round trip; runbooks | `TestBackupRealRoundTrip`, `docs/runbooks/backup-restore.md` |
| Upstream REST/WebSocket compatibility | ✅ 107 of 117 pinned operations supported, 10 answered 501 with reason; differential run against a real Traccar 6.17.0 (re-run 2026-12-02): **0 open differences** (50 accepted, reasons listed) | `internal/modules/compatibility/COVERAGE.csv`, `tests/compat/report/diff-report.md` |
| Migration from Traccar | ✅ import from real Traccar databases on PostgreSQL 18 and MySQL 8.4, populated by Traccar itself with **every** entity type (users incl. a managed operator, nested groups, devices, geofences, calendars, computed attributes, drivers, maintenance, saved commands, notifications, orders) and their permission links: 0 bugs (9 accepted each); computed attributes evaluated on both servers give identical results | `tests/compat/report/import-diff-report*.md` |
| Configuration keys | ✅ all pinned upstream keys classified (mapped / unsupported with reason); never silently dropped | `internal/modules/compatibility/upstream_keys.csv`, `TestConfigInventoryClassified` |
| Protocols PR-001…PR-040 | ✅ 40/40 packages delivered as 41 adapters — PR-007 "queclink" is upstream's `gl200`; PR-015 ships `navis` plus `naviset` (a separate upstream protocol, row `scope=additional`) — all pass **every** upstream test vector (fixture parity), fuzzed, bounded | `parity/protocol-candidates.csv` (one row per registered adapter, `TestProtocolCandidatesMatchRegistry`), `protocols/*/PARITY.md` |
| Two-container deployment | ✅ image builds and runs non-root; compose bootstrap with owner/runtime roles tested | `TestComposeDatabaseBootstrap`, Docker smoke run |
| 100/1k/5k/10k benchmark, P95 live latency < 1 s | ⚠️ **met for 100, 1k, 5k; not met for 10k** on the lab host | `tests/load/RESULTS.md` |
| 72-hour soak | ❌ **not performed** (30-minute 1k soaks only) | `tests/load/RESULTS.md` |
| ACK timeouts under malformed input (open item of 2026-11-26) | ✅ root cause found and fixed: corrupt length fields stalled TCP framing; `gateway.frameTimeout` | 30-min 1k A/B runs, see "2026-12-02 update" |

## Residual gaps (disclosed, not claimed)

1. **Physical devices:** no protocol has been verified against real hardware;
   parity is fixture parity against the pinned upstream tests. Every protocol
   row says `NOT VERIFIED ON PHYSICAL DEVICE`.
2. **Upstream protocol catalogue:** 42 adapters implemented (Startek added in v0.2.0); the remaining 226
   upstream protocols are registered as candidates only (no decoder). The
   planning package scoped 40 candidate work packages; full catalogue parity is
   not claimed.
3. **Scale:** 10k devices exceeds this lab host (co-located, untuned
   PostgreSQL); the 72 h soak and a separate-database-host benchmark remain.
   The accumulating ACK timeouts are explained and fixed (2026-12-02 update).
4. **Upstream operations not supported (501):** admin impersonation
   (`/session/{id}`), device image upload, server file/gc/cache/reboot,
   free-form notificator send, device-list report, JT1078 HLS live streams,
   `/reports/*/mail` — see `COVERAGE.csv`. `share/device` and `share/group`
   are supported since 2026-12-02 (native public shares).
5. **Not ported:** TeltonikaIridium, OsmAnd `notificationToken`, upstream
   "unaccompaniedMotion" device-to-device linking uses group/tenant peers
   (no device→device link contract), AMQP/Kafka/Redis/MQTT forwarders, upstream
   deletion of invalid push tokens.
6. **Durability nuance:** OsmAnd queued commands are held in memory for the
   HTTP session; lost if the session expires before the next poll.
7. **Operational items:** golangci-lint not executed locally (configured in
   CI); S3 storage tested against a fake server only. The Web Push service
   worker ships since 2026-12-02 (registration verified in Chromium); end-to-end
   delivery through a real push service needs VAPID keys and was not exercised.
8. **Environment:** a root-owned empty folder
   `trackcore/deploy/caddy/Caddyfile/` was created by mistake in the planning
   package and must be removed by the operator (`sudo rm -rf …/trackcore/deploy`).

## 2026-12-02 update

Re-verification of the current tree (`go test -race ./...` 97 packages,
web lint, 569 unit tests, 188 mocked E2E) plus these changes:

* **Gateway — stalled framing (fixes the open ACK-timeout item).** A corrupt
  length field made an adapter wait for bytes that never came while every
  following valid message was swallowed; data kept resetting the idle timeout.
  `gateway.frameTimeout` (default 2m) closes a connection whose frame stays
  incomplete over at least 3 transmissions and 64 bytes, so the device
  reconnects and retransmits (`internal/gateway/tcp/stall.go`,
  `TestStallDetector`, `TestTCPFrameTimeout`). Evidence, three concurrent
  30-minute runs with 1 000 devices on one host: clean input **0** ACK
  timeouts; `-malformed 0.001` with the check disabled **165** (steadily
  growing, like the 157 of 2026-11-26); with the check **54**, returning to
  zero between incidents (the remainder are messages sent during the 2-minute
  detection window, which the simulator never retransmits). Latency figures of
  these runs are not capacity evidence (three servers shared one database).
* **Gateway — malformed identifiers** (NUL, invalid UTF-8, control characters)
  are rejected before the device lookup instead of looping on a PostgreSQL
  error, and never count towards the IP quarantine (`TestTCPInvalidIdentifier`).
* **Computed attributes — knots.** Converted JEXL used upstream knot values
  against m/s speeds (a 50 kn threshold became 50 m/s). The converter now
  emits `knots(speed)` / `fromKnots(...)`, idempotent on re-conversion; a bare
  attribute as ternary condition is guarded like upstream. Converter
  diagnostics are written to the import report.
* **Auto-registration** applies `tracking.registerUnknownRegex` (upstream
  default `\w{3,15}`, previously no filter), `registerUnknownCategory` and
  `registerUnknownGroup`; the three `traccar.xml` keys are now mapped.
* **Setup wizard** writes `compose.override.yaml` for device ports that
  `compose.yaml` does not publish and rejects unsupported protocol names.
* **Web:** Web Push service worker; `/event/<id>` links from e-mail and push
  open the event (they previously ended on "not found").
* **Upstream API:** `POST /api/share/device|group` (native public shares,
  `/?token=` opens the public page).

Still open after this update: items 1–3 and 5–6 above, the remaining 10
unsupported operations, the 226 candidate protocols, LDAP, AMQP/Kafka/MQTT/
Redis forwarders, account/device expiration reminders and
`users.defaultExpirationDays`, road speed-limit providers, attribute copying.

## Decision
Feature-complete against the planning package with evidence for every task.
**Not yet production-gated** for 10k-device scale and long-duration stability
until items 3 (benchmark on a dedicated database host, 72 h soak) are closed;
deployments up to ~5k devices are supported by the recorded evidence.
