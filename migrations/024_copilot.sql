-- +goose Up
ALTER TABLE operations ADD COLUMN proposed_by text NOT NULL DEFAULT '',
 ADD COLUMN conversation_id uuid, ADD COLUMN grant_id text NOT NULL DEFAULT '';
CREATE VIEW operation_checks AS
 SELECT o.id, s.id::text service_id, s.name, m.sampled_at,
 CASE WHEN m.sampled_at IS NULL THEN 'pending' WHEN m.sampled_at < now()-interval '30 seconds' THEN 'stale' ELSE m.status END AS status
 FROM operations o JOIN service_targets s ON s.host_id=o.host_id
 AND EXISTS (SELECT FROM jsonb_array_elements(o.baseline#>'{docker,steps}') step WHERE step->>'id'=s.resolved_id)
 LEFT JOIN LATERAL (SELECT status,sampled_at FROM monitor_samples WHERE service_id=s.id AND sampled_at>o.verified_at ORDER BY sampled_at DESC LIMIT 1) m ON true
 WHERE o.state='completed' AND o.action IN ('docker.restart','docker.start');
-- +goose Down
DROP VIEW operation_checks;
ALTER TABLE operations DROP COLUMN proposed_by, DROP COLUMN conversation_id, DROP COLUMN grant_id;
