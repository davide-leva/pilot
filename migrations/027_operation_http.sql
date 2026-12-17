-- +goose Up
ALTER TABLE monitor_samples ADD COLUMN http_target text;
ALTER TABLE release_checks ADD COLUMN probed_at timestamptz;
CREATE OR REPLACE VIEW operation_checks AS
 SELECT o.id,s.id::text service_id,s.name,coalesce(m.sampled_at,r.probed_at) sampled_at,
 CASE WHEN svc.maintenance_until>now() THEN 'maintenance'
 WHEN m.sampled_at>=now()-interval '30 seconds' THEN m.status
 WHEN r.probed_at>=now()-interval '90 seconds' THEN CASE WHEN r.healthy THEN 'up' ELSE 'down' END
 WHEN m.sampled_at IS NOT NULL OR r.probed_at IS NOT NULL THEN 'stale'
 WHEN now()-o.verified_at<interval '15 seconds' OR r.service_id IS NOT NULL THEN 'pending'
 ELSE 'unverified' END AS status
 FROM operations o JOIN service_targets s ON s.host_id=o.host_id
 AND EXISTS (SELECT FROM jsonb_array_elements(o.baseline#>'{docker,steps}') step WHERE step->>'id'=s.resolved_id)
 JOIN services svc ON svc.id=s.id
 LEFT JOIN LATERAL (SELECT status,sampled_at FROM monitor_samples WHERE service_id=s.id AND sampled_at>o.verified_at AND http_target=md5(s.upstream) ORDER BY sampled_at DESC LIMIT 1) m ON true
 LEFT JOIN release_checks r ON r.service_id=s.id AND r.domain=s.domain AND r.upstream=s.upstream AND r.probed_at>o.verified_at
 WHERE o.state='completed' AND o.action IN ('docker.restart','docker.start');
-- +goose Down
CREATE OR REPLACE VIEW operation_checks AS
 SELECT o.id, s.id::text service_id, s.name, m.sampled_at,
 CASE WHEN m.sampled_at IS NULL THEN 'pending' WHEN m.sampled_at < now()-interval '30 seconds' THEN 'stale' ELSE m.status END AS status
 FROM operations o JOIN service_targets s ON s.host_id=o.host_id
 AND EXISTS (SELECT FROM jsonb_array_elements(o.baseline#>'{docker,steps}') step WHERE step->>'id'=s.resolved_id)
 LEFT JOIN LATERAL (SELECT status,sampled_at FROM monitor_samples WHERE service_id=s.id AND sampled_at>o.verified_at ORDER BY sampled_at DESC LIMIT 1) m ON true
 WHERE o.state='completed' AND o.action IN ('docker.restart','docker.start');
ALTER TABLE monitor_samples DROP COLUMN http_target;
ALTER TABLE release_checks DROP COLUMN probed_at;
