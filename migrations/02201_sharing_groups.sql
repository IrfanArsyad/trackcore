-- +goose Up
-- Module: sharing (TC-24). Group shares (upstream POST /api/share/group):
-- the group is expanded to its devices (incl. nested subgroups) at access time.
CREATE TABLE share_groups (
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  share_id   uuid NOT NULL,
  group_id   uuid NOT NULL,
  PRIMARY KEY (tenant_id, share_id, group_id),
  CONSTRAINT share_groups_share_fk FOREIGN KEY (tenant_id, share_id) REFERENCES shares (tenant_id, id) ON DELETE CASCADE,
  CONSTRAINT share_groups_group_fk FOREIGN KEY (tenant_id, group_id) REFERENCES device_groups (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX share_groups_group_idx ON share_groups (tenant_id, group_id);
SELECT tc_enable_tenant_rls('share_groups');

-- +goose Down
DROP TABLE IF EXISTS share_groups;
