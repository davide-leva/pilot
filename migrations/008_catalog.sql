-- +goose Up
CREATE TABLE services (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 name text NOT NULL,
 domain text NOT NULL UNIQUE,
 upstream text NOT NULL,
 tls boolean NOT NULL,
 websocket boolean NOT NULL,
 docker_env_id bigint REFERENCES docker_environments(id),
 docker_container_id text,
 docker_name text,
 project text,
 compose_service text,
 CHECK ((docker_env_id IS NULL) = (docker_container_id IS NULL)),
 created_at timestamptz NOT NULL DEFAULT now()
);

-- An exact ID takes precedence. After recreation only the same named
-- Compose instance in the same project and environment can take its place.
CREATE VIEW service_targets AS SELECT s.*,d.host_id, item.c->>'id' AS resolved_id,
 CASE WHEN d.available AND d.collected_at>now()-interval '30 seconds' AND a.last_seen>now()-interval '30 seconds'
 THEN item.c->>'state' END AS container_state
 FROM services s LEFT JOIN docker_environments d ON d.id=s.docker_env_id
 LEFT JOIN agents a ON a.host_id=d.host_id
 LEFT JOIN LATERAL (SELECT c FROM jsonb_array_elements(d.containers) c
 WHERE c->>'id'=s.docker_container_id OR (s.project<>'' AND s.compose_service<>''
 AND c->'labels'->>'com.docker.compose.project'=s.project
 AND c->'labels'->>'com.docker.compose.service'=s.compose_service AND c->'names'->>0=s.docker_name)
 ORDER BY (c->>'id'=s.docker_container_id) DESC LIMIT 1) item ON true;

CREATE TABLE providers (
 kind text PRIMARY KEY CHECK(kind IN ('cloudflare','npm')),
 endpoint text NOT NULL,
 zone text NOT NULL,
 secret_id text NOT NULL REFERENCES secrets(id),
 revision text NOT NULL,
 checked_at timestamptz,
 healthy boolean NOT NULL DEFAULT false,
 snapshot jsonb
);
CREATE TABLE resource_bindings (
 provider text REFERENCES providers(kind) ON DELETE CASCADE,
 kind text NOT NULL,
 resource text NOT NULL,
 service_id bigint REFERENCES services(id) ON DELETE CASCADE,
 desired jsonb NOT NULL,
 PRIMARY KEY(provider,kind,resource)
);
CREATE TABLE catalog_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 actor_id bigint NOT NULL REFERENCES users(id),
 message text NOT NULL,
 occurred_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
DROP VIEW service_targets;
DROP TABLE resource_bindings,providers,services,catalog_events;
