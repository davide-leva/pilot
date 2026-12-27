-- +goose Up
-- Refresh Pilot-owned listeners without starting a maintenance window.
UPDATE services SET maintenance_page='pending' WHERE id IN (SELECT id FROM service_maintenance WHERE managed);

-- +goose Down
SELECT 1;
