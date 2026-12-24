-- +goose Up
CREATE TABLE service_publications (
 id text PRIMARY KEY, actor_id bigint NOT NULL REFERENCES users(id),
 service_id bigint NOT NULL REFERENCES services(id) ON DELETE CASCADE,
 preview jsonb NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '5 minutes',
 status text NOT NULL DEFAULT 'pending'
);
-- +goose Down
DROP TABLE service_publications;
