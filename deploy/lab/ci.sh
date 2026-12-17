#!/bin/sh
set -eu
cd "$(dirname "$0")"
compose() { docker compose --env-file .env -p pilot-lab -f compose.yaml "$@"; }
if ! compose run --rm -T --no-deps --entrypoint sh runner -c 'test -s .runner'; then
  compose run --rm -T --no-deps --entrypoint node setup /actions.mjs register |
    compose run --rm -T --no-deps --entrypoint sh runner -ec '
      read -r token
      act_runner register --no-interactive --instance http://gitea:3000 --name studio-lab --labels studio-lab:host --token "$token" >/dev/null 2>&1'
fi
compose up -d --no-deps runner
compose run --rm -T --no-deps --entrypoint node setup /actions.mjs
