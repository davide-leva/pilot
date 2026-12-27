-- +goose Up
-- Older policy hashes cannot be reversed. Preserve the owning project when
-- its policy changes so that unlinking also removes superseded bindings.
ALTER TABLE project_settings ADD COLUMN project text;
-- +goose Down
ALTER TABLE project_settings DROP COLUMN project;
