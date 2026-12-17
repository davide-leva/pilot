-- +goose Up
ALTER TABLE project_builds ADD COLUMN auto_revision bigint, ADD COLUMN auto_scope text;
CREATE INDEX pending_builds ON project_builds(received_at) WHERE auto_revision IS NOT NULL;
CREATE UNIQUE INDEX deployment_host_active ON deployments(host_id) WHERE state IN ('queued','running');
CREATE UNIQUE INDEX deployment_delivery ON deployments(scope,(plan->>'run_id'),(plan->>'attempt')) WHERE owner_id IS NULL;
-- +goose Down
DROP INDEX deployment_delivery,deployment_host_active,pending_builds;
ALTER TABLE project_builds DROP COLUMN auto_revision,DROP COLUMN auto_scope;
