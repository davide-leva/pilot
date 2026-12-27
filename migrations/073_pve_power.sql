-- +goose Up
ALTER TABLE pve_sources ADD COLUMN power_token_id text NOT NULL DEFAULT '',
    ADD COLUMN power_credential bytea;
CREATE TABLE pve_actions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint NOT NULL REFERENCES users(id),
    source_id text NOT NULL,
    vmid integer NOT NULL,
    snapshot timestamptz NOT NULL,
    resource text NOT NULL,
    state text NOT NULL DEFAULT 'running',
    message text NOT NULL DEFAULT 'Richiesta in corso',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(source_id,vmid,snapshot)
);
CREATE UNIQUE INDEX pve_action_running ON pve_actions(source_id,vmid) WHERE state='running';

-- +goose Down
DROP TABLE pve_actions;
ALTER TABLE pve_sources DROP COLUMN power_token_id, DROP COLUMN power_credential;
