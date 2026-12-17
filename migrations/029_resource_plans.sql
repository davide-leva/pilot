-- +goose Up
CREATE TABLE resource_plans(
 id text PRIMARY KEY, actor_id bigint NOT NULL REFERENCES users(id),
 revision text NOT NULL, mutation jsonb NOT NULL, fingerprint bytea NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '5 minutes',
 status text NOT NULL DEFAULT 'pending'
);
-- +goose Down
DROP TABLE resource_plans;
