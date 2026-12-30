#!/usr/bin/env bash
#
# Main process of the development app container.
#
# A new container only waits, so `make dev.up` does not run installs or the
# API/UI stack. `make dev.server` leaves a marker in the container. When Docker
# or the computer restarts, the same container starts again with that marker,
# and the stack comes back without a command. A recreated container has no
# marker.
#
set -euo pipefail

if [ -f /var/tmp/superplane-dev-server ]; then
  bash "$(dirname "$0")/../docker-entrypoint.dev.sh" &
fi

exec sleep infinity
