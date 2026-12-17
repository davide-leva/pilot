-- +goose Up
ALTER TABLE project_builds ADD COLUMN irreversible boolean NOT NULL DEFAULT false;
ALTER TABLE deployments ADD COLUMN restored_id uuid REFERENCES deployments;
CREATE INDEX deployment_healthy ON deployments(scope,finished_at DESC) WHERE state='healthy';
-- +goose Down
DROP INDEX deployment_healthy;
ALTER TABLE deployments DROP COLUMN restored_id;
ALTER TABLE project_builds DROP COLUMN irreversible;
