-- +goose Up
ALTER TABLE project_settings ADD COLUMN variable_values jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(variable_values)='object');

-- +goose Down
ALTER TABLE project_settings DROP COLUMN variable_values;
