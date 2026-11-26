# ADR 009 — Row-level security context

Status: accepted

## Context
docs/05 requires "RLS with transaction-local tenant context and non-owner
runtime role" and explicit object-level checks. Some internal workers must
operate across tenants: gateway identifier → tenant resolution (identifiers
are globally unique), outbox leasing, scheduler, retention.

## Decision
* Every transaction declares a scope via `database.Tx(ctx, scope, fn)`:
  `set_config('app.scope', 'tenant'|'system', true)` and
  `set_config('app.tenant_id', <uuid>, true)` (transaction-local).
* Every tenant table enables **and forces** RLS with policy
  `tc_tenant_visible(tenant_id)` (helper `tc_enable_tenant_rls`).
* System scope is only constructed in code paths that never take the scope
  from user input (gateway resolution, outbox, scheduler, migrations, admin
  server-level operations after `RequireServerAdmin`).
* Production uses two roles: the owner role runs migrations
  (`database.migrateDsnEnv`), the runtime role (`database.runtimeRole`) is a
  non-owner `NOSUPERUSER NOBYPASSRLS` role granted DML by
  `database.GrantRuntimeRole` after migrations (compose init script creates both).
* Services still filter `tenant_id` explicitly; RLS is defense in depth.

## Consequences
A SQL injection in a tenant-scoped transaction cannot read other tenants
unless it also sets `app.scope`; this residual risk is accepted because all
SQL is parameterised (tested in TC-31-002) and is documented in the threat
model. Superuser connections bypass RLS, so the RLS test
(`internal/core/database/database_test.go`) connects as a dedicated non-owner role.
