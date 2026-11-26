-- +goose Up
-- Module: media (TC-25). Owns media (metadata) and media_orphans (blob
-- deletion journal). Blobs live in the configured storage backend (local
-- directory or S3); every metadata delete - explicit, retention, or the
-- ON DELETE CASCADE from devices/tenants - journals the storage key so the
-- blob is removed after commit (and retried by the retention job).
CREATE TABLE media (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id            uuid NOT NULL DEFAULT gen_random_uuid(),
  device_id     uuid NOT NULL,
  content_type  text NOT NULL CHECK (length(content_type) BETWEEN 3 AND 100),
  name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
  size          bigint NOT NULL CHECK (size >= 0),
  sha256        text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
  storage       text NOT NULL CHECK (storage IN ('local','s3')),
  storage_key   text NOT NULL,
  source        text NOT NULL CHECK (source IN ('device','upload')),
  position_id   bigint,
  uploaded_by   uuid,
  captured_at   timestamptz NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT media_storage_key UNIQUE (storage_key),
  CONSTRAINT media_device_fk FOREIGN KEY (tenant_id, device_id)
    REFERENCES devices (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX media_device_time_idx ON media (tenant_id, device_id, captured_at DESC, id);
CREATE INDEX media_tenant_time_idx ON media (tenant_id, captured_at DESC, id);
CREATE INDEX media_created_idx ON media (created_at);
SELECT tc_enable_tenant_rls('media');

-- Deletion journal. No FK to tenants on purpose: rows are written while a
-- tenant/device cascade is deleting media and must outlive it.
CREATE TABLE media_orphans (
  storage_key  text PRIMARY KEY,
  tenant_id    uuid NOT NULL,
  storage      text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  attempts     integer NOT NULL DEFAULT 0
);
SELECT tc_enable_tenant_rls('media_orphans');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tc_media_journal_delete() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO media_orphans (storage_key, tenant_id, storage)
  VALUES (OLD.storage_key, OLD.tenant_id, OLD.storage)
  ON CONFLICT (storage_key) DO NOTHING;
  RETURN OLD;
END $$;
-- +goose StatementEnd

CREATE TRIGGER media_journal_delete AFTER DELETE ON media
  FOR EACH ROW EXECUTE FUNCTION tc_media_journal_delete();

-- +goose Down
DROP TRIGGER IF EXISTS media_journal_delete ON media;
DROP FUNCTION IF EXISTS tc_media_journal_delete();
DROP TABLE IF EXISTS media_orphans;
DROP TABLE IF EXISTS media;
