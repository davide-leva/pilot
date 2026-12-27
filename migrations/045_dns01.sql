-- +goose Up
CREATE TABLE acme_account (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 ciphertext bytea NOT NULL
);
CREATE TABLE dns01_certificates (
 endpoint text NOT NULL,
 domain text NOT NULL,
 certificate_id integer NOT NULL CHECK (certificate_id>0),
 fingerprint text NOT NULL,
 expires_at timestamptz NOT NULL,
 next_attempt timestamptz NOT NULL,
 PRIMARY KEY (endpoint,domain),
 UNIQUE(endpoint,certificate_id)
);
-- +goose Down
DROP TABLE dns01_certificates, acme_account;
