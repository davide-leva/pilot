-- +goose Up
CREATE TABLE project_configs(name text PRIMARY KEY, config jsonb NOT NULL);
CREATE TABLE project_settings(
 scope text PRIMARY KEY, revision bigint NOT NULL DEFAULT 1,
 allowed boolean NOT NULL DEFAULT false, resources boolean NOT NULL DEFAULT false,
 automatic boolean NOT NULL DEFAULT false, CHECK(NOT automatic OR allowed)
);
CREATE TABLE project_secrets(
 scope text REFERENCES project_settings(scope) ON DELETE CASCADE,
 variable text NOT NULL, secret_id text NOT NULL REFERENCES secrets(id) ON DELETE RESTRICT,
 PRIMARY KEY(scope,variable)
);
-- +goose Down
DROP TABLE project_secrets,project_settings,project_configs;
