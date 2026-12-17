-- +goose Up
ALTER TABLE release_checks ADD COLUMN health_path text NOT NULL DEFAULT '/api/health';
-- +goose Down
ALTER TABLE release_checks DROP COLUMN health_path;
