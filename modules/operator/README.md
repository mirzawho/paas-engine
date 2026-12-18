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
`IMAGE`, `TARGET_NAMESPACES` and `INGRESS_CLASS`. Image tags and digest references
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

Raw/rendered namespace Roles include Middleware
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
