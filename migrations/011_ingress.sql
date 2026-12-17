-- +goose Up
CREATE TABLE lab_pushes(repo_id bigint NOT NULL, sha text NOT NULL, received_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(repo_id,sha));
ALTER TABLE provider_plans DROP CONSTRAINT provider_plans_kind_check,
 ADD CHECK(kind IN ('routes','records','locations','redirects','streams'));

-- +goose Down
DROP TABLE lab_pushes;
DELETE FROM provider_plans WHERE kind NOT IN ('routes','records');
ALTER TABLE provider_plans DROP CONSTRAINT provider_plans_kind_check,
 ADD CHECK(kind IN ('routes','records'));
