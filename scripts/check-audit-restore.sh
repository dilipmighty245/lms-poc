#!/usr/bin/env bash
# Config: CONTAINER (default lms-postgres), DB (lms_audit), OWNER (lms_owner),
# LMS_PG_PORT (54329), and LMS_ENV_FILE (backend/.env). The env file supplies the
# owner password used to connect to the scratch database for audit-verify.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CONTAINER="${CONTAINER:-${LMS_PG_CONTAINER:-lms-postgres}}"
DB="${DB:-lms_audit}"
OWNER="${OWNER:-lms_owner}"
PORT="${LMS_PG_PORT:-54329}"
ENV_FILE="${LMS_ENV_FILE:-$ROOT/backend/.env}"
[[ "$ENV_FILE" = /* ]] || ENV_FILE="$ROOT/backend/$ENV_FILE"
SCRATCH="lms_audit_restore_$$"
DUMP="$(mktemp "${TMPDIR:-/tmp}/lms-audit-restore.XXXXXX")"
CREATED=0

fail() { printf 'FAIL audit restore: %s\n' "$*" >&2; exit 1; }
env_get() { grep -E "^$1=" "$ENV_FILE" | head -1 | cut -d= -f2- || true; }
finish() {
  local status=$?
  trap - EXIT
  if [ "$CREATED" = 1 ]; then
    if ! docker exec "$CONTAINER" dropdb -U "$OWNER" --if-exists "$SCRATCH" >/dev/null; then
      status=1
    fi
  fi
  rm -f "$DUMP"
  if [ "$status" -eq 0 ]; then
    printf 'PASS audit restore\n'
  else
    printf 'FAIL audit restore\n' >&2
  fi
  exit "$status"
}
trap finish EXIT

[ -f "$ENV_FILE" ] || fail "$ENV_FILE not found"
OWNER_PASSWORD="$(env_get LMS_AUDIT_OWNER_PASSWORD)"
[ -n "$OWNER_PASSWORD" ] || fail "LMS_AUDIT_OWNER_PASSWORD is not set in $ENV_FILE"
SOURCE_COUNT="$(docker exec "$CONTAINER" psql -U "$OWNER" -d "$DB" -v ON_ERROR_STOP=1 -Atq -c 'SELECT count(*) FROM audit.events')"
docker exec "$CONTAINER" pg_dump -U "$OWNER" -d "$DB" -n audit -Fc >"$DUMP"
docker exec "$CONTAINER" createdb -U "$OWNER" "$SCRATCH"
CREATED=1
docker exec -i "$CONTAINER" pg_restore -U "$OWNER" -d "$SCRATCH" --no-owner <"$DUMP"
RESTORE_COUNT="$(docker exec "$CONTAINER" psql -U "$OWNER" -d "$SCRATCH" -v ON_ERROR_STOP=1 -Atq -c 'SELECT count(*) FROM audit.events')"
[ "$SOURCE_COUNT" = "$RESTORE_COUNT" ] || fail "audit.events count differs: source=$SOURCE_COUNT restore=$RESTORE_COUNT"
VERIFY_DSN="postgres://$OWNER:$OWNER_PASSWORD@127.0.0.1:$PORT/$SCRATCH?sslmode=disable"
printf 'audit.events rows: source=%s restore=%s\n' "$SOURCE_COUNT" "$RESTORE_COUNT"
LMS_AUDIT_VERIFY_DSN="$VERIFY_DSN" LMS_ENV_FILE="$ENV_FILE" make -s -C "$ROOT/backend" audit-verify
