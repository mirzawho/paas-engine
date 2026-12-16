# Operator development foundation

This module currently supplies development layout, pinned tooling, an isolated
API-server smoke command, and the separately delivered pure env helper. It does
not contain final Application types, admission, a Controller implementation,
an Operator executable, generated CRDs/RBAC, or installation/package resources.
It does not establish API-storage precision, process env delivery, or Phase 1
completion.

## Versions and compatibility

| Component | Pin |
|---|---|
| Go language / development toolchain | `1.27.0` / `1.27.3` |
| controller-runtime | `v0.25.3` |
| Kubernetes API, apimachinery, client-go | `v0.37.0` |
| controller-gen | `v0.23.0` |
| setup-envtest | `v0.25.3` |
| kustomize | `v5.8.3` |
| Isolated Kubernetes API-server assets | `1.37.0` |

The selected controller-runtime and controller-tools module requirements align
with Kubernetes `v0.37.0` and require Go `1.26.0`; kustomize requires Go `1.27.0`.
Go `1.27.3` satisfies these requirements. Versions come from the previously
validated baseline, not `latest`. Module requirements and retrieved dependency
checksums are recorded in `go.mod` and `go.sum`; the unrelated image-reference
parser is not included.

The owner-verified local k3s target is `v1.37.1+k3s1`. API modules and envtest
`1.37.0` share its minor version. This foundation does not reconnect to that
target, establish workload compatibility, or generalize smoke results to
another Kubernetes version.

## Layout

`api/v1alpha1/` reserves the API/DeepCopy location; `cmd/` the future entrypoint;
`internal/controller/` reconciliation; `config/crd/bases/` generated CRDs;
`config/default/`, `config/manager/`, `config/rbac/`, and `config/samples/` future
composition, workload, permissions, and examples. Empty locations contain only
`.gitkeep`. The package/group documentation does not define a public API type.

## Reproducible checks

Run from `modules/operator/` with Go `1.27.3`:

```sh
make tools
make generate manifests
gofmt -l api cmd internal tools
make build test vet
make envtest-smoke
```

`make tools` retrieves pinned Go tools only when their versioned binaries are
absent. Tool/dependency retrieval and envtest asset downloads require applicable
authorization. CI prepares these pins on its runner; it does not install system
packages or use cluster credentials. `GOTOOLCHAIN=local` prevents automatic Go
toolchain switching.

To reuse an existing compatible tool/asset directory offline, replace the
placeholder with its approved location; do not commit a personal path:

```sh
GOPROXY=off ENVTEST_INSTALLED_ONLY=1 make \
  LOCALBIN="<EXISTING_TOOL_DIRECTORY>" tools generate manifests build test vet envtest-smoke
```

The override expects the three versioned tool filenames from the Makefile and
setup-envtest's `k8s/` asset layout. Binaries/assets in the default `bin/` are
ignored and are never source deliverables.

Generation currently has no final API types to process: a successful command
with no generated DeepCopy/CRD output is a baseline tooling result, not a final
CRD generation/validation result. No RBAC artifact is generated. Kustomize is
prepared for later composition; no installation rendering is claimed here.
The smoke command forces an isolated local API server/etcd and verifies
startup/shutdown only: no CRD behavior, running Pods, HTTP, or real rollout
timing. Setup/import/tool failures are environment/build failures, not
behavioral RED.
