.DEFAULT_GOAL := build
GO := GOTOOLCHAIN=go1.27.5 go
CONTROLLER_GEN := sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0
ENVTEST := sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.25.3
INDEX := https://raw.githubusercontent.com/kubernetes-sigs/controller-tools/9fc0e5d79909a49a48698ca4fd58cc144afb195b/envtest-releases.yaml
KUSTOMIZE := sigs.k8s.io/kustomize/kustomize/v5@v5.8.3
SCHEMA := ./tests/integration/v1alpha1
API := ./api/v1alpha1
CRDS := ./config/crd/bases

.PHONY: generate manifests tools check test-integration render-manager build run docker-build docker-oci build-metadata print-build-metadata
VERSION ?= dev
ifeq ($(VERSION),dev)
GIT_COMMIT ?= $(shell git rev-parse HEAD)
endif
GIT_COMMIT ?=
COMMIT_DATE := $(shell TZ=UTC git show -s --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ HEAD)
BUILD_DATE ?= $(COMMIT_DATE)
IMAGE ?= paas-engine/operator:dev
OCI_ARCHIVE ?= /tmp/paas-operator.oci.tar
export VERSION GIT_COMMIT BUILD_DATE IMAGE OCI_ARCHIVE
export SOURCE_DATE_EPOCH := $(shell git show -s --format=%ct HEAD)
export COMMIT_DATE
BUILDINFO := github.com/mirzawho/paas-engine/modules/operator/internal/buildinfo

.PHONY: help
help:
	@echo 'make build or make docker-build (IMAGE=paas-engine/operator:dev)'
	@echo 'make docker-oci exports both platforms (OCI_ARCHIVE=/tmp/paas-operator.oci.tar)'
	@echo 'VERSION=dev defaults to the current commit. For a release, supply VERSION and full GIT_COMMIT.'
	@echo 'BUILD_DATE defaults to the UTC commit timestamp. Both identity inputs must match HEAD.'

build-metadata:
	@inputs=$$(git status --porcelain --untracked-files=all --ignored=matching -- go.mod go.sum api internal cmd/manager Makefile Dockerfile .dockerignore) && \
		test -z "$$inputs" || { echo "Build inputs must match the committed source" >&2; exit 1; }
	@test -n "$$GIT_COMMIT" && test "$$GIT_COMMIT" = "$$(git rev-parse HEAD)" && \
		test -n "$$BUILD_DATE" && test "$$BUILD_DATE" = "$$COMMIT_DATE" || \
		{ echo "GIT_COMMIT and BUILD_DATE must match HEAD" >&2; exit 1; }
	@case "$$VERSION" in ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*) echo "Invalid VERSION" >&2; exit 1 ;; esac
	@test "$${#VERSION}" -le 64 || { echo "VERSION exceeds 64 characters" >&2; exit 1; }

print-build-metadata: build-metadata
	@printf "epoch=%s\ndate=%s\n" "$$SOURCE_DATE_EPOCH" "$$BUILD_DATE"

BUILD_ARGS := --build-arg SOURCE_DATE_EPOCH --build-arg VERSION --build-arg GIT_COMMIT --build-arg BUILD_DATE

docker-oci: build-metadata
	@docker buildx build --platform linux/amd64,linux/arm64 --provenance=false $(BUILD_ARGS) \
		--output "type=oci,dest=$$OCI_ARCHIVE,rewrite-timestamp=true" .

docker-build: build-metadata
	@docker buildx build --output type=docker,rewrite-timestamp=true $(BUILD_ARGS) --tag "$$IMAGE" .

build: build-metadata
	GOWORK=off GOFLAGS= GOENV=off $(GO) build -mod=readonly -trimpath -buildvcs=false -ldflags="-X $(BUILDINFO).version=$$VERSION -X $(BUILDINFO).gitCommit=$$GIT_COMMIT -X $(BUILDINFO).buildDate=$$BUILD_DATE" -o bin/manager ./cmd/manager

run:
	$(GO) run ./cmd/manager $(ARGS)

