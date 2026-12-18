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

**Historical restricted-package scope:** the earlier CI/release package targeted
`phase1-acceptance,phase1-secondary,operator-example`. That retained evidence is
not the standard cluster-wide installation contract or issue #34 acceptance.

## Namespace scope and source packages

The standard newly generated source package explicitly supplies
`--all-namespaces` to both bootstrap and runtime. Existing and future namespaces
are watched without a fixed list, label, registration, restart, bootstrap rerun,
or per-namespace runtime RBAC installation. Watching a namespace does not create
workloads without an Application, create user namespaces, or adopt/relabel
existing ones. An authorized user or administrator creates the tutorial namespace.

Runtime permissions are limited to the resource types, verbs, and subresources
needed by the Operator, but granting those permissions cluster-wide is broader
than restricted access. It is not tenant isolation or user authorization.
Users remain responsible for Kubernetes namespace/Application RBAC and appropriate
source permissions; packaging does not grant users access or modify their
RoleBindings. Generated resources and `baseEnv` references stay in the
Application's namespace; external environment sources remain unchanged.

Explicit restricted compatibility uses `--namespaces=team-a,team-b`, not an
omitted scope. Missing scope, an empty/invalid namespace list, or combining
`--all-namespaces` with any supplied `--namespaces` (even empty) is invalid by
flag presence, including when `--all-namespaces=false` is supplied.
Restricted configuration is never silently reinterpreted as cluster-wide.
Namespace scope and IngressClass are installation settings, not Application fields.

From `modules/operator/`, with approved build tools/image availability and
explicit values identifying the exact source snapshot and eligible node platform:

```sh
unset TARGET_NAMESPACES
make package IMAGE="$IMAGE" SOURCE_REVISION="$SOURCE_REVISION" \
  PLATFORM="$PLATFORM" INGRESS_CLASS="$INGRESS_CLASS"
```

