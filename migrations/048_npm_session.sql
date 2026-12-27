-- +goose Up
ALTER TABLE providers ADD COLUMN npm_login bytea,
 ADD COLUMN npm_renew_at timestamptz;

-- +goose Down
ALTER TABLE providers DROP COLUMN npm_login, DROP COLUMN npm_renew_at;
