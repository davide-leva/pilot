-- +goose Up
CREATE TABLE agent_registration_token (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  digest bytea NOT NULL,
  ciphertext bytea NOT NULL
);

-- +goose Down
DROP TABLE agent_registration_token;
