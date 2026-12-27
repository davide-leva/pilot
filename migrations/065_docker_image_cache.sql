-- +goose Up
ALTER TABLE docker_environments ADD COLUMN last_image_checks jsonb NOT NULL DEFAULT '{}';
UPDATE docker_environments d SET last_image_checks = coalesce((
 SELECT jsonb_object_agg(c->>'id', c->'image_update')
 FROM jsonb_array_elements(d.containers) c
 WHERE c#>>'{image_update,latest_version}' IS NOT NULL AND c->>'id' IS NOT NULL
), '{}');
-- +goose Down
ALTER TABLE docker_environments DROP COLUMN last_image_checks;
