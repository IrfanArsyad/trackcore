# Architecture decision records

ADR-001…007 are the proposed baselines from the planning package
(`trackcore/docs/adr`). This directory records how the implementation
validated them and every refinement or deviation (AGENTS.md: "Record ADR for
contract changes").

| ADR | Title | Status |
|---|---|---|
| 001 | Single executable (Go monolith, embedded Vue, two containers) | Accepted — implemented (`cmd/trackcore`, `internal/webassets`, `compose.yaml`) |
| 002 | Persistence: PostgreSQL/PostGIS, durable outbox, no broker | Accepted — see ADR-011 for outbox details |
| 003 | Compatibility target pinned Traccar 6.17.0 | Accepted — pinned commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`, web `09c926c245bb3e30d0f70f9541da4637e15496ee` (docs/PARITY.md) |
| 004 | Authorization: tenant-scoped service checks + DB defense in depth | Accepted — see ADR-009 |
| 005 | UI: Fleetly/Fleety references, orange neutral map-first | Accepted — `web/` |
| 006 | Expressions: CEL-Go native, JEXL compatibility tested | Accepted — `internal/modules/attributes` |
| 007 | SQLite deferred | Accepted — config validation rejects non-postgres drivers |
| 008 | Typed cross-module contracts package | Accepted |
| 009 | RLS context via transaction-local GUCs and system scope | Accepted |
| 010 | Hand-written pgx queries instead of sqlc code generation | Accepted (deviation from TRD) |
| 011 | Outbox: one row per consumer, per-partition ordering | Accepted |
| 012 | Legacy numeric IDs for upstream-compatible API | Accepted |
| 013 | Importer writes history rows directly (owner DSN, schema-checked) | Accepted |
| 014 | Asynchronous commit for replayable outbox work; global in-flight cap | Accepted |
| 015 | Optional AI assistant; more colourful UI within the approved structure | Accepted (product owner) |
