#!/usr/bin/env bash
#
# Update this SuperPlane installation from the upstream repository (run via
# `make update`). The checks run first. If a check fails, nothing changes and
# the server continues to run.
#
# UPDATE_REMOTE  Git remote with the new version. Default: upstream if it
#                exists, else origin.
# UPDATE_BRANCH  Branch of that remote. Default: main.
#
set -euo pipefail

step="the checks"
old_commit=""
server_stopped=no
merged=no

stop() {
  echo "$1" >&2
  exit 1
}

report_failure() {
  local status=$?
  [ "$status" -ne 0 ] || return 0

  if [ "$merged" = yes ]; then
    cat >&2 <<EOF

The update stopped during ${step}. Correct the problem and run \`make update\` again.

To return to the old version:
  git reset --hard ${old_commit}
  make dev.up
  make db.restore
  make dev.setup
  make dev.server
EOF
    return
  fi

  echo "The update stopped during ${step}. Your version did not change." >&2
  if [ "$server_stopped" = yes ]; then
    echo "Starting the server again." >&2
    make dev.server || echo "Could not start the server. Run \`make dev.server\`." >&2
  fi
}

# A migration writes db/structure.sql again. The text can differ after a
# restore, so a difference in this file is not a local change.
check_working_tree() {
  git symbolic-ref -q HEAD >/dev/null || stop "Check out a branch first. The update needs a branch for the merge."
  [ -z "$(git status --porcelain --untracked-files=no -- . ':!db/structure.sql')" ] ||
    stop "Commit or stash your changes first. \`git status\` shows them."
}

check_app() {
  make dev.test.is.running
  local tasks
  tasks="$(docker ps -q --filter label=superplane.managed-runner=true --filter "network=${LOCAL_RUNNER_NETWORK:-superplane_runners}" | wc -l | tr -d ' ')"
  [ "$tasks" -eq 0 ] || stop "Agents are at work in ${tasks} runner(s). Wait until they finish, then run \`make update\` again."
}

report_conflicts() {
  echo "The new version changes the same lines as your version in these files:" >&2
  echo "$2" | sed 's/^/  /' >&2
  stop "Run \`git merge $1\`, correct the files, commit the merge, then run \`make update\` again."
}

# Find conflicts without a change to the files. Git before 2.38 cannot do this
# (status 129). The merge finds the conflicts then.
check_conflicts() {
  local status=0 files
  files="$(git merge-tree --write-tree --name-only --no-messages HEAD "$1" 2>/dev/null)" || status=$?
  [ "$status" -ne 1 ] || report_conflicts "$1" "$(echo "$files" | tail -n +2)"
}

# The migration tool saves only the newest version number. It never runs a
# migration that is older than the newest one.
check_migrations() {
  local dir newest version file late=""
  for dir in db/migrations db/data_migrations; do
    newest="$(git ls-tree --name-only HEAD "$dir/" | sed 's|.*/||' | grep -Eo '^[0-9]+' | sort -n | tail -1 || true)"
    for file in $(git diff --name-only --diff-filter=A "HEAD...$1" -- "$dir" | grep '\.up\.sql$' || true); do
      version="$(basename "$file" | grep -Eo '^[0-9]+')"
      [ "$version" -gt "${newest:-0}" ] || late="${late}  ${file}"$'\n'
    done
  done
  [ -z "$late" ] || stop "These new migrations are older than your newest migration, so they would not run:
${late}Ask a developer to combine the migrations first."
}

main() {
  local remote="${UPDATE_REMOTE:-}" branch="${UPDATE_BRANCH:-main}" target
  if [ -z "$remote" ]; then
    remote=origin
    ! git remote get-url upstream >/dev/null 2>&1 || remote=upstream
  fi
  target="${remote}/${branch}"

  trap report_failure EXIT
  old_commit="$(git rev-parse HEAD)"
  check_working_tree
  check_app
  git fetch "$remote" "+refs/heads/${branch}:refs/remotes/${target}"
  check_conflicts "$target"
  check_migrations "$target"
  echo "${target} has $(git rev-list --count "HEAD..$target") new commits. The next steps can take several minutes."

  step="the stop of the server"
  server_stopped=yes
  make dev.server.stop

  step="the snapshot"
  make db.snapshot

  step="the merge"
  git checkout --quiet HEAD -- db/structure.sql
  if ! git merge --no-edit --signoff "$target"; then
    local files
    files="$(git diff --name-only --diff-filter=U)"
    git merge --abort 2>/dev/null || true
    [ -z "$files" ] || report_conflicts "$target" "$files"
    exit 1
  fi
  merged=yes

  # These targets come from the new version.
  step="the rebuild of the containers"
  make dev.up
  step="the setup"
  make dev.setup
  step="the start of the server"
  make dev.server
  echo "SuperPlane is up to date with ${target}."
  echo "The update did not change installed automations. The installation settings in the admin area show which ones differ from the new templates."
}

# Git replaces this file during the merge. Bash must read all of it first.
main
exit
