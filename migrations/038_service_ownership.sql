-- +goose Up
-- Only resources actually created for a service are deleted with it.
-- Static entries, imported bindings and laboratory fixtures remain external.
ALTER TABLE resource_bindings ADD COLUMN created_by_service boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT service_resource_kind CHECK (NOT created_by_service OR
 (service_id IS NOT NULL AND ((provider='npm' AND kind='routes') OR
 (provider='cloudflare' AND kind='records'))));

UPDATE resource_bindings b SET created_by_service=true
FROM services s
WHERE s.id=b.service_id AND b.desired->>'key'=b.resource AND EXISTS (
 SELECT 1 FROM service_publications p
 WHERE p.service_id=s.id AND p.preview->>'domain'=s.domain
 AND p.status IN ('verified','uncertain') AND (
   (b.provider='npm' AND b.kind='routes' AND b.desired->>'domain'=s.domain
     AND p.preview->>'route_key'='' AND p.preview->>'endpoint'=(SELECT endpoint FROM providers WHERE kind='npm'))
   OR (b.provider='cloudflare' AND b.kind='records' AND b.desired->>'name'=s.domain
     AND p.preview->>'record_key'='' AND p.preview->>'target'=b.desired->>'value'
     AND p.preview->>'type'=b.desired->>'record_type')
 ));

-- +goose Down
ALTER TABLE resource_bindings DROP COLUMN created_by_service;
