-- +goose Up
CREATE TABLE assistant_usage (
 month date PRIMARY KEY,
 microcents bigint NOT NULL CHECK(microcents>=0)
);
-- +goose Down
DROP TABLE assistant_usage;
