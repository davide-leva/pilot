-- +goose Up
ALTER TABLE services ADD COLUMN proxy_paths jsonb NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE services DROP COLUMN proxy_paths;
