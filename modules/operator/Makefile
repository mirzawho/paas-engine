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
