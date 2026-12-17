-- +goose Up
CREATE TABLE assistant_reviews(
 id text PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users, client text NOT NULL,
 conversation_id uuid, grant_id text NOT NULL, scope text NOT NULL, resource text NOT NULL,
 preview jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE VIEW assistant_review_status AS
 SELECT r.id,r.owner_id,r.client,r.scope,r.resource,r.preview,r.created_at,
 coalesce(p.expires_at,d.created_at+interval '5 minutes') expires_at,d.job_id,
 CASE WHEN p.status='pending' AND p.expires_at<=now() OR d.state='planned' AND d.created_at+interval '5 minutes'<=now() THEN 'expired'
 WHEN p.status='pending' THEN 'planned' ELSE coalesce(p.status,d.state) END state
 FROM assistant_reviews r LEFT JOIN provider_plans p ON p.id=r.id AND r.scope!='deploy:plan'
 LEFT JOIN deployments d ON d.id=CASE WHEN r.scope='deploy:plan' THEN r.id::uuid END;
-- +goose Down
DROP VIEW assistant_review_status;
DROP TABLE assistant_reviews;
