-- +goose Up
CREATE TABLE assistant_outcomes(
 conversation_id uuid NOT NULL REFERENCES conversations ON DELETE CASCADE,
 plan_id text NOT NULL,
 action text NOT NULL, state text NOT NULL,
 observed_at timestamptz NOT NULL DEFAULT now(),
 checks jsonb NOT NULL,
 PRIMARY KEY(conversation_id,plan_id)
);
CREATE INDEX assistant_outcomes_recent ON assistant_outcomes(conversation_id,observed_at DESC);
CREATE INDEX assistant_chat_jobs ON operations(conversation_id,id) WHERE proposed_by='chat';
-- +goose Down
DROP INDEX assistant_chat_jobs;
DROP TABLE assistant_outcomes;
