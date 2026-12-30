#!/usr/bin/env bash
# Start a real database for the checks of one task. The runner has no Docker,
# so the servers run as the runner user. Every server needs a password, because
# an empty password hides login faults that production has.
set -euo pipefail

root="${TEST_SERVICE_DIR:-/tmp/test-services}"
user="app"
password="app-password"
database="app"

usage() {
  cat >&2 <<'TEXT'
usage: test-service start|restart|stop|url mysql|postgres|redis

start    starts an empty server and prints its URL
restart  restarts the server, keeps its data, and forgets cached logins
stop     stops the server and deletes its data
url      prints the URL again

TEST_SERVICE_PORT selects another port. TEST_SERVICE_DIR selects another
directory, so two servers of the same kind can run.
TEXT
  exit 2
}

[ $# -eq 2 ] || usage
action="$1"
service="$2"
directory="$root/$service"
log="$directory/server.log"

case "$service" in
  mysql) default_port=3306 ;;
  postgres) default_port=5432 ;;
  redis) default_port=6379 ;;
  *) usage ;;
esac

# The port of an existing server wins, so restart and url need no setting.
port="$(cat "$directory/port" 2>/dev/null || echo "${TEST_SERVICE_PORT:-$default_port}")"

fail() {
  echo "test-service: $1" >&2
  [ -f "$log" ] && tail -n 20 "$log" >&2
  exit 1
}

server_url() {
  case "$service" in
    mysql) echo "mysql://$user:$password@127.0.0.1:$port/$database" ;;
    postgres) echo "postgresql://$user:$password@127.0.0.1:$port/$database" ;;
    redis) echo "redis://:$password@127.0.0.1:$port" ;;
  esac
}

postgres_bin() {
  local bin
  bin="$(find /usr/lib/postgresql -maxdepth 2 -name bin 2>/dev/null | sort -V | tail -n 1)"
  [ -n "$bin" ] || fail "PostgreSQL is not installed on this runner"
  echo "$bin"
}

# The path of a Unix socket is limited to about 100 characters. MySQL and its
# clients use a path relative to the data directory. PostgreSQL uses only TCP.
in_data() {
  (cd "$directory/data" && "$@")
}

# The readiness checks do not log in as the application user. A login fills
# the password cache of MySQL, and then the first real login is not tested.
ready() {
  case "$service" in
    mysql) in_data mysqladmin --no-defaults --socket=mysql.sock --user=nobody ping ;;
    postgres) "$(postgres_bin)/pg_isready" --quiet --host=127.0.0.1 --port="$port" ;;
    redis) redis-cli -h 127.0.0.1 -p "$port" --no-auth-warning -a "$password" ping | grep -q PONG ;;
  esac >/dev/null 2>&1
}

# A stopped server can stay a zombie when nothing collects its exit status.
alive() {
  local state
  state="$(ps -o stat= -p "$1" 2>/dev/null)" && [[ "$state" != Z* ]]
}

running() {
  [ -f "$directory/pid" ] && alive "$(cat "$directory/pid")"
}

remove() {
  halt
  rm -rf "$directory"
}

port_in_use() {
  (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

initialize() {
  case "$service" in
    mysql)
      command -v mysqld >/dev/null || fail "MySQL is not installed on this runner"
      mysqld --no-defaults --initialize-insecure --datadir="$directory/data" --secure-file-priv= >"$log" 2>&1 || fail "MySQL did not initialize"
      ;;
    postgres)
      printf '%s' "$password" >"$directory/password"
      "$(postgres_bin)/initdb" --pgdata="$directory/data" --username="$user" --pwfile="$directory/password" \
        --auth=scram-sha-256 --encoding=UTF8 --locale=C.UTF-8 >"$log" 2>&1 || fail "PostgreSQL did not initialize"
      rm -f "$directory/password"
      ;;
    redis)
      command -v redis-server >/dev/null || fail "Redis is not installed on this runner"
      mkdir -p "$directory/data"
      ;;
  esac
}

create_database() {
  case "$service" in
    mysql)
      in_data mysql --no-defaults --socket=mysql.sock --user=root >>"$log" 2>&1 <<SQL || fail "MySQL did not create the user"
CREATE DATABASE $database;
CREATE USER '$user'@'%' IDENTIFIED BY '$password';
GRANT ALL PRIVILEGES ON *.* TO '$user'@'%' WITH GRANT OPTION;
ALTER USER 'root'@'localhost' IDENTIFIED BY '$password';
SQL
      ;;
    postgres)
      PGPASSWORD="$password" "$(postgres_bin)/createdb" --host=127.0.0.1 --port="$port" --username="$user" "$database" \
        >>"$log" 2>&1 || fail "PostgreSQL did not create the database"
      ;;
  esac
}

launch() {
  local command
  case "$service" in
    mysql)
      command=(mysqld --no-defaults --datadir="$directory/data" --port="$port" --bind-address=127.0.0.1
        --socket=mysql.sock --pid-file="$directory/mysql.pid" --mysqlx=OFF --secure-file-priv=)
      ;;
    postgres)
      command=("$(postgres_bin)/postgres" -D "$directory/data" -p "$port" -h 127.0.0.1 -k "")
      ;;
    redis)
      command=(redis-server --port "$port" --bind 127.0.0.1 --requirepass "$password" --dir "$directory/data")
      ;;
  esac
  # A new session keeps the server alive when the shell of the agent ends.
  setsid nohup "${command[@]}" >>"$log" 2>&1 </dev/null &
  echo $! >"$directory/pid"
  echo "$port" >"$directory/port"
  for _ in $(seq 120); do
    running || fail "$service stopped during the start"
    ready && return
    sleep 0.5
  done
  fail "$service was not ready in 60 seconds"
}

halt() {
  running || return 0
  local pid
  pid="$(cat "$directory/pid")"
  # SIGINT is the fast shutdown of PostgreSQL. SIGTERM waits for open clients.
  if [ "$service" = postgres ]; then kill -INT "$pid"; else kill -TERM "$pid"; fi
  for _ in $(seq 60); do
    alive "$pid" || return 0
    sleep 0.5
  done
  kill -KILL "$pid"
  while alive "$pid"; do sleep 0.1; done
}

case "$action" in
  start)
    if running && [ -f "$directory/ready" ]; then
      server_url
      exit 0
    fi
    # A start that did not finish leaves a server without the database.
    remove
    port="${TEST_SERVICE_PORT:-$default_port}"
    port_in_use && fail "port $port is in use; set TEST_SERVICE_PORT"
    mkdir -p "$directory"
    initialize
    launch
    create_database
    # The setup logged in. Restart, so the first login of the application is
    # the same as after a deployment.
    halt
    launch
    touch "$directory/ready"
    server_url
    ;;
  restart)
    [ -f "$directory/ready" ] || fail "$service is not started"
    halt
    launch
    server_url
    ;;
  stop)
    remove
    ;;
  url)
    { running && [ -f "$directory/ready" ]; } || fail "$service is not started"
    server_url
    ;;
  *) usage ;;
esac
