-- +goose Up
-- Tokens previously bound to a separate TLS identity require re-entry.
UPDATE pve_sources SET failure='Verifica il certificato dell’indirizzo HTTPS e aggiorna il token PVE'
WHERE tls_name <> '';
ALTER TABLE pve_sources DROP COLUMN tls_name;

-- +goose Down
ALTER TABLE pve_sources ADD COLUMN tls_name text NOT NULL DEFAULT '';
