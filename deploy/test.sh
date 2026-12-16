#!/bin/sh
set -eu
password=$(openssl rand -hex 24)
id=$(docker run --rm -d -e POSTGRES_PASSWORD="$password" -p 127.0.0.1::5432 postgres:17.7-alpine)
trap 'docker stop "$id" >/dev/null' EXIT
port=$(docker port "$id" 5432/tcp)
for i in $(seq 1 30); do
  if docker exec "$id" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
PILOT_TEST_DATABASE_URL="postgres://postgres:$password@$port/postgres?sslmode=disable" go test -count=1 ./...
