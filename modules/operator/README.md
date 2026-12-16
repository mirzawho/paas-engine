# Operator development

This Phase 1 branch includes the Application API and Operator implementation.
Use the single [Operator guide](../../docs/operator.md) for its contract,
installation, usage, evidence, and unresolved limitations. Its
[owner-approved numeric contract](../../docs/operator.md#numeric-contract-decision)
requires JSON strings for exact values, including nested string contents;
ordinary JSON numbers retain existing Kubernetes-native limitations. This is
not a codec fix or current CI success. The independent [foundation delivery](https://github.com/mirzawho/paas-engine/pull/23)
and [pure env helper delivery](https://github.com/mirzawho/paas-engine/pull/22)
provide the development baseline retained below. Their acceptance does not
establish runtime/API acceptance or whole-phase completion.

**Later delegated design addendum (2026-12-16):** under the owner's explicit
Phase 1 design/delivery delegation, the [existing product guide's decision
record](../../docs/operator.md#phase1-design-decisions) now finalizes the bounded
fail-closed webhook/internal TLS, same-namespace `baseEnv` kind/name, validated
flags, bootstrap/runtime permission split and `observedGeneration`/`Ready`
choices. Unsupported reference fields, including any `namespace`, are rejected;
absent/null means no base. Missing sources fail preparation without fallback.
The separate numeric decision alone did not approve these choices, and the new
delegation is not retroactive approval of historical work. Manual invalid/expired
certificate repair is convergent and outage-tolerant, not proactive/automatic
renewal or atomic rotation; valid certificates are reused even near expiry.
Listener readiness is not proof of CA trust or API-server reachability. No new runtime change, test/CI/live
result, exact-package installation or whole-phase acceptance is claimed here.

The final CI package explicitly targets `phase1-acceptance,phase1-secondary,operator-example`,
matching the retained authorized scope so HTTP fixtures, managed isolation and
mandatory guide examples can use the same exact CI archive and manifest.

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
checksums for the complete implementation are recorded in `go.mod` and `go.sum`.

The owner-verified local k3s target is `v1.37.1+k3s1`. API modules and envtest
`1.37.0` share its minor version. These development checks do not reconnect to that
target, establish workload compatibility, or generalize smoke results to
another Kubernetes version.

## Layout

`api/v1alpha1/` contains API/DeepCopy code; `cmd/` the Operator entrypoint;
`internal/controller/` reconciliation; `config/crd/bases/` generated CRDs;
`config/default/`, `config/manager/`, `config/rbac/`, and `config/samples/`
contain composition, workload, permissions, and examples. Retained `.gitkeep`
files preserve layout history without replacing the implementation.

## Reproducible checks

Run from `modules/operator/` with Go `1.27.3`:

```sh
make tools
make generate manifests
gofmt -l api cmd internal tools
make build test vet
USE_EXISTING_CLUSTER=false make envtest-smoke
```

`make tools` retrieves pinned Go tools only when their versioned binaries are
absent. Tool/dependency retrieval and envtest asset downloads require applicable
authorization. CI prepares these pins on its runner; it does not install system
packages or use cluster credentials. `GOTOOLCHAIN=local` prevents automatic Go
toolchain switching.

To reuse an existing compatible tool/asset directory offline, replace the
placeholder with its approved location; do not commit a personal path:

```sh
USE_EXISTING_CLUSTER=false GOPROXY=off ENVTEST_INSTALLED_ONLY=1 make \
  LOCALBIN="<EXISTING_TOOL_DIRECTORY>" tools generate manifests build test vet envtest-smoke
```

The override expects the three versioned tool filenames from the Makefile and
setup-envtest's `k8s/` asset layout. Binaries/assets in the default `bin/` are
ignored and are never source deliverables.

The foundation-only delivery had no final API types or generated CRD/RBAC.
This full branch's generation targets process the existing API types and RBAC
markers; verify generated-file drift rather than inferring final API acceptance
from the earlier foundation checks. The smoke command above selects an isolated
local API server/etcd and verifies startup/shutdown only, not CRD behavior,
running Pods, HTTP, or real rollout timing. Setup/import/tool failures are
environment/build failures, not behavioral RED. Full integration/package gates
require actual current-version validation of the approved string contract;
the guide retains the genuinely failed historical strict numeric regression.
