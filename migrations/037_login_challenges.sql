-- +goose Up
CREATE TABLE login_challenges (
  digest bytea PRIMARY KEY,
  user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL DEFAULT now() + interval '5 minutes',
  attempts integer NOT NULL DEFAULT 5
);
CREATE INDEX login_challenges_expiry ON login_challenges(expires_at);
-- +goose Down
DROP TABLE login_challenges;
