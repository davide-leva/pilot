-- +goose Up
ALTER TABLE users ADD COLUMN notifications_seen bigint NOT NULL DEFAULT 0;
-- +goose Down
ALTER TABLE users DROP COLUMN notifications_seen;
