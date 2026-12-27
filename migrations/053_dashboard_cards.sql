-- +goose Up
ALTER TABLE users ADD COLUMN dashboard_cards jsonb NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE users DROP COLUMN dashboard_cards;
