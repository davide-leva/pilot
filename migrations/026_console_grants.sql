-- +goose Up
CREATE TABLE assistant_console_events(
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 delegation uuid NOT NULL, owner_id bigint NOT NULL, conversation_id uuid NOT NULL,
 client text NOT NULL, model text NOT NULL, host_id bigint NOT NULL,
 account text NOT NULL DEFAULT 'pilot-ai', purpose text NOT NULL DEFAULT 'service-recovery',
 expires_at timestamptz NOT NULL, event text NOT NULL
);
-- +goose Down
DROP TABLE assistant_console_events;
