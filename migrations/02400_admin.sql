-- +goose Up
-- Module: admin (TC-26). Owns the aggregated server statistics tables fed by
-- the "admin.stats" outbox consumer on position.created. The admin module is
-- also the designated writer of the platform tables server_settings and
-- module_state (contracts.Settings, module enable/disable).

-- Messages stored per UTC day, tenant and protocol (upstream Statistics.messagesStored
-- and Statistics.protocols, aggregated instead of sampled).
CREATE TABLE admin_position_stats (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  day         date NOT NULL,
  protocol    text NOT NULL DEFAULT '' CHECK (length(protocol) <= 64),
  messages    bigint NOT NULL DEFAULT 0 CHECK (messages >= 0),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, day, protocol)
);
CREATE INDEX admin_position_stats_day_idx ON admin_position_stats (day);
SELECT tc_enable_tenant_rls('admin_position_stats');

-- Distinct devices that stored at least one position per UTC day
-- (upstream Statistics.activeDevices). No FK to devices: statistics survive
-- device deletion and the consumer never fails on a concurrently deleted device.
CREATE TABLE admin_active_devices (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  day         date NOT NULL,
  device_id   uuid NOT NULL,
  PRIMARY KEY (tenant_id, day, device_id)
);
CREATE INDEX admin_active_devices_day_idx ON admin_active_devices (day);
SELECT tc_enable_tenant_rls('admin_active_devices');

-- Envelope ids already counted (at-least-once outbox -> exactly-once counts).
-- Pruned by the admin.stats-retention job well after the outbox retention.
CREATE TABLE admin_stats_events (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_id      uuid NOT NULL,
  processed_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, event_id)
);
CREATE INDEX admin_stats_events_processed_idx ON admin_stats_events (processed_at);
SELECT tc_enable_tenant_rls('admin_stats_events');

-- +goose Down
DROP TABLE IF EXISTS admin_stats_events;
DROP TABLE IF EXISTS admin_active_devices;
DROP TABLE IF EXISTS admin_position_stats;
