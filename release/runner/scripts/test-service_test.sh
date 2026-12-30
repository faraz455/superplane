#!/usr/bin/env bash
# Test test-service.sh in the local runner image, without network access.
set -euo pipefail

image="${RUNNER_IMAGE:-superplane-runner-local:dev}"
scripts="$(cd "$(dirname "$0")" && pwd)"

if [ "${1:-}" != "--in-container" ]; then
  # "sleep" is process 1 and collects no exit status, so a stopped server
  # stays a zombie here.
  container="$(docker run -d --rm --network none -v "$scripts:/scripts:ro" --entrypoint sleep "$image" 600)"
  trap 'docker rm -f "$container" >/dev/null' EXIT
  docker exec "$container" bash /scripts/test-service_test.sh --in-container
  exit
fi

failed=0
check() {
  if "${@:2}"; then echo "ok: $1"; else echo "FAIL: $1" && failed=1; fi
}
service() { bash /scripts/test-service.sh "$@" 2>/dev/null; }
refused() { ! "$@" >/dev/null 2>&1; }
port_is() { [[ "$(TEST_SERVICE_PORT="$1" service "$2" redis)" == *":$3" ]]; }
postgres_answers() { [ "$("$postgres" "$(service url postgres)" -Atc "$1")" = "$2" ]; }
mysql_answers() {
  [ "$(MYSQL_PWD=app-password mysql --no-defaults -h127.0.0.1 -uapp app -Nse 'select 1')" = 1 ]
}
postgres="$(find /usr/lib/postgresql -name psql | tail -n 1)"

service start redis >/dev/null
check "url keeps the port of the server" port_is 7777 url 6379
check "start keeps the port of the server" port_is 7777 start 6379
SECONDS=0
service restart redis >/dev/null
service stop redis
check "restart and stop do not wait for a zombie" test "$SECONDS" -lt 10
check "url fails after stop" refused service url redis
check "a new server uses the selected port" port_is 7777 start 7777
service stop redis

service start postgres >/dev/null &
start=$!
until [ -f /tmp/test-services/postgres/pid ]; do sleep 0.02; done
kill -TERM "$start"
wait "$start" || true
pkill -f "test-service.sh start postgres" || true
check "url fails after an interrupted start" refused service url postgres
service start postgres >/dev/null
check "start recovers from an interrupted start" postgres_answers "select 1" 1
"$postgres" -q "$(service url postgres)" -c "create table kept(a int); insert into kept values (5)"
service restart postgres >/dev/null
check "restart keeps the data" postgres_answers "select a from kept" 5
service stop postgres

TEST_SERVICE_DIR="/tmp/$(printf 'x%.0s' {1..100})"
export TEST_SERVICE_DIR
service start postgres >/dev/null || true
check "PostgreSQL starts in a long directory" postgres_answers "select 1" 1
service start mysql >/dev/null || true
check "MySQL starts in a long directory" mysql_answers
check "MySQL refuses an empty password" refused mysql --no-defaults -h127.0.0.1 -uroot -e "select 1"
kill -KILL "$(cat "$TEST_SERVICE_DIR/mysql/pid")"
sleep 1
check "url fails after a crash" refused service url mysql
service start mysql >/dev/null || true
check "MySQL starts after a crash" mysql_answers

exit "$failed"
