-- +goose Up
CREATE TABLE observer_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 occurred_at timestamptz NOT NULL DEFAULT now(),
 user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
 client text NOT NULL, tool text NOT NULL, resource text NOT NULL,
 outcome text NOT NULL, conversation_id uuid, model text NOT NULL DEFAULT ''
);
CREATE INDEX observer_audit_owner ON observer_audit(user_id,occurred_at DESC);
-- +goose Down
DROP TABLE observer_audit;
