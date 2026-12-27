# Carbon LMS (lms-poc)

A multi-tenant learning management system. Plan 01 (sign-in and the learning module) is built: a Go API on the Nexus graph and a React UI. There is no mock data anywhere; everything on screen comes from stored records.

| Path | What |
| --- | --- |
| [docs/](docs/) | Architecture and the 11 module plans. Plan 01 is implemented. |
| [backend/](backend/) | Go API on the Nexus graph (generated client in `backend/build/`). |
| [ui/](ui/) | React + Vite + TypeScript + Tailwind + TanStack Query front end, and the Playwright e2e tests. |
| [scripts/](scripts/) | `dev.sh`, which `make dev` runs. |

## Quick start

Prerequisites: Go 1.27+, Node 20+, Docker (running), `kind`, `kubectl`, and the sibling checkout `../graph-framework-for-microservices` (Nexus compiler and runtime).

```sh
make dev        # from the repo root: graph + API + UI together, prints all endpoints
```

`make dev` starts the Nexus kind cluster and CRDs, starts the audit PostgreSQL container (`lms-postgres`), builds and starts the API (`127.0.0.1:8090`) and the UI (`localhost:5180`), waits until both are healthy, prints the endpoints, and follows both logs. Ctrl-C stops only what it started. Set `LMS_RUN_DIR` to a separate directory when running a concurrent test stack; pass the same value to `make stop` to target its PID files.

On first run, in another shell:

```sh
make demo       # provisions a tenant, users and courses through the real HTTP API
```

The audit ledger lives in PostgreSQL (`postgres:18.7`, container `lms-postgres`, `127.0.0.1:54329`, named volume `lms-postgres-data`). `make stop` and Ctrl-C leave the container and its data alone. To start over: `docker rm -f lms-postgres && docker volume rm lms-postgres-data`.

If `backend/build/` is missing, `make dev` generates it. To regenerate after changing the datamodel: `make -C backend datamodel-build`.

## Make targets (repo root)

| Command | What it does |
| --- | --- |
| `make dev` | Start the graph, API and UI; print endpoints; follow logs. |
| `make stop` | Stop the processes started by `make dev` (from another shell). |
| `make demo` | Seed a demo tenant, users and courses via the API. Needs the stack running. |
| `make e2e` | Playwright learner and admin journeys against the running stack. |
| `make test` | Backend unit tests (RBAC matrix, route-policy coverage). |

Backend-only targets live in [backend/Makefile](backend/Makefile): `datamodel-build`, `cluster`, `crds`, `build`, `run`, `test`, `test-integration`, `demo`, `audit-migrate`, `audit-verify` and `rbac-migrate`. On an existing install, run `make -C backend rbac-migrate` once to add `audit:read` to each tenant's `institution_admin` role; it leaves roles already current unchanged. The root `generate-api` regenerates the UI client; `check-api` checks generated output, `typecheck-ui` runs `npx tsc -b`, `check` runs both, and `check-dev-postgres` checks real ledger persistence across a local dev database restart; it restarts the database container and is dev-only. `check-audit-restore` validates an audit-schema backup and restore.

## Accounts

| Account | Role | Notes |
| --- | --- | --- |
| `admin@saurient.com` (Santosh Samudrala) | Platform admin | Seeded at API startup. Provisions and deletes institutions. Password: `LMS_DEFAULT_ADMIN_PASSWORD` in `backend/.env`. |
| `admin@northfield.example` | Institution admin | Created by `make demo`. Manages people and roles. |
| `author@`, `teacher@`, `student1@`, `student2@northfield.example` | Content author, teacher, learners | Created by `make demo`. |

All `make demo` accounts share the password printed by `make demo` and saved to `backend/.demo-password`.

A newly created environment-seeded default admin must change its password before using the platform. `/api/me` returns `mustChangePassword`; while true, the API allows only identity lookup, password change, logout and refresh. `POST /api/auth/password/change` verifies the current password, enforces the password policy, rejects reuse and revokes every other session. Incorrect current passwords count toward the login lockout, and the endpoint shares login rate limits. Existing admins are never overwritten or retroactively flagged; bootstrap and provisioned admins are not flagged.

A platform admin cannot see an institution's people or learner data (by design). To manage people, sign in as an institution admin.

## Configuration

`backend/.env` is created on first run with fresh random secrets. Variables:

| Variable | Purpose |
| --- | --- |
| `LMS_SIGNING_KEY` | Ed25519 seed for access tokens. Required. The service refuses to start without it; there is no default. |
| `LMS_BOOTSTRAP_TOKEN` | One-time secret for creating the first platform admin (`POST /api/platform/bootstrap`). |
| `LMS_DEFAULT_ADMIN_EMAIL`, `_NAME`, `_PASSWORD` | Default platform admin, created at startup if absent and never overwritten. |
| `LMS_COOKIE_SECURE` | `false` only for local HTTP development. |
| `LMS_ADDR` | API listen address (default `127.0.0.1:8090`). |
| `KUBECONFIG` | Cluster that hosts the Nexus graph. |
| `LMS_AUDIT_DSN` | Audit database, runtime role `lms_runtime` (insert and select only). Required; the API refuses to start without a reachable database. |
| `LMS_AUDIT_MIGRATE_DSN` | Audit database, owner role `lms_owner`. Used only by the one-shot migrate command and by tests, never by the API. |
| `LMS_AUDIT_OWNER_PASSWORD`, `LMS_AUDIT_RUNTIME_PASSWORD` | Role passwords, generated into `backend/.env` by `scripts/postgres.sh env`. |

