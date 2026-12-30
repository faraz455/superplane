#!/usr/bin/env bash
#
# Ask a person before a Make target deletes local data.
#
# Usage: scripts/confirm_data_loss.sh <what is deleted>
#
set -euo pipefail

if [ -n "${CI:-}" ] || [ "${CONFIRM_DATA_LOSS:-}" = yes ]; then
  exit 0
fi

echo "This deletes $1." >&2
echo "Run make db.snapshot first if you want to keep the database and the uploaded files." >&2

if [ ! -t 0 ]; then
  echo "Set CONFIRM_DATA_LOSS=yes to continue without a terminal." >&2
  exit 1
fi

read -r -p "Type \"delete\" to continue: " answer
if [ "$answer" != delete ]; then
  echo "Nothing was deleted." >&2
  exit 1
fi
