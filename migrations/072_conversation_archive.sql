-- +goose Up
ALTER TABLE conversations ADD COLUMN archived boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE conversations DROP COLUMN archived;
