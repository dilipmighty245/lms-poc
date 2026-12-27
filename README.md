# Carbon LMS (lms-poc)

| Path | What |
| --- | --- |
| [docs/](docs/) | Architecture and the 11 module plans. Plan 01 is being built. |
| [backend/](backend/) | Go API on the Nexus graph (generated client in `backend/build/`). |
| [ui/](ui/) | React + Vite + TypeScript + Tailwind front end. |

## Run locally (plan 01)

Prerequisites: Go, Node 20+, Docker, `kind`, `kubectl`, and the sibling checkout
`../graph-framework-for-microservices` (Nexus compiler and runtime).

```sh
cd backend
make datamodel-build      # compile the Nexus datamodel into build/
make crds                 # kind cluster + CRDs (Nexus runs on Kubernetes CRDs)
make run                  # API on 127.0.0.1:8090 (creates .env with fresh secrets)
make demo                 # in another shell: provisions a tenant, users, courses via the real API

cd ../ui
npm install
npm run dev               # http://localhost:5180
```

There is no mock data: `make demo` calls the same HTTP API a real operator would.

## Notes

- `backend/.env`, `.kubeconfig` and `.demo-password` are local secrets and gitignored.
- The service refuses to start without `LMS_SIGNING_KEY`; there is no default.
- Until the framework tags (`nexus/v0.0.2`) are pushed, `backend/go.mod` resolves the framework from the sibling checkout via `replace`.
