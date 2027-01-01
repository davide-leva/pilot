-- +goose Up
ALTER TABLE providers DROP CONSTRAINT providers_kind_check,
 ADD CONSTRAINT providers_kind_check CHECK (kind IN ('cloudflare','technitium','npm'));
CREATE UNIQUE INDEX one_dns_provider ON providers ((true)) WHERE kind IN ('cloudflare','technitium');
ALTER TABLE resource_bindings DROP CONSTRAINT service_resource_kind,
 ADD CONSTRAINT service_resource_kind CHECK (NOT created_by_service OR
 (service_id IS NOT NULL AND ((provider='npm' AND kind='routes') OR
 (provider IN ('cloudflare','technitium') AND kind='records'))));

-- +goose Down
-- Disconnect Technitium before downgrading to preserve remote resources.
ALTER TABLE providers DROP CONSTRAINT providers_kind_check,
 ADD CONSTRAINT providers_kind_check CHECK (kind IN ('cloudflare','npm'));
DROP INDEX one_dns_provider;
ALTER TABLE resource_bindings DROP CONSTRAINT service_resource_kind,
 ADD CONSTRAINT service_resource_kind CHECK (NOT created_by_service OR
 (service_id IS NOT NULL AND ((provider='npm' AND kind='routes') OR
 (provider='cloudflare' AND kind='records'))));
