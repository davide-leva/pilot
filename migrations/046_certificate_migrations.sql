-- +goose Up
-- Only the reviewed hosts may be reloaded when the migrated certificate renews.
CREATE TABLE certificate_migrations (
 endpoint text NOT NULL,
 certificate_id integer NOT NULL,
 source_key text NOT NULL,
 routes jsonb NOT NULL,
 PRIMARY KEY(endpoint,certificate_id,source_key),
 FOREIGN KEY(endpoint,certificate_id) REFERENCES dns01_certificates(endpoint,certificate_id) ON DELETE CASCADE
);
-- +goose Down
DROP TABLE certificate_migrations;
