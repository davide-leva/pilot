-- +goose Up
CREATE TABLE conversations(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 owner_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
 title text NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conversation_owner ON conversations(owner_id,updated_at DESC);
CREATE TABLE assistant_turns(
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 conversation_id uuid NOT NULL REFERENCES conversations ON DELETE CASCADE,
 question text NOT NULL, answer text NOT NULL, sources jsonb NOT NULL,
 model text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conversation_history ON assistant_turns(conversation_id,id DESC);
-- +goose Down
DROP TABLE assistant_turns,conversations;
