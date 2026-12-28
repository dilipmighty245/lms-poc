#!/usr/bin/env bash
# AC12 (stop-keeps-data): the real audit ledger survives `make stop` and restart.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PG="$ROOT/scripts/postgres.sh"
ENV_FILE="${LMS_ENV_FILE:-$ROOT/backend/.env}"
[[ "$ENV_FILE" = /* ]] || ENV_FILE="$ROOT/backend/$ENV_FILE"
CONTAINER="${LMS_PG_CONTAINER:-lms-postgres}"
VOLUME="${LMS_PG_VOLUME:-lms-postgres-data}"
CHAIN_ID="$(printf '%064x' "$$")"
EVENT_ID="check-$$"
HASH="$(printf '%064x' 1)"

fail() { printf 'FAIL stop-keeps-data: %s\n' "$*" >&2; exit 1; }
sql() { docker exec -i "$CONTAINER" psql -U lms_owner -d lms_audit -v ON_ERROR_STOP=1 -Atq -c "$1"; }

cleanup() { sql "DELETE FROM audit.events WHERE chain_id = '$CHAIN_ID' AND event_id = '$EVENT_ID'" >/dev/null 2>&1 || true; }
trap cleanup EXIT

"$PG" env
"$PG" up

LMS_ENV_FILE="$ENV_FILE" make -s -C "$ROOT/backend" audit-migrate

sql "INSERT INTO audit.events (schema_version,event_id,operation_id,phase,chain_id,seq,occurred_at,actor_type,action,object_type,reason_code,request_id,ip_class,prev_hash,hash) VALUES (1,'$EVENT_ID','$EVENT_ID','intent','$CHAIN_ID',1,now(),'system','admin.seed','platform','none','$EVENT_ID','unknown',repeat('0',64),'$HASH')"
EXPECTED="$(sql "SELECT event_id || '|' || operation_id || '|' || phase || '|' || chain_id || '|' || seq || '|' || prev_hash || '|' || hash FROM audit.events WHERE chain_id = '$CHAIN_ID' AND event_id = '$EVENT_ID'")"
[ -n "$EXPECTED" ] || fail "ledger marker row was not inserted"

# 1. `make stop` stops only the API and UI.
make -s -C "$ROOT" stop >/dev/null
[ "$(docker inspect -f '{{.State.Running}}' "$CONTAINER" 2>/dev/null)" = "true" ] || fail "container $CONTAINER is not running after make stop"
docker volume inspect "$VOLUME" >/dev/null 2>&1 || fail "volume $VOLUME is gone after make stop"
# The data must live on the named volume, not in the container's writable layer.
docker inspect -f '{{range .Mounts}}{{.Name}} {{end}}' "$CONTAINER" | grep -qw "$VOLUME" || fail "container $CONTAINER does not mount volume $VOLUME"

# 2. A container restart keeps the data (the volume, not the container, holds it).
docker stop "$CONTAINER" >/dev/null
"$PG" up
[ "$(sql "SELECT count(*) FROM audit.events WHERE chain_id = '$CHAIN_ID' AND event_id = '$EVENT_ID'")" = "1" ] || fail "ledger marker row missing after restart"
LMS_ENV_FILE="$ENV_FILE" make -s -C "$ROOT/backend" audit-migrate
[ "$(sql "SELECT event_id || '|' || operation_id || '|' || phase || '|' || chain_id || '|' || seq || '|' || prev_hash || '|' || hash FROM audit.events WHERE chain_id = '$CHAIN_ID' AND event_id = '$EVENT_ID'")" = "$EXPECTED" ] || fail "audit-migrate altered the ledger marker row"

# 3. `up` is idempotent: a second call keeps the same row count and the container.
"$PG" up
[ "$(sql "SELECT count(*) FROM audit.events WHERE chain_id = '$CHAIN_ID' AND event_id = '$EVENT_ID'")" = "1" ] || fail "ledger marker row changed after second up"
cleanup

printf 'PASS stop-keeps-data\n'
