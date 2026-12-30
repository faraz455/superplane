#!/usr/bin/env bash
# Check the order and the safety rules of `make update` in throwaway clones.
# Uses fake make and docker commands, so it does not change the real stack.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
mkdir "$fixture/bin"
export CALLS="$fixture/calls" OUTPUT="$fixture/output"

cat >"$fixture/bin/make" <<'FAKE'
#!/usr/bin/env bash
echo "$*:$(cat version)" >> "$CALLS"
[ "$*" != "${FAIL_AT:-none}" ]
FAKE
cat >"$fixture/bin/docker" <<'FAKE'
#!/usr/bin/env bash
[ -z "${RUNNERS:-}" ] || printf '%s\n' "$RUNNERS"
FAKE
chmod +x "$fixture/bin/"*
export PATH="$fixture/bin:$PATH"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=Test GIT_AUTHOR_EMAIL=test@example.com GIT_COMMITTER_NAME=Test GIT_COMMITTER_EMAIL=test@example.com
unset UPDATE_REMOTE UPDATE_BRANCH

fail() {
  cat "$OUTPUT" >&2
  echo "FAIL $1" >&2
  exit 1
}

commit() {
  git -C "$1" add -A
  git -C "$1" commit -qm "$2"
}

# Create an upstream repository with a new version and a local clone without it.
new_case() {
  cd "$fixture"
  rm -rf "$fixture/upstream" "$fixture/local"
  : > "$CALLS"
  git init -q -b main "$fixture/upstream"
  mkdir -p "$fixture/upstream/db/migrations"
  echo old > "$fixture/upstream/version"
  touch "$fixture/upstream/db/migrations/20260102000000_first.up.sql"
  echo old > "$fixture/upstream/db/structure.sql"
  commit "$fixture/upstream" old
  git clone -q -o upstream "$fixture/upstream" "$fixture/local"
  echo local > "$fixture/local/local-change"
  commit "$fixture/local" 'local change'
  echo new > "$fixture/upstream/version"
  echo new > "$fixture/upstream/db/structure.sql"
  commit "$fixture/upstream" new
  cd "$fixture/local"
}

update() {
  bash "$repo_root/scripts/update_dev.sh" >"$OUTPUT" 2>&1
}

expect_calls() {
  local expected
  expected="$(printf '%s\n' "$@")"
  [ "$(cat "$CALLS")" = "$expected" ] || { cat "$CALLS" >&2; fail "unexpected steps"; }
}

expect_nothing_changed() {
  [ "$(cat version)" = old ] || fail "$1: the version changed"
  ! grep -Eq '^(dev.server.stop|db.snapshot|dev.up|dev.setup)' "$CALLS" || fail "$1: the server stopped"
}

new_case
update || fail 'the update failed'
expect_calls dev.test.is.running:old dev.server.stop:old db.snapshot:old dev.up:new dev.setup:new dev.server:new
[ "$(cat local-change)" = local ] || fail 'the local change is lost'
git log -1 --format=%B | grep -q '^Signed-off-by: Test' || fail 'the merge has no sign-off'
echo 'PASS an update stops, saves, merges, installs, and starts'

new_case
echo 'written by a migration' > db/structure.sql
update || fail 'a generated file stopped the update'
[ "$(cat db/structure.sql)" = new ] || fail 'the update kept the old database structure'
echo 'PASS the generated database structure does not stop the update'

new_case
echo changed > version
if update; then fail 'an update with local changes succeeded'; fi
[ "$(cat version)" = changed ] || fail 'the local change is lost'
expect_calls ''
echo 'PASS uncommitted changes stop the update'

new_case
echo mine > version
commit . 'my version'
if update; then fail 'an update with a conflict succeeded'; fi
[ "$(cat version)" = mine ] || fail 'the conflict changed a file'
! grep -Eq '^(dev.up|dev.setup)' "$CALLS" || fail 'the conflict did not stop the update'
grep -q '^  version$' "$OUTPUT" || fail 'the message does not name the file'
[ -z "$(git status --porcelain)" ] || fail 'the conflict left a merge open'
echo 'PASS a conflict changes nothing'

new_case
if RUNNERS=abc123 update; then fail 'an update with a busy runner succeeded'; fi
expect_nothing_changed 'busy runner'
echo 'PASS agents at work stop the update'

new_case
touch "$fixture/upstream/db/migrations/20260101000000_late.up.sql"
commit "$fixture/upstream" 'late migration'
if update; then fail 'an update with a late migration succeeded'; fi
expect_nothing_changed 'late migration'
grep -q '20260101000000_late.up.sql' "$OUTPUT" || fail 'the message does not name the migration'
echo 'PASS a migration that would not run stops the update'

new_case
if FAIL_AT=db.snapshot update; then fail 'an update without a snapshot succeeded'; fi
expect_calls dev.test.is.running:old dev.server.stop:old db.snapshot:old dev.server:old
echo 'PASS a failed snapshot starts the old version again'

new_case
old_commit="$(git rev-parse HEAD)"
if FAIL_AT=dev.setup update; then fail 'an update with a failed setup succeeded'; fi
grep -q "git reset --hard ${old_commit}" "$OUTPUT" || fail 'the message does not tell how to go back'
: > "$CALLS"
update || fail 'the second update failed'
expect_calls dev.test.is.running:new dev.server.stop:new db.snapshot:new dev.up:new dev.setup:new dev.server:new
echo 'PASS a failed setup tells how to go back and can run again'
