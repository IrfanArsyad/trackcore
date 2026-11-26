-- +goose Up
-- Module: trips (TC-09). Owns trips, stops and trip_state: the materialized,
-- versioned output of the deterministic motion segmentation
-- (internal/modules/trips/segment.go). Only closed segments are stored as
-- rows; the trailing open segment and the streaming segmenter state live in
-- trip_state so live positions are processed in O(1) and late positions
-- recompute a bounded window.
CREATE TABLE trips (
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id                 uuid NOT NULL,
  device_id          uuid NOT NULL,
  start_time         timestamptz NOT NULL,
  end_time           timestamptz NOT NULL,
  start_position_id  bigint NOT NULL,
  end_position_id    bigint NOT NULL,
  start_lat          double precision NOT NULL,
  start_lon          double precision NOT NULL,
  end_lat            double precision NOT NULL,
  end_lon            double precision NOT NULL,
  start_address      text,
  end_address        text,
  distance           double precision NOT NULL DEFAULT 0,
  average_speed      double precision NOT NULL DEFAULT 0,
  max_speed          double precision NOT NULL DEFAULT 0,
  duration           bigint NOT NULL DEFAULT 0,
  spent_fuel         double precision NOT NULL DEFAULT 0,
  start_odometer     double precision NOT NULL DEFAULT 0,
  end_odometer       double precision NOT NULL DEFAULT 0,
  engine_hours       bigint NOT NULL DEFAULT 0,
  driver_unique_id   text NOT NULL DEFAULT '',
  version            integer NOT NULL DEFAULT 1 CHECK (version >= 1),
  fingerprint        text NOT NULL,
  boundary           jsonb NOT NULL,
  updated_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT trips_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE,
  CONSTRAINT trips_time_order CHECK (end_time >= start_time)
);
CREATE INDEX trips_device_time_idx ON trips (tenant_id, device_id, start_time);
SELECT tc_enable_tenant_rls('trips');

CREATE TABLE stops (
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id                 uuid NOT NULL,
  device_id          uuid NOT NULL,
  start_time         timestamptz NOT NULL,
  end_time           timestamptz NOT NULL,
  position_id        bigint NOT NULL,
  end_position_id    bigint NOT NULL,
  latitude           double precision NOT NULL,
  longitude          double precision NOT NULL,
  address            text,
  duration           bigint NOT NULL DEFAULT 0,
  engine_hours       bigint NOT NULL DEFAULT 0,
  idle               boolean NOT NULL DEFAULT false,
  spent_fuel         double precision NOT NULL DEFAULT 0,
  start_odometer     double precision NOT NULL DEFAULT 0,
  end_odometer       double precision NOT NULL DEFAULT 0,
  version            integer NOT NULL DEFAULT 1 CHECK (version >= 1),
  fingerprint        text NOT NULL,
  boundary           jsonb NOT NULL,
  updated_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT stops_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE,
  CONSTRAINT stops_time_order CHECK (end_time >= start_time)
);
CREATE INDEX stops_device_time_idx ON stops (tenant_id, device_id, start_time);
SELECT tc_enable_tenant_rls('stops');

-- Per-device streaming segmenter state. state IS NULL means "never
-- processed" (the first event replays the device history).
CREATE TABLE trip_state (
  tenant_id         uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  device_id         uuid NOT NULL,
  state             jsonb,
  open_segment      jsonb,
  last_fix_time     timestamptz,
  last_position_id  bigint,
  version           integer NOT NULL DEFAULT 0 CHECK (version >= 0),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, device_id),
  CONSTRAINT trip_state_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE
);
SELECT tc_enable_tenant_rls('trip_state');

-- +goose Down
DROP TABLE IF EXISTS trip_state;
DROP TABLE IF EXISTS stops;
DROP TABLE IF EXISTS trips;
