.PHONY: build up test
build:
	cd frontend && npm run build
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-server ./cmd/server
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-agent ./cmd/agent
up: build
	@if [ ! -e .env ]; then (umask 077; set -C; password=$$(openssl rand -hex 32) && printf "POSTGRES_PASSWORD=%s\n" "$$password" > .env); fi
	@files=$$(docker compose config --environment | sed -n 's/^COMPOSE_FILE=//p'); \
	COMPOSE_FILE="$${files:-compose.yaml}:deploy/compose.local.yaml" docker compose up -d --build --wait
test: build
	sh deploy/test.sh
	cd frontend && npm test

.PHONY: setup-code
setup-code:
	@docker exec pilot /pilot-server setup-code
