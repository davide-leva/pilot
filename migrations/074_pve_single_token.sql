-- +goose Up
-- Existing inventory credentials never gain management access implicitly.
ALTER TABLE pve_sources ADD COLUMN power_enabled boolean NOT NULL DEFAULT false,
    DROP COLUMN power_token_id, DROP COLUMN power_credential;

-- +goose Down
ALTER TABLE pve_sources DROP COLUMN power_enabled,
    ADD COLUMN power_token_id text NOT NULL DEFAULT '',
    ADD COLUMN power_credential bytea;
