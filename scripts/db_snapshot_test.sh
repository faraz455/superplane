#!/usr/bin/env bash
# Check that snapshots and restores never replace good data with bad data.
# Uses fake Postgres tools, so it does not need a database.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture/bin" "$fixture/repo/scripts" "$fixture/blobs"
cd "$fixture/repo"
cp "$repo_root/scripts/db_snapshot.sh" "$repo_root/scripts/db_restore.sh" scripts/

cat >"$fixture/bin/pg_dump" <<'FAKE'
#!/usr/bin/env bash
while [ "$1" != -f ]; do shift; done
echo "${DUMP_CONTENT:-rows}" > "$2"
exit "${DUMP_STATUS:-0}"
FAKE
cat >"$fixture/bin/fake" <<'FAKE'
#!/usr/bin/env bash
echo "$(basename "$0") $*" >> "$CALLS"
[ "$(basename "$0")" != pg_restore ] || exit "${RESTORE_STATUS:-0}"
FAKE
chmod +x "$fixture/bin/"*
for tool in dropdb createdb pg_restore psql; do cp "$fixture/bin/fake" "$fixture/bin/$tool"; done
cp "$fixture/bin/fake" scripts/db_migrate.sh
export PATH="$fixture/bin:$PATH" CALLS="$fixture/calls" BLOB_STORAGE_LOCAL_PATH="$fixture/blobs"
unset DUMP_PATH BLOB_STORAGE_PROVIDER PUBLIC_API_PORT

fail() {
  echo "FAIL $1" >&2
  exit 1
}

echo picture > "$fixture/blobs/file"
DUMP_CONTENT=good bash scripts/db_snapshot.sh superplane_dev >/dev/null
[ "$(cat .local/superplane_dev.dump)" = good ] || fail 'the snapshot has no rows'
[ "$(tar -xzOf .local/superplane_dev.blobs.tar.gz ./file)" = picture ] || fail 'the snapshot has no uploaded files'
echo 'PASS a snapshot saves rows and uploaded files'

if DUMP_CONTENT=partial DUMP_STATUS=1 bash scripts/db_snapshot.sh superplane_dev >/dev/null 2>&1; then
  fail 'a failed dump reported success'
fi
[ "$(cat .local/superplane_dev.dump)" = good ] || fail 'a failed dump replaced the last snapshot'
[ -z "$(find .local -name '*.partial')" ] || fail 'a failed dump left a partial file'
echo 'PASS a failed snapshot keeps the last one'

for day in 1 2 3 4 5 6 7 8 9; do
  touch ".local/snapshots/superplane_dev-2020010${day}T000000Z."{dump,blobs.tar.gz}
done
bash scripts/db_snapshot.sh superplane_dev >/dev/null
[ "$(ls .local/snapshots/*.dump | wc -l)" -eq 7 ] || fail 'did not keep seven dumps'
[ "$(ls .local/snapshots/*.blobs.tar.gz | wc -l)" -eq 7 ] || fail 'did not keep seven file archives'
[ ! -e .local/snapshots/superplane_dev-20200101T000000Z.dump ] || fail 'removed a newer snapshot first'
echo 'PASS only the last seven snapshots stay'

: > "$CALLS"
if RESTORE_STATUS=1 bash scripts/db_restore.sh superplane_dev >/dev/null 2>&1; then
  fail 'a failed restore reported success'
fi
! grep -Eq '^dropdb .* superplane_dev$|RENAME' "$CALLS" || fail 'a damaged dump dropped superplane_dev'
echo 'PASS a damaged dump keeps the database'

: > "$CALLS"
echo damaged > .local/superplane_dev.blobs.tar.gz
if bash scripts/db_restore.sh superplane_dev >/dev/null 2>&1; then
  fail 'a damaged file archive reported success'
fi
[ ! -s "$CALLS" ] || fail 'a damaged file archive changed the database'
echo 'PASS a damaged file archive keeps the database'

: > "$CALLS"
bash scripts/db_snapshot.sh superplane_dev >/dev/null
rm "$fixture/blobs/file"
bash scripts/db_restore.sh superplane_dev >/dev/null
grep -q '^psql .*RENAME TO "superplane_dev"' "$CALLS" || fail 'the restore did not replace superplane_dev'
[ "$(cat "$fixture/blobs/file")" = picture ] || fail 'the restore did not put back the uploaded files'
echo 'PASS a restore puts back rows and uploaded files'

if CI= CONFIRM_DATA_LOSS= bash "$repo_root/scripts/confirm_data_loss.sh" "test data" </dev/null 2>/dev/null; then
  fail 'data loss was allowed without an answer'
fi
CI= CONFIRM_DATA_LOSS=yes bash "$repo_root/scripts/confirm_data_loss.sh" "test data"
echo 'PASS data loss needs a confirmation'
