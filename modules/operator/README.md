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
   `docker.io/library/nginx@sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d`,
   CPU `"100m"`, and memory `"128Mi"`. Do not restart/reconfigure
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

The original documentation assignment did not execute this fixture. Compilation
with `-run '^$'` and discovery with `-list` alone establish neither a live result
nor behavioral RED. Live evidence must identify the exact source/package and
approved fixture input; an earlier successful run does not validate later
product changes.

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
`imagePullPolicy: Never`; the exact pinned nginx digest above must also be available. Manifest bytes,
source revision, image reference/config identity, and `linux/arm64` package
platform must agree. Do not use historical restricted-release assets.

The Application Pod uses `IfNotPresent` for the pinned image. Cached availability
does not prove network-free execution: a runtime may still perform registry
resolution or pulls. This fixture is not a cold DNS or online-registry health
test, and a successful run does not establish those prerequisites generally.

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

## Unreleased optional Traefik HTTPS (#36/#37)

Issues #36 and #37 share one source implementation. This addendum does not
change the published `operator-v0.1.0` release or imply production readiness.
The lifecycle CLI (#35) and namespace capability (#34) remain separately
integrated work. Preserve their documentation when combining branches.

### Runtime and renderer configuration

All inputs are strings. The package renderer supplies the same effective network
arguments to the bootstrap Job and runtime Deployment. Bootstrap validates them;
the runtime consumes them through Manager and Application reconciliation.

| Flag | Default / contract |
| --- | --- |
| `--network-mode` | `http`; alternatively `traefik-https` |
| `--ingress-class` | Required existing IngressClass name |
| `--traefik-http-entrypoint` | `web` |
| `--traefik-https-entrypoint` | `websecure` |
| `--traefik-certificate-resolver` | `letsencrypt`; for example `letsencrypt-prod` |

Entrypoint/resolver identifiers are 1–63 ASCII characters matching
`[A-Za-z0-9][A-Za-z0-9_-]*`. Entrypoints must differ. Explicit empty CLI values
are invalid; omitted programmatic strings default. In HTTP mode, exact default
Traefik values are allowed but nondefault Traefik settings are rejected rather
than ignored. IngressClass names retain Kubernetes DNS-subdomain validation.

Makefile render/package inputs are `NETWORK_MODE`, `TRAEFIK_HTTP_ENTRYPOINT`,
`TRAEFIK_HTTPS_ENTRYPOINT`, `TRAEFIK_CERTIFICATE_RESOLVER`, plus the existing
`IMAGE` and `INGRESS_CLASS`. Standard recipes select all namespaces and reject
`TARGET_NAMESPACES`; explicit restricted compatibility uses the renderer above.
Image tags and digest references
are accepted. These development targets do not themselves authorize installation,
registry publication or changes to existing release assets.

The hostname remains exclusively each Application's `spec.domain`; no shared
installation hostname or new Application API field is added. HTTPS mode reads
the actual class's `spec.controller` and requires
`traefik.io/ingress-controller`, regardless of the class's resource name.

### Existing Traefik prerequisites

The exercised controller version is Traefik `3.7.13`, not every controller or
Traefik version. An administrator must provide:

- Existing Kubernetes Ingress/CRD providers and `traefik.io/v1alpha1` Middleware
  CRD, watching the managed namespaces and accepting the selected class.
- Legacy provider naming (`safeNaming=false`) and any cross-provider namespace
  allowlists configured to permit the same-namespace Middleware reference.
- Distinct cleartext HTTP and TLS entrypoints; HTTPS externally exposed on
  standard port 443. Configuring names does not configure controller listeners.
- The existing named resolver, its account/storage/challenge configuration, DNS
  and reachability. The resolver is not automatically built in.
- Working internal HTTP-01 routing when used, and trusted-proxy settings that
  cannot let a cleartext client impersonate an already-HTTPS request.

The Operator installs no Traefik CRD/extension, creates no resolver or ACME
account, changes no DNS, and does not configure the controller. Accepting a name
does not prove resolver existence, successful issuance or renewal.

### Routing, permissions and lifecycle ownership

| Resource | Role / owner |
| --- | --- |
| Existing UID-derived Service | Application UID; explicit port and matching Pods |
| Base Ingress | Application UID; secure entrypoint only, TLS hosts from `spec.domain`, configured resolver |
| `<base>-http` Ingress | Application UID; HTTP entrypoint only, Middleware reference, priority 1 |
| `<base>-redirect` Middleware | Application UID; HTTPS `redirectScheme`, permanent 301, destination port 443 |

HTTP redirects to the corresponding hostname/path/query instead of independently
serving the backend. Only the HTTP router has the redirect Middleware, avoiding
HTTPS redirect loops. The low priority preserves Traefik's internal HTTP-01
handler precedence. A challenge-path response is not proof of ACME issuance.
TLS terminates at Traefik; the managed Service uses an HTTP upstream even when
the application port number is 443.

Reconciliation repairs managed TLS/redirect settings and indexed TLS-domain
overrides while preserving unrelated metadata. Domain, port, mode, entrypoint and
resolver changes converge. Same-name Applications remain namespace/UID isolated;
foreign, ownerless and old-UID conflicts are not adopted or deleted. Removing
networking retires only unnecessary owned resources with guarded deletion.

Raw source/restricted runtime Roles and all-namespace runtime ClusterRoles include Middleware
`get,list,watch,create,patch,delete`, retained in HTTP mode for previous HTTPS
cleanup. A genuinely absent Middleware API is harmless in HTTP mode; permission
denial is not proof of absence. HTTPS rendering additionally emits runtime-stage
`ClusterRole/operator-ingress-class` and its same-named binding: only `get` for
the selected class, bound to `paas-system/operator`, with no class write/list/watch.

Default Operator uninstall must preserve Applications, workloads, Services,
Application-owned Ingresses/Middlewares and external Traefik/CRDs/certificates/
resolver state. Those routes are not installation assets. Application deletion
is a separate UID-based Kubernetes GC operation. The CLI must consume runtime
settings, not patch Application routes outside reconciliation.

Admission webhook TLS remains independent. Ready still means workload/resource
convergence, not verified external HTTPS, hostname trust or issuance.

### Validation scope and remaining acceptance

The source candidate passed independent unit, envtest, build, vet and
generated-content checks. Local HTTPS validation is independent of public
certificate issuance: a synthetic certificate can validate TLS termination and
routing without a public hostname, DNS or an ACME account.

| Evidence | Actual scope |
| --- | --- |
| Resources/configuration | Fake-client/API/package tests and production Manager fixture confirm effective entrypoints/resolver and backend wiring |
| Real HTTP | Independently observed 301 with exact `https://app.example.test/hello%20world/nested?x=a%2Fb&n=1` Location |
| Real HTTPS | Independently observed nginx 200 and no redirect |
| Certificate | Separate synthetic CA-chain/hostname verification passed without insecure skip; not public trust |
| HTTP-01 | Unknown fixture token returned 404 without redirect; not issuance |
| Live GC | Author observed all four previously present UID-owned resources removed and unrelated/shared resources preserved; the command later exited 1 at a separate in-process HTTP Manager name collision |
| Runtime identity/restart | Independently accepted real-API test with rendered RBAC and a synthetic token mapped to the runtime ServiceAccount identity; full Manager restart repaired TLS/redirect, preserved unrelated metadata and converged changed settings |
| Genuine runtime token | Author exercised API-issued ServiceAccount TokenRequest authentication, actual rendered runtime RBAC and HTTPS resource convergence; this was host-run, not an installed Pod |
| Local ACME issuance | Not run: no functioning local ACME server fixture was exercised |
| Public/staging issuance | Not run in development; the owner assigned public issuance and destination-server operational verification to human deployment review |
| Package/CLI/CI | Packaged Pod identity, bootstrap/admission installation, coordinated CLI/namespace integration and remote CI/merge unperformed |

Earlier live reruns failed during bounded cached-image export, before cluster
creation. A later registry-backed attempt lost its failure diagnostic.
The newest diagnostic run retained the exact setup failure: Traefik's required
CRDs did not become available within the wait; the related Helm installer Pods
reported `ImagePullBackOff`. The underlying pull cause was not established.
No routing/TLS/GC assertions were reached in these setup failures.
These results do not demonstrate an HTTPS defect, an operating-system
limitation or general registry unavailability. Earlier independent routing/TLS
evidence applies to the unchanged product source, not to corrected live GC or
successful operation of the new image-supply mode.
Independent implementation/package evaluation accepted this change for PR
preparation; required CI, review and authorized merged delivery remain pending.
This is not completion or production readiness. Public issuance alone is not a
development completion gate under the owner's decision. The latest GC command
did not pass end-to-end: HTTP-mode restart and bootstrap stages were not reached
after its GC assertions passed.
End-to-end lifecycle CLI testing belongs to #35,
not an implementation of the full CLI in this feature.
The fixture's sequential Managers now use distinct test-only controller names;
the offline configuration regression and tagged compilation pass. The corrected
whole fixture has not been rerun, so its later HTTP-mode and bootstrap stages
are not reported as live-verified.

| Issue / acceptance criteria | Coverage boundary |
| --- | --- |
| #36 AC-1–2 | Validated settings and effective runtime resources covered |
| #36 AC-3 | Earlier bounded real routing/TLS/challenge dispatch passed; latest fixture failed setup |
| #36 AC-4–5 | Object-level isolation/ownership/cleanup/regressions and rendered-identity API test covered; author observed actual GC and genuine runtime token; installed Pod identity unverified |
| #36 AC-6 | TDD/docs/independent local evidence recorded; required CI/merged delivery incomplete |
| #37 AC-1,3,7,8 | Configuration, redirect, error semantics and regressions covered within the stated local scope |
| #37 AC-2,4 | Synthetic HTTPS/backend passed; public certificate issuance and operational checks explicitly assigned to human deployment review, not claimed as tested |
| #37 AC-5–6 | Reconciliation/cleanup and real-API Manager restart/repair covered; author observed actual UID-based GC and unrelated-resource preservation, not an end-to-end pass of the whole GC fixture |
| #37 AC-9–10 | Resource/RBAC tests and bounded evidence recorded; actual installation/CI/delivery incomplete |

The historical release validator remains strict; its Role fixture is frozen to
the baseline rather than changing the old release when source permissions grow.

The optional fixture requires Docker, kubectl and the images listed in
`internal/acceptance/https_traefik_test.go`. It creates only a uniquely identified
disposable cluster. `PAAS_HTTPS_IMAGE_SOURCE=cache` (also the default) imports
already-cached dependencies with bounded export; `registry` avoids export and
uses fixed public image digests with version-pinned chart dependencies. Registry
mode requires separate permission for those downloads and an already-cached
outer cluster image; it does not install tools.
Cache mode preloads images but does not enforce offline operation or prevent
inner-node pulls. Before either mode, authorize its complete potential image
fetch inventory or separately establish that unauthorized pulls are prevented.

The fixture uses a pre-provisioned certificate for a synthetic hostname and
trusts its CA only in the test clients, checking the hostname and chain.
It does not modify the global trust store or disable TLS verification.
The synthetic certificate is not a product default. The configured resolver
points at an unreachable loopback CA: this deliberately cannot establish ACME
issuance. The unknown-token HTTP-01 check establishes challenge-path handling
only, not a successful challenge, resolver operation, issuance or renewal.

Cleanup is scoped to its own container, any fixture image tag and captured
anonymous volumes; verification-query failures fail visibly. The traffic
fixture uses shared context deadlines and reserves a separate cleanup budget
before the ten-minute test deadline. These bounds do not guarantee timely return
from uninterruptible operating-system/filesystem operations; Go's timeout is a
final backstop, not the cleanup mechanism.
The registry image override uses the `image.repository`/`tag`/`digest` keys and
version override supported by the pinned k3s manifest and upstream chart values.
Successful application of the repackaged bundled chart and workload image pulls
were not established by the failed registry-mode run; compatibility and image
availability remain unverified.
It uses production `ParseConfig`/`NewManager` with fixture administrative
credentials, not an installed runtime ServiceAccount. The separate identity/
restart test uses a fresh local API server and rendered permissions, not Pods,
Traefik traffic or Kubernetes garbage collection.

Do not use existing clusters, download/install missing dependencies, change
DNS/controller/network/account settings or run public issuance without explicit
authorization. Never publish kubeconfig/private keys/ACME data or treat disabled
TLS verification as trust. Public issuance remains a separate unexecuted
deployment check assigned to human review. Public ACME issuance has not been
tested in this environment and will be checked during deployment. This exception
does not waive local routing/TLS/cleanup checks, known defects or repository
delivery requirements.

Only with approval for the selected mode and a bounded disposable run, execute
from `modules/operator/`:

```sh
PAAS_HTTPS_DISPOSABLE=1 PAAS_HTTPS_IMAGE_SOURCE=cache \
  GOTOOLCHAIN=local GOPROXY=off go test -timeout=10m \
  -tags=traefikacceptance \
  -run '^TestVerifyRealTraefikRedirectTLSBackendAndChallengeFixture$' \
  -count=1 -v ./internal/acceptance
```
