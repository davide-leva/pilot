-- +goose Up
ALTER TABLE agents ADD COLUMN peer_ip inet;
-- +goose Down
ALTER TABLE agents DROP COLUMN peer_ip;
