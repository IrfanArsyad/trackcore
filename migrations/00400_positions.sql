-- +goose Up
-- Module: positions (TC-06). Owns positions (monthly RANGE partitions on
-- fix_time, UTC) and latest_positions (live state, never rewound by late data).
--
-- Deduplication: one row per (tenant, device, fix_time, message_key) where
-- message_key is the protocol message identity or a deterministic hash of
-- the decoded fix (see internal/modules/positions/dedupe.go).
CREATE SEQUENCE positions_id_seq AS bigint;

CREATE TABLE positions (
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id             bigint NOT NULL DEFAULT nextval('positions_id_seq'),
  device_id      uuid NOT NULL,
  protocol       text NOT NULL DEFAULT '',
  server_time    timestamptz NOT NULL,
  device_time    timestamptz NOT NULL,
  fix_time       timestamptz NOT NULL,
  valid          boolean NOT NULL DEFAULT false,
  outdated       boolean NOT NULL DEFAULT false,
  latitude       double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
  longitude      double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
  altitude       double precision NOT NULL DEFAULT 0,
  speed          double precision NOT NULL DEFAULT 0 CHECK (speed >= 0),
  course         double precision NOT NULL DEFAULT 0 CHECK (course >= 0 AND course < 360),
  accuracy       double precision NOT NULL DEFAULT 0 CHECK (accuracy >= 0),
  address        text,
  network        jsonb,
  attributes     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(attributes) = 'object'),
  distance       double precision NOT NULL DEFAULT 0,
  total_distance double precision NOT NULL DEFAULT 0,
  geofence_ids   uuid[],
  message_key    text NOT NULL CHECK (length(message_key) BETWEEN 1 AND 160),
  PRIMARY KEY (tenant_id, fix_time, id),
  CONSTRAINT positions_dedupe UNIQUE (tenant_id, device_id, fix_time, message_key),
  CONSTRAINT positions_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE
) PARTITION BY RANGE (fix_time);
ALTER SEQUENCE positions_id_seq OWNED BY positions.id;
CREATE INDEX positions_device_time_idx ON positions (tenant_id, device_id, fix_time DESC, id DESC);
CREATE INDEX positions_id_idx ON positions (id);
SELECT tc_enable_tenant_rls('positions');

-- Creates the monthly partition containing ts (idempotent, concurrency safe).
-- SECURITY DEFINER so the non-owner runtime role can extend the table
-- without DDL privileges; search_path pinned against hijacking.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ensure_positions_partition(ts timestamptz) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  month_start timestamp := date_trunc('month', ts AT TIME ZONE 'UTC');
  lo timestamptz := month_start AT TIME ZONE 'UTC';
  hi timestamptz := (month_start + interval '1 month') AT TIME ZONE 'UTC';
  part text := 'positions_p' || to_char(month_start, 'YYYYMM');
BEGIN
  IF ts IS NULL THEN
    RAISE EXCEPTION 'ensure_positions_partition: ts must not be null';
  END IF;
  IF to_regclass(part) IS NOT NULL THEN
    RETURN part;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('trackcore.positions.partition', 0));
  IF to_regclass(part) IS NOT NULL THEN
    RETURN part;
  END IF;
  EXECUTE format('CREATE TABLE %I PARTITION OF positions FOR VALUES FROM (%L) TO (%L)', part, lo, hi);
  PERFORM tc_enable_tenant_rls(part::regclass);
  RETURN part;
END $$;
-- +goose StatementEnd

-- Lists monthly partitions with their bounds (used by maintenance/admin).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION positions_partitions()
RETURNS TABLE (name text, range_start timestamptz, range_end timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.relname::text,
         to_date(substr(c.relname, 12), 'YYYYMM')::timestamp AT TIME ZONE 'UTC',
         (to_date(substr(c.relname, 12), 'YYYYMM')::timestamp + interval '1 month') AT TIME ZONE 'UTC'
  FROM pg_inherits i
  JOIN pg_class c ON c.oid = i.inhrelid
  WHERE i.inhparent = 'positions'::regclass AND c.relname ~ '^positions_p[0-9]{6}$'
  ORDER BY c.relname
$$;
-- +goose StatementEnd

-- Drops partitions whose whole range ends at or before cutoff (retention).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION drop_positions_partitions_before(cutoff timestamptz) RETURNS SETOF text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  r record;
BEGIN
  IF cutoff IS NULL THEN
    RAISE EXCEPTION 'drop_positions_partitions_before: cutoff must not be null';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('trackcore.positions.partition', 0));
  FOR r IN SELECT * FROM positions_partitions() p WHERE p.range_end <= cutoff LOOP
    EXECUTE format('DROP TABLE %I', r.name);
    RETURN NEXT r.name;
  END LOOP;
END $$;
-- +goose StatementEnd

-- Partition for the current month so a fresh install accepts data at once.
SELECT ensure_positions_partition(now());

-- Live state: one row per device, only advanced when fix_time >= current.
CREATE TABLE latest_positions (
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  device_id    uuid NOT NULL,
  position_id  bigint NOT NULL,
  fix_time     timestamptz NOT NULL,
  server_time  timestamptz NOT NULL,
  payload      jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, device_id),
  CONSTRAINT latest_positions_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE
);
SELECT tc_enable_tenant_rls('latest_positions');

-- +goose Down
DROP TABLE IF EXISTS latest_positions;
DROP FUNCTION IF EXISTS drop_positions_partitions_before(timestamptz);
DROP FUNCTION IF EXISTS positions_partitions();
DROP FUNCTION IF EXISTS ensure_positions_partition(timestamptz);
DROP TABLE IF EXISTS positions;
