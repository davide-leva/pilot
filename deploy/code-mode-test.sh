#!/bin/sh
# Live OpenAI usage. The instance must already be configured and the DB running.
set -eu
dir=$(mktemp -d)
trap 'rm -f "$dir/test"; rmdir "$dir"' EXIT
CGO_ENABLED=0 GOOS=linux go test -c -o "$dir/test" ./internal/server
docker compose run --rm --no-deps -T -v "$dir/test:/pilot-ab:ro" \
  -e PILOT_LIVE_AB=1 -e PILOT_TEST_DATABASE_URL=dbname=pilot \
  -e PILOT_AB_REVERSE="${PILOT_AB_REVERSE:-0}" \
  --entrypoint /pilot-ab server -test.v -test.run '^TestCodeModeLive$'
