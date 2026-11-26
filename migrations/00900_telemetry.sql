-- +goose Up
-- Module: telemetry (TC-11). Owns per-device sensor calibrations
-- (linear factor/offset or lookup-table interpolation) applied by the
-- telemetry.calibration position enricher. Raw attributes are never
-- overwritten: target_key must differ from source_key.
CREATE TABLE telemetry_calibrations (
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id           uuid NOT NULL DEFAULT gen_random_uuid(),
  device_id    uuid NOT NULL,
  source_key   text NOT NULL CHECK (source_key ~ '^[A-Za-z][A-Za-z0-9_.-]{0,63}$'),
  target_key   text NOT NULL CHECK (target_key ~ '^[A-Za-z][A-Za-z0-9_.-]{0,63}$'),
  method       text NOT NULL CHECK (method IN ('linear','table')),
  factor       double precision NOT NULL DEFAULT 1,
  "offset"     double precision NOT NULL DEFAULT 0,
  points       jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(points) = 'array'),
  clamp        boolean NOT NULL DEFAULT true,
  unit         text NOT NULL DEFAULT '' CHECK (length(unit) <= 32),
  description  text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
  enabled      boolean NOT NULL DEFAULT true,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT telemetry_calibrations_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE,
  CONSTRAINT telemetry_calibrations_target UNIQUE (tenant_id, device_id, target_key),
  CONSTRAINT telemetry_calibrations_keys_differ CHECK (source_key <> target_key)
);
CREATE INDEX telemetry_calibrations_device_idx ON telemetry_calibrations (tenant_id, device_id);
SELECT tc_enable_tenant_rls('telemetry_calibrations');

-- +goose Down
DROP TABLE IF EXISTS telemetry_calibrations;
