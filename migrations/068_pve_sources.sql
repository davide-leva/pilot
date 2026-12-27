-- +goose Up
CREATE TABLE pve_sources (
    id text PRIMARY KEY,
    revision text NOT NULL,
    name text NOT NULL,
    endpoint text NOT NULL UNIQUE,
    token_id text NOT NULL,
    credential bytea NOT NULL,
    ca_pem text NOT NULL DEFAULT '',
    resources jsonb NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now(),
    attempted_at timestamptz NOT NULL DEFAULT now(),
    failure text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE pve_sources;
