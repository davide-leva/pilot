.PHONY: build up test
build:
	cd frontend && npm run build
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-server ./cmd/server
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-agent ./cmd/agent
up: build
	@if [ ! -e .env ]; then (umask 077; set -C; password=$$(openssl rand -hex 32) && printf "POSTGRES_PASSWORD=%s\n" "$$password" > .env); fi
	docker compose up -d --build --wait
test: build
	sh deploy/test.sh
	cd frontend && npm test

.PHONY: setup-code
setup-code:
	@docker compose exec -T server /pilot-server setup-code
