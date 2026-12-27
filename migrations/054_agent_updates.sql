-- +goose Up
ALTER TABLE agents
  ADD COLUMN update_id text NOT NULL DEFAULT '',
  ADD COLUMN update_status text NOT NULL DEFAULT '',
  ADD COLUMN update_repo text NOT NULL DEFAULT '',
  ADD COLUMN update_until timestamptz;
-- +goose Down
ALTER TABLE agents DROP COLUMN update_id, DROP COLUMN update_status,
  DROP COLUMN update_repo, DROP COLUMN update_until;
