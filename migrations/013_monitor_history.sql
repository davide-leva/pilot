-- +goose Up
-- Compact availability separately from the last probe. Each service needs
-- at most 48 rows/day regardless of sampling frequency.
CREATE TABLE monitor_history (
 service_id bigint REFERENCES services(id) ON DELETE CASCADE,
 bucket timestamptz NOT NULL,
 first_seen timestamptz NOT NULL,
 last_seen timestamptz NOT NULL,
 observed integer NOT NULL,
 healthy integer NOT NULL,
 PRIMARY KEY(service_id,bucket)
);
INSERT INTO monitor_history
 SELECT service_id,date_bin(interval '30 minutes',sampled_at,timestamptz '2000-01-01 UTC'),
 min(sampled_at),max(sampled_at),count(*),count(*) FILTER(WHERE status='up')
 FROM monitor_samples WHERE status IN ('up','down','error') GROUP BY 1,2;
-- +goose Down
DROP TABLE monitor_history;
