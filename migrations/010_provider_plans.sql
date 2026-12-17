-- +goose Up
CREATE TABLE provider_plans (
 id text PRIMARY KEY,
 actor_id bigint NOT NULL REFERENCES users(id),
 kind text NOT NULL CHECK(kind IN ('routes','records')),
 resource text NOT NULL,
 revision text NOT NULL,
 fingerprint bytea NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now() + interval '5 minutes',
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','verified','failed','stale'))
);
-- +goose Down
DROP TABLE provider_plans;
