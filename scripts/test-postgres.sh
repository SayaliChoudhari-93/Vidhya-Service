#!/usr/bin/env bash
# Run the Go test suite against real Postgres with the real Liquibase
# changelogs (sql/), the way CI does.
#
#   scripts/test-postgres.sh                 # start a throwaway Postgres in Docker
#   PG_URL=postgres://u:p@host:5432/db scripts/test-postgres.sh
#                                            # use an existing, empty database
#
# The database is migrated with Liquibase (Docker image) and then used only
# as a template: every test copies it into its own database and drops the
# copy afterwards, so tests never see each other's rows.
#
# Extra arguments go to `go test` (default: -race -count=1 ./...).
set -euo pipefail

cd "$(dirname "$0")/.."

LIQUIBASE_IMAGE="liquibase/liquibase:4.33.0" # same as devops/local/liquibase
POSTGRES_IMAGE="postgres:16"
container=""

cleanup() {
  if [ -n "$container" ]; then docker rm -f "$container" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

if [ -z "${PG_URL:-}" ]; then
  port="${PG_PORT:-55433}"
  container="vidhya-test-pg-$$"
  echo "Starting $POSTGRES_IMAGE on port $port..."
  docker run -d --rm --name "$container" -p "127.0.0.1:${port}:5432" \
    -e POSTGRES_USER=vidhya -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_DB=vidhya_template \
    "$POSTGRES_IMAGE" >/dev/null
  for _ in $(seq 1 60); do
    if docker exec "$container" pg_isready -U vidhya -d vidhya_template >/dev/null 2>&1; then break; fi
    sleep 1
  done
  # Throwaway container bound to 127.0.0.1, so no password is needed.
  # pg_isready can succeed while the init scripts restart the server.
  sleep 2
  PG_URL="postgres://vidhya@127.0.0.1:${port}/vidhya_template?sslmode=disable"
fi

# Split PG_URL into the user, optional password, host:port and database name for Liquibase.
rest="${PG_URL#*://}"
creds="${rest%%@*}"
hostpart="${rest#*@}"
user="${creds%%:*}"
auth=(--username="$user")
if [ "$creds" != "$user" ]; then auth+=(--password="${creds#*:}"); fi
hostport="${hostpart%%/*}"
db="${hostpart#*/}"
db="${db%%\?*}"

liquibase() {
  docker run --rm --network host \
    -v "$PWD/sql:/liquibase/changelog:ro" \
    -e LIQUIBASE_ANALYTICS_ENABLED=false \
    "$LIQUIBASE_IMAGE" \
    --show-banner=false \
    --search-path=/liquibase/changelog \
    --changelog-file=dbchangelog.xml \
    --url="jdbc:postgresql://${hostport}/${db}" \
    "${auth[@]}" \
    "$@"
}

echo "Applying sql/changelogs to $db with Liquibase..."
liquibase update

# Rollback round trip (rule DB-03): undo every changeset from 020 on, then
# apply them again. A rollback that fails, or leaves something behind that
# the re-apply trips over, fails the run here instead of during an incident.
reversible=$(cat sql/changelogs/0[2-9][0-9]-*.sql sql/changelogs/[1-9][0-9][0-9]-*.sql 2>/dev/null | grep -c '^--changeset ' || true)
if [ "$reversible" -gt 0 ]; then
  echo "Rolling back the last $reversible changesets and re-applying them..."
  liquibase rollback-count --count="$reversible"
  liquibase update
fi

# Backup check (A4): dump the migrated database, restore it into a scratch
# database and compare row counts and schema version.
# pg_dump must be at least the server's major version.
if command -v pg_dump >/dev/null && command -v pg_restore >/dev/null && command -v psql >/dev/null; then
  client_major=$(pg_dump --version | grep -oE '[0-9]+' | head -1)
  server_major=$(psql "$PG_URL" -qtAc "SHOW server_version_num" | cut -c1-2)
  if [ "$client_major" -ge "$server_major" ]; then
    SOURCE_URL="$PG_URL" scripts/backup-verify.sh
  else
    echo "pg_dump $client_major is older than server $server_major: skipping scripts/backup-verify.sh"
  fi
else
  echo "pg_dump/pg_restore/psql not installed: skipping scripts/backup-verify.sh"
fi

if [ "$#" -eq 0 ]; then set -- -race -count=1 ./...; fi
echo "go test $* (on Postgres)"
VIDHYA_TEST_DATABASE_URL="$PG_URL" go test "$@"
