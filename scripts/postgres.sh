#!/usr/bin/env bash
# Dev PostgreSQL for the audit ledger.
#
#   postgres.sh env   append the audit settings to backend/.env if they are missing
#   postgres.sh up    start (or create) the container and wait until it accepts connections
#
# The container and its named volume are never removed by `make stop`. To start over:
#   docker rm -f lms-postgres && docker volume rm lms-postgres-data
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${LMS_ENV_FILE:-$ROOT/backend/.env}"
[[ "$ENV_FILE" = /* ]] || ENV_FILE="$ROOT/backend/$ENV_FILE"

IMAGE="postgres:18.7"
# The overrides exist so the script can be exercised against a throwaway container.
CONTAINER="${LMS_PG_CONTAINER:-lms-postgres}"
VOLUME="${LMS_PG_VOLUME:-lms-postgres-data}"
HOST_PORT="${LMS_PG_PORT:-54329}"
DB="lms_audit"
OWNER="lms_owner"
RUNTIME="lms_runtime"
READY_SECONDS=60

die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }
say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }

env_get() { grep -E "^$1=" "$ENV_FILE" | head -1 | cut -d= -f2- || true; }

# Passwords end up in SQL literals, URIs and shell assignments without escaping, so only a
# safe alphabet is accepted (the generated ones are hex).
safe_password() { [[ "$1" =~ ^[A-Za-z0-9_-]+$ ]]; }

cmd_env() {
  [ -f "$ENV_FILE" ] || die "$ENV_FILE not found; run 'make -C backend .env' first"
  # Validate whatever is already configured before writing anything, so a rejection
  # leaves the file untouched.
  local owner_pw runtime_pw
  owner_pw="$(env_get LMS_AUDIT_OWNER_PASSWORD)"
  runtime_pw="$(env_get LMS_AUDIT_RUNTIME_PASSWORD)"
  if [ -n "$owner_pw" ]; then
    safe_password "$owner_pw" || die "LMS_AUDIT_OWNER_PASSWORD in $ENV_FILE must match [A-Za-z0-9_-]+ (unquoted)"
  fi
  if [ -n "$runtime_pw" ]; then
    safe_password "$runtime_pw" || die "LMS_AUDIT_RUNTIME_PASSWORD in $ENV_FILE must match [A-Za-z0-9_-]+ (unquoted)"
  fi
  grep -qE '^LMS_AUDIT_OWNER_PASSWORD=' "$ENV_FILE" && [ -z "$owner_pw" ] && die "LMS_AUDIT_OWNER_PASSWORD in $ENV_FILE is empty"
  grep -qE '^LMS_AUDIT_RUNTIME_PASSWORD=' "$ENV_FILE" && [ -z "$runtime_pw" ] && die "LMS_AUDIT_RUNTIME_PASSWORD in $ENV_FILE is empty"

  # An existing file may lack a final newline; appending would join two assignments.
  if [ -s "$ENV_FILE" ] && [ -n "$(tail -c1 "$ENV_FILE")" ]; then printf '\n' >>"$ENV_FILE"; fi
  if [ -z "$owner_pw" ]; then
    owner_pw="$(openssl rand -hex 16)"
    printf 'LMS_AUDIT_OWNER_PASSWORD=%s\n' "$owner_pw" >>"$ENV_FILE"
  fi
  if [ -z "$runtime_pw" ]; then
    runtime_pw="$(openssl rand -hex 16)"
    printf 'LMS_AUDIT_RUNTIME_PASSWORD=%s\n' "$runtime_pw" >>"$ENV_FILE"
  fi
  grep -q '^LMS_AUDIT_MIGRATE_DSN=' "$ENV_FILE" ||
    printf 'LMS_AUDIT_MIGRATE_DSN=postgres://%s:%s@127.0.0.1:%s/%s?sslmode=disable\n' "$OWNER" "$owner_pw" "$HOST_PORT" "$DB" >>"$ENV_FILE"
  grep -q '^LMS_AUDIT_DSN=' "$ENV_FILE" ||
    printf 'LMS_AUDIT_DSN=postgres://%s:%s@127.0.0.1:%s/%s?sslmode=disable\n' "$RUNTIME" "$runtime_pw" "$HOST_PORT" "$DB" >>"$ENV_FILE"
  chmod 600 "$ENV_FILE"
}

# Probe TCP, not the socket: on first start the image runs a socket-only temporary server
# while it initialises, and only the final server listens on TCP.
ready() { docker exec "$CONTAINER" pg_isready -q -h 127.0.0.1 -U "$OWNER" -d "$DB" >/dev/null 2>&1; }

cmd_up() {
  command -v docker >/dev/null || die "docker is required"
  docker info >/dev/null 2>&1 || die "Docker is not running"
  [ -f "$ENV_FILE" ] || die "$ENV_FILE not found; run 'make -C backend .env' first"
  local owner_pw
  owner_pw="$(env_get LMS_AUDIT_OWNER_PASSWORD)"
  [ -n "$owner_pw" ] || die "LMS_AUDIT_OWNER_PASSWORD is not set in $ENV_FILE; run 'scripts/postgres.sh env'"
  safe_password "$owner_pw" || die "LMS_AUDIT_OWNER_PASSWORD in $ENV_FILE must match [A-Za-z0-9_-]+ (unquoted)"

  if docker inspect "$CONTAINER" >/dev/null 2>&1; then
    if [ "$(docker inspect -f '{{.State.Running}}' "$CONTAINER")" != "true" ]; then
      say "PostgreSQL: starting existing container $CONTAINER"
      docker start "$CONTAINER" >/dev/null
    fi
  else
    say "PostgreSQL: creating container $CONTAINER ($IMAGE, 127.0.0.1:$HOST_PORT)"
    docker run -d --name "$CONTAINER" --restart unless-stopped \
      -p "127.0.0.1:$HOST_PORT:5432" \
      -v "$VOLUME:/var/lib/postgresql" \
      -e POSTGRES_USER="$OWNER" -e POSTGRES_PASSWORD="$owner_pw" -e POSTGRES_DB="$DB" \
      "$IMAGE" >/dev/null
  fi

  local i
  for i in $(seq 1 "$READY_SECONDS"); do
    ready && break
    [ "$i" = "$READY_SECONDS" ] && { docker logs --tail 20 "$CONTAINER" >&2; die "PostgreSQL did not become ready within ${READY_SECONDS}s"; }
    sleep 1
  done

  # Keep the owner password in step with .env (a volume created from an older .env keeps its
  # old password). The local socket inside the container is trusted, so no password is needed.
  docker exec -i "$CONTAINER" psql -U "$OWNER" -d "$DB" -v ON_ERROR_STOP=1 -q \
    -c "ALTER ROLE $OWNER PASSWORD '$owner_pw'" >/dev/null
}

case "${1:-}" in
  env) cmd_env ;;
  up) cmd_up ;;
  *) die "usage: postgres.sh env|up" ;;
esac
