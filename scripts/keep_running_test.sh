#!/usr/bin/env bash
# Check that a stopped command starts again and that an interrupt stops the loop.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/keep-running"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

wait_for_starts() {
  local expected="$1" i
  for i in $(seq 1 50); do
    [ "$(wc -l < "$fixture/starts")" -ge "$expected" ] && return 0
    sleep 0.1
  done
  return 1
}

fail() {
  echo "FAIL $1" >&2
  exit 1
}

touch "$fixture/starts"
KEEP_RUNNING_DELAY_SECONDS=0.2 bash "$script" bash -c "echo start >> '$fixture/starts'; exit 1" 2>/dev/null &
loop=$!
wait_for_starts 3 || fail 'a failed command did not start again'
echo 'PASS a failed command starts again'
kill -TERM "$loop"
wait "$loop" || true
stopped_at="$(wc -l < "$fixture/starts")"
sleep 0.6
[ "$(wc -l < "$fixture/starts")" -eq "$stopped_at" ] || fail 'the loop continued after a stop signal'
echo 'PASS a stop signal ends the loop'

: > "$fixture/starts"
KEEP_RUNNING_DELAY_SECONDS=30 bash "$script" bash -c "echo start >> '$fixture/starts'; exit 1" 2>/dev/null &
loop=$!
wait_for_starts 1 || fail 'the command did not start'
sleep 0.5
[ "$(wc -l < "$fixture/starts")" -eq 1 ] || fail 'the command started again before the delay'
echo 'PASS the loop waits before the next start'
kill -TERM "$loop"
wait "$loop" || true
