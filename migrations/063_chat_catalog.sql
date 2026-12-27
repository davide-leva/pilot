-- +goose Up
CREATE OR REPLACE VIEW assistant_review_status AS
 SELECT r.id,r.owner_id,r.client,r.scope,r.resource,r.preview,r.created_at,
 coalesce(m.expires_at,p.expires_at,d.created_at+interval '5 minutes') expires_at,d.job_id,
 CASE WHEN m.status='pending' AND m.expires_at<=now() OR p.status='pending' AND p.expires_at<=now() OR d.state='planned' AND d.created_at+interval '5 minutes'<=now() THEN 'expired'
 WHEN m.status='pending' OR p.status='pending' THEN 'planned' ELSE coalesce(m.status,p.status,d.state) END state
 FROM assistant_reviews r LEFT JOIN provider_plans p ON p.id=r.id AND r.scope!='deploy:plan'
 LEFT JOIN resource_plans m ON m.id=r.id AND r.scope IN ('dns:plan','proxy:plan')
 LEFT JOIN deployments d ON d.id=CASE WHEN r.scope='deploy:plan' THEN r.id::uuid END;
-- +goose Down
CREATE OR REPLACE VIEW assistant_review_status AS
 SELECT r.id,r.owner_id,r.client,r.scope,r.resource,r.preview,r.created_at,
 coalesce(m.expires_at,p.expires_at,d.created_at+interval '5 minutes') expires_at,d.job_id,
 CASE WHEN m.status='pending' AND m.expires_at<=now() OR p.status='pending' AND p.expires_at<=now() OR d.state='planned' AND d.created_at+interval '5 minutes'<=now() THEN 'expired'
 WHEN m.status='pending' OR p.status='pending' THEN 'planned' ELSE coalesce(m.status,p.status,d.state) END state
 FROM assistant_reviews r LEFT JOIN provider_plans p ON p.id=r.id AND r.scope!='deploy:plan'
 LEFT JOIN resource_plans m ON m.id=r.id AND r.scope='dns:plan'
 LEFT JOIN deployments d ON d.id=CASE WHEN r.scope='deploy:plan' THEN r.id::uuid END;
