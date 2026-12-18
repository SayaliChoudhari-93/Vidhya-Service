#!/usr/bin/env bash
# Prove a backup can be restored: dump SOURCE, restore it into a new
# database, and compare every table's exact row count and the applied
# Liquibase changesets. Exits non-zero on any difference.
#
#   SOURCE_URL=postgres://user@host:5432/vidhya scripts/backup-verify.sh
#   SOURCE_URL=... RESTORE_URL=postgres://user@host:5432/postgres scripts/backup-verify.sh
#
# SOURCE_URL   database to back up (read-only access is enough).
# RESTORE_URL  server/database to connect to for creating the scratch
#              database (default: SOURCE_URL's server, database "postgres").
# KEEP=1       keep the restored database and dump for inspection.
#
# Use it against a point-in-time restore (scripts/rds-restore-drill.sh) or
# a replica, not the live primary during school hours: pg_dump reads every
# row.
set -euo pipefail

: "${SOURCE_URL:?set SOURCE_URL to the database to back up}"
base="${SOURCE_URL%/*}"
query="${SOURCE_URL#*\?}"
[ "$query" = "$SOURCE_URL" ] && query="" || query="?$query"
RESTORE_URL="${RESTORE_URL:-$base/postgres$query}"
scratch="vidhya_restore_check_$(date +%Y%m%d%H%M%S)"
scratch_url="${RESTORE_URL%/*}/$scratch$query"
dump="$(mktemp -d)/vidhya.dump"

cleanup() {
  if [ "${KEEP:-0}" != "1" ]; then
    psql "$RESTORE_URL" -qtAc "DROP DATABASE IF EXISTS $scratch" >/dev/null 2>&1 || true
    rm -rf "$(dirname "$dump")"
  else
    echo "kept database $scratch and dump $dump"
  fi
}
trap cleanup EXIT

# A dump made by a newer pg_dump can contain settings an older server
# rejects on restore (e.g. 17's transaction_timeout on 16). Use the
# server's own major version, as production backups do.
client_major=$(pg_dump --version | grep -oE '[0-9]+' | head -1)
server_major=$(psql "$SOURCE_URL" -qtAc "SHOW server_version_num" | cut -c1-2)
if [ "$client_major" != "$server_major" ]; then
  echo "pg_dump is version $client_major but the server is $server_major; run with the server's version" >&2
  echo "(e.g. docker run --rm --network host -v \"\$PWD:/w\" -w /w -e SOURCE_URL postgres:$server_major scripts/backup-verify.sh)" >&2
  exit 2
fi

started=$(date +%s)
echo "1/4 dumping source..."
pg_dump --format=custom --no-owner --no-privileges --file="$dump" "$SOURCE_URL"
echo "    $(du -h "$dump" | cut -f1)"

echo "2/4 restoring into $scratch..."
psql "$RESTORE_URL" -qtAc "CREATE DATABASE $scratch" >/dev/null
pg_restore --no-owner --no-privileges --exit-on-error --dbname="$scratch_url" "$dump"

counts() {
  # Exact counts (not pg_class estimates) for every table in public.
  psql "$1" -qtA -F'|' <<'SQL'
SELECT format('SELECT %L, count(*) FROM public.%I', tablename, tablename)
FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename
\gexec
SQL
}

echo "3/4 comparing row counts..."
src_counts=$(counts "$SOURCE_URL")
dst_counts=$(counts "$scratch_url")
if [ "$src_counts" != "$dst_counts" ]; then
  echo "row counts differ (source < > restored):"
  diff <(echo "$src_counts") <(echo "$dst_counts") || true
  exit 1
fi
tables=$(echo "$src_counts" | grep -c '|' || true)
rows=$(echo "$src_counts" | awk -F'|' '{s+=$2} END {print s+0}')
echo "    $tables tables, $rows rows identical"

echo "4/4 comparing schema version..."
changesets() { psql "$1" -qtAc "SELECT count(*) || ' changesets, last ' || coalesce(max(id), 'none') FROM databasechangelog"; }
src_cs=$(changesets "$SOURCE_URL")
dst_cs=$(changesets "$scratch_url")
if [ "$src_cs" != "$dst_cs" ]; then
  echo "schema version differs: source $src_cs, restored $dst_cs"
  exit 1
fi
echo "    $src_cs"

echo "OK: backup restored and verified in $(( $(date +%s) - started ))s"
