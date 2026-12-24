-- +goose Up
-- Existing installations start complete, including restored databases.
CREATE TABLE pilot_setup (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 step integer NOT NULL CHECK (step BETWEEN 1 AND 7),
 revision bigint NOT NULL DEFAULT 1,
 deferred integer[] NOT NULL DEFAULT '{}',
 settings jsonb NOT NULL DEFAULT '{}',
 code_hash bytea, expires_at timestamptz, pending_factor bytea,
 pending_recovery jsonb
);
INSERT INTO pilot_setup(step) SELECT CASE WHEN EXISTS(SELECT FROM users) THEN 7 ELSE 1 END;
ALTER TABLE users ADD COLUMN factor bytea, ADD COLUMN last_counter bigint NOT NULL DEFAULT 0,
 ADD COLUMN recovery jsonb NOT NULL DEFAULT '[]';
CREATE TABLE setup_invites (
 id text PRIMARY KEY, label text NOT NULL, digest bytea UNIQUE NOT NULL,
 expires_at timestamptz NOT NULL, agent_id text UNIQUE REFERENCES agents(id)
);
-- +goose Down
DROP TABLE setup_invites, pilot_setup;
ALTER TABLE users DROP COLUMN factor, DROP COLUMN last_counter, DROP COLUMN recovery;
