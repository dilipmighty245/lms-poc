.PHONY: dev stop clean demo e2e test test-integration generate-api check-api check-dev-postgres check-audit-restore typecheck-ui check

generate-api:
	@cd ui && npx openapi-ts -f openapi-ts.config.ts && node scripts/generate-operations.mjs

check-api:
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	  cd ui && npx openapi-ts -f openapi-ts.config.ts -o "$$tmp" && \
	  node scripts/generate-operations.mjs "$$tmp/operations.gen.ts" && \
	  diff -ru src/generated "$$tmp"

typecheck-ui:
	@cd ui && npx tsc -b

check-dev-postgres:
	@./scripts/check-dev-postgres.sh

check-audit-restore:
	@./scripts/check-audit-restore.sh

check: check-api typecheck-ui

# Start Nexus (kind), the API and the UI; print endpoints; follow logs.
dev:
	@./scripts/dev.sh

# Delete all local LMS data, credentials, cluster, database and generated files.
clean:
	@./scripts/clean.sh

# Stop only the processes started by `make dev` (recorded in .run/*.pid). The audit
# PostgreSQL container (lms-postgres) and its volume are deliberately left running.
stop:
	@run="$${LMS_RUN_DIR:-.run}"; for f in "$$run/api.pid" "$$run/ui.pid"; do \
	  if [ -s "$$f" ]; then kill "$$(cat "$$f")" 2>/dev/null && echo "stopped $$(basename "$$f" .pid)"; fi; \
	done; true

# Provision a tenant, users and courses through the real API.
demo:
	@$(MAKE) -s -C backend demo

test:
	@$(MAKE) -s -C backend test

test-integration:
	@$(MAKE) -s -C backend test-integration

# Playwright journeys against the running stack (`make dev`). Throwaway platform
# admins come from the integration-only graph helper; tenant fixtures use the API.
# The fixture password may come from E2E_PLATFORM_PASSWORD or the local demo setup.
e2e:
	@cd ui && \
	E2E_PLATFORM_PASSWORD="$${E2E_PLATFORM_PASSWORD:-$$(head -n1 ../backend/.demo-password 2>/dev/null)}" \
	npx playwright test
