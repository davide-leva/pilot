-- +goose Up
CREATE TABLE operations (
 id text PRIMARY KEY,
 owner_id bigint NOT NULL REFERENCES users(id),
 host_id bigint NOT NULL REFERENCES hosts(id),
 action text NOT NULL,
 version text NOT NULL,
 baseline jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '10 minutes',
 confirmed_at timestamptz,
 job_id bigint UNIQUE,
 state text NOT NULL DEFAULT 'planned' CHECK (state IN
 ('planned','queued','running','retrying','verified','completed','cancelled','failed','expired','obsolete')),
 progress smallint NOT NULL DEFAULT 0 CHECK (progress BETWEEN 0 AND 100),
 attempt integer NOT NULL DEFAULT 0,
 verified_at timestamptz,
 message text NOT NULL DEFAULT 'Piano pronto per la revisione'
);
CREATE INDEX operations_history ON operations(owner_id,created_at DESC);
CREATE UNIQUE INDEX operations_active_host ON operations(host_id)
 WHERE state IN ('queued','running','retrying','verified');
CREATE TABLE operation_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 operation_id text NOT NULL REFERENCES operations(id),
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 actor text NOT NULL,
 state text NOT NULL,
 job_id bigint,
 attempt integer NOT NULL,
 progress smallint NOT NULL,
 message text NOT NULL
);
CREATE INDEX operation_events_history ON operation_events(operation_id,id);

-- +goose StatementBegin
CREATE FUNCTION record_operation_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO operation_events(operation_id,actor,state,job_id,attempt,progress,message)
 VALUES (NEW.id,CASE WHEN NEW.state IN ('planned','queued','cancelled') THEN
 (SELECT username FROM users WHERE id=NEW.owner_id) ELSE 'pilot-server' END,
 NEW.state,NEW.job_id,NEW.attempt,NEW.progress,NEW.message);
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER operation_audit AFTER INSERT OR UPDATE ON operations
 FOR EACH ROW EXECUTE FUNCTION record_operation_event();
-- +goose Down
DROP TABLE operation_events, operations;
DROP FUNCTION record_operation_event();
