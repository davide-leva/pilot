-- +goose Up
CREATE TABLE host_samples (
 host_id bigint NOT NULL REFERENCES hosts(id),
 collected_at timestamptz NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(),
 address text NOT NULL,
 metrics jsonb NOT NULL,
 PRIMARY KEY(host_id, collected_at)
);
ALTER TABLE docker_environments
 ADD COLUMN available boolean NOT NULL DEFAULT false,
 ADD COLUMN collected_at timestamptz,
 ADD COLUMN containers jsonb;
-- +goose Down
ALTER TABLE docker_environments DROP COLUMN available, DROP COLUMN collected_at, DROP COLUMN containers;
DROP TABLE host_samples;
