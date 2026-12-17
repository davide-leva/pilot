-- +goose Up
CREATE TABLE deployments (
 id uuid PRIMARY KEY, project text NOT NULL, scope text NOT NULL,
 host_id bigint NOT NULL REFERENCES hosts, stack text NOT NULL,
 owner_id bigint REFERENCES users, plan jsonb NOT NULL,
 state text NOT NULL DEFAULT 'planned', message text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), confirmed_at timestamptz,
 finished_at timestamptz, job_id bigint UNIQUE
);
CREATE INDEX deployment_history ON deployments(project,created_at DESC);
CREATE UNIQUE INDEX deployment_active ON deployments(host_id,stack) WHERE state IN ('queued','running');
-- +goose Down
DROP TABLE deployments;
