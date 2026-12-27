-- +goose Up
ALTER TABLE operations ALTER COLUMN message SET DEFAULT 'Plan ready for review';
ALTER TABLE pve_actions ALTER COLUMN message SET DEFAULT 'Request in progress';

-- +goose Down
ALTER TABLE operations ALTER COLUMN message SET DEFAULT 'Piano pronto per la revisione';
ALTER TABLE pve_actions ALTER COLUMN message SET DEFAULT 'Richiesta in corso';
