.PHONY: datamodel-build cluster crds build test test-integration run demo audit-migrate audit-verify rbac-migrate dev-admin-sync

KIND_CLUSTER ?= lms
ENV_FILE := $(abspath $(or $(LMS_ENV_FILE),.env))
export LMS_ENV_FILE := $(ENV_FILE)

datamodel-build:
	./scripts/build_datamodel.sh

cluster:
	kind get clusters | grep -qx $(KIND_CLUSTER) || kind create cluster --name $(KIND_CLUSTER) --wait 120s
	kind get kubeconfig --name $(KIND_CLUSTER) > .kubeconfig && chmod 600 .kubeconfig

crds: cluster
	go run ./cmd/crdtool | kubectl --kubeconfig .kubeconfig apply -f -

build:
	go build -o bin/api ./cmd/api
	go build -o bin/demo ./cmd/demo
	go build -o bin/audit-migrate ./cmd/audit-migrate

audit-migrate:
	set -a; . "$(ENV_FILE)" && { set +a; go run ./cmd/audit-migrate; }

audit-verify:
	set -a; . "$(ENV_FILE)" && { set +a; go run ./cmd/audit-verify; }

rbac-migrate:
	set -a; . "$(ENV_FILE)" && { set +a; go run ./cmd/rbac-migrate; }

dev-admin-sync:
	set -a; . "$(ENV_FILE)" && { set +a; LMS_DEV_ADMIN_SYNC=1 go run ./cmd/dev-admin-sync; }

test:
	go test ./internal/...

INTEGRATION_PACKAGES ?= ./internal/... ./cmd/...
test-integration:
	@test -f "$(ENV_FILE)" || { echo "$(ENV_FILE) is required for integration tests" >&2; exit 1; }
	set -a; . "$(ENV_FILE)" && { set +a; go test -tags integration -race -count=1 $(INTEGRATION_PACKAGES); }

# Secrets live in .env (gitignored): LMS_SIGNING_KEY, LMS_BOOTSTRAP_TOKEN, KUBECONFIG,
# LMS_DEFAULT_ADMIN_* (the default platform admin, seeded at API startup), and the audit ledger
# settings LMS_AUDIT_* (appended by scripts/postgres.sh env).
.env: $(ENV_FILE)

$(ENV_FILE):
	umask 077; printf 'LMS_SIGNING_KEY=%s\nLMS_BOOTSTRAP_TOKEN=%s\nLMS_COOKIE_SECURE=false\nKUBECONFIG=%s/.kubeconfig\nLMS_DEFAULT_ADMIN_EMAIL=admin@saurient.com\nLMS_DEFAULT_ADMIN_NAME="Santosh Samudrala"\nLMS_DEFAULT_ADMIN_PASSWORD=%s\n' \
		"$$(go run ./cmd/api keygen)" "$$(openssl rand -hex 16)" "$$(pwd)" "$$(openssl rand -hex 12)" > "$(ENV_FILE)" && chmod 600 "$(ENV_FILE)"
	LMS_ENV_FILE="$(ENV_FILE)" ../scripts/postgres.sh env

run: build .env
	set -a; . "$(ENV_FILE)" && { set +a; env -u LMS_AUDIT_MIGRATE_DSN -u LMS_AUDIT_OWNER_PASSWORD -u LMS_AUDIT_RUNTIME_PASSWORD ./bin/api; }

demo: build
	set -a; . "$(ENV_FILE)" && { set +a; ./bin/demo; }
