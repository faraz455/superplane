#!/bin/bash

set -euo pipefail
IFS=$'\n\t'

# Local-only. Saves superplane_dev and the uploaded files so that a later
# restore can skip owner setup and GitHub connection. Do not commit the
# snapshots.
#
# The last snapshot is .local/superplane_dev.dump and
# .local/superplane_dev.blobs.tar.gz. The last seven snapshots stay in
# .local/snapshots with their time.

DUMP_PATH="${DUMP_PATH:-.local/superplane_dev.dump}"
DB_NAME="${1:-superplane_dev}"
SNAPSHOTS_TO_KEEP=7

if [[ "$DB_NAME" != "superplane_dev" ]]; then
  echo "db.snapshot only runs against superplane_dev." >&2
  exit 1
fi

export PGPASSWORD=the-cake-is-a-lie

history_dir="$(dirname "$DUMP_PATH")/snapshots"
name="$(basename "$DUMP_PATH" .dump)"
snapshot="${history_dir}/${name}-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -p "$history_dir"
trap 'rm -f "$snapshot".*.partial "${DUMP_PATH%.dump}".*.partial' EXIT

# Replace a file only with a complete one, so that a failure keeps the old file.
publish() {
  cp "$1" "$2.partial"
  mv "$2.partial" "$2"
}

pg_dump -Fc --no-owner --no-acl \
  -h db -p 5432 -U postgres -d "$DB_NAME" \
  -f "${snapshot}.dump.partial"

# Save the files after the rows, so that each file of a saved row is included.
blobs=no
if [[ "${BLOB_STORAGE_PROVIDER:-filesystem}" == "filesystem" && -d "${BLOB_STORAGE_LOCAL_PATH:-}" ]]; then
  # Status 1 means that a file changed during the read. Other files are complete.
  tar -czf "${snapshot}.blobs.tar.gz.partial" -C "$BLOB_STORAGE_LOCAL_PATH" . || [[ $? -eq 1 ]]
  blobs=yes
fi

if [[ "$blobs" == "yes" ]]; then
  mv "${snapshot}.blobs.tar.gz.partial" "${snapshot}.blobs.tar.gz"
  publish "${snapshot}.blobs.tar.gz" "${DUMP_PATH%.dump}.blobs.tar.gz"
else
  rm -f "${DUMP_PATH%.dump}.blobs.tar.gz"
  echo "The uploaded files are not on a local disk. The snapshot does not include them." >&2
fi
mv "${snapshot}.dump.partial" "${snapshot}.dump"
publish "${snapshot}.dump" "$DUMP_PATH"

for old in $(ls -1 "$history_dir" | grep "^${name}-.*\.dump$" | sort -r | tail -n "+$((SNAPSHOTS_TO_KEEP + 1))"); do
  rm -f "${history_dir}/${old}" "${history_dir}/${old%.dump}.blobs.tar.gz"
done

if [[ -n "${PUBLIC_API_PORT:-}" ]]; then
  echo "Wrote ${DUMP_PATH} from the database for http://localhost:${PUBLIC_API_PORT}."
else
  echo "Wrote ${DUMP_PATH}."
fi
echo "Kept a copy in ${snapshot}.dump."
