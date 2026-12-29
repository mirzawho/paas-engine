GO := GOTOOLCHAIN=go1.27.5 go
CONTROLLER_GEN := sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0
ENVTEST := sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.25.3
INDEX := https://raw.githubusercontent.com/kubernetes-sigs/controller-tools/9fc0e5d79909a49a48698ca4fd58cc144afb195b/envtest-releases.yaml
KUSTOMIZE := sigs.k8s.io/kustomize/kustomize/v5@v5.8.3
SCHEMA := ./tests/integration/v1alpha1

.PHONY: generate tools check test-integration
generate:
	$(GO) run $(CONTROLLER_GEN) object crd paths=$(SCHEMA) output:crd:dir=$(SCHEMA)

tools:
	$(GO) run $(CONTROLLER_GEN) --version
	$(GO) run $(KUSTOMIZE) version
	$(GO) run $(ENVTEST) list --index $(INDEX) 1.37.0

check:
	$(GO) mod tidy -diff
	$(GO) mod verify
	$(GO) vet ./...
	$(GO) test ./tests/integration -run '^TestInputParsing$$' -count=1
	$(MAKE) generate
	git diff --exit-code -- $(SCHEMA)
	$(MAKE) test-integration

test-integration:
	@assets="$$($(GO) run $(ENVTEST) use --index $(INDEX) -p path 1.37.0)" && \
		KUBEBUILDER_ASSETS="$$assets" $(GO) test ./tests/integration -run '^TestSchemaSpike$$' -count=1 -timeout=3m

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
	@mkdir -p "$(DEV_BIN)"
	@set -eu; failed=0; suffix=$$($(GO) env GOEXE); \
	for spec in $(DEV_TOOLS); do \
		pkg=$${spec%@*}; version=$${spec##*@}; bin="$(DEV_BIN)/$${pkg##*/}$$suffix"; \
		if test -x "$$bin" && $(GO) version -m "$$bin" | \
			awk -v pkg="$$pkg" -v version="$$version" '$$1 == "path" && $$2 == pkg { found = 1 } $$1 == "mod" && $$3 == version { matched = 1 } END { exit !(found && matched) }'; then \
			printf 'Reusing %s\n' "$$spec"; \
		else \
			GOBIN="$(DEV_BIN)" $(GO) install "$$spec" || { \
				printf 'Failed to install %s\n' "$$spec" >&2; failed=1; \
			}; \
		fi; \
	done; exit "$$failed"
