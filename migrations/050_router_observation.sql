-- +goose Up
ALTER TABLE pilot_setup ADD COLUMN router_snapshot jsonb,
 ADD COLUMN router_attempt timestamptz, ADD COLUMN router_error text;

-- +goose Down
ALTER TABLE pilot_setup DROP COLUMN router_snapshot,
 DROP COLUMN router_attempt, DROP COLUMN router_error;
