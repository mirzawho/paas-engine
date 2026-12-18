# Application Operator user guide

The Application Operator is for people who want to run an **existing container
image** on Kubernetes without maintaining its workload and networking YAML
separately. An `Application` describes the image, resource allocation, optional
environment variables, and optional HTTP hostname. It does not build source code.

For a standard cluster-wide fresh installation, generate a new matching source
package as described below. Applying YAML alone is not a complete installation:
import its matching image before bootstrap/runtime. Public `operator-v0.1.0`
assets are a [historical restricted-release alternative](#historical-restricted-release-operator-v010),
not a package containing the cluster-wide feature.

**Validation boundary:** no issue #34 live-cluster execution or current CI success
is claimed here. Historical release results do not validate a newly generated
package. Each package and destination cluster need their own checks.

## How it works

1. You save and submit an Application YAML file to the Kubernetes API.
2. Input validation rejects invalid requests before they are stored.
3. The Operator creates and maintains a **Deployment**: Kubernetes' description
   of the container workload. Kubernetes runs it in a **Pod** and handles restarts.
4. With a port, the Operator creates a **Service**, a stable internal network
   address. With a hostname too, it creates an **Ingress**, an HTTP routing rule
   consumed by an independently installed Ingress Controller.
5. You inspect the Application's status to see progress or failures.

Edit the Application and apply it again to change the requested configuration.
Workload/environment changes can replace Pods; updates are not an atomic
transaction across all resources. Manage the Application rather than editing
generated resources, whose managed fields the Operator restores.

## Namespace scope and permissions

The standard source-generated package explicitly selects `--all-namespaces` for
bootstrap and runtime. Applications in **all existing and future namespaces**
are discovered automatically: no fixed allowlist, opt-in namespace label,
registration, Operator restart/reconfiguration, bootstrap rerun, or new
per-namespace runtime RBAC installation is needed when a namespace is created.
An empty namespace does not cause workloads to be created. The Operator does not
automatically create user namespaces or adopt/relabel existing namespaces.

An authorized user or administrator must create the namespace and have the
Kubernetes RBAC permissions needed to submit/manage Applications and use
environment sources there. Operator scope grants users no additional permissions
and does not change their RoleBindings. The runtime ServiceAccount receives only
the resource types, verbs, and subresources needed for its responsibilities, but
cluster-wide access to those resources is broader than restricted access.
**This is not a tenant-isolation guarantee.** Generated Deployment, Service,
Ingress, ConfigMap, and Secret resources stay in their Application's namespace;
`baseEnv` remains same-namespace and external sources are not adopted or modified.

Explicit restricted compatibility uses `--namespaces=team-a,team-b`. Exactly one
scope must be selected: missing scope, an empty/invalid namespace list, and
combining `--all-namespaces` with any supplied `--namespaces` (including an empty
value) are rejected by flag presence, even with `--all-namespaces=false`.
An existing restricted configuration is never silently widened. Admission
accepting an Application alone does not prove it is watched in restricted mode.
Existing-installation migration is not part of these steps.

<a id="installation-conditional-fresh-install-procedure"></a>

## Installation: fresh-install procedure

**Fresh installations only.** Ask your cluster administrator to confirm there is
no existing Operator installation or conflicting fixed-name package resource.
For an existing installation, upgrade, or certificate repair, stop and arrange
an administrator-led maintenance plan. Do not apply these steps over an existing
bootstrap Job or perform a rolling Operator restart: the Job template is
immutable, and the Operator has no leader election to protect overlapping
instances.

### Prerequisites and explicit inputs

You need:

- A reachable Kubernetes cluster and `kubectl` configured for an explicitly
  approved context. The package uses standard Kubernetes CRD, admission webhook,
  Deployment, Service, and Ingress APIs; compatibility with your cluster version
  needs administrator assessment.
- Nodes matching the explicitly selected package platform wherever the Operator
  bootstrap Job or Deployment may schedule. For example, `linux/arm64` requires
  Linux/ARM64 nodes; do not infer node architecture from your terminal.
- Permission to read/create the system namespace, install cluster-scoped CRD,
  RBAC and validating-webhook resources, and install namespaced ServiceAccounts,
  Roles/RoleBindings, Job, Service and Deployment. Bootstrap and runtime use
  separate packaged ServiceAccounts and permissions; bootstrap prepares admission
  TLS, not arbitrary user namespaces in cluster-wide mode.
- Authorized access to each eligible node's container runtime to import the
  archive. Application images, including `nginx:latest`, must separately be
  accessible to those nodes.
- An authorized package builder with the pinned Go/build tools, Docker Buildx,
  compatible image availability, and permission for any required downloads.
  See [Operator development](../modules/operator/README.md). Build authorization
  is not cluster, registry-publication, or release-publication authorization.
- Either `sha256sum` (commonly on Linux) or `shasum` (available on macOS).
  Use an existing tool; if neither is available, stop and ask your administrator.
- All four matching package files in one fresh dedicated directory:
  `install.yaml`, `operator-image.tar`, `metadata.txt`, and `SHA256SUMS`.
  Never mix files from different packages or reuse an earlier download directory.

The Operator namespace is `paas-system`. The standard package has no fixed list
of Application namespaces. This tutorial explicitly creates `operator-example`
after installation; its name is not a special registration. Choose the
IngressClass during generation (`traefik` for the HTTP examples below), not by an
undocumented edit to the resulting manifest.

Running the minimal example needs neither external HTTP nor an Ingress
Controller. HTTP examples additionally need an installed controller handling
IngressClass `traefik`, its reachable HTTP entrypoint, and either DNS/manual
hostname mapping or the [local forwarded-entrypoint alternative](#2-add-http-access)
below. No public domain, application TLS certificate, HTTPS, or certificate
resolver is needed for these HTTP steps.
Internal admission TLS is separate and prepared during bootstrap.

### 1. Obtain and inspect the matching package

Use source containing the coordinated cluster-wide implementation, not the
historical release tag. Have the authorized builder run from `modules/operator/`
in a dedicated source checkout with explicit inputs:

```sh
set -eu
: "${IMAGE:?Set the unique local Operator image reference}"
: "${SOURCE_REVISION:?Set the exact source revision or content-snapshot identifier}"
: "${PLATFORM:?Set the eligible node platform, for example linux/arm64}"
: "${INGRESS_CLASS:?Set the installed IngressClass, traefik for this tutorial}"
unset TARGET_NAMESPACES
make package IMAGE="$IMAGE" SOURCE_REVISION="$SOURCE_REVISION" \
  PLATFORM="$PLATFORM" INGRESS_CLASS="$INGRESS_CLASS"
```

The default standard package explicitly selects `--all-namespaces`; do not carry
over an old fixed-list package override. Standard `make render` and `make package`
reject **any supplied `TARGET_NAMESPACES`**, even an empty environment variable or
Makefile command-line assignment. Unset it and omit any such assignment; these
targets are not restricted-mode switches. See the
[explicit restricted renderer](../modules/operator/README.md#restricted-renderer-only)
for compatibility, not an existing-installation migration.

`SOURCE_REVISION` must identify the actual bytes used to build the package: a
dirty checkout needs a distinguishable content snapshot, not just its base
commit. Package generation runs build/test gates and creates a local image
archive; do not infer a current CI or live-cluster result from these instructions.
Stop on any generation failure.

The output is in `modules/operator/bin/package/` (or `bin/package/` relative to
the module). Before distributing the unchanged matching files, the builder
should record checksums for this exact package in that directory:

```sh
cd bin/package
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum install.yaml operator-image.tar metadata.txt > SHA256SUMS
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 install.yaml operator-image.tar metadata.txt > SHA256SUMS
else
  printf '%s\n' 'No supported SHA256 tool available; stop.' >&2
  exit 1
fi
```

For installation, obtain all four files in a fresh dedicated package directory
from this builder. Never merge an earlier package directory or mix source
revisions, manifests, metadata, and archives. Verify them before import:

```sh
set -eu
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum --check SHA256SUMS
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 --check SHA256SUMS
else
  printf '%s\n' 'No supported SHA256 tool available; stop.' >&2
  exit 1
fi
```

Expect checksum entries for exactly `install.yaml`, `operator-image.tar`, and
`metadata.txt`, each reporting `OK`. `SHA256SUMS` does not checksum itself.
Checksums supplied with the package verify consistency, not separate publisher
authenticity. Confirm the repository, source snapshot, and provenance with your
administrator; a checksum alone does not establish trust.

Stay in this package directory. Set `KUBE_CONTEXT` to the exact context approved
by your administrator; the prompt below deliberately supplies no default:

```sh
printf 'Approved kubectl context: '
read -r KUBE_CONTEXT
test -n "$KUBE_CONTEXT"
export KUBE_CONTEXT
ls install.yaml operator-image.tar metadata.txt SHA256SUMS
cat metadata.txt
kubectl --context "$KUBE_CONTEXT" get nodes \
  -o custom-columns=NAME:.metadata.name,OS:.status.nodeInfo.operatingSystem,ARCH:.status.nodeInfo.architecture
```

Keep this variable set for every later terminal step. Raw `make package` metadata
contains `source_revision`, `image_reference`, `image_id`, `platform`, `buildx`,
`go`, `controller_gen`, `setup_envtest`, `envtest_kubernetes`, `kustomize`, and
`builder`. Require these identity/toolchain fields and compare them with the
builder's exact source snapshot, selected platform, image identity, and pinned
tools. **Raw metadata has no namespace-scope or IngressClass fields.** Inspect
`install.yaml` itself for scope and class; absent metadata fields do not establish
either, and source installation does not require release preparation/publication.

Inspect `install.yaml` locally: both `Job/operator-bootstrap` and
`Deployment/operator` must use the `image_reference` recorded in `metadata.txt`,
`imagePullPolicy: Never`, explicit `--all-namespaces` with no `--namespaces`,
and the selected IngressClass (`--ingress-class=traefik` for this tutorial).
Check that runtime permissions are cluster-wide only for the Operator's required
resource types/verbs, bind its packaged ServiceAccount, and do not grant users
access or include cluster-admin/unrelated wildcards. Compare source revision and
image identity with the provider's package identity and archive contents;
filenames alone do not prove they match. If any required metadata is absent,
anything differs, or provenance cannot be established, stop. The manifest and
image archive must remain unchanged throughout import and installation.

### 2. Import the Operator image on every eligible node

Have the administrator transfer the unchanged `operator-image.tar` to **each
node where either Operator workload can schedule**, then import it into that
node's Kubernetes container runtime. On k3s with the bundled `ctr` client and
the following socket, run from the directory containing the archive **on each
node**, not on your workstation:

```sh
sudo ctr --address /run/k3s/containerd/containerd.sock --namespace k8s.io \
  images import operator-image.tar
sudo ctr --address /run/k3s/containerd/containerd.sock --namespace k8s.io \
  images list
```

Confirm the exact metadata image reference and matching image identity in every
node runtime. Other runtimes/socket locations need their administrator's
equivalent import procedure. For containerized nodes, use authorized access
inside each node container. Loading the image into host Docker does **not**
load a node's runtime. `Never` means Kubernetes will not pull the Operator image
if it is missing.

### 3. Apply bootstrap, then runtime

Return to your terminal in the package directory. Stop on any failed command;
do not bypass admission or delete conflicting resources to continue.

```sh
set -eu
: "${KUBE_CONTEXT:?Set the approved context first}"
system_namespace="$(kubectl --context "$KUBE_CONTEXT" get namespace paas-system --ignore-not-found -o name)"
if [ -z "$system_namespace" ]; then
  kubectl --context "$KUBE_CONTEXT" create namespace paas-system
fi
kubectl --context "$KUBE_CONTEXT" apply \
  -l paas.mhmirzaei.ir/install-stage=bootstrap -f install.yaml
kubectl --context "$KUBE_CONTEXT" -n paas-system wait \
  --for=condition=Complete job/operator-bootstrap --timeout=180s
kubectl --context "$KUBE_CONTEXT" apply \
  -l paas.mhmirzaei.ir/install-stage=runtime -f install.yaml
kubectl --context "$KUBE_CONTEXT" wait --for=condition=Established \
  crd/applications.paas.mhmirzaei.ir --timeout=120s
kubectl --context "$KUBE_CONTEXT" -n paas-system rollout status \
  deployment/operator --timeout=180s
```

In the standard cluster-wide package, bootstrap prepares internal TLS and
admission trust using its separate ServiceAccount; it does not create, adopt, or
relabel user namespaces. Job completion alone does not mean the runtime webhook
is reachable. The runtime
stage installs the CRD, resource-type-limited cluster-wide runtime permissions,
webhook Service, and Operator.
The rollout should finish with one available Operator replica. The next
Application apply also checks that an actual API request can reach admission;
an unavailable/untrusted webhook rejects creates/updates rather than bypassing
validation. Rollout readiness alone does not prove certificate trust.

## Use it: nginx from minimal to HTTP and environment

Continue only after installation is ready and you have permission to manage
Applications in `operator-example`. An authorized user/administrator must
explicitly create this namespace; the package does not create it for you:

```sh
: "${KUBE_CONTEXT:?Set the approved context first}"
kubectl --context "$KUBE_CONTEXT" create namespace operator-example
```

If it already exists or the name conflicts, stop and confirm ownership and
authorization rather than adopting, relabeling, or deleting it. No Operator
restart, configuration edit, bootstrap rerun, or new per-namespace runtime grant
is needed for this post-install namespace. Save the following files in your
current working directory. These examples update **one** Application,
`example-nginx`, rather than creating three separate workloads.

### 1. Start with a minimal Application

Save as `nginx-minimal.yaml`:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-nginx
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
```

```sh
kubectl --context "$KUBE_CONTEXT" -n operator-example apply -f nginx-minimal.yaml
kubectl --context "$KUBE_CONTEXT" -n operator-example wait \
  --for=condition=Ready application/example-nginx --timeout=180s
kubectl --context "$KUBE_CONTEXT" -n operator-example get application example-nginx \
  -o jsonpath='{.metadata.generation}{" requested; "}{.status.observedGeneration}{" observed\n"}{.status.conditions}{"\n"}'
```

Expect `Ready=True` for the current generation after the workload is available.
Check that **both** `status.observedGeneration` and the Ready condition's
`observedGeneration` equal `metadata.generation`. A wait can see an older
condition immediately after an edit; if the generations differ, inspect again
until they match. On timeout or `Ready=False`, use the reason/message and the
troubleshooting table, rather than assuming success.

No port is inferred from nginx: this first example creates neither Service nor
Ingress. CPU `100m` means one tenth of a CPU; memory `128Mi` means 128
mebibytes. These are small example allocations, not a guarantee that every
image or cluster can run within them.

### 2. Add HTTP access

Save as `nginx-http.yaml`:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-nginx
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
  domain: app.example.test
```

```sh
kubectl --context "$KUBE_CONTEXT" -n operator-example apply -f nginx-http.yaml
kubectl --context "$KUBE_CONTEXT" -n operator-example wait \
  --for=condition=Ready application/example-nginx --timeout=180s
kubectl --context "$KUBE_CONTEXT" -n operator-example get application example-nginx -o yaml
kubectl --context "$KUBE_CONTEXT" -n operator-example get deployment,service,ingress
```

Verify the latest-generation status as above. Generated resource names are not
the Application name; identify this Application's resources by their
`metadata.ownerReferences` in resource YAML if the namespace has other workloads.
The Service routes TCP port 80 to the container's port 80; the Ingress routes
HTTP host `app.example.test`, prefix `/`, through class `traefik`.

Choose **one** of the following HTTP methods and reuse it after later changes.

**Normal DNS/manual mapping:** ask your administrator for the reachable HTTP
entrypoint address. Arrange DNS or an administrator-maintained local `/etc/hosts`
mapping of `app.example.test` to that address on the machine where you will browse
or run curl. The synthetic hostname does not resolve automatically; it is not
necessarily a node address or `127.0.0.1`. Once that mapping exists and port 80
is reachable:

```sh
curl --fail --show-error --include http://app.example.test/
```

**Local forwarded entrypoint:** if your administrator instead provides an
approved loopback HTTP forward to the Ingress Controller, enter its address and
port below. This needs no DNS or `/etc/hosts` change:

```sh
printf 'Approved loopback HTTP entrypoint (address:port): '
read -r HTTP_ENTRYPOINT
test -n "$HTTP_ENTRYPOINT"
curl --connect-to "app.example.test:80:${HTTP_ENTRYPOINT}" \
  --noproxy app.example.test --fail --show-error --include http://app.example.test/
```

`--connect-to` changes only the connection destination. The URL's hostname and
HTTP Host remain `app.example.test`, as required by the Ingress. Keep
`HTTP_ENTRYPOINT` set for the later check. It is a terminal connection setting,
not an Application environment variable; keep `spec.domain: app.example.test`
without a port.
This is HTTP, not a TLS or certificate configuration.

Expect HTTP `200` and the default nginx page containing `Welcome to nginx!`.
With normal DNS/manual mapping, you can also check the page in a browser.
**Ready is not an HTTP check**: DNS, the Ingress Controller, routing, or
application behavior can still fail.

### 3. Add synthetic environment configuration

Save as `nginx-env.yaml`:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-nginx
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
  domain: app.example.test
  env:
    - name: EXAMPLE_COLOR
      value: blue
    - name: EXAMPLE_TOKEN
      value: synthetic-not-a-credential
      secret: true
```

```sh
kubectl --context "$KUBE_CONTEXT" -n operator-example apply -f nginx-env.yaml
kubectl --context "$KUBE_CONTEXT" -n operator-example wait \
  --for=condition=Ready application/example-nginx --timeout=180s
kubectl --context "$KUBE_CONTEXT" -n operator-example get application example-nginx -o yaml
```

Check latest-generation status again. The values are delivered through dedicated
ConfigMap/Secret references. A **ConfigMap** stores non-confidential configuration;
a **Secret** is a Kubernetes object intended for confidential data and needs
appropriate access controls. These values are synthetic: `secret: true` does
not hide the literal already present in this Application file or API object.
Arbitrary environment variables do **not** reconfigure stock nginx or change its
welcome page.

### 4. Edit, verify, and delete only the example

In `nginx-env.yaml`, change `spec.resources.memory` from `"128Mi"` to `"192Mi"`.
Apply that file again, wait, and compare generations:

```sh
kubectl --context "$KUBE_CONTEXT" -n operator-example apply -f nginx-env.yaml
kubectl --context "$KUBE_CONTEXT" -n operator-example wait \
  --for=condition=Ready application/example-nginx --timeout=180s
kubectl --context "$KUBE_CONTEXT" -n operator-example get application example-nginx -o yaml
```

Repeat the HTTP method you chose in step 2. For normal DNS/manual mapping:

```sh
curl --fail --show-error --include http://app.example.test/
```

For a local forwarded entrypoint, reuse the approved destination:

```sh
: "${HTTP_ENTRYPOINT:?Set the approved loopback HTTP entrypoint first}"
curl --connect-to "app.example.test:80:${HTTP_ENTRYPOINT}" \
  --noproxy app.example.test --fail --show-error --include http://app.example.test/
```

Expect current-generation readiness and the same nginx HTTP response. When
finished, delete only this Application:

```sh
kubectl --context "$KUBE_CONTEXT" -n operator-example delete application example-nginx
kubectl --context "$KUBE_CONTEXT" -n operator-example get application example-nginx --ignore-not-found
```

The final query should return no Application. Kubernetes garbage collection
removes its owned resources asynchronously. Do not delete the namespace,
Operator, CRD, or shared environment sources as tutorial cleanup.

## Complete input and field reference

The small tutorial does not need a base environment. The following independent
reference shows **all supported Spec fields** and a complete synthetic
ConfigMap source. Save as `nginx-reference.yaml` if you want to try it; it creates
`reference-nginx`, not the tutorial Application. Applying it requires permission
to create the ConfigMap as well as the Application in `operator-example`.

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: shared-example
  namespace: operator-example
data:
  EXAMPLE_COLOR: blue
  EXAMPLE_SHARED: unchanged
---
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: reference-nginx
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
  domain: reference.example.test
  baseEnv:
    kind: ConfigMap
    name: shared-example
  env:
    - name: EXAMPLE_COLOR
      value: green
      secret: false
      overwrite: true
    - name: EXAMPLE_SHARED
      value: not-selected-over-base
      secret: false
      overwrite: false
    - name: EXAMPLE_TOKEN
      value: synthetic-not-a-credential
      secret: true
      overwrite: false
```

The process receives `EXAMPLE_COLOR=green` and `EXAMPLE_SHARED=unchanged`.
The shared ConfigMap stays blue and is neither adopted nor modified.
`reference.example.test` would need its own external hostname mapping for HTTP.

| Input | Type / required | Meaning, constraints, and absence behavior |
| --- | --- | --- |
| `apiVersion` | String; required | `paas.mhmirzaei.ir/v1alpha1`. |
| `kind` | String; required | `Application`. |
| `metadata.name` | String; required here | Kubernetes DNS-subdomain resource name, unique in its namespace; use a short lowercase name such as `example-nginx`. |
| `metadata.namespace` | String; explicit in examples | Existing Kubernetes namespace where you are authorized to manage Applications; examples use `operator-example`. Standard cluster-wide scope watches every namespace; an explicit restricted install watches only its configured list. Without this field, kubectl's selected namespace applies. |
| `spec.image` | String; required | Nonempty valid Docker image reference. Validation does not check that the tag exists or is pullable. |
| `spec.resources` | Object; required | Both `cpu` and `memory` are required; neither has a default. |
| `spec.resources.cpu` | Quantity string; required | Minimum `100m` (equivalent to `0.1` CPU). The same quantity becomes request and limit. |
| `spec.resources.memory` | Quantity string; required | Minimum `64Mi`. The same quantity becomes request and limit. Use Kubernetes Quantity syntax, for example `"128Mi"`, not invented `MB`/`GB` units. |
| `spec.port` | Integer; optional | If supplied, `1..65535`; null is invalid. No default or image-port inference. Creates a ClusterIP Service and container port with this number. Omission means no Service. |
| `spec.domain` | String or null; optional | Nonempty lowercase DNS hostname, not an IP, wildcard, URL, protocol, path, or port suffix; requires `spec.port`. Absent/null/empty means no Ingress. A port without a domain gives only an internal Service. |
| `spec.env` | Ordered list; optional | No default; omit for no entries, or use `[]`. Explicit null is invalid. Duplicate names are allowed. |
| `spec.env[].name` | String; required when value exists | Nonempty valid environment name and ConfigMap/Secret key. Names such as `EXAMPLE_COLOR` satisfy both. Items without `value` are skipped. |
| `spec.env[].value` | Any JSON value; optional | Missing means skip the item; `null` means the text `null`; `""` means an empty string. Conversion details below. |
| `spec.env[].secret` | Boolean, number, string, or null; optional | Only boolean `true`, numeric one, and exact string `"true"` select Secret; other permitted values select ConfigMap. No default field value. Arrays/objects are invalid. |
| `spec.env[].overwrite` | Boolean; optional | Defaults to false. If a base has this name, false/absent keeps its value; true uses this Application's selected value without changing the base. Null and strings are invalid. |
| `spec.baseEnv` | Object or null; optional | Absent/null means none. Otherwise exactly `kind` and `name` are required. No extra fields, including `namespace`. |
| `spec.baseEnv.kind` | String; required in object | Exactly `ConfigMap` or `Secret`; one source only. |
| `spec.baseEnv.name` | String; required in object | Nonempty DNS-subdomain name in the Application's own namespace. Cross-namespace references are unsupported. |

### Environment selection and shared sources

For each name, first prefer entries selecting Secret over all ConfigMap entries,
then use the **last entry within the winning group**, including its `overwrite`
setting. An item without `value` never participates, but supplied `secret` and
`overwrite` fields still must have valid types.

Numeric `1`, `1.0`, and `1e0` select Secret after Kubernetes decoding; string
`"1"`, `"True"`, false, and null do not. Numeric input can normalize before
selection; classification from its original token spelling is not guaranteed.

The winning value becomes a dedicated ConfigMap/Secret key reference. With a
same-name base key, false/absent overwrite leaves the base value effective; true
overrides it for this Application only. Without a matching base key, the selected
value is used regardless of overwrite. False does not freeze managed values
against future edits.

The base source is consumed through `envFrom` in the same namespace. A missing,
unreadable, or terminating source prevents preparation and latest-generation
readiness; it does not silently supply an empty base or fall back to an older
reference. Existing Pods may continue running. Creating/restoring the source
allows recovery without changing the Application. Source changes can roll Pods;
environment changes do not alter an already running process in place. Removing
`baseEnv` detaches it. Neither overwrite, detachment, nor deleting an Application
modifies the external source or other consumers.

<a id="numeric-contract-decision"></a>

### Value conversion and exact strings

Top-level strings become their decoded text, preserving embedded/leading/trailing
whitespace. Booleans and ordinary numbers become text. Arrays and objects become
compact semantic JSON text, preserving nested string contents and JSON kinds,
not source whitespace, object-key order, equivalent escaping, or numeric token
spelling. Explicit null becomes `null`.

Use quoted strings when precision matters: `"9223372036854775809"`, `"0001"`,
and `"1e+30"` remain exact text, including when nested inside arrays/objects.
Ordinary JSON numbers are accepted with Kubernetes-native precision limitations;
arbitrary-precision number preservation is not guaranteed.

**A Secret destination does not conceal manifest literals.** Never put real
credentials into examples or reports. For existing confidential data, arrange a
properly permissioned same-namespace Secret source rather than copying its
contents into an Application.

## Status: output, not input

Do not author `status` in Application YAML. The Operator writes it separately.
`status.observedGeneration` and each condition's `observedGeneration` identify
the Application generation evaluated; compare both with `metadata.generation`
before treating a result as current. The Deployment has its own independent
generation counter, which is not comparable to the Application's.

The primary condition is `Ready`. `True` means required resources have converged
and the current single-replica rollout is available, including its ten-second
minimum ready period. It does not guarantee application health or HTTP reachability.
Conditions also provide a `reason`, safe `message`, and `lastTransitionTime`.

| Reason | Interpretation |
| --- | --- |
| `Ready` | Current execution available and required resources converged. |
| `Progressing` | Waiting for the current execution. |
| `ImagePullFailed` | Current container cannot pull its image. |
| `ContainerPreparationFailed` | Container configuration/creation failed. |
| `CrashLoopBackOff`, `OOMKilled`, `ProcessExited` | Container is crashing, exceeded memory, or exited; Kubernetes continues recovery. |
| `PermissionDenied` | A required API operation is forbidden. |
| `OwnershipConflict` | A required resource belongs to another controller. |
| `ReconcileFailed` | Other preparation/reconciliation failure, including a missing required base. |

## Troubleshooting

Use the explicit context and namespace on every diagnostic command. Inspect
resource descriptions, status, events, and only relevant sanitized logs. Do not
dump Secrets, kubeconfig, or entire environments into reports.

| Symptom | Likely check | Next action |
| --- | --- | --- |
| Bootstrap or Operator not ready | Job/Pod events in `paas-system`, imported image identity/platform on every eligible node, RBAC, and stage ordering | Ask the administrator to correct the prerequisite; Job Complete is not runtime readiness. Do not force-replace resources. |
| Application create/update reports a webhook/TLS error | Runtime availability, webhook Service routing, certificate validity and trust | Administrator maintenance is required; do not disable fail-closed validation. |
| Application has no status/workload | Exact installed source/package identity, explicit runtime scope, runtime permissions and sanitized controller errors | Standard scope must use `--all-namespaces`; restricted installs watch only their explicit list. Do not widen an existing install silently or rerun bootstrap to register a namespace. Admission acceptance alone is insufficient. |
| Operator image missing / application image pull failure | Operator archive in node runtime versus application's image tag, architecture, registry connectivity and permissions | Import the matching Operator archive where needed; fix application image availability separately. A host Docker image is insufficient. |
| Invalid Application rejected | Error field, required Quantity strings/minima, port/domain dependency, env types, base reference shape | Correct the YAML and reapply; a rejected update does not replace the previously stored Spec. |
| Ready is false or stale | Compare generations; inspect current workload events and reason/message | Wait for the latest rollout or resolve scheduling/capacity, crash, memory, or container preparation problems. A Running Pod alone is insufficient. |
| Base environment unavailable | Exact kind/name in the same namespace, existence, termination and read permissions | Restore the required source/permission; do not substitute or mutate a shared source to mask the failure. |
| Ownership conflict | Owner references on the conflicting generated resource | Ask the administrator to resolve the conflict; do not delete/adopt an unfamiliar resource. |
| Ready but HTTP fails | Host mapping, reachable entrypoint, `traefik` controller/class, Ingress host, Service port and ready backends | Correct the external prerequisite or routing; test `/` with the exact configured hostname. |
| Environment change does not change nginx page | Stock nginx does not interpret arbitrary variables as configuration | Verify intended environment wiring; use image-supported configuration for real behavior changes. |

## Cluster-wide acceptance fixture

The synthetic [issue #34 fixture](https://github.com/mirzawho/paas-engine/issues/34)
is **not one pre-install apply**. With separately approved cluster access,
installation, fixture creation, and test-owned cleanup authority:

1. Create only `operator-scope-before` before installation. Stop if its name or
   any fixed package resource conflicts with a foreign resource.
2. Install the exact generated package in bootstrap/runtime order and wait for
   CRD/admission availability and runtime readiness. The packaged
   `paas-system/operator-bootstrap` and `paas-system/operator` ServiceAccounts
   must perform bootstrap and reconciliation, respectively; administrator repair
   must not hide missing packaged permissions.
3. Submit `scope-nginx` in the first namespace, with `nginx:latest`, CPU `"100m"`,
   and memory `"128Mi"`. Only after the Operator is ready, create
   `operator-scope-after` and its same-name Application with the same Spec.
   Do not restart/reconfigure the Operator, rerun bootstrap, or add per-namespace
   runtime grants. Do not let setup pre-create the second namespace.
4. Require real available Pods and current-generation `Ready=True` for both.
   Update the first Application to memory `"192Mi"` and then delete only that
   Application. Verify namespace isolation, eventual owned-resource cleanup,
   and preservation of the second Application and unrelated resources.
5. Exercise post-install env/baseEnv and optional Service/Ingress behavior,
   source-change/restoration and ownership-conflict recovery, and reconciliation
   in a surviving namespace while a test-owned namespace terminates.

See the [developer acceptance boundaries](../modules/operator/README.md#cluster-wide-acceptance-order-and-boundaries)
and [exact authorized local-fixture invocation](../modules/operator/README.md#authorized-local-cluster-fixture-invocation).
The automated fixture performs this order itself and requires all reserved
namespaces to be absent initially; do not manually pre-create them before running
it. Cleanup must be explicitly authorized, test-owned, and UID-bounded, preserving
replaced/unrelated objects. It may release its own deliberately held test
finalizer, not foreign finalizers or forced finalization. No broad delete or
unfamiliar namespace adoption is allowed.

The fixture verifies effective Pod environment references/sources, not a runtime
process probe, and network wiring/readiness, not an HTTP response body. Static
checks, isolated API tests, or Running Pods alone are not packaged-identity
acceptance. The new fixture has only compiled and been discovered; no issue #34
live result or behavioral RED is established by that. No cluster execution is
recorded or authorized by this documentation.

<a id="historical-restricted-release-operator-v010"></a>

## Historical restricted release: operator-v0.1.0

The published
[operator-v0.1.0 release](https://github.com/mirzawho/paas-engine/releases/tag/operator-v0.1.0)
is a historical **restricted-scope** alternative, not the standard cluster-wide
source package. Its pinned files are
[install.yaml](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/install.yaml),
[operator-image.tar](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/operator-image.tar),
[metadata.txt](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/metadata.txt),
and [SHA256SUMS](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/SHA256SUMS).
They do not contain issue #34. Do not substitute them into the cluster-wide
walkthrough or edit their manifests to simulate a new matching package.

**Historical validated scope:** the exact published assets passed fresh
installation, current-generation nginx readiness, and HTTP checks through a
locally forwarded Ingress entrypoint on Linux/ARM64 k3s `v1.37.1+k3s1`.
That evidence applies only to those assets and that restricted installation,
not a newly generated package, another cluster, current CI, or issue #34.

The historical configuration used `paas-system`, the explicit managed list
`phase1-acceptance,phase1-secondary,operator-example`, and IngressClass `traefik`.
Its bootstrap prepared missing target namespaces without adopting existing ones.
The historical metadata includes `release_version=operator-v0.1.0`,
`source_revision=3b0a3013614e54683fb6ad890e0a985a450c60b3c40d3ea21e4aa8905ea28165`,
`platform=linux/arm64`, `target_namespaces`, `ingress_class`, `image_reference`,
and `image_id`. Both workloads used the matching image with
`imagePullPolicy: Never`, the restricted namespace list, and
`--ingress-class=traefik`. These are historical identity checks, not the schema
or scope of the new standard package.

For an administrator who intentionally selects this historical alternative,
obtain all four unchanged files in a fresh dedicated directory and verify
checksums. Do not merge an existing directory or proceed after a failed download:

```sh
set -eu
RELEASE_TAG=operator-v0.1.0
PACKAGE_DIR="operator-package-${RELEASE_TAG}"
mkdir "$PACKAGE_DIR"
cd "$PACKAGE_DIR"
BASE_URL="https://github.com/mirzawho/paas-engine/releases/download/${RELEASE_TAG}"
curl -q --fail --location --show-error --output install.yaml "${BASE_URL}/install.yaml"
curl -q --fail --location --show-error --output operator-image.tar "${BASE_URL}/operator-image.tar"
curl -q --fail --location --show-error --output metadata.txt "${BASE_URL}/metadata.txt"
curl -q --fail --location --show-error --output SHA256SUMS "${BASE_URL}/SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum --check SHA256SUMS
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 --check SHA256SUMS
else
  printf '%s\n' 'No supported SHA256 tool available; stop.' >&2
  exit 1
fi
```

These pinned entrypoints were historically verified anonymously; no login/token
was needed. `curl -q` ignores local curl configuration, and `--location` follows
GitHub's signed expiring redirects. Retain the pinned GitHub entrypoint, not a
temporary redirect URL. Checksums verify consistency, not independent publisher
authenticity. This is a download reference, not authorization to install, upgrade,
or migrate an existing installation; arrange any fresh restricted installation
with the administrator under that release's matching instructions.

<a id="phase1-design-decisions"></a>

## Current limitations and operating boundaries

- This Operator runs existing images with one replica. It provides no source
  build, autoscaling, manual-stop field, application health probes,
  HTTPS/certificate automation, or Gateway API configuration.
- Namespace scope and IngressClass are installation settings, not Application
  fields. Cluster-wide reconciliation is not tenant authorization or isolation.
  The webhook can handle Application creates/updates outside a restricted
  runtime's watched list too. Administrators must separately control user access.
- Updates across resources are not atomic. Readiness is latest-configuration
  rollout information, not a business-health or external-network guarantee.
- Shared environment sources remain unchanged by reconciliation; this is not
  an object-level RBAC write-isolation guarantee.
- Internal admission certificates last one year. There is no proactive automatic
  renewal; valid material is reused even near expiry. Invalid/expired material
  needs administrator-driven bootstrap repair and serialized runtime replacement,
  with admission trust checked again. Do not use this fresh-install tutorial as
  a repair or upgrade procedure.
- There is no leader election or guaranteed zero-downtime Operator maintenance.
  Keep a single Operator instance.
