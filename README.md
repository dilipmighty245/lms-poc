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

`make dev` starts the Nexus kind cluster and CRDs, builds and starts the API (`127.0.0.1:8090`) and the UI (`localhost:5180`), waits until both are healthy, prints the endpoints, and follows both logs. Ctrl-C stops only what it started.

On first run, in another shell:

```sh
make demo       # provisions a tenant, users and courses through the real HTTP API
```

If `backend/build/` is missing, `make dev` generates it. To regenerate after changing the datamodel: `make -C backend datamodel-build`.

## Make targets (repo root)

| Command | What it does |
| --- | --- |
| `make dev` | Start the graph, API and UI; print endpoints; follow logs. |
| `make stop` | Stop the processes started by `make dev` (from another shell). |
| `make demo` | Seed a demo tenant, users and courses via the API. Needs the stack running. |
| `make e2e` | Playwright learner and admin journeys against the running stack. |
| `make test` | Backend unit tests (RBAC matrix, route-policy coverage). |

Backend-only targets live in [backend/Makefile](backend/Makefile): `datamodel-build`, `cluster`, `crds`, `build`, `run`, `test`, `demo`.

## Accounts

| Account | Role | Notes |
| --- | --- | --- |
| `admin@saurient.com` (Santosh Samudrala) | Platform admin | Seeded at API startup. Provisions and deletes institutions. Password: `LMS_DEFAULT_ADMIN_PASSWORD` in `backend/.env`. |
| `admin@northfield.example` | Institution admin | Created by `make demo`. Manages people and roles. |
| `author@`, `teacher@`, `student1@`, `student2@northfield.example` | Content author, teacher, learners | Created by `make demo`. |

All `make demo` accounts share the password printed by `make demo` and saved to `backend/.demo-password`.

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

## Testing

- **Backend:** `make test` runs unit tests. The integration suite runs against a real graph when `KUBECONFIG` points at a cluster with the CRDs and a clean platform (it skips otherwise): `KUBECONFIG=... go test ./internal/httpapi -run TestRBAC` from `backend/`. It checks cross-tenant isolation, RBAC, privilege escalation, last-admin protection, duplicate emails, lockout and tenant deletion.
- **End to end:** `make e2e` (with `make dev` running). Fixtures are created through the public API, a fresh tenant per run, and removed in teardown. It signs in as the platform admin from `backend/.demo-password` or `E2E_PLATFORM_EMAIL` / `E2E_PLATFORM_PASSWORD`, so run `make demo` once first.

## Notes

- `backend/.env`, `.kubeconfig`, `.demo-password`, `bin/`, logs, `node_modules` and `package-lock.json` are gitignored. Never commit secrets.
- Run `npm install` in `ui/` against the public registry (`ui/.npmrc` pins it).
- Until the framework tags (`nexus/v0.0.2`) are pushed, `backend/go.mod` resolves the framework from the sibling checkout via `replace`, so the backend only builds with that checkout next to this repo.
- The generated Nexus CRDs have no schema; `backend/cmd/crdtool` adds a permissive one so Kubernetes accepts them.
- Nexus `Add*` calls are idempotent and swallow "already exists", so uniqueness (emails, bootstrap) is enforced in the graph layer.
- Audit events go to the structured log for now; a durable audit store is plan decision D1.
