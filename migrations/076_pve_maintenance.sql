-- +goose Up
CREATE OR REPLACE VIEW service_maintenance AS
 SELECT s.id, s.maintenance_until, s.maintenance_page,
 coalesce(s.maintenance_until>now(),false) AS manual,
 coalesce(s.maintenance_until>now(),false) OR a.reason IS NOT NULL AS active,
 a.reason AS automatic,
 EXISTS(SELECT FROM resource_bindings b WHERE b.service_id=s.id AND b.kind='routes' AND b.created_by_service) AS managed, s.maintenance_countdown
 FROM services s LEFT JOIN LATERAL (
 SELECT reason FROM maintenance_jobs j WHERE j.service_id=s.id AND j.deadline>now() AND
 (EXISTS(SELECT FROM operations o WHERE o.id=j.job AND o.state='running')
 OR EXISTS(SELECT FROM pve_actions p WHERE 'pve-'||p.id::text=j.job AND p.state='running')
 OR EXISTS(SELECT FROM deployments d WHERE d.id::text=j.job AND d.state='running'))
 ORDER BY j.deadline DESC LIMIT 1
 ) a ON true;

-- +goose Down
CREATE OR REPLACE VIEW service_maintenance AS
 SELECT s.id, s.maintenance_until, s.maintenance_page,
 coalesce(s.maintenance_until>now(),false) AS manual,
 coalesce(s.maintenance_until>now(),false) OR a.reason IS NOT NULL AS active,
 a.reason AS automatic,
 EXISTS(SELECT FROM resource_bindings b WHERE b.service_id=s.id AND b.kind='routes' AND b.created_by_service) AS managed, s.maintenance_countdown
 FROM services s LEFT JOIN LATERAL (
 SELECT reason FROM maintenance_jobs j WHERE j.service_id=s.id AND j.deadline>now() AND
 (EXISTS(SELECT FROM operations o WHERE o.id=j.job AND o.state='running')
 OR EXISTS(SELECT FROM deployments d WHERE d.id::text=j.job AND d.state='running'))
 ORDER BY j.deadline DESC LIMIT 1
 ) a ON true;
