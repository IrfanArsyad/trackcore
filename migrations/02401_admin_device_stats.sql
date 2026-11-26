-- +goose Up
-- Module: admin (TC-26-006). Statistics without hot rows.
--
-- admin_position_stats kept one counter row per (tenant, day, protocol), so
-- every position of a tenant updated the same row: with the outbox running
-- partitions (devices) in parallel the workers serialised on that row lock.
-- Counters are now keyed per (tenant, day, device, protocol). The outbox
-- partitions position.created by device, so each row is written by at most
-- one worker at a time; statistics aggregate at query time
-- (messagesStored = sum, activeDevices = count(DISTINCT device_id)).
CREATE TABLE admin_device_day_stats (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  day         date NOT NULL,
  device_id   uuid NOT NULL, -- uuid nil = no device (legacy aggregate rows, device-less envelopes)
  protocol    text NOT NULL DEFAULT '' CHECK (length(protocol) <= 64),
  messages    bigint NOT NULL DEFAULT 0 CHECK (messages >= 0),
  PRIMARY KEY (tenant_id, day, device_id, protocol)
);
CREATE INDEX admin_device_day_stats_day_idx ON admin_device_day_stats (day, tenant_id);
SELECT tc_enable_tenant_rls('admin_device_day_stats');

-- carry over existing aggregates: message counts as device-less rows,
-- active devices as zero-message rows
INSERT INTO admin_device_day_stats (tenant_id, day, device_id, protocol, messages)
  SELECT tenant_id, day, '00000000-0000-0000-0000-000000000000', protocol, messages FROM admin_position_stats
  ON CONFLICT DO NOTHING;
INSERT INTO admin_device_day_stats (tenant_id, day, device_id, protocol, messages)
  SELECT tenant_id, day, device_id, '', 0 FROM admin_active_devices
  ON CONFLICT DO NOTHING;

DROP TABLE admin_position_stats;
DROP TABLE admin_active_devices;

-- +goose Down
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
CREATE TABLE admin_active_devices (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  day         date NOT NULL,
  device_id   uuid NOT NULL,
  PRIMARY KEY (tenant_id, day, device_id)
);
CREATE INDEX admin_active_devices_day_idx ON admin_active_devices (day);
SELECT tc_enable_tenant_rls('admin_active_devices');
INSERT INTO admin_position_stats (tenant_id, day, protocol, messages)
  SELECT tenant_id, day, protocol, sum(messages) FROM admin_device_day_stats WHERE messages > 0 GROUP BY 1, 2, 3;
INSERT INTO admin_active_devices (tenant_id, day, device_id)
  SELECT DISTINCT tenant_id, day, device_id FROM admin_device_day_stats WHERE device_id <> '00000000-0000-0000-0000-000000000000';
DROP TABLE admin_device_day_stats;
