-- +goose Up
-- The agent sends a command receipt once. Keep the corresponding sample time
-- until a newer inventory settles the stop, without dispatching it again.
ALTER TABLE operations ADD COLUMN stop_receipt_sample timestamptz;
-- +goose Down
ALTER TABLE operations DROP COLUMN stop_receipt_sample;
