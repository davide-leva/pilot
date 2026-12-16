-- +goose Up
ALTER TABLE operations
 ADD COLUMN dispatched_at timestamptz,
 ADD COLUMN results jsonb NOT NULL DEFAULT '[]';
-- +goose Down
ALTER TABLE operations DROP COLUMN dispatched_at, DROP COLUMN results;