Audit events are written to PostgreSQL before protected changes. If the audit write fails, the request fails closed with HTTP 503; an intent without its later outcome is unresolved and can be queried with `unresolved=true`. `GET /api/audit/events` lists events and `GET /api/audit/verify` checks the caller's chain. Institution admins need `audit:read` and see their tenant chain; platform principals need `platform:audit:read` and see the platform chain. The application role can append and read the ledger, and verification detects chain changes. A database owner can still rewrite it; signed external checkpoints are not implemented.

Newly published course versions store an immutable SHA-256 `contentHash`, returned by course detail and enrolment outline for that pinned version. The version-1 canonical encoding is fixed-field JSON (`encoding`, `outcomes`, `modules`): ordered arrays with explicit empty arrays; module fields `id`, `title`, `lessons`; lesson fields `id`, `title`, `kind`, `minutes`, `body`, using Go JSON string escaping. IDs are included; course identity, version number and publication metadata are excluded. Drafts and versions published before this feature omit the hash. Existing published content is not backfilled.

The API sweeps expired and orphaned login sessions at startup and hourly.

## Audit operations

For production upgrades, start PostgreSQL, run `make -C backend audit-migrate` with the owner DSN available to that one-shot command, run `make -C backend rbac-migrate` once, then deploy the API with only `LMS_AUDIT_DSN` set to the runtime role. The API must not receive `LMS_AUDIT_MIGRATE_DSN`, `LMS_AUDIT_OWNER_PASSWORD`, or `LMS_AUDIT_RUNTIME_PASSWORD`. On rollback, older API versions ignore the ledger; keep the ledger and its data.

Back up only the audit schema in PostgreSQL custom format and restore it into an empty database. Set `CONTAINER`, `DB`, and `OWNER` to select the source; `make check-audit-restore` uses defaults `lms-postgres`, `lms_audit`, and `lms_owner` (and `LMS_PG_PORT`, default `54329`, for verification):

```sh
CONTAINER="${CONTAINER:-lms-postgres}" DB="${DB:-lms_audit}" OWNER="${OWNER:-lms_owner}"
RESTORE_DB="${RESTORE_DB:-${DB}_restore_test}"
docker exec "$CONTAINER" pg_dump -U "$OWNER" -d "$DB" -n audit -Fc > lms-audit.dump
docker exec "$CONTAINER" createdb -U "$OWNER" "$RESTORE_DB"
docker exec -i "$CONTAINER" pg_restore -U "$OWNER" -d "$RESTORE_DB" --no-owner < lms-audit.dump
```

Run `make -C backend audit-verify` to verify every stored chain, including deleted tenants' chains. Run `make check-audit-restore` to compare source and restored row counts and verify the scratch restore; it drops its scratch database on exit. Keep the dump for recovery, and drop any manually created restore database after checking it. Retention and growth controls are deferred.

Deleting a tenant does not delete its audit chain. Since the API and startup scan only cover existing tenants, use this owner query to find intents without an outcome for the same chain and operation:

```sql
SELECT i.chain_id, i.operation_id FROM audit.events i
WHERE i.phase = 'intent' AND NOT EXISTS (
  SELECT 1 FROM audit.events o WHERE o.chain_id = i.chain_id
    AND o.operation_id = i.operation_id AND o.phase = 'outcome'
);
```

## Testing

- **Backend:** `make test` runs unit tests. `make test-integration` runs the integration suite against a real graph when `KUBECONFIG` points at a cluster with the CRDs and a clean platform. Root `make check-api` validates generated API output, `make typecheck-ui` runs TypeScript build checking, `make check` runs both, and `make check-dev-postgres` validates ledger persistence across container restart and migration.
- **End to end:** `make e2e` (with `make dev` running). A fresh tenant and its users/content are created through the public API and removed in teardown. An integration-only graph helper creates throwaway platform admins (including a flagged admin for password-change coverage) and removes them and their sessions afterwards; it uses `backend/.kubeconfig` or `KUBECONFIG`. `E2E_PLATFORM_PASSWORD`, or the first line of `backend/.demo-password` with `make e2e`, supplies the fixture platform password when available; otherwise the helper generates one. Existing platform accounts are not used.

## Notes

- `backend/.env`, `.kubeconfig`, `.demo-password`, `bin/`, logs, `node_modules` and `package-lock.json` are gitignored. Never commit secrets.
- Run `npm install` in `ui/` against the public registry (`ui/.npmrc` pins it).
- Until the framework tags (`nexus/v0.0.2`) are pushed, `backend/go.mod` resolves the framework from the sibling checkout via `replace`, so the backend only builds with that checkout next to this repo.
- The generated Nexus CRDs have no schema; `backend/cmd/crdtool` adds a permissive one so Kubernetes accepts them.
- Nexus `Add*` calls are idempotent and swallow "already exists", so uniqueness (emails, bootstrap) is enforced in the graph layer.
