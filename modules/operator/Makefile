# Run from modules/operator. Tools and API-server binaries stay in ignored bin/.
# This baseline uses Kubernetes 1.37.0; destination k3s compatibility must be
# checked before treating it as acceptance evidence for that target.
export GOTOOLCHAIN := local
SHELL := /bin/bash

export IMAGE ?=
export INGRESS_CLASS ?= traefik
export NETWORK_MODE ?= http
export TRAEFIK_HTTP_ENTRYPOINT ?= web
export TRAEFIK_HTTPS_ENTRYPOINT ?= websecure
export TRAEFIK_CERTIFICATE_RESOLVER ?= letsencrypt
export PLATFORM ?= linux/arm64
# A dirty checkout needs an explicit content-snapshot identifier.
export SOURCE_REVISION ?= $(shell test -z "$$(git status --porcelain --untracked-files=normal)" && git rev-parse HEAD)
DOCKER ?= docker

LOCALBIN := $(CURDIR)/bin
CONTROLLER_GEN_VERSION := v0.23.0
SETUP_ENVTEST_VERSION := v0.25.3
KUSTOMIZE_VERSION := v5.8.3
ENVTEST_K8S_VERSION ?= 1.37.0

CONTROLLER_GEN := $(LOCALBIN)/controller-gen-$(CONTROLLER_GEN_VERSION)
SETUP_ENVTEST := $(LOCALBIN)/setup-envtest-$(SETUP_ENVTEST_VERSION)
KUSTOMIZE := $(LOCALBIN)/kustomize-$(KUSTOMIZE_VERSION)

.PHONY: tools generate manifests build test test-integration vet fmt envtest-smoke render package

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

generate: $(CONTROLLER_GEN)
	@$(CONTROLLER_GEN) object paths="./api/..."

manifests: $(CONTROLLER_GEN)
	@$(CONTROLLER_GEN) crd rbac:roleName=operator paths="./api/...;./internal/controller/..." output:crd:artifacts:config=config/crd/bases output:rbac:artifacts:config=config/rbac

build:
	go build ./...

test:
	go test -count=1 ./...

# Integration tests require a real isolated API server and etcd.
test-integration: $(SETUP_ENVTEST)
	@set -e; assets="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path --bin-dir "$(LOCALBIN)/k8s")"; \
	KUBEBUILDER_ASSETS="$$assets" go test -tags=integration -count=1 -v ./...

vet:
	go vet ./...

fmt:
	gofmt -w api cmd internal tools

# This is a setup smoke check, not behavioral RED or workload acceptance.
envtest-smoke: $(SETUP_ENVTEST)
	@set -e; assets="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path --bin-dir "$(LOCALBIN)/k8s")"; \
	KUBEBUILDER_ASSETS="$$assets" go run ./tools/envtest

# Render validates settings before replacing the previous output.
render: generate manifests $(KUSTOMIZE) | $(LOCALBIN)
	@set -euo pipefail; temporary=$$(mktemp "$(LOCALBIN)/install.XXXXXX"); \
	trap 'rm -f "$$temporary"' EXIT; \
	test "$(origin TARGET_NAMESPACES)" = undefined || { printf 'TARGET_NAMESPACES is no longer supported by standard recipes; unset it and use tools/package --namespaces for explicit restricted rendering\n' >&2; exit 1; }; \
	$(KUSTOMIZE) build config/default | go run ./tools/package --image "$$IMAGE" --all-namespaces --ingress-class "$$INGRESS_CLASS" --network-mode "$$NETWORK_MODE" --traefik-http-entrypoint "$$TRAEFIK_HTTP_ENTRYPOINT" --traefik-https-entrypoint "$$TRAEFIK_HTTPS_ENTRYPOINT" --traefik-certificate-resolver "$$TRAEFIK_CERTIFICATE_RESOLVER" > "$$temporary"; \
	mv "$$temporary" "$(LOCALBIN)/install.yaml"

# The image is loaded locally and saved; no registry push or installation occurs.
package: generate manifests $(KUSTOMIZE) | $(LOCALBIN)
	@set -euo pipefail; \
	test "$(origin TARGET_NAMESPACES)" = undefined || { printf 'TARGET_NAMESPACES is no longer supported by standard recipes; unset it and use tools/package --namespaces for explicit restricted rendering\n' >&2; exit 1; }; \
	case "$$SOURCE_REVISION" in ""|*[!A-Za-z0-9._:-]*) printf 'An explicit source revision identifier is required for a dirty checkout\n' >&2; exit 1 ;; esac; \
	stage=$$(mktemp -d "$(LOCALBIN)/package.XXXXXX"); \
	trap 'rm -rf "$$stage"' EXIT; \
	$(KUSTOMIZE) build config/default | go run ./tools/package --image "$$IMAGE" --all-namespaces --ingress-class "$$INGRESS_CLASS" --network-mode "$$NETWORK_MODE" --traefik-http-entrypoint "$$TRAEFIK_HTTP_ENTRYPOINT" --traefik-https-entrypoint "$$TRAEFIK_HTTPS_ENTRYPOINT" --traefik-certificate-resolver "$$TRAEFIK_CERTIFICATE_RESOLVER" > "$$stage/install.yaml"; \
	$(MAKE) --no-print-directory build; $(MAKE) --no-print-directory test; $(MAKE) --no-print-directory test-integration; \
	$(DOCKER) buildx build --quiet --platform "$$PLATFORM" --build-arg "SOURCE_REVISION=$$SOURCE_REVISION" --load --tag "$$IMAGE" .; \
	actual_platform=$$($(DOCKER) image inspect --format '{{.Os}}/{{.Architecture}}' "$$IMAGE"); \
	test "$$actual_platform" = "$$PLATFORM"; \
	$(DOCKER) image save --output "$$stage/operator-image.tar" "$$IMAGE"; \
	image_id=$$($(DOCKER) image inspect --format '{{.Id}}' "$$IMAGE"); \
	buildx_version=$$($(DOCKER) buildx version | awk '{print $$2}'); \
	printf 'source_revision=%s\nimage_reference=%s\nimage_id=%s\nplatform=%s\nbuildx=%s\ngo=1.27.3\ncontroller_gen=$(CONTROLLER_GEN_VERSION)\nsetup_envtest=$(SETUP_ENVTEST_VERSION)\nenvtest_kubernetes=$(ENVTEST_K8S_VERSION)\nkustomize=$(KUSTOMIZE_VERSION)\nbuilder=golang:1.27.3@sha256:e519d3b0a5b285e5aa53ab9eef02bc6bbb9cb04608389b743a136a9ce75f0d1e\n' "$$SOURCE_REVISION" "$$IMAGE" "$$image_id" "$$PLATFORM" "$$buildx_version" > "$$stage/metadata.txt"; \
	mkdir -p "$(LOCALBIN)/package"; \
	mv "$$stage/operator-image.tar" "$(LOCALBIN)/package/operator-image.tar"; \
	mv "$$stage/install.yaml" "$(LOCALBIN)/package/install.yaml"; \
	mv "$$stage/metadata.txt" "$(LOCALBIN)/package/metadata.txt"
