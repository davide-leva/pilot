-- +goose Up
ALTER TABLE monitor_samples ADD COLUMN http_code integer;
CREATE TABLE recovery_rules (
 id text PRIMARY KEY, actor_id bigint NOT NULL REFERENCES users,
 service_id bigint NOT NULL, host_id bigint NOT NULL, container text NOT NULL,
 target text NOT NULL, failures integer NOT NULL CHECK(failures BETWEEN 3 AND 10),
 cooldown integer NOT NULL CHECK(cooldown BETWEEN 15 AND 1440),
 channel text NOT NULL DEFAULT 'Pannello' CHECK(channel IN ('Pannello','Telegram','Gotify','Webhook')),
 enabled boolean NOT NULL DEFAULT true, authorized_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 paused_at timestamptz, CHECK(enabled=(paused_at IS NULL))
);
CREATE UNIQUE INDEX recovery_enabled ON recovery_rules(host_id,container) WHERE enabled;
CREATE UNIQUE INDEX recovery_service ON recovery_rules(service_id) WHERE enabled;
CREATE TABLE recovery_runs (
 operation_id text PRIMARY KEY REFERENCES operations,
 rule_id text NOT NULL REFERENCES recovery_rules, created_at timestamptz NOT NULL DEFAULT now(),
 evidence jsonb NOT NULL, result text CHECK(result IN ('recovered','unverified','failed','cancelled')),
 finished_at timestamptz, CHECK ((finished_at IS NULL)=(result IS NULL))
);
CREATE INDEX recovery_recent ON recovery_runs(rule_id,created_at DESC);
CREATE VIEW recovery_signals AS
 SELECT r.*,s.name,s.upstream,t.container_state,
 coalesce(t.host_id=r.host_id AND t.resolved_id=r.container AND s.docker_container_id=r.container AND
 md5(s.upstream)=r.target AND t.container_state='running' AND d.local_id='local'
 AND NOT coalesce(s.maintenance_until>now(),false),false) eligible,
 coalesce(samples.n=r.failures AND samples.bad AND samples.latest BETWEEN now()-interval '12 seconds' AND now()
 AND samples.oldest>=r.authorized_at AND samples.max_gap<=interval '12 seconds',false) triggered,
 samples.evidence
 FROM recovery_rules r LEFT JOIN services s ON s.id=r.service_id
 LEFT JOIN service_targets t ON t.id=r.service_id LEFT JOIN docker_environments d ON d.id=s.docker_env_id
 LEFT JOIN LATERAL (
 SELECT count(*) n,max(sampled_at) latest,min(sampled_at) oldest,max(gap) max_gap,
 bool_and(coalesce(http_target=r.target AND (status='down' OR status='error' AND http_code>=500),false)) bad,
 jsonb_agg(jsonb_build_object('time',sampled_at,'status',status,'code',http_code,'ms',response_ms) ORDER BY sampled_at) evidence
 FROM (SELECT m.*,lag(sampled_at) OVER (ORDER BY sampled_at DESC)-sampled_at gap FROM
 (SELECT sampled_at,status,http_target,http_code,response_ms FROM monitor_samples WHERE service_id=r.service_id ORDER BY sampled_at DESC LIMIT r.failures) m) recent
 ) samples ON true WHERE r.enabled;
-- +goose Down
DROP VIEW recovery_signals;
DROP TABLE recovery_runs,recovery_rules;
ALTER TABLE monitor_samples DROP COLUMN http_code;
