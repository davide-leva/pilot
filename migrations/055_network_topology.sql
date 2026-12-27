-- +goose Up
ALTER TABLE pilot_setup ADD COLUMN network_topology jsonb NOT NULL DEFAULT '{"revision":0,"devices":[],"links":[],"positions":{}}';

-- +goose Down
ALTER TABLE pilot_setup DROP COLUMN network_topology;
