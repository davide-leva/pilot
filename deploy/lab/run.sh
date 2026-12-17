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
# Keep the UI private until both inventories have been verified, also on restart.
compose build server cloudflare
compose stop gateway
compose up -d --wait --no-build server npm cloudflare
# Only the disposable setup container receives this ephemeral self-signed pair.
openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj /CN=studio.pilot.test \
  -addext subjectAltName=DNS:studio.pilot.test -keyout /dev/stdout -out /dev/stdout 2>/dev/null |
  compose run -T --rm --no-deps setup
compose up -d --wait --no-deps gateway
echo 'Pilot pronto · http://127.0.0.1:8190/#/providers · admin · LAB_ADMIN in deploy/lab/.env'
