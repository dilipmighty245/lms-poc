# Carbon LMS (lms-poc)

A multi-tenant learning management system. The Plan 01 sign-in and learning slice is built: a Go API on the Nexus graph and a React UI. Screens use stored records. Remaining hardening and design decisions, including administrator MFA, are tracked in [docs/gaps.md](docs/gaps.md#5-closed-implementation-gaps-and-remaining-gaps).

| Path | What |
| --- | --- |
| [docs/](docs/) | Architecture and the 11 module plans. Plan 01 is implemented. |
| [backend/](backend/) | Go API on the Nexus graph (generated client in `backend/build/`). |
| [ui/](ui/) | React + Vite + TypeScript + Tailwind + TanStack Query front end, and the Playwright e2e tests. |
| [scripts/](scripts/) | `dev.sh`, which `make dev` runs. |

## Quick start

Prerequisites: Go 1.27.3+ (matching the Go modules), Node 22.18.0+ (required by the pinned OpenAPI generator), Docker (running), `kind`, `kubectl`, and Git. The Nexus SDK and compiler source both use the published `nexus/v0.0.2` tag. Datamodel generation downloads the source into `backend/.tools/` and builds a versioned compiler there. No sibling framework checkout is required. The first build needs network access to GitHub and the Go module dependencies.

```sh
make dev        # generates the datamodel and .env, installs UI dependencies, starts the stack
```

`make dev` starts the Nexus kind cluster and CRDs, starts the audit PostgreSQL container (`lms-postgres`), builds and starts the API (`127.0.0.1:8090`) and the UI (`localhost:5180`), waits until both are healthy, prints the endpoints, and follows both logs. Ctrl-C stops only what it started. Set `LMS_RUN_DIR` to a separate directory when running a concurrent test stack; pass the same value to `make stop` to target its PID files.

Plain `make dev` automatically runs the equivalent of `make -C backend .env`: it creates `backend/.env` only when missing and preserves an existing file. Sign in with `LMS_DEFAULT_ADMIN_EMAIL` and `LMS_DEFAULT_ADMIN_PASSWORD` from that file. Each local development startup synchronizes the default administrator to that password and disables the mandatory password-change prompt for this development account. Restarting with the same `.env` preserves the password and matching sessions. If you delete/regenerate `.env`, or change this account's password through the UI, the next `make dev` resets this one administrator to the password in `.env` and revokes its old sessions. Institution accounts are unaffected. Password hashes cannot be converted back into plaintext; `.env` is the local development credential source.

No `LMS_ENV_FILE` setting is needed. To use another file, set `LMS_ENV_FILE` to an absolute path or a path relative to `backend/`; for example, `LMS_ENV_FILE=./.env make dev` selects the same default file. Generation, PostgreSQL setup, migrations, and the API all use that selected file. Its parent directory must already exist.

To create the optional Northfield demo accounts and content on a development installation, run in another shell:

```sh
make demo       # provisions a tenant, users and courses through the real HTTP API
```

The demo command needs the demo platform account's password when reusing an existing installation; see [Accounts](#accounts). To create your own institution instead, use the platform administrator workflow below.

The audit ledger lives in PostgreSQL (`postgres:18.7`, container `lms-postgres`, `127.0.0.1:54329`, named volume `lms-postgres-data`). `make stop` and Ctrl-C keep the cluster, database and credentials. **`make clean` deletes all local LMS data:** the kind cluster, PostgreSQL container/volume, `.env`, `.demo-password`, kubeconfig, generated clients/binaries, compiler cache, UI dependencies and run/test artifacts. Run `make dev` afterward for a fresh installation and generated password. Docker must be running for cleanup. Shared Docker images, Go/npm caches, other projects and source files are preserved. Custom cleanup paths must be inside this checkout; run directories must be under `.run/` or start with `.run-`.

`make dev` generates `backend/build/` before applying CRDs when the generated code is missing. After datamodel changes, run `make -C backend datamodel-build` and `make -C backend crds`; `make dev` also applies the CRDs at startup. Keep generated backend build output out of git.

To run a separate test stack alongside a developer's stack, use separate ports and run files:

```sh
LMS_ADDR=127.0.0.1:18090 UI_PORT=15180 \
VITE_API_PROXY_TARGET=http://127.0.0.1:18090 \
LMS_RUN_DIR="$PWD/.run/manual-check" ./scripts/dev.sh
```

Stop that stack with Ctrl-C in its terminal, or `LMS_RUN_DIR="$PWD/.run/manual-check" make stop` from the repo root. The default `make stop` targets the default run directory.

## Make targets (repo root)

| Command | What it does |
| --- | --- |
| `make dev` | Start the graph, API and UI; print endpoints; follow logs. |
| `make stop` | Stop the processes started by `make dev` (from another shell). |
| `make clean` | Delete all local LMS records, cluster/database storage, credentials and generated files. |
| `make demo` | Seed a demo tenant, users and courses via the API. Needs the stack running. |
| `make e2e` | Playwright learner and admin journeys against the running stack. |
| `make test` | Backend unit tests (RBAC matrix, route-policy coverage). |
| `make test-integration` | Real kind/PostgreSQL integration tests with the race detector; loads `backend/.env`. |
| `make generate-api` | Regenerate the UI client/types from `backend/api/openapi.yaml`. |
| `make check-api` | Compare generated API output with the committed client. |
| `make typecheck-ui` | TypeScript build check. |
| `make check` | Run `check-api` and `typecheck-ui`. |
| `make check-audit-restore` | Back up and restore the audit schema in a temporary database, then verify it. |
| `make check-dev-postgres` | Check ledger persistence across a PostgreSQL container restart; development only. |

Backend-only targets live in [backend/Makefile](backend/Makefile): `datamodel-build`, `cluster`, `crds`, `build`, `run`, `test`, `test-integration`, `demo`, `audit-migrate`, `audit-verify` and `rbac-migrate`. On an existing install, run `make -C backend rbac-migrate` once to add `audit:read` to each tenant's `institution_admin` role; it leaves roles already current unchanged. The root `generate-api` regenerates the UI client; `check-api` checks generated output, `typecheck-ui` runs `npx tsc -b`, `check` runs both, and `check-dev-postgres` checks real ledger persistence across a local dev database restart; it restarts the database container and is dev-only. `check-audit-restore` validates an audit-schema backup and restore.

## Accounts

| Account | Role | Notes |
| --- | --- | --- |
| Configured `LMS_DEFAULT_ADMIN_EMAIL` | Platform admin | With `make dev`, uses `LMS_DEFAULT_ADMIN_PASSWORD` from `.env` on every startup. Provisions and deletes institutions. |
| `platform@northfield.example` | Demo platform admin | Created by `make demo` through the one-time bootstrap endpoint, if bootstrap has not already happened. |
| `admin@northfield.example` | Institution admin | Created by `make demo`. Manages people and roles. |
| `author@`, `teacher@`, `student1@`, `student2@northfield.example` | Content author, teacher, learners | Created by `make demo`. |

The demo command uses `LMS_DEMO_PASSWORD` when supplied; otherwise it generates and prints a password for that run. It does **not** save `backend/.demo-password` or reset existing accounts. When rerunning, supply a password accepted by the existing demo accounts; changed passwords are not reset. If bootstrap already belongs to a different account, `make demo` cannot create its expected platform account. `LMS_DEMO_DOMAIN` changes the demo email domain (default `northfield.example`), and `LMS_URL` selects the API base URL (default `http://127.0.0.1:8090`).

`backend/.demo-password` is an optional, gitignored local convenience file whose first line is used by `make e2e` when no `E2E_PLATFORM_PASSWORD` is provided. Its contents do not automatically apply to institutions provisioned through the UI.

Outside the explicit `make dev` workflow, a newly created environment-seeded default admin must change its password before using the platform. `/api/me` returns `mustChangePassword`; while true, the API allows only identity lookup, password change, logout and refresh. `POST /api/auth/password/change` verifies the current password, enforces the password policy, rejects reuse and revokes every other session. Incorrect current passwords count toward the login lockout, and the endpoint shares login rate limits. Normal API startup never overwrites an existing admin; bootstrap and provisioned admins are not flagged. Only the local development launcher invokes `dev-admin-sync`, before the API is running; production startup does not use it.

A platform admin cannot see an institution's people or learner data (by design). To manage people, sign in as an institution admin.

### Provision an institution and sign in to it

1. Sign in as the platform admin and open **Institutions**.
2. Enter **Institution name**, **Short name**, optional **Country code**, **Administrator name**, **Administrator email** and **Initial password (12+ chars)**. Click **Provision institution**.
3. Keep the administrator email and password you entered. They are the credentials for that institution's first administrator.
4. Sign out, then use the same login page with that administrator email and password. The email identifies the institution automatically; there is no institution selector or platform-admin impersonation step.

For an existing institution such as GMS, use the administrator email and current password supplied for that institution. Changing the platform seed settings or rerunning the demo does not reset its credentials. A forgotten-password or platform-admin password-reset flow is not implemented yet.

### Create teachers, students and other institution users

While signed in as an institution admin, open **People & roles**. Enter **Email**, **Name** and an **Initial password** of at least 12 characters, select **Role**, then click **Add person**. The new user can sign in on the same login page immediately. Email addresses must be unique across the installation.

| Role in the form | Current access |
| --- | --- |
| Student | Browse published courses, self-enrol, complete lessons and view own progress. |
| Teacher | Read courses, lessons and enrolments within the assigned scope. |
| Content author | Create, edit and publish courses. |
| Institution admin | Manage institution users, roles, content and tenant audit access. |

The form creates institution-wide role bindings. Course-scoped bindings are supported through the role-assignment API. Examiner, Lab Admin and Parent/Mentor roles are defined but have no permissions in this slice, so the form hides them. Editing an existing user's roles is currently an API operation; the page lists those roles but has no role-edit controls.

## Configuration

`backend/.env` is created on first run with fresh random secrets. Variables:

| Variable | Purpose |
| --- | --- |
| `LMS_SIGNING_KEY` | Ed25519 seed for access tokens. Required. The service refuses to start without it; there is no default. |
| `LMS_BOOTSTRAP_TOKEN` | One-time secret for creating the first platform admin (`POST /api/platform/bootstrap`). |
| `LMS_DEFAULT_ADMIN_EMAIL`, `_NAME`, `_PASSWORD` | Default platform admin. `make dev` synchronizes this account's password; normal API startup creates it only if absent. |
| `LMS_COOKIE_SECURE` | `false` only for local HTTP development. |
| `LMS_ADDR` | API listen address (default `127.0.0.1:8090`). |
| `UI_PORT`, `VITE_API_PROXY_TARGET` | UI port and API proxy target for the dev script. Set both when using a separate test stack. |
| `LMS_RUN_DIR` | Dev-stack logs and PID files (default `.run/`); also used by `make stop`. |
| `LMS_ENV_FILE` | Optional env file, default `backend/.env`. Relative paths resolve from `backend/` for Make targets and scripts. |
| `KUBECONFIG` | Cluster that hosts the Nexus graph. |
| `LMS_AUDIT_DSN` | Audit database, runtime role `lms_runtime` (insert and select only). Required; the API refuses to start without a reachable database. |
| `LMS_AUDIT_MIGRATE_DSN` | Audit database, owner role `lms_owner`. Used only by the one-shot migrate command and by tests, never by the API. |
| `LMS_AUDIT_VERIFY_DSN` | Optional audit-verification connection override; `audit-verify` otherwise uses `LMS_AUDIT_DSN`. |
| `LMS_AUDIT_OWNER_PASSWORD`, `LMS_AUDIT_RUNTIME_PASSWORD` | Role passwords, generated into `backend/.env` by `scripts/postgres.sh env`. |

Audit events are written to PostgreSQL before protected changes. If the audit write fails, the request fails closed with HTTP 503; an intent without its later outcome is unresolved and can be queried with `unresolved=true`. `GET /api/audit/events` lists events and `GET /api/audit/verify` checks the caller's chain. Institution admins need `audit:read` and see their tenant chain; platform principals need `platform:audit:read` and see the platform chain. The application role can append and read the ledger, and verification detects chain changes. A database owner can still rewrite it; signed external checkpoints are not implemented.

Newly published course versions store an immutable SHA-256 `contentHash`, returned by course detail and enrolment outline for that pinned version. The version-1 canonical encoding is fixed-field JSON (`encoding`, `outcomes`, `modules`): ordered arrays with explicit empty arrays; module fields `id`, `title`, `lessons`; lesson fields `id`, `title`, `kind`, `minutes`, `body`, using Go JSON string escaping. IDs are included; course identity, version number and publication metadata are excluded. Drafts and versions published before this feature omit the hash. Existing published content is not backfilled.

The API sweeps expired and orphaned login sessions at startup and hourly.

All application update paths in `backend/internal/graph` use typed-clientset merge patches. The enrolment activity path preserves the enrolment and its completion children on a rejected update. Generated Nexus `Update` helpers are not called by the application; their error behavior can delete objects.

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

- **Backend:** `make test` runs DB-free unit tests. `make test-integration` loads `backend/.env` and runs `go test -tags integration -race -count=1 ./internal/... ./cmd/...` from `backend/`, against the real kind graph and PostgreSQL. The cluster needs current CRDs and the database needs the audit migrations. Tests use their own fixtures; the legacy bootstrap-dependent RBAC test skips on an already bootstrapped cluster. On a shared cluster, preserve developer records/sessions, run on a quiet stack, and compare institution/admin/session counts before and after. Root `make check` checks generated API output and UI types; `make check-dev-postgres` restarts the development database container to check persistence.
- **End to end:** `make e2e` (with `make dev` running). A fresh tenant and its users/content are created through the public API and removed in teardown. An integration-only graph helper creates throwaway platform admins (including a flagged admin for password-change coverage) and removes them and their sessions afterwards; it uses `backend/.kubeconfig` or `KUBECONFIG`. `E2E_PLATFORM_PASSWORD`, or the first line of `backend/.demo-password` with `make e2e`, supplies the fixture platform password when available; otherwise the helper generates one. Existing platform accounts are not used.

For the isolated stack above, run `E2E_UI_URL=http://localhost:15180 E2E_API_URL=http://127.0.0.1:18090 make e2e`. Install Chromium first if needed with `(cd ui && npx playwright install chromium)`. Login and password-change requests share a 20-attempts-per-minute IP limit; allow a minute between repeated suites. Crash-boundary integration tests deliberately leave unresolved audit intents, which verification reports separately from broken chains; preserve that history.

## Notes

- `backend/.env`, `.kubeconfig`, `.demo-password`, `bin/`, logs, `node_modules` and `package-lock.json` are gitignored. Never commit secrets.
- Run `npm install` in `ui/` against the public registry (`ui/.npmrc` pins it).
- Framework dependencies are pinned to published release tags. `backend/go.mod` keeps only the local datamodel replacement; `backend/.tools/` caches the downloaded compiler source and binary and stays out of git.
- The generated Nexus CRDs have no schema; `backend/cmd/crdtool` adds a permissive one so Kubernetes accepts them.
- Nexus `Add*` calls are idempotent and swallow "already exists", so uniqueness (emails, bootstrap) is enforced in the graph layer.
