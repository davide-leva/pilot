-- +goose Up
ALTER TABLE assistant_turns ADD COLUMN usage jsonb;
-- +goose Down
ALTER TABLE assistant_turns DROP COLUMN usage;
