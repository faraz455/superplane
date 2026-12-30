#!/bin/bash

set -euo pipefail
IFS=$'\n\t'

# Local-only. Replaces superplane_dev from .local/superplane_dev.dump, then
# applies pending migrations. Also puts back the uploaded files of the
# snapshot. Use this to create a new local environment without owner setup or
# GitHub connection. It does not touch superplane_test. It does not wipe
# Docker volumes.

DUMP_PATH="${DUMP_PATH:-.local/superplane_dev.dump}"
DB_NAME="${1:-superplane_dev}"
RESTORE_DB_NAME="${DB_NAME}_restore"
BLOBS_PATH="${DUMP_PATH%.dump}.blobs.tar.gz"

if [[ "$DB_NAME" != "superplane_dev" ]]; then
  echo "db.restore only runs against superplane_dev." >&2
  exit 1
fi

if [[ ! -f "$DUMP_PATH" ]]; then
  echo "Dump file ${DUMP_PATH} is missing." >&2
  echo "Set up the UI, then run make db.snapshot." >&2
  exit 1
fi

if [[ -f "$BLOBS_PATH" ]] && ! tar -tzf "$BLOBS_PATH" >/dev/null; then
  echo "${BLOBS_PATH} is damaged. SuperPlane did not change ${DB_NAME}." >&2
  exit 1
fi

export PGPASSWORD=the-cake-is-a-lie

# Load the full dump into a second database first. A damaged dump then stops
# here and superplane_dev keeps its data.
dropdb -h db -p 5432 -U postgres --if-exists --force "$RESTORE_DB_NAME"
createdb -h db -p 5432 -U postgres "$RESTORE_DB_NAME"
if ! pg_restore --exit-on-error --no-owner --no-acl \
  -h db -p 5432 -U postgres -d "$RESTORE_DB_NAME" \
  "$DUMP_PATH"; then
  dropdb -h db -p 5432 -U postgres --if-exists --force "$RESTORE_DB_NAME"
  echo "Could not load ${DUMP_PATH}. SuperPlane did not change ${DB_NAME}." >&2
  exit 1
fi

dropdb -h db -p 5432 -U postgres --if-exists --force "$DB_NAME"
psql -h db -p 5432 -U postgres -d postgres -q -v ON_ERROR_STOP=1 \
  -c "ALTER DATABASE \"${RESTORE_DB_NAME}\" RENAME TO \"${DB_NAME}\";"

if [[ ! -f "$BLOBS_PATH" ]]; then
  echo "The snapshot has no uploaded files. The current files did not change." >&2
elif [[ "${BLOB_STORAGE_PROVIDER:-filesystem}" == "filesystem" && -n "${BLOB_STORAGE_LOCAL_PATH:-}" ]]; then
  mkdir -p "$BLOB_STORAGE_LOCAL_PATH"
  tar -xzf "$BLOBS_PATH" -C "$BLOB_STORAGE_LOCAL_PATH"
fi

./scripts/db_migrate.sh "$DB_NAME"

if [[ -n "${PUBLIC_API_PORT:-}" ]]; then
  echo "Restored ${DUMP_PATH} into ${DB_NAME} for http://localhost:${PUBLIC_API_PORT}."
else
  echo "Restored ${DUMP_PATH} into ${DB_NAME}."
fi
echo "Run make db.snapshot to refresh the local dump after migrations."
