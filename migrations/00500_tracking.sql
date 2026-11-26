-- +goose Up
-- Module: tracking (TC-07). Per-user favorite devices for the live map.
-- user_id references the identity module's users by value only (no
-- cross-module foreign key); rows are removed with the device or tenant.
CREATE TABLE tracking_favorites (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id     uuid NOT NULL,
  device_id   uuid NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id, device_id),
  CONSTRAINT tracking_favorites_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX tracking_favorites_device_idx ON tracking_favorites (tenant_id, device_id);
SELECT tc_enable_tenant_rls('tracking_favorites');

-- +goose Down
DROP TABLE IF EXISTS tracking_favorites;
