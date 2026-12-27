-- +goose Up
-- Move existing sealed tokens without changing their source-bound encryption.
ALTER TABLE pve_sources ADD COLUMN secret_id text;
UPDATE pve_sources SET secret_id='pve-'||id;
INSERT INTO secrets(id,ref,ciphertext)
SELECT secret_id, CASE WHEN row_number() OVER (ORDER BY id)=1
 AND NOT EXISTS(SELECT FROM secrets WHERE ref='secret://pilot/pve')
 THEN 'secret://pilot/pve' ELSE 'secret://pilot/pve-'||id END, credential
FROM pve_sources;
INSERT INTO secret_events(secret_id,ref,actor_id,action,version)
SELECT s.id,s.ref,u.id,'create',s.version FROM pve_sources p
JOIN secrets s ON s.id=p.secret_id JOIN users u ON u.username='admin';
ALTER TABLE pve_sources ALTER COLUMN secret_id SET NOT NULL,
    ADD UNIQUE(secret_id), ADD FOREIGN KEY(secret_id) REFERENCES secrets(id), DROP COLUMN credential;

-- +goose Down
ALTER TABLE pve_sources ADD COLUMN credential bytea;
UPDATE pve_sources p SET credential=s.ciphertext FROM secrets s WHERE s.id=p.secret_id;
ALTER TABLE pve_sources ALTER COLUMN credential SET NOT NULL,
    DROP CONSTRAINT pve_sources_secret_id_fkey;
DELETE FROM secrets WHERE id IN (SELECT secret_id FROM pve_sources);
ALTER TABLE pve_sources DROP COLUMN secret_id;
