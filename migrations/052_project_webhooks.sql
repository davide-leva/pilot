-- +goose Up
CREATE TABLE project_webhooks (
  project text PRIMARY KEY REFERENCES project_configs(name) ON DELETE CASCADE,
  signing_key bytea NOT NULL,
  hook_id bigint,
  callback text NOT NULL DEFAULT '',
  issue text NOT NULL DEFAULT '',
  received_at timestamptz
);
-- +goose Down
DROP TABLE project_webhooks;
