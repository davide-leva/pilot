-- +goose Up
-- Reinstall the updated script through the normal guarded proxy reconciliation.
UPDATE services SET maintenance_page='pending' WHERE id IN (SELECT id FROM service_maintenance WHERE managed);

-- +goose Down
SELECT 1;
