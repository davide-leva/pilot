-- +goose Up
-- Reconcile installed pages through the normal ownership and template checks.
-- Existing manual deadlines and automatic jobs are unaffected.
UPDATE services SET maintenance_page='pending' WHERE maintenance_page='on';

-- +goose Down
SELECT 1;
