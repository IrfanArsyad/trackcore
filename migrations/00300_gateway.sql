-- +goose Up
-- Module: gateway (TC-03, admin TC-26-002..004). Server-level operational
-- tables (no tenant: devices may be unknown; readable only by server
-- administrators through the gateway service in system scope).

-- Admin overrides of protocols.<id> listener settings (PUT /admin/protocols/{id}).
CREATE TABLE gateway_protocol_overrides (
  protocol    text PRIMARY KEY CHECK (protocol ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
  enabled     boolean NOT NULL,
  port        integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
  transports  text[] NOT NULL DEFAULT '{}'
              CHECK (transports <@ ARRAY['tcp','udp','http']::text[]),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid
);

-- Identification attempts with unregistered identifiers (quarantine evidence).
CREATE TABLE unknown_devices (
  unique_id          text NOT NULL CHECK (length(unique_id) BETWEEN 1 AND 128),
  protocol           text NOT NULL CHECK (length(protocol) BETWEEN 1 AND 64),
  remote             text NOT NULL DEFAULT '' CHECK (length(remote) <= 128),
  first_seen         timestamptz NOT NULL DEFAULT now(),
  last_seen          timestamptz NOT NULL DEFAULT now(),
  count              bigint NOT NULL DEFAULT 1 CHECK (count > 0),
  quarantined_until  timestamptz,
  PRIMARY KEY (unique_id, protocol)
);
CREATE INDEX unknown_devices_last_seen_idx ON unknown_devices (last_seen DESC);

-- Raw packet capture (truncated to gateway.captureMaxBytes, optionally
-- redacted); purged by the gateway.capture-retention job.
CREATE TABLE packet_captures (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  captured_at  timestamptz NOT NULL DEFAULT now(),
  protocol     text NOT NULL CHECK (length(protocol) BETWEEN 1 AND 64),
  transport    text NOT NULL DEFAULT '' CHECK (transport IN ('', 'tcp', 'udp', 'http')),
  direction    text NOT NULL CHECK (direction IN ('in', 'out')),
  remote       text NOT NULL DEFAULT '' CHECK (length(remote) <= 128),
  unique_id    text NOT NULL DEFAULT '' CHECK (length(unique_id) <= 128),
  length       integer NOT NULL CHECK (length >= 0),
  payload      bytea NOT NULL CHECK (octet_length(payload) <= 65536),
  truncated    boolean NOT NULL DEFAULT false,
  note         text NOT NULL DEFAULT '' CHECK (length(note) <= 256)
);
CREATE INDEX packet_captures_time_idx ON packet_captures (captured_at);
CREATE INDEX packet_captures_protocol_idx ON packet_captures (protocol, id DESC);
CREATE INDEX packet_captures_unique_idx ON packet_captures (unique_id, id DESC) WHERE unique_id <> '';

-- +goose Down
DROP TABLE IF EXISTS packet_captures;
DROP TABLE IF EXISTS unknown_devices;
DROP TABLE IF EXISTS gateway_protocol_overrides;
