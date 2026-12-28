#!/usr/bin/env bash
# Destructive local LMS reset. Only named LMS resources and generated project
# paths are removed; Docker images, shared caches and other projects stay alone.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
BACK="$ROOT/backend"
CLUSTER="${KIND_CLUSTER:-lms}"
CONTAINER="${LMS_PG_CONTAINER:-lms-postgres}"
VOLUME="${LMS_PG_VOLUME:-lms-postgres-data}"
ENV_FILE="${LMS_ENV_FILE:-$BACK/.env}"
RUN="${LMS_RUN_DIR:-$ROOT/.run}"
[[ "$ENV_FILE" = /* ]] || ENV_FILE="$BACK/$ENV_FILE"
[[ "$RUN" = /* ]] || RUN="$ROOT/$RUN"

die() { printf 'clean: %s\n' "$*" >&2; exit 1; }
inside_repo() {
  case "$1" in "$ROOT"/*) ;; *) die "refusing to remove a path outside this checkout: $1";; esac
  case "$1" in */../*|*/..) die "use a path without '..' for cleanup: $1";; esac
}
inside_repo "$ENV_FILE"
inside_repo "$RUN"
if git -C "$ROOT" ls-files --error-unmatch -- "${ENV_FILE#"$ROOT/"}" >/dev/null 2>&1; then
  die "refusing to remove a tracked source file as LMS_ENV_FILE"
fi
# A directory override must never name the checkout itself or tracked source.
case "$RUN" in "$ROOT/.run"|"$ROOT/.run/"*|"$ROOT/.run-"*) ;;
  *) die "LMS_RUN_DIR must be under .run/ or start with .run- for cleanup";;
esac
for tool in docker kind lsof pgrep; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
docker info >/dev/null 2>&1 || die "start Docker before make clean; credentials were preserved"

terminate_tree() {
  local pid="$1" child
  while read -r child; do
    [ -z "$child" ] || terminate_tree "$child"
  done < <(pgrep -P "$pid" || true)
  kill "$pid" 2>/dev/null || true
}
stop_pid() {
  local pid="$1" cwd
  case "$pid" in ''|*[!0-9]*) die "invalid development PID";; esac
  [ "$pid" -gt 1 ] || die "invalid development PID"
  kill -0 "$pid" 2>/dev/null || return 0
  cwd="$(lsof -a -p "$pid" -d cwd -Fn 2>/dev/null | sed -n 's/^n//p' | head -1)" || true
  case "$cwd" in "$ROOT"|"$ROOT"/*) terminate_tree "$pid";;
    *) if [ "${2:-}" != quiet ]; then printf 'clean: skipping stale PID %s outside this checkout\n' "$pid"; fi;;
  esac
}
stop_pid_file() {
  local file="$1" pid
  [ -s "$file" ] || return 0
  read -r pid <"$file" || return 0
  stop_pid "$pid"
}

echo "==> Stopping LMS development processes"
for dir in "$ROOT/.run" "$RUN"; do
  if [ -d "$dir" ]; then
    while IFS= read -r file; do stop_pid_file "$file"; done < <(
      find "$dir" -type f \( -name dev.pid -o -name api.pid -o -name ui.pid \)
    )
  fi
done
# Also catch a Vite child left behind after its npm parent/PID file disappeared.
while read -r pid; do
  [ -z "$pid" ] || stop_pid "$pid" quiet
done < <(lsof -nP -t -iTCP -sTCP:LISTEN 2>/dev/null | sort -u || true)
# Let the launcher's EXIT trap finish before removing its PID/log directory.
sleep 1

echo "==> Deleting kind cluster $CLUSTER (all LMS graph records)"
env -u KUBECONFIG kind delete cluster --name "$CLUSTER"
echo "==> Deleting PostgreSQL $CONTAINER and volume $VOLUME (all audit records)"
if docker container inspect "$CONTAINER" >/dev/null 2>&1; then
  docker rm -f "$CONTAINER" >/dev/null
fi
if docker volume inspect "$VOLUME" >/dev/null 2>&1; then
  docker volume rm "$VOLUME" >/dev/null
fi

echo "==> Removing LMS credentials, generated code, dependencies and run artifacts"
rm -rf "$ROOT/.run" "$RUN" "$BACK/bin" "$BACK/build" "$BACK/.tools" \
  "$ROOT/ui/node_modules" "$ROOT/ui/dist" "$ROOT/ui/playwright-report" \
  "$ROOT/ui/test-results" "$ROOT/e2e/.run" "$ROOT/playwright-report" "$ROOT/test-results"
rm -f "$BACK/.env" "$ENV_FILE" "$BACK/.demo-password" "$BACK/.kubeconfig" \
  "$ROOT/ui/package-lock.json" "$ROOT/ui/tsconfig.tsbuildinfo" \
  "$ROOT/.api.pid" "$ROOT/.dev-session.log" "$ROOT/backend/vite.log" \
  "$ROOT/backend/.vite.pid" "$ROOT/backend/.api.pid"
echo "==> LMS is clean. Run make dev to create a fresh installation and password."
