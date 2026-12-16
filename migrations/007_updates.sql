-- +goose Up
ALTER TABLE docker_environments
 ADD COLUMN scan_requested bigint NOT NULL DEFAULT 0,
 ADD COLUMN scan_completed bigint NOT NULL DEFAULT 0,
 ADD COLUMN scan_requested_at timestamptz;
-- +goose Down
ALTER TABLE docker_environments DROP COLUMN scan_requested, DROP COLUMN scan_completed, DROP COLUMN scan_requested_at;
