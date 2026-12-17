-- +goose Up
CREATE TABLE project_pushes (
 project text NOT NULL, origin text NOT NULL, repo_id bigint NOT NULL, branch text NOT NULL,
 sha text NOT NULL CHECK(sha ~ '^[0-9a-f]{40}$'),
 received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(project,origin,repo_id,branch,sha)
);
-- +goose Down
DROP TABLE project_pushes;
