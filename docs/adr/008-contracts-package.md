# ADR 008 — Typed cross-module contracts package

Status: accepted

## Context
docs/modules/* require "typed service interfaces", "no access to another
module's private tables" and constructor injection without a service locator
(docs/04). Modules form a dependency graph (e.g. events → positions, trips,
geofences, telemetry) and Go forbids import cycles.

## Decision
All cross-module interfaces, DTOs and event topics live in
`internal/core/contracts` (plus `auth.Access`, `auth.DeviceAccess`,
`auth.Authenticator`, `auth.Links` in `internal/core/auth`). A module package
never imports another module package outside `_test.go`. `cmd/trackcore`
constructs modules in dependency order and injects implementations; mutual
dependencies (devices ↔ identity) use explicit setters after construction.
Optional capabilities (routes, consumers, jobs, link handlers, enrichers) are
discovered through interfaces in `internal/core/module/providers.go`.

## Consequences
Contract changes are visible in one package and require an ADR. Modules can
be unit-tested with fakes. Wiring is explicit and statically checked.
