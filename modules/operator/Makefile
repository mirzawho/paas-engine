# Run from modules/operator. Tool binaries and API-server assets are not source.
export GOTOOLCHAIN := local
SHELL := /bin/bash

LOCALBIN ?= $(CURDIR)/bin
CONTROLLER_GEN_VERSION := v0.23.0
SETUP_ENVTEST_VERSION := v0.25.3
KUSTOMIZE_VERSION := v5.8.3
ENVTEST_K8S_VERSION ?= 1.37.0

CONTROLLER_GEN := $(LOCALBIN)/controller-gen-$(CONTROLLER_GEN_VERSION)
SETUP_ENVTEST := $(LOCALBIN)/setup-envtest-$(SETUP_ENVTEST_VERSION)
KUSTOMIZE := $(LOCALBIN)/kustomize-$(KUSTOMIZE_VERSION)

.PHONY: tools generate manifests build test vet fmt envtest-smoke

tools: $(CONTROLLER_GEN) $(SETUP_ENVTEST) $(KUSTOMIZE)

$(LOCALBIN):
	@mkdir -p "$@"

$(CONTROLLER_GEN): | $(LOCALBIN)
	@GOBIN="$(LOCALBIN)" go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
	@mv "$(LOCALBIN)/controller-gen" "$@"

$(SETUP_ENVTEST): | $(LOCALBIN)
	@GOBIN="$(LOCALBIN)" go install sigs.k8s.io/controller-runtime/tools/setup-envtest@$(SETUP_ENVTEST_VERSION)
	@mv "$(LOCALBIN)/setup-envtest" "$@"

$(KUSTOMIZE): | $(LOCALBIN)
	@GOBIN="$(LOCALBIN)" go install sigs.k8s.io/kustomize/kustomize/v5@$(KUSTOMIZE_VERSION)
	@mv "$(LOCALBIN)/kustomize" "$@"

# There are no final types or RBAC markers in this foundation.
generate: $(CONTROLLER_GEN)
	@$(CONTROLLER_GEN) object paths="./api/..."

manifests: $(CONTROLLER_GEN)
	@$(CONTROLLER_GEN) crd paths="./api/..." output:crd:artifacts:config=config/crd/bases

build:
	go build ./...

test:
	go test -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -w api cmd internal tools

# A local API server/etcd startup check, not CRD or workload acceptance.
envtest-smoke: $(SETUP_ENVTEST)
	@set -e; assets="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path --bin-dir "$(LOCALBIN)/k8s")"; \
	USE_EXISTING_CLUSTER=false KUBEBUILDER_ASSETS="$$assets" go run ./tools/envtest
