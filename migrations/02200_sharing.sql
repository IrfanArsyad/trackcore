-- +goose Up
-- Module: sharing (TC-24, TC-07-009). Expiring, revocable public location
-- shares. Only the SHA-256 of the opaque token is stored; created_by /
-- revoked_by reference identity users by value (no cross-module FK).
CREATE TABLE shares (
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id             uuid NOT NULL DEFAULT gen_random_uuid(),
  token_hash     bytea NOT NULL CHECK (length(token_hash) = 32),
  name           text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
  created_by     uuid NOT NULL,
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL,
  revoked_at     timestamptz,
  revoked_by     uuid,
  last_access_at timestamptz,
  access_count   bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT shares_token_hash UNIQUE (token_hash),
  CONSTRAINT shares_expiry_after_creation CHECK (expires_at > created_at)
);
CREATE INDEX shares_creator_idx ON shares (tenant_id, created_by, created_at DESC);
CREATE INDEX shares_expires_idx ON shares (expires_at);
SELECT tc_enable_tenant_rls('shares');

CREATE TABLE share_devices (
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  share_id   uuid NOT NULL,
  device_id  uuid NOT NULL,
  PRIMARY KEY (tenant_id, share_id, device_id),
  CONSTRAINT share_devices_share_fk FOREIGN KEY (tenant_id, share_id) REFERENCES shares (tenant_id, id) ON DELETE CASCADE,
  CONSTRAINT share_devices_device_fk FOREIGN KEY (tenant_id, device_id) REFERENCES devices (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX share_devices_device_idx ON share_devices (tenant_id, device_id);
SELECT tc_enable_tenant_rls('share_devices');

CREATE TABLE share_access_log (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id          bigint GENERATED ALWAYS AS IDENTITY,
  share_id    uuid NOT NULL,
  accessed_at timestamptz NOT NULL DEFAULT now(),
  ip          text NOT NULL DEFAULT '' CHECK (length(ip) <= 64),
  user_agent  text NOT NULL DEFAULT '' CHECK (length(user_agent) <= 256),
  outcome     text NOT NULL CHECK (outcome IN ('ok','expired','revoked','creator_inactive')),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT share_access_log_share_fk FOREIGN KEY (tenant_id, share_id) REFERENCES shares (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX share_access_log_share_idx ON share_access_log (tenant_id, share_id, accessed_at DESC);
SELECT tc_enable_tenant_rls('share_access_log');

-- +goose Down
DROP TABLE IF EXISTS share_access_log;
DROP TABLE IF EXISTS share_devices;
DROP TABLE IF EXISTS shares;
