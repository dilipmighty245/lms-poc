.PHONY: datamodel-build cluster crds build test run demo

KIND_CLUSTER ?= lms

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

test:
	go test ./internal/...

# Secrets live in .env (gitignored): LMS_SIGNING_KEY, LMS_BOOTSTRAP_TOKEN, KUBECONFIG,
# LMS_DEFAULT_ADMIN_* (the default platform admin, seeded at API startup).
.env:
	printf 'LMS_SIGNING_KEY=%s\nLMS_BOOTSTRAP_TOKEN=%s\nLMS_COOKIE_SECURE=false\nKUBECONFIG=%s/.kubeconfig\nLMS_DEFAULT_ADMIN_EMAIL=admin@saurient.com\nLMS_DEFAULT_ADMIN_NAME="Santosh Samudrala"\nLMS_DEFAULT_ADMIN_PASSWORD=%s\n' \
		"$$(go run ./cmd/api keygen)" "$$(openssl rand -hex 16)" "$$(pwd)" "$$(openssl rand -hex 12)" > .env && chmod 600 .env

run: build .env
	set -a; . ./.env; set +a; ./bin/api

demo: build
	set -a; . ./.env; set +a; ./bin/demo
