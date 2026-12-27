-- +goose Up
UPDATE pilot_setup SET settings = settings - 'agent_auto_update', revision = revision + 1
WHERE settings ? 'agent_auto_update';
-- +goose Down
-- Never reinstate unattended installation on rollback.
SELECT 1;
