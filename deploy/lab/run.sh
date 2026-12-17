#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ ! -f .env ]; then
  (umask 077
   for key in LAB_DB LAB_ADMIN LAB_NPM LAB_LOOKALYKE; do
     echo "$key=$(openssl rand -hex 18)"
   done > .env)
fi
for key in LAB_GITEA LAB_HOOK; do
  grep -q "^${key}=" .env || echo "$key=$(openssl rand -hex 24)" >> .env
done
base_compose() {
  docker compose --env-file .env -p pilot-lab -f compose.yaml "$@"
}
openai=false
if base_compose config --environment | grep -qx 'PILOT_AI_PROVIDER=openai' &&
   ! base_compose config --environment | grep -qx 'PILOT_AI_ENABLED=0'; then
  openai=true
fi
compose() {
  if "$openai"; then
    base_compose -f compose.openai.yaml "$@"
  else
    base_compose "$@"
  fi
}
if [ "${1:-}" = stop ]; then
  rm -f .inventory/feed/live
  base_compose -f compose.openai.yaml down
  exit
fi
# Keep the UI private until both inventories have been verified, also on restart.
mkdir -p -m 700 .inventory
mkdir -p -m 711 .inventory/feed
compose build server cloudflare runner agent console-agent
compose stop gateway
if ! "$openai"; then
  base_compose -f compose.openai.yaml rm -s -f openai-relay
fi
compose up -d --wait --no-build gitea registry runtime
if ! compose exec -T gitea gitea admin user list | grep -qw pilotlab; then
  sed -n 's/^LAB_GITEA=//p' .env | compose exec -T gitea sh -ec '
    read -r password
    gitea admin user create --username pilotlab --email pilotlab@pilot.test --password "$password" --must-change-password=false --admin'
fi
if ! grep -q '^LAB_READER=' .env; then
  token=$(compose exec -T gitea gitea admin user generate-access-token --username pilotlab --token-name pilot-reader-b12 --scopes public-only,read:repository --raw)
  test -n "$token"
  printf 'LAB_READER=%s\n' "$token" >> .env
fi
compose up -d --wait --no-build server npm cloudflare studio
# NPM stream upstreams cache the address resolved when nginx starts.
compose exec -T npm nginx -s reload
compose up -d --force-recreate --no-deps agent console-agent
nohup python3 listeners.py </dev/null >.inventory/log 2>&1 &
# Generate a separate self-signed pair for each fixture.
for domain in studio.pilot.test gitea.pilot.test release.pilot.test; do
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj /CN="$domain" \
    -addext subjectAltName=DNS:"$domain" -keyout /dev/stdout -out /dev/stdout 2>/dev/null
done |
  compose run -T --rm --no-deps setup
sh ci.sh
compose up -d --wait --no-deps gateway
echo 'Pilot pronto · http://127.0.0.1:8190/#/providers · admin · LAB_ADMIN in deploy/lab/.env'
