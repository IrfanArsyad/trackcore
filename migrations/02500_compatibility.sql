-- +goose Up
-- Module: compatibility (TC-29). Owns the Traccar import bookkeeping:
-- import batches (one per `trackcore import run`), the original-id mapping
-- (docs/08 "preserve original IDs through mapping table", ADR-012) and the
-- history import checkpoints (resumable batches, ADR-013).
-- These tables are written only by the offline importer (owner credentials);
-- the runtime adapter never reads them.

CREATE TABLE import_batches (
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id             uuid NOT NULL,
  source_dialect text NOT NULL CHECK (source_dialect IN ('postgres','mysql')),
  source_ref     text NOT NULL DEFAULT '' CHECK (length(source_ref) <= 512), -- redacted DSN
  source_schema  text NOT NULL DEFAULT '' CHECK (length(source_schema) <= 128),
  target_schema  bigint NOT NULL DEFAULT 0,
  status         text NOT NULL CHECK (status IN ('running','entities_done','history_running','completed','failed','rolled_back')),
  options        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(options) = 'object'),
  report         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(report) = 'object'),
  error          text,
  started_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  finished_at    timestamptz,
  PRIMARY KEY (tenant_id, id)
);
SELECT tc_enable_tenant_rls('import_batches');

-- One row per imported object: original Traccar id → TrackCore UUID (and the
-- legacy_id finally assigned, equal to the original id unless remapped).
-- Positions are mapped only when their ids had to be remapped.
CREATE TABLE import_id_map (
  tenant_id   uuid NOT NULL,
  batch_id    uuid NOT NULL,
  entity      text NOT NULL CHECK (entity IN ('user','group','device','calendar','geofence','attribute','driver',
                'maintenance','command','notification','order','event','position','link')),
  source_id   bigint NOT NULL,
  target_id   uuid,
  target_num  bigint,
  legacy_id   bigint,
  ordinal     bigint NOT NULL DEFAULT 0, -- creation order (rollback runs in reverse)
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, batch_id, entity, source_id),
  CONSTRAINT import_id_map_batch_fk FOREIGN KEY (tenant_id, batch_id)
    REFERENCES import_batches (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX import_id_map_target_idx ON import_id_map (tenant_id, entity, target_id);
SELECT tc_enable_tenant_rls('import_id_map');

-- History checkpoints: committed in the same transaction as each batch of
-- imported rows, so a crash resumes exactly after the last committed row.
CREATE TABLE import_checkpoints (
  tenant_id       uuid NOT NULL,
  batch_id        uuid NOT NULL,
  stream          text NOT NULL CHECK (stream IN ('positions','events')),
  last_source_id  bigint NOT NULL DEFAULT 0,
  rows_imported   bigint NOT NULL DEFAULT 0,
  rows_skipped    bigint NOT NULL DEFAULT 0,
  done            boolean NOT NULL DEFAULT false,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, batch_id, stream),
  CONSTRAINT import_checkpoints_batch_fk FOREIGN KEY (tenant_id, batch_id)
    REFERENCES import_batches (tenant_id, id) ON DELETE CASCADE
);
SELECT tc_enable_tenant_rls('import_checkpoints');

-- +goose Down
DROP TABLE IF EXISTS import_checkpoints;
DROP TABLE IF EXISTS import_id_map;
DROP TABLE IF EXISTS import_batches;
