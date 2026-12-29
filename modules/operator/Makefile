GO := GOTOOLCHAIN=go1.27.5 go
CONTROLLER_GEN := sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0
ENVTEST := sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.25.3
INDEX := https://raw.githubusercontent.com/kubernetes-sigs/controller-tools/9fc0e5d79909a49a48698ca4fd58cc144afb195b/envtest-releases.yaml
KUSTOMIZE := sigs.k8s.io/kustomize/kustomize/v5@v5.8.3
SCHEMA := ./tests/integration/v1alpha1
API := ./api/v1alpha1
CRDS := ./config/crd/bases

.PHONY: generate manifests tools check test-integration build run
build:
	$(GO) build -o bin/manager ./cmd/manager

run:
	$(GO) run ./cmd/manager $(ARGS)

generate:
	$(GO) run $(CONTROLLER_GEN) object paths=$(API)
	$(GO) run $(CONTROLLER_GEN) object crd paths=$(SCHEMA) output:crd:dir=$(SCHEMA)

manifests:
	$(GO) run $(CONTROLLER_GEN) crd paths=$(API) output:crd:dir=$(CRDS)

tools:
	$(GO) run $(CONTROLLER_GEN) --version
	$(GO) run $(KUSTOMIZE) version
	$(GO) run $(ENVTEST) list --index $(INDEX) 1.37.0

check:
	$(GO) mod tidy -diff
	$(GO) mod verify
	$(GO) vet ./...
	$(GO) test ./tests/integration -run '^TestInputParsing$$' -count=1
	$(GO) test ./api/v1alpha1 -count=1
	$(GO) test ./internal/validation ./internal/webhook ./internal/config ./internal/controller ./internal/manager -count=1
	$(MAKE) generate manifests
	git diff --exit-code -- $(SCHEMA) $(API)/zz_generated.deepcopy.go $(CRDS)
	$(GO) run $(KUSTOMIZE) build config/crd >/dev/null
	$(GO) run $(KUSTOMIZE) build config/webhook >/dev/null
	$(MAKE) test-integration

test-integration:
	@assets="$$($(GO) run $(ENVTEST) use --index $(INDEX) -p path 1.37.0)" && \
		KUBEBUILDER_ASSETS="$$assets" $(GO) test ./tests/integration -run '^(TestSchemaSpike|TestApplicationAPI|TestApplicationAdmission|TestManager.*|TestNamespaces.*|TestOwnership.*)$$' -count=1 -timeout=5m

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
