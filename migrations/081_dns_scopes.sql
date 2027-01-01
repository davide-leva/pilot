-- +goose Up
DROP INDEX one_dns_provider;
ALTER TABLE providers
 ADD COLUMN domain_scope boolean NOT NULL DEFAULT true,
 ADD COLUMN acme_scope boolean NOT NULL DEFAULT true;

-- +goose Down
-- Disconnect one DNS provider before downgrading.
CREATE UNIQUE INDEX one_dns_provider ON providers ((true)) WHERE kind IN ('cloudflare','technitium');
ALTER TABLE providers DROP COLUMN domain_scope, DROP COLUMN acme_scope;
