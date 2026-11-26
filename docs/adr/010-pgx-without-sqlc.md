# ADR 010 — Hand-written pgx queries instead of sqlc

Status: accepted (deviation from docs/03-TRD.md "pgx/sqlc")

## Context
The TRD lists sqlc. Repositories need dynamic, tenant-scoped filters
(visible-ID sets, optional filters, keyset pagination), partitioned-table
DDL helpers and PostGIS functions, which sqlc expresses poorly, and the
generated code would add a mandatory code-generation step to every build.

## Decision
Repositories use pgx v5 directly with parameterised SQL only. Dynamic SQL is
limited to whitelisted fragments built in code (never user strings). Each
module keeps its SQL in `repository.go` next to its migrations.

## Consequences
No codegen toolchain; query/type mismatches are caught by integration tests
against real PostgreSQL/PostGIS (one database per test, `internal/testutil/pgtest`).
sqlc may be adopted later per module without affecting contracts.
