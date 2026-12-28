#!/usr/bin/env bash
# Starts the whole local stack (Nexus on kind, API, UI), prints every endpoint,
# then follows the logs. Ctrl-C stops only the processes this script started.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BACK="$ROOT/backend"
UI="$ROOT/ui"
ENV_FILE="${LMS_ENV_FILE:-$BACK/.env}"
[[ "$ENV_FILE" = /* ]] || ENV_FILE="$BACK/$ENV_FILE"
export LMS_ENV_FILE="$ENV_FILE"
API_ADDR="${LMS_ADDR:-127.0.0.1:8090}"
UI_PORT="${UI_PORT:-5180}"
RUN="${LMS_RUN_DIR:-$ROOT/.run}"
mkdir -p "$RUN"

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

for tool in go node npm docker kind kubectl lsof curl git; do
  command -v "$tool" >/dev/null || die "$tool is required but not installed"
done
docker info >/dev/null 2>&1 || die "Docker is not running"

port_busy() { lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }
API_PORT="${API_ADDR##*:}"
port_busy "$API_PORT" && die "port $API_PORT is already in use (run 'make stop' if it is a previous 'make dev')"
port_busy "$UI_PORT" && die "port $UI_PORT is already in use (run 'make stop' if it is a previous 'make dev')"

say "Datamodel: generate if missing"
[ -d "$BACK/build" ] || make -s -C "$BACK" datamodel-build >/dev/null

say "Nexus graph: kind cluster + CRDs"
make -s -C "$BACK" crds >/dev/null

say "Backend: build and persistent development credentials"
make -s -C "$BACK" build .env
KUBECONFIG_PATH="$BACK/.kubeconfig"

say "Audit ledger: PostgreSQL"
"$ROOT/scripts/postgres.sh" env
"$ROOT/scripts/postgres.sh" up
make -s -C "$BACK" audit-migrate
make -s -C "$BACK" rbac-migrate
make -s -C "$BACK" dev-admin-sync

if [ ! -x "$UI/node_modules/.bin/vite" ]; then
  say "UI: npm install"
  (cd "$UI" && npm install --prefer-offline --no-audit --no-fund >/dev/null)
fi

PIDS=()
cleanup() {
  trap - INT TERM EXIT
  echo
  say "stopping"
  for p in "${PIDS[@]:-}"; do
    if [ -n "$p" ]; then kill "$p" 2>/dev/null || true; fi
  done
  : >"$RUN/api.pid"
  : >"$RUN/ui.pid"
  : >"$RUN/dev.pid"
}
trap cleanup INT TERM EXIT
echo "$$" >"$RUN/dev.pid"

say "Backend: start"
(cd "$BACK" && set -a && . "$ENV_FILE" && set +a && LMS_ADDR="$API_ADDR" exec env -u LMS_AUDIT_MIGRATE_DSN -u LMS_AUDIT_OWNER_PASSWORD -u LMS_AUDIT_RUNTIME_PASSWORD ./bin/api) >"$RUN/api.log" 2>&1 &
API_PID=$!
PIDS+=("$API_PID")
echo "$API_PID" >"$RUN/api.pid"

say "UI: start"
(cd "$UI" && exec npx vite --port "$UI_PORT" --strictPort) >"$RUN/ui.log" 2>&1 &
UI_PID=$!
PIDS+=("$UI_PID")
echo "$UI_PID" >"$RUN/ui.pid"

wait_for() { # url name pid
  for _ in $(seq 1 60); do
    curl -fsS -o /dev/null "$1" 2>/dev/null && return 0
    kill -0 "$3" 2>/dev/null || { tail -20 "$RUN/$2.log" >&2; die "$2 exited during startup"; }
    sleep 1
  done
  tail -20 "$RUN/$2.log" >&2
  die "$2 did not become ready"
}
wait_for "http://$API_ADDR/healthz" api "$API_PID"
wait_for "http://localhost:$UI_PORT/" ui "$UI_PID"

ADMIN_EMAIL="$(grep '^LMS_DEFAULT_ADMIN_EMAIL=' "$ENV_FILE" | cut -d= -f2-)"
K8S_SERVER="$(kubectl --kubeconfig "$KUBECONFIG_PATH" config view --minify -o jsonpath='{.clusters[0].cluster.server}')"
cat <<BANNER

  ┌─ Carbon LMS is running ─────────────────────────────────────────────
  │  UI                 http://localhost:$UI_PORT
  │  API base           http://$API_ADDR/api
  │  API health         http://$API_ADDR/healthz
  │    sign in          POST http://$API_ADDR/api/auth/login
  │    current user     GET  http://$API_ADDR/api/me
  │    courses          GET  http://$API_ADDR/api/courses
  │  Nexus graph (k8s)  $K8S_SERVER   (kubeconfig: backend/.kubeconfig)
  │  Audit ledger (pg)  127.0.0.1:54329  container lms-postgres  (kept by 'make stop')
  │  Logs               $RUN/api.log   $RUN/ui.log
  │  Default admin      ${ADMIN_EMAIL:-not configured}   (configured platform admin)
  │  Password           LMS_DEFAULT_ADMIN_PASSWORD in $ENV_FILE
  │  Local dev          This account is synchronized with .env at each make dev.
  │
  │  First run? In another shell:  make demo   (tenant, users, courses via the API)
  │  Browser tests:                make e2e
  │  Stop:                         Ctrl-C  (or LMS_RUN_DIR="$RUN" make stop)
  └─────────────────────────────────────────────────────────────────────

BANNER

tail -n 0 -F "$RUN/api.log" "$RUN/ui.log" &
PIDS+=($!)
wait "$API_PID" "$UI_PID" || true
