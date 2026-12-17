-- +goose Up
CREATE TABLE release_checks (
 service_id bigint PRIMARY KEY REFERENCES services ON DELETE CASCADE,
 domain text NOT NULL, upstream text NOT NULL,
 checked_at timestamptz NOT NULL DEFAULT now(), healthy boolean NOT NULL
);
-- +goose Down
DROP TABLE release_checks;
