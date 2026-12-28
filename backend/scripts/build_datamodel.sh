#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRAMEWORK_VERSION="v0.0.2"
FRAMEWORK_TAG="nexus/${FRAMEWORK_VERSION}"
FRAMEWORK_DIR="${REPO_ROOT}/.tools/framework-${FRAMEWORK_VERSION}"
COMPILER_DIR="${FRAMEWORK_DIR}/compiler"
DATAMODEL_DIR="${REPO_ROOT}/datamodel"
BUILD_DIR="${REPO_ROOT}/build"
MODULE_PATH="lms-poc/build"

echo "==> [1/6] Preparing datamodel and compiler (${FRAMEWORK_TAG})..."
if [ ! -d "${FRAMEWORK_DIR}" ]; then
  mkdir -p "${REPO_ROOT}/.tools"
  (
    framework_tmp="$(mktemp -d "${REPO_ROOT}/.tools/framework-download.XXXXXX")"
    trap 'rm -rf "${framework_tmp}"' EXIT
    git -c advice.detachedHead=false clone --quiet --depth 1 --single-branch --branch "${FRAMEWORK_TAG}" \
      https://github.com/dilipmighty245/graph-framework-for-microservices.git \
      "${framework_tmp}/source"
    mv "${framework_tmp}/source" "${FRAMEWORK_DIR}"
  )
fi

NEXUS_SDK_BIN="${REPO_ROOT}/.tools/nexus-sdk-${FRAMEWORK_VERSION}"
if [ ! -x "${NEXUS_SDK_BIN}" ]; then
  mkdir -p "${REPO_ROOT}/.tools"; echo "    Building nexus-sdk compiler binary..."
  (cd "${COMPILER_DIR}" && go build -o "${NEXUS_SDK_BIN}" ./cmd/nexus-sdk)
fi

echo "==> [2/6] Scaffolding build output directory..."
rm -rf "${BUILD_DIR}"
mkdir -p "${BUILD_DIR}/crds"
cp -r "${COMPILER_DIR}/_generated_base_structure/"* "${BUILD_DIR}/"

echo "==> [3/6] Running Nexus SDK compiler on datamodel..."
CRD_MODULE_PATH="${MODULE_PATH}/" "${NEXUS_SDK_BIN}" \
  -dsl "${DATAMODEL_DIR}" \
  -config-file "${DATAMODEL_DIR}/nexus.yaml" \
  -crd-output "${BUILD_DIR}" \
  -log-level ERROR

echo "==> [4/6] Running Kubernetes code-generator (clientset, listers, informers)..."
API_NAMES="$(cat "${BUILD_DIR}/api_names.sh" | sed -E 's/API_NAMES="([^"]+)"/\1/')"
export GOPATH="$(go env GOPATH)"
MODULE_CACHE="$(go env GOMODCACHE)"

# A fresh machine has none of the generator's legacy input modules cached.
go mod download k8s.io/code-generator@v0.26.3 k8s.io/apimachinery@v0.26.3 \
  k8s.io/api@v0.26.3 k8s.io/client-go@v0.29.2

# Prepare GOPATH link for k8s generator
mkdir -p "${GOPATH}/src/lms-poc" "${GOPATH}/src/k8s.io"
rm -rf "${GOPATH}/src/lms-poc/build" "${GOPATH}/src/nexustempmodule"
cp -r "${BUILD_DIR}" "${GOPATH}/src/lms-poc/build"
ln -sf "${GOPATH}/src/lms-poc/build" "${GOPATH}/src/nexustempmodule"

rm -rf "${GOPATH}/src/k8s.io/apimachinery" "${GOPATH}/src/k8s.io/api" "${GOPATH}/src/k8s.io/client-go"
ln -s "${MODULE_CACHE}/k8s.io/apimachinery@v0.26.3" "${GOPATH}/src/k8s.io/apimachinery"
ln -s "${MODULE_CACHE}/k8s.io/api@v0.26.3" "${GOPATH}/src/k8s.io/api"
ln -s "${MODULE_CACHE}/k8s.io/client-go@v0.29.2" "${GOPATH}/src/k8s.io/client-go"

CODEGEN_SCRIPT="${MODULE_CACHE}/k8s.io/code-generator@v0.26.3/generate-groups.sh"
BOILERPLATE="${COMPILER_DIR}/pkg/openapi_generator/openapi/boilerplate.go.txt"

GO111MODULE=off bash "${CODEGEN_SCRIPT}" all \
  "${MODULE_PATH}/client" \
  "${MODULE_PATH}/apis" \
  "${API_NAMES}" \
  --go-header-file "${BOILERPLATE}" \
  --output-base "${GOPATH}/src"

echo "==> [5/6] Syncing generated client code back to repository..."
cp -r "${GOPATH}/src/lms-poc/build/"* "${BUILD_DIR}/"

# Replace module imports
find "${BUILD_DIR}" -type f -name "*.go" -exec sed -i.bak -e "s|nexustempmodule/|${MODULE_PATH}/|g" {} +

# GraphQL server is not used by this backend
rm -rf "${BUILD_DIR}/nexus-gql"

# Fix Go 1.24+ non-constant format string vet rule in generated client
if [ -f "${BUILD_DIR}/nexus-client/client.go" ]; then
  sed -i.bak -e 's|fmt.Sprintf("parent found (event loop is stalled) " + nc.DisplayName())|fmt.Sprintf("parent found (event loop is stalled) %s", nc.DisplayName())|g' "${BUILD_DIR}/nexus-client/client.go"
  sed -i.bak -e 's|logger\.Fatalf("\[Get\([a-zA-Z]*\)ByName\] Getting version of Object: %s failed with error %v"|logger.Debugf("[Get\1ByName] Getting version of Object: %s failed with error %v"|g' "${BUILD_DIR}/nexus-client/client.go"
  sed -i.bak -e 's|logger\.Fatalf("\[Get\([a-zA-Z]*\)ByName\] Getting version of Object: %s in write cache failed with error %v"|logger.Debugf("[Get\1ByName] Getting version of Object: %s in write cache failed with error %v"|g' "${BUILD_DIR}/nexus-client/client.go"
fi

find "${BUILD_DIR}" -type f -name '*.bak' -delete

echo "==> [6/6] Verifying Go compilation of generated client..."
(cd "${REPO_ROOT}" && go build -v ./build/nexus-client ./build/client/... ./build/apis/... ./build/helper ./build/common > /dev/null)

echo "==> SUCCESS: Nexus datamodel compiled successfully into ${BUILD_DIR}/"
echo "    - CRDs:            ${BUILD_DIR}/crds/"
echo "    - Nexus Client:    ${BUILD_DIR}/nexus-client/"
echo "    - K8s Client:      ${BUILD_DIR}/client/"
echo "    - K8s APIs:        ${BUILD_DIR}/apis/"
