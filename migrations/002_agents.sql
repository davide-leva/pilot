-- +goose Up
CREATE TABLE enrollment_tokens (
  digest bytea PRIMARY KEY,
  expires_at timestamptz NOT NULL
);
CREATE TABLE hosts (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  hostname text NOT NULL
);
CREATE TABLE agents (
  id text PRIMARY KEY,
  host_id bigint UNIQUE NOT NULL REFERENCES hosts(id),
  certificate_hash bytea UNIQUE NOT NULL,
  version text NOT NULL DEFAULT '',
  capabilities text[] NOT NULL DEFAULT '{}',
  last_seen timestamptz
);
CREATE TABLE host_interfaces (
  host_id bigint REFERENCES hosts(id),
  local_id text NOT NULL,
  PRIMARY KEY(host_id,local_id)
);
CREATE TABLE docker_environments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  host_id bigint NOT NULL REFERENCES hosts(id),
  local_id text NOT NULL,
  UNIQUE(host_id,local_id)
);
-- +goose Down
DROP TABLE docker_environments, host_interfaces, agents, hosts, enrollment_tokens;