generate:
	$(GO) run $(CONTROLLER_GEN) object paths=$(API)
	$(GO) run $(CONTROLLER_GEN) object crd paths=$(SCHEMA) output:crd:dir=$(SCHEMA)

.PHONY: bundle render-bundle
bundle:
	@../../scripts/release/build-bundle.sh --image "$$IMAGE" --version "$$VERSION" --output dist/install.yaml

render-bundle:
	@$(GO) run $(KUSTOMIZE) build config/default

render-manager:
	@$(GO) run $(KUSTOMIZE) build config/manager

manifests:
	$(GO) run $(CONTROLLER_GEN) crd paths=$(API) output:crd:dir=$(CRDS)
	$(GO) run $(CONTROLLER_GEN) rbac:roleName=paas-engine-operator paths=./internal/controller output:rbac:dir=./config/rbac
	$(GO) run $(CONTROLLER_GEN) rbac:roleName=paas-engine-operator-system paths=./internal/rbac output:rbac:dir=./config/rbac/system

tools:
	$(GO) run $(CONTROLLER_GEN) --version
	$(GO) run $(KUSTOMIZE) version
	$(GO) run $(ENVTEST) list --index $(INDEX) 1.37.0

check:
	$(GO) mod tidy -diff
	$(GO) mod verify
	$(GO) vet ./...
	$(GO) test ./tests/integration -run '^TestInputParsing$$' -count=1
	$(GO) test ./api/v1alpha1 ./internal/buildinfo ./cmd/manager -count=1
	$(GO) test ./internal/validation ./internal/webhook ./internal/config ./internal/controller ./internal/manager -count=1
	$(MAKE) generate manifests
	git diff --exit-code -- $(SCHEMA) $(API)/zz_generated.deepcopy.go $(CRDS) config/rbac/role.yaml config/rbac/system/role.yaml
	$(GO) run $(KUSTOMIZE) build config/crd >/dev/null
	$(GO) run $(KUSTOMIZE) build config/webhook >/dev/null
	$(MAKE) --no-print-directory -s render-bundle | python3 ../../scripts/release/validate-bundle.py /dev/stdin
	bash tests/image/fixtures_test.sh
	$(GO) test -tags=e2e ./tests/e2e -run '^TestReconciliationLog$$' -count=1
	$(MAKE) test-integration

test-integration:
	@assets="$$($(GO) run $(ENVTEST) use --index $(INDEX) -p path 1.37.0)" && \
		KUBEBUILDER_ASSETS="$$assets" $(GO) test ./tests/integration -run '^(TestSchemaSpike|TestApplicationAPI|TestApplicationAdmission|TestApplicationProbeAdmission|TestApplicationScaling|TestNativeScale|TestKubectlApply|TestManager.*|TestNamespaces.*|TestOwnership.*|TestDeployment.*|TestServiceReconcile|TestStatusSubresource|TestStatusConflict)$$' -count=1 -timeout=8m

# Optional developer binaries live outside the module dependency graph.
DEV_BIN := $(abspath ../../.tools/bin)
GRAPHIFY := graphifyy==0.9.100
KIND_NODE_IMAGE := kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
DEV_TOOLS := golang.org/x/tools/gopls@v0.25.0 \
	honnef.co/go/tools/cmd/staticcheck@v0.8.2 \
	golang.org/x/vuln/cmd/govulncheck@v1.11.0 \
	sigs.k8s.io/kind@v0.33.0 \
	gotest.tools/gotestsum@v1.13.0 \
	github.com/go-delve/delve/cmd/dlv@v1.28.0

.PHONY: dev-tools dev-versions
dev-versions:
	@printf "%s\n" $(DEV_TOOLS) $(GRAPHIFY) $(KIND_NODE_IMAGE)

