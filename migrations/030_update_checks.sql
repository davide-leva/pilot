-- +goose Up
CREATE OR REPLACE VIEW operation_checks AS
 SELECT o.id,s.id::text service_id,s.name,coalesce(m.sampled_at,r.probed_at) sampled_at,
 CASE WHEN svc.maintenance_until>now() THEN 'maintenance'
 WHEN m.sampled_at>=now()-interval '30 seconds' THEN m.status
 WHEN r.probed_at>=now()-interval '90 seconds' THEN CASE WHEN r.healthy THEN 'up' ELSE 'down' END
 WHEN m.sampled_at IS NOT NULL OR r.probed_at IS NOT NULL THEN 'stale'
 WHEN now()-o.verified_at<interval '15 seconds' OR r.service_id IS NOT NULL THEN 'pending'
 ELSE 'unverified' END AS status
 FROM operations o JOIN service_targets s ON s.host_id=o.host_id
 AND EXISTS (SELECT FROM jsonb_array_elements(o.baseline#>'{docker,steps}') step WHERE step->>'id'=s.resolved_id OR (o.action='docker.update' AND step->>'id'=s.docker_container_id AND s.resolved_id IS NOT NULL))
 JOIN services svc ON svc.id=s.id
 LEFT JOIN LATERAL (SELECT status,sampled_at FROM monitor_samples WHERE service_id=s.id AND sampled_at>o.verified_at AND http_target=md5(s.upstream) ORDER BY sampled_at DESC LIMIT 1) m ON true
 LEFT JOIN release_checks r ON r.service_id=s.id AND r.domain=s.domain AND r.upstream=s.upstream AND r.probed_at>o.verified_at
 WHERE o.state='completed' AND o.action IN ('docker.restart','docker.start','docker.update');
-- +goose Down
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
