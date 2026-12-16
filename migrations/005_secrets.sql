-- +goose Up
CREATE TABLE vault_identity (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 key_hash bytea NOT NULL
);
CREATE TABLE secrets (
 id text PRIMARY KEY,
 ref text NOT NULL UNIQUE,
 ciphertext bytea NOT NULL,
 version bigint NOT NULL DEFAULT 1,
 revision bigint NOT NULL DEFAULT 1,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE secret_bindings (
 secret_id text REFERENCES secrets(id) ON DELETE RESTRICT,
 env_id bigint REFERENCES docker_environments(id),
 stack text NOT NULL,
 service text NOT NULL DEFAULT '',
 variable text NOT NULL,
 PRIMARY KEY(env_id,stack,service,variable)
);
CREATE INDEX secret_usage ON secret_bindings(secret_id);
CREATE TABLE secret_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 secret_id text NOT NULL,
 ref text NOT NULL,
 actor_id bigint NOT NULL REFERENCES users(id),
 action text NOT NULL,
 version bigint NOT NULL,
 occurred_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX secret_history ON secret_events(secret_id,id);
CREATE VIEW secret_targets AS
 SELECT DISTINCT d.id AS env_id,h.hostname,c->'labels'->>'com.docker.compose.project' AS stack,
 coalesce(c->'labels'->>'com.docker.compose.service','') AS service
 FROM docker_environments d JOIN hosts h ON d.host_id=h.id JOIN agents a ON h.id=a.host_id
 CROSS JOIN LATERAL jsonb_array_elements(d.containers) c
 WHERE d.available AND d.collected_at>now()-interval '60 seconds'
 AND a.last_seen>now()-interval '30 seconds'
 AND coalesce(c->'labels'->>'com.docker.compose.project','')<>'';
-- +goose Down
DROP VIEW secret_targets;
DROP TABLE secret_events,secret_bindings,secrets,vault_identity;
