-- +goose Up
ALTER TABLE pilot_setup ADD COLUMN router jsonb, ADD COLUMN router_login bytea,
 ADD CONSTRAINT router_credentials CHECK ((router IS NULL) = (router_login IS NULL));

-- +goose Down
ALTER TABLE pilot_setup DROP COLUMN router, DROP COLUMN router_login;
