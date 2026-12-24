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

.PHONY: lab lab-stop
lab:
	cd frontend && VITE_PILOT_LAB=1 PILOT_API=http://server:8090 npm run build -- --outDir dist-lab
	CGO_ENABLED=0 GOOS=linux go build -tags pilotlab -o deploy/lab/pilot-server ./cmd/server
	CGO_ENABLED=0 GOOS=linux go build -o deploy/pilot-agent ./cmd/agent
	sh deploy/lab/run.sh
lab-stop:
	sh deploy/lab/run.sh stop

.PHONY: setup-code
setup-code:
	@docker compose exec -T server /pilot-server setup-code
