-- +goose Up
ALTER TABLE pve_sources ADD COLUMN tls_name text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE pve_sources DROP COLUMN tls_name;
