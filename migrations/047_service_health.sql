-- +goose Up
ALTER TABLE services ADD COLUMN health_config jsonb NOT NULL DEFAULT '{"path":"/","codes":"200-399","interval":15,"public_interval":30,"timeout":3,"failures":3}',
 ADD COLUMN health_revision uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE monitor_samples ADD COLUMN health jsonb, ADD COLUMN health_revision uuid;

-- Keep the direct upstream evidence used by recovery separate from the
-- user-facing aggregate. Both screens consume this same fresh observation.
CREATE VIEW service_health AS
 SELECT s.id,s.health_config,s.health_revision,
 CASE WHEN sm.active THEN '{"code":"maintenance"}'::jsonb
 WHEN m.sampled_at>now()-interval '16 seconds' AND m.status<>'maintenance'
 THEN coalesce(m.health,jsonb_build_object('code',m.status,'response_ms',m.response_ms)) || jsonb_build_object('sampled_at',m.sampled_at)
 ELSE '{"code":"unknown"}'::jsonb END AS status
 FROM services s JOIN service_maintenance sm USING(id)
 LEFT JOIN LATERAL (SELECT status,response_ms,sampled_at,health FROM monitor_samples
 WHERE service_id=s.id AND sampled_at>now()-interval '16 seconds' AND health_revision=s.health_revision ORDER BY sampled_at DESC LIMIT 1) m ON true;
-- +goose Down
DROP VIEW service_health;
ALTER TABLE monitor_samples DROP COLUMN health, DROP COLUMN health_revision;
ALTER TABLE services DROP COLUMN health_config, DROP COLUMN health_revision;