dev-tools:
	@set -eu; failed=0; suffix=$$($(GO) env GOEXE); \
	dir="$(DEV_BIN)"; \
	if test -L "$$dir" || test -L "$$(dirname "$$dir")"; then \
		printf 'Refusing symbolic link in tool directory: %s\n' "$$dir" >&2; exit 1; \
	fi; \
	mkdir -p "$$dir"; \
	for spec in $(DEV_TOOLS); do \
		pkg=$${spec%@*}; version=$${spec##*@}; bin="$$dir/$${pkg##*/}$$suffix"; \
		if test -L "$$bin" || test -e "$$bin"; then \
			state=conflict; \
			if ! test -L "$$bin" && test -f "$$bin" && test -x "$$bin" && \
				info=$$($(GO) version -m "$$bin" 2>/dev/null); then \
				state=$$(printf '%s\n' "$$info" | awk -v pkg="$$pkg" -v version="$$version" '\
					$$1 == "path" && $$2 == pkg { found = 1 } \
					$$1 == "mod" && ($$2 == pkg || index(pkg, $$2 "/") == 1) && $$3 ~ /^v[0-9]/ { installed = $$3 } \
					END { print !found || !installed ? "conflict" : (installed == version ? "reuse" : "update") }'); \
			fi; \
			case "$$state" in \
				reuse) printf 'Reusing %s\n' "$$spec"; continue ;; \
				update) ;; \
				*) printf 'Tool collision at %s for %s; existing entry preserved\n' "$$bin" "$$spec" >&2; \
					failed=1; continue ;; \
			esac; \
		fi; \
		GOBIN="$$dir" $(GO) install "$$spec" || { \
			printf 'Failed to install %s\n' "$$spec" >&2; failed=1; \
		}; \
	done; exit "$$failed"

.PHONY: test-namespaces
test-namespaces:
	@assets="$$($(GO) run $(ENVTEST) use --index $(INDEX) -p path 1.37.0)" && \
		KUBEBUILDER_ASSETS="$$assets" $(GO) test ./tests/integration -run '^TestNamespaces' -count=1 -timeout=2m

.PHONY: test-e2e
test-e2e:
	@test "$${TEST_DISPOSABLE}" = true && test -n "$${TEST_CONTEXT}" && test -n "$${OPERATOR_IMAGE}" || { echo 'TEST_DISPOSABLE=true, TEST_CONTEXT and OPERATOR_IMAGE are required' >&2; exit 1; }
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^(TestDeploymentLifecycle|TestInternalService|TestNamedTargetPortRollout)$$' | grep -Ec '^(TestDeploymentLifecycle|TestInternalService|TestNamedTargetPortRollout)$$'); test "$$selected" -eq 3 || { echo 'Expected exactly three selected tests' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^(TestDeploymentLifecycle|TestInternalService|TestNamedTargetPortRollout)$$' -count=1 -timeout=20m
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^TestResources$$' | grep -c '^TestResources$$'); test "$$selected" -eq 1 || { echo 'Expected exactly one resource test' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^TestResources$$' -count=1 -timeout=20m
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^(TestNginxSecurityCompatibility|TestWorkloadTokenNotMounted)$$' | grep -Ec '^(TestNginxSecurityCompatibility|TestWorkloadTokenNotMounted)$$'); test "$$selected" -eq 2 || { echo 'Expected exactly two security tests' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^(TestNginxSecurityCompatibility|TestWorkloadTokenNotMounted)$$' -count=1 -timeout=15m
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^(TestReplicaScaling|TestApplicationStopStart)$$' | grep -Ec '^(TestReplicaScaling|TestApplicationStopStart)$$'); test "$$selected" -eq 2 || { echo 'Expected exactly two lifecycle tests' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^(TestReplicaScaling|TestApplicationStopStart)$$' -count=1 -timeout=30m
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^TestSimpleProbes$$' | grep -c '^TestSimpleProbes$$'); test "$$selected" -eq 1 || { echo 'Expected exactly one probe test' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^TestSimpleProbes$$' -count=1 -timeout=20m
	@selected=$$($(GO) test -tags=e2e ./tests/e2e -list '^(TestCurrentGenerationReady|TestMinReadySeconds)$$' | grep -Ec '^(TestCurrentGenerationReady|TestMinReadySeconds)$$'); test "$$selected" -eq 2 || { echo 'Expected exactly two readiness tests' >&2; exit 1; }; echo "selected=$$selected"
	$(GO) test -v -tags=e2e ./tests/e2e -run '^(TestCurrentGenerationReady|TestMinReadySeconds)$$' -count=1 -timeout=15m
