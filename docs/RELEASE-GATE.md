# Release gate and residual gaps (TC-31-010)

Assessment date: 2026-11-26 · Baseline: Traccar v6.17.0 @ `45ae7321` (pinned,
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
| Upstream REST/WebSocket compatibility | ✅ 105 of 117 pinned operations supported, 12 answered 501 with reason; differential run against a real Traccar 6.17.0: **0 open differences** (50 accepted, reasons listed) | `internal/modules/compatibility/COVERAGE.csv`, `tests/compat/report/diff-report.md` |
| Migration from Traccar | ✅ import from real Traccar databases on PostgreSQL 18 and MySQL 8.4: 0 open differences (1 accepted each) | `tests/compat/report/import-diff-report*.md` |
| Configuration keys | ✅ all pinned upstream keys classified (mapped / unsupported with reason); never silently dropped | `internal/modules/compatibility/upstream_keys.csv`, `TestConfigInventoryClassified` |
| Protocols PR-001…PR-040 | ✅ 40/40 packages delivered as 41 adapters — PR-007 "queclink" is upstream's `gl200`; PR-015 ships `navis` plus `naviset` (a separate upstream protocol, row `scope=additional`) — all pass **every** upstream test vector (fixture parity), fuzzed, bounded | `parity/protocol-candidates.csv` (one row per registered adapter, `TestProtocolCandidatesMatchRegistry`), `protocols/*/PARITY.md` |
| Two-container deployment | ✅ image builds and runs non-root; compose bootstrap with owner/runtime roles tested | `TestComposeDatabaseBootstrap`, Docker smoke run |
| 100/1k/5k/10k benchmark, P95 live latency < 1 s | ⚠️ **met for 100, 1k, 5k; not met for 10k** on the lab host | `tests/load/RESULTS.md` |
| 72-hour soak | ❌ **not performed** (30-minute 1k soak only) | `tests/load/RESULTS.md` |

## Residual gaps (disclosed, not claimed)

1. **Physical devices:** no protocol has been verified against real hardware;
   parity is fixture parity against the pinned upstream tests. Every protocol
   row says `NOT VERIFIED ON PHYSICAL DEVICE`.
2. **Upstream protocol catalogue:** 41 adapters implemented; the remaining 227
   upstream protocols are registered as candidates only (no decoder). The
   planning package scoped 40 candidate work packages; full catalogue parity is
   not claimed.
3. **Scale:** 10k devices exceeds this lab host (co-located, untuned
   PostgreSQL); the 72 h soak and a separate-database-host benchmark remain.
   Slowly accumulating ACK timeouts (0.26 % over 30 min) are unexplained.
4. **Upstream operations not supported (501):** admin impersonation
   (`/session/{id}`), device image upload, `share/device` & `share/group`
   (TrackCore shares are native `/api/v1/shares`), server
   file/gc/cache/reboot, free-form notificator send, device-list report,
   JT1078 HLS live streams, `/reports/*/mail` — see `COVERAGE.csv`.
5. **Not ported:** TeltonikaIridium, OsmAnd `notificationToken`, upstream
   "unaccompaniedMotion" device-to-device linking uses group/tenant peers
   (no device→device link contract), AMQP/Kafka/Redis/MQTT forwarders, upstream
   deletion of invalid push tokens.
6. **Durability nuance:** OsmAnd queued commands are held in memory for the
   HTTP session; lost if the session expires before the next poll.
7. **Operational items:** golangci-lint not executed locally (configured in
   CI); S3 storage tested against a fake server only; Web Push service worker
   not shipped (push option shows "not available").
8. **Environment:** a root-owned empty folder
   `trackcore/deploy/caddy/Caddyfile/` was created by mistake in the planning
   package and must be removed by the operator (`sudo rm -rf …/trackcore/deploy`).

## Decision
Feature-complete against the planning package with evidence for every task.
**Not yet production-gated** for 10k-device scale and long-duration stability
until items 3 (benchmark on a dedicated database host, 72 h soak) are closed;
deployments up to ~5k devices are supported by the recorded evidence.