The default standard package selects cluster-wide scope. Standard `make render`
and `make package` reject any supplied `TARGET_NAMESPACES`, even an empty
environment variable or command-line assignment; unset it and omit such
assignments. See the [fresh-install guide](../../docs/operator.md#installation-conditional-fresh-install-procedure)
for package identity, checksum, node-runtime import, and staged installation
checks. A dirty checkout requires a content-snapshot identifier, not a misleading
clean-commit label. Build/package commands can require authorized tool, dependency,
image, and envtest downloads; they do not authorize cluster execution or release
publication. Existing-installation upgrades/migrations are outside issue #34:
stop rather than changing an installed Operator.

The published `operator-v0.1.0` assets remain a
[historical restricted alternative](../../docs/operator.md#historical-restricted-release-operator-v010);
they do not contain issue #34. No issue #34 live execution or current CI success
is claimed by these instructions. The completed live fixture's
[invocation contract](#authorized-local-cluster-fixture-invocation) is separate
from authorization to execute it.

Raw `make package` metadata retains these fields only: `source_revision`,
`image_reference`, `image_id`, `platform`, `buildx`, `go`, `controller_gen`,
`setup_envtest`, `envtest_kubernetes`, `kustomize`, and `builder`. Check scope and
IngressClass in the generated manifest, not nonexistent raw metadata fields.
The local `tools/release` Prepare operation adds `release_version`,
`namespace_scope=all`, and `ingress_class=traefik` only after strict validation of
the entire standard manifest. Cluster-wide release-prepared metadata has no
`target_namespaces`; historical restricted release-prepared metadata instead
retains its original `target_namespaces` list and has no `namespace_scope`.
Source installation needs neither Prepare nor publication. These documentation
changes did not execute Prepare or publish a release.

### Restricted renderer only

There is no optional restricted `make package`/`make render` namespace variable.
For explicit restricted compatibility, use the renderer directly with the
existing pinned kustomize binary, from `modules/operator/`:

```sh
: "${IMAGE:?Set the matching Operator image reference}"
: "${INGRESS_CLASS:?Set the intended installed IngressClass}"
bin/kustomize-v5.8.3 build config/default |
  GOTOOLCHAIN=local go run ./tools/package --image "$IMAGE" \
    --namespaces=team-a,team-b --ingress-class "$INGRESS_CLASS"
```

This prints a restricted manifest; it does not build a matching image/archive or
metadata, install resources, or authorize applying it over an existing install.
Do not mix it with a cluster-wide source package's files. Existing-installation
upgrades/migrations remain out of scope.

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

## Cluster-wide acceptance order and boundaries

The synthetic issue [#34 fixture](https://github.com/mirzawho/paas-engine/issues/34)
is ordered, not one pre-install apply. The automated fixture below performs
this sequence itself; do not manually pre-create its reserved namespaces:

1. Obtain explicit cluster/context, package/image identity, namespace creation,
   installation, and test-owned cleanup authorization. Stop on foreign fixed-name
   resources or fixture-name conflicts; do not adopt, relabel, or delete them.
2. Create `operator-scope-before` before installing the generated package.
   Do not pre-create `operator-scope-after`.
3. Import the matching image; run the packaged bootstrap Job as
   `paas-system/operator-bootstrap`, then the runtime Deployment as
   `paas-system/operator`. Wait for CRD/admission availability and runtime readiness.
4. Submit `scope-nginx` in the first namespace, then create
   `operator-scope-after` and submit its same-name Application. Both use
   `nginx:latest`, CPU `"100m"`, and memory `"128Mi"`. Do not restart/reconfigure
   the Operator, rerun bootstrap, or install new per-namespace runtime grants.
5. Require real available Pods and `Ready=True`, with both Application
   `status.observedGeneration` and Ready condition `observedGeneration` equal to
   that Application's `metadata.generation`. Change only the first Application's
   memory to `"192Mi"`, then delete it; verify the second and unrelated resources
   are unchanged and the first's owned resources are eventually removed.
6. In post-install namespaces, exercise env/baseEnv, optional Service/Ingress,
   source restoration/change, ownership-conflict recovery, and namespace
   termination while a surviving namespace continues reconciling. Keep external
   sources unchanged and references namespace-local.

The actual packaged ServiceAccounts must perform bootstrap and reconciliation;
an administrator client may prepare authorized fixtures and observe results,
but must not repair workloads or hide runtime permission gaps. Isolated envtest,
static RBAC checks, Running Pods alone, or fabricated status are not substitutes
for this packaged-identity acceptance. Cleanup must be explicitly authorized,
test-owned, and UID-bounded, preserving replacements and unrelated resources;
no broad namespace/resource deletion or forced/foreign finalizer removal.

No issue #34 cluster execution has occurred or is authorized by this documentation
assignment. Test Generator compiled the new fixture with `-run '^$'` and
confirmed discovery with `-list`; neither is a live result or behavioral RED.

### Authorized local-cluster fixture invocation

Run only after the owner explicitly authorizes the target, fresh installation,
fixture creation, and test-owned cleanup. Environment variables record required
inputs and consent; **they do not grant authority**. The target must be a
TLS-verified, HTTPS loopback-only local k3s `v1.37.1+k3s1` API
(`localhost`, `127.0.0.1`, or `::1`) with Linux/ARM64 nodes at that version.
Proxy routing and user/group impersonation are not allowed.

Use a fresh, exclusive test target. Stop if any of `paas-system`,
`operator-scope-before`, `operator-scope-after`, `operator-scope-empty`, or
`operator-scope-terminating` already exists, or if fixed package/bootstrap-output
resources conflict. Do not delete/adopt/relabel conflicting resources to make
the preflight pass. The invoking identity needs installation, inventory, fixture
management/cleanup, and SubjectAccessReview access. The fixture creates no user
RoleBindings; actual packaged ServiceAccounts perform bootstrap/reconciliation.

All inputs are mandatory:

| Environment variable | Required value |
| --- | --- |
| `SCOPE_DESTRUCTIVE_CONSENT` | Exactly `issue-34-test-owned-resources`, only after explicit authorization. |
| `SCOPE_KUBECONFIG` | Approved kubeconfig file path. Supply it privately; never publish personal paths, credentials, or kubeconfig contents. |
| `SCOPE_K3S_CONTEXT` | Explicit approved context within that config; no default-context inference. |
| `SCOPE_INSTALL_YAML` | Path to the exact generated file named `install.yaml`, with matching `metadata.txt` in the same directory. |
| `SCOPE_INSTALL_SHA256` | Lowercase 64-hex SHA256 of the exact manifest bytes, without a `sha256:` prefix. |
| `SCOPE_SOURCE_REVISION` | Full lowercase 40- or 64-hex source revision matching the package; not a short hash or arbitrary snapshot label. |
| `SCOPE_OPERATOR_IMAGE` | Exactly `paas-engine/operator:<source-revision>`, using `SCOPE_SOURCE_REVISION` as the tag. |
| `SCOPE_IMAGE_ID` | `sha256:` followed by the lowercase 64-hex image config identity, matching metadata and actual bootstrap/runtime Pod image identities. |

Pre-import that exact Operator image on every eligible node for
`imagePullPolicy: Never`; `nginx:latest` must also be available. Manifest bytes,
source revision, image reference/config identity, and `linux/arm64` package
platform must agree. Do not use historical restricted-release assets.

From `modules/operator/`, after supplying the approved private/path and package
identity values, run **only this named test**:

```sh
: "${SCOPE_KUBECONFIG:?Set the approved config path privately}"
: "${SCOPE_K3S_CONTEXT:?Set the explicitly approved local context}"
: "${SCOPE_INSTALL_YAML:?Set the generated install.yaml path}"
: "${SCOPE_INSTALL_SHA256:?Set the exact manifest byte digest}"
: "${SCOPE_SOURCE_REVISION:?Set the full lowercase source revision}"
: "${SCOPE_OPERATOR_IMAGE:?Set the exact source-pinned local image reference}"
: "${SCOPE_IMAGE_ID:?Set the matching image config identity}"
export SCOPE_KUBECONFIG SCOPE_K3S_CONTEXT SCOPE_INSTALL_YAML SCOPE_INSTALL_SHA256
export SCOPE_SOURCE_REVISION SCOPE_OPERATOR_IMAGE SCOPE_IMAGE_ID
export SCOPE_DESTRUCTIVE_CONSENT=issue-34-test-owned-resources
GOTOOLCHAIN=local go test -tags='integration k3s' \
  -run '^TestReconcileOrderedNamespaceFixturesUsingTheGeneratedClusterWidePackage$' \
  -count=1 -v ./internal/acceptance
```

Do **not** run the old installed-target acceptance suites with this fresh-install
fixture, or broaden the command to the whole acceptance package. The fixture
checks effective Pod environment references/sources, not environment values
inside the running process; it checks network wiring/readiness, not an HTTP
response body. Keep the guide's separate HTTP checks for that evidence.

Cleanup is UID-preconditioned and limited to explicitly authorized test-owned
objects. It may release only a finalizer deliberately held by this test; it must
not force finalization, remove foreign finalizers, or delete replaced/unrelated
resources. Do not supplement it with broad cleanup commands.
