-- +goose Up
DROP TABLE IF EXISTS lab_pushes;

-- +goose Down
-- Only the schema can be restored. The retired test events are discarded.
CREATE TABLE lab_pushes (
    repo_id bigint NOT NULL,
    sha text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repo_id, sha)
);
