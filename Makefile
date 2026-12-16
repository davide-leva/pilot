.PHONY: build up test
build:
	cd frontend && npm run build
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-server ./cmd/server
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-agent ./cmd/agent
up: build
	docker compose up -d --build --wait
test: build
	sh deploy/test.sh
	cd frontend && npm test
