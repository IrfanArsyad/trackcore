-- +goose Up
-- Module: platform (TC-01). Owns tenants, outbox, scheduled jobs, audit log,
-- server settings and module state. Every tenant-owned table in later
-- migrations MUST enable + force RLS with the tc_tenant_visible() policy.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- RLS predicate: transaction-local tenant context or internal system scope.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tc_tenant_visible(t uuid) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE AS $$
  SELECT coalesce(current_setting('app.scope', true), '') = 'system'
      OR t = nullif(current_setting('app.tenant_id', true), '')::uuid
$$;
-- +goose StatementEnd

-- Helper used by later migrations: enable + force RLS with the standard policy.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tc_enable_tenant_rls(tbl regclass) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
  EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %s', tbl);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s USING (tc_tenant_visible(tenant_id)) WITH CHECK (tc_tenant_visible(tenant_id))', tbl);
END $$;
-- +goose StatementEnd

CREATE TABLE tenants (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended')),
  attributes  jsonb NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenants USING (tc_tenant_visible(id)) WITH CHECK (tc_tenant_visible(id));

-- Durable outbox: one row per (consumer, event). Consumers lease rows with
-- FOR UPDATE SKIP LOCKED; per partition_key ordering is preserved.
CREATE TABLE outbox (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  event_id      uuid NOT NULL,
  tenant_id     uuid,
  topic         text NOT NULL,
  consumer      text NOT NULL,
  partition_key text NOT NULL DEFAULT '',
  payload       jsonb NOT NULL,
  status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','leased','done','dead')),
  available_at  timestamptz NOT NULL DEFAULT now(),
  lease_until   timestamptz,
  lease_owner   text,
  attempts      integer NOT NULL DEFAULT 0,
  last_error    text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  processed_at  timestamptz,
  CONSTRAINT outbox_consumer_event UNIQUE (consumer, event_id)
);
CREATE INDEX outbox_ready_idx ON outbox (consumer, available_at, id) WHERE status IN ('pending','leased');
CREATE INDEX outbox_partition_idx ON outbox (consumer, partition_key, id) WHERE status IN ('pending','leased');
CREATE INDEX outbox_done_idx ON outbox (processed_at) WHERE status = 'done';

CREATE TABLE scheduled_jobs (
  name             text PRIMARY KEY,
  interval_seconds integer NOT NULL CHECK (interval_seconds > 0),
  enabled          boolean NOT NULL DEFAULT true,
  next_run_at      timestamptz NOT NULL DEFAULT now(),
  last_run_at      timestamptz,
  last_status      text,
  last_error       text,
  last_duration_ms bigint,
  run_count        bigint NOT NULL DEFAULT 0,
  updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id    uuid,
  occurred_at  timestamptz NOT NULL DEFAULT now(),
  actor_type   text NOT NULL DEFAULT 'user' CHECK (actor_type IN ('user','token','system','device','share','anonymous')),
  actor_id     uuid,
  action       text NOT NULL,
  object_type  text NOT NULL DEFAULT '',
  object_id    text NOT NULL DEFAULT '',
  outcome      text NOT NULL DEFAULT 'success' CHECK (outcome IN ('success','denied','failure')),
  ip           text,
  request_id   text,
  details      jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_tenant_time_idx ON audit_log (tenant_id, occurred_at DESC);
CREATE INDEX audit_log_object_idx ON audit_log (tenant_id, object_type, object_id);
ALTER TABLE audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
-- Server-level entries (tenant_id NULL) are visible only in system scope.
CREATE POLICY tenant_isolation ON audit_log
  USING (coalesce(current_setting('app.scope', true), '') = 'system' OR (tenant_id IS NOT NULL AND tc_tenant_visible(tenant_id)))
  WITH CHECK (coalesce(current_setting('app.scope', true), '') = 'system' OR (tenant_id IS NOT NULL AND tc_tenant_visible(tenant_id)));

CREATE TABLE server_settings (
  key         text PRIMARY KEY CHECK (key ~ '^[a-zA-Z][a-zA-Z0-9_.-]{0,127}$'),
  value       jsonb NOT NULL,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid
);

CREATE TABLE module_state (
  id          text PRIMARY KEY,
  enabled     boolean NOT NULL,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid
);

-- +goose Down
DROP TABLE IF EXISTS module_state;
DROP TABLE IF EXISTS server_settings;
DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS scheduled_jobs;
DROP TABLE IF EXISTS outbox;
DROP TABLE IF EXISTS tenants;
DROP FUNCTION IF EXISTS tc_enable_tenant_rls(regclass);
DROP FUNCTION IF EXISTS tc_tenant_visible(uuid);
