#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ ! -f .env ]; then
  (umask 077
   for key in LAB_DB LAB_ADMIN LAB_NPM LAB_LOOKALYKE; do
     echo "$key=$(openssl rand -hex 18)"
   done > .env)
fi
compose() {
  docker compose --env-file .env -p pilot-lab -f compose.yaml "$@"
}
if [ "${1:-}" = stop ]; then
  compose down
  exit
fi
compose up -d --wait --build
compose run --rm --no-deps setup
