#!/usr/bin/env bash
#
# Hot-reload stack for local development (run via `make dev.server`).
# With the argument `stop`, stop the stack (run via `make dev.server.stop`).
# Install JS deps with `make dev.setup` first so Vite can start quickly.
#
set -euo pipefail

# Best-effort: allow re-running `make dev.server` without recreating the container.
# Multiple `air` processes (e.g. after interrupted `make dev.server.fg`) race on the same
# ./tmp/superplane binary and (historically) shared module cache — `go build` then fails with
# "failed to build, error: exit status 1" while Vite may already show "ready". Force-stop prior
# watchers a few times (pgrep is unreliable here because old `air` PIDs can linger as zombies).
stop_watchers() {
  local i
  for i in 1 2 3; do
    pkill -9 -x air 2>/dev/null || true
    # Stop the restart loops before the processes that they start again.
    pkill -9 -f 'scripts/keep-running ' 2>/dev/null || true
    pkill -9 -f 'tmp/superplane$' 2>/dev/null || true
    pkill -9 -f 'node_modules/.bin/vite' 2>/dev/null || true
    sleep 1
  done
}
stop_watchers

# scripts/dev-container.sh starts this script again when the container restarts
# and the marker exists. Ctrl-C means that the stack must stay stopped.
marker=/var/tmp/superplane-dev-server
if [ "${1:-}" = stop ]; then
  rm -f "$marker"
  exit 0
fi
touch "$marker"
trap 'rm -f "$marker"; stop_watchers; exit 130' INT

air &

cd web_src
../scripts/keep-running npm run dev &
cd ..

wait -n
exit $?
