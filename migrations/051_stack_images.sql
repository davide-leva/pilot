-- +goose Up
ALTER TABLE project_builds ADD COLUMN digests jsonb NOT NULL DEFAULT '{}';
-- +goose Down
ALTER TABLE project_builds DROP COLUMN digests;
