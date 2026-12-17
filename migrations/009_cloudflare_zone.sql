-- +goose Up
-- Existing Cloudflare connections already contain the ID. Keep their DNS
-- inventory and bindings intact, and backfill the name on the next sync.
ALTER TABLE providers RENAME COLUMN zone TO zone_id;
ALTER TABLE providers ALTER COLUMN zone_id SET DEFAULT '';
ALTER TABLE providers ADD COLUMN zone text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE providers DROP COLUMN zone;
ALTER TABLE providers ALTER COLUMN zone_id DROP DEFAULT;
ALTER TABLE providers RENAME COLUMN zone_id TO zone;
