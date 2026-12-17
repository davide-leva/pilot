-- +goose Up
ALTER TABLE deployments ADD COLUMN events jsonb NOT NULL DEFAULT '[]';
-- +goose Down
ALTER TABLE deployments DROP COLUMN events;
