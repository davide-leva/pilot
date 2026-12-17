-- +goose Up
-- Only verified builds carry a digest. Delivery IDs change on redelivery.
CREATE TABLE project_builds (
 project text NOT NULL,
 origin text NOT NULL,
 repo_id bigint NOT NULL,
 run_id bigint NOT NULL,
 attempt bigint NOT NULL,
 sha text NOT NULL CHECK(sha ~ '^[0-9a-f]{40}$'),
 policy jsonb NOT NULL,
 status text NOT NULL CHECK(status IN ('verified','failed','blocked')),
 digest text NOT NULL DEFAULT '',
 issue text NOT NULL DEFAULT '',
 received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(project,origin,repo_id,run_id,attempt),
 CHECK ((status='verified' AND digest ~ '^sha256:[0-9a-f]{64}$') OR (status<>'verified' AND digest=''))
);
-- +goose Down
DROP TABLE project_builds;
