-- +goose Up
-- Module: assistant (ADR-015). Optional in-app AI assistant: stored
-- conversations of one user (user_id references identity users by value, no
-- cross-module FK). Only the user's question and the assistant's answer text
-- plus tool activity summaries are stored; raw tool results and provider
-- payloads are never persisted. Expired by the assistant.retention job.
CREATE TABLE assistant_conversations (
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id           uuid NOT NULL DEFAULT gen_random_uuid(),
  user_id      uuid NOT NULL,
  title        text NOT NULL DEFAULT '' CHECK (length(title) <= 200),
  provider_id  text NOT NULL DEFAULT '' CHECK (length(provider_id) <= 64),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX assistant_conversations_user_idx ON assistant_conversations (tenant_id, user_id, updated_at DESC, id);
CREATE INDEX assistant_conversations_updated_idx ON assistant_conversations (updated_at);
SELECT tc_enable_tenant_rls('assistant_conversations');

CREATE TABLE assistant_messages (
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  id               bigint GENERATED ALWAYS AS IDENTITY,
  conversation_id  uuid NOT NULL,
  role             text NOT NULL CHECK (role IN ('user','assistant')),
  content          text NOT NULL DEFAULT '' CHECK (length(content) <= 200000),
  tools            jsonb NOT NULL DEFAULT '[]',
  created_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT assistant_messages_conversation_fk FOREIGN KEY (tenant_id, conversation_id)
    REFERENCES assistant_conversations (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX assistant_messages_conversation_idx ON assistant_messages (tenant_id, conversation_id, id);
SELECT tc_enable_tenant_rls('assistant_messages');

-- +goose Down
DROP TABLE IF EXISTS assistant_messages;
DROP TABLE IF EXISTS assistant_conversations;
