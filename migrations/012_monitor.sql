-- +goose Up
ALTER TABLE services ADD COLUMN maintenance_until timestamptz;
CREATE TABLE monitor_config (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 revision bigint NOT NULL DEFAULT 1,
 rules jsonb NOT NULL DEFAULT '[]',
 states jsonb NOT NULL DEFAULT '{}',
 resources jsonb NOT NULL DEFAULT '{}',
 sampled_at timestamptz
);
INSERT INTO monitor_config DEFAULT VALUES;
CREATE TABLE monitor_samples (
 service_id bigint REFERENCES services(id) ON DELETE CASCADE,
 sampled_at timestamptz NOT NULL,
 status text NOT NULL,
 response_ms int,
 PRIMARY KEY(service_id,sampled_at)
);
CREATE INDEX monitor_retention ON monitor_samples(sampled_at);
CREATE TABLE monitor_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 occurred_at timestamptz NOT NULL DEFAULT now(),
 actor_id bigint REFERENCES users(id),
 rule_id text,
 resource text NOT NULL,
 message text NOT NULL,
 severity text NOT NULL,
 kind text NOT NULL,
 delivery text NOT NULL DEFAULT 'panel' CHECK(delivery IN ('panel','queued','sending','sent','failed','uncertain')),
 attempted_at timestamptz
);
CREATE INDEX monitor_outbox ON monitor_events(id) WHERE delivery='queued';
-- +goose Down
DROP TABLE monitor_events,monitor_samples,monitor_config;
ALTER TABLE services DROP COLUMN maintenance_until;
