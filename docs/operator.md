# Application Operator user guide

The Application Operator is for people who want to run an **existing container
image** on Kubernetes without maintaining its workload and networking YAML
separately. An `Application` describes the image, resource allocation, optional
environment variables, and optional HTTP hostname. It does not build source code.

Download the version-pinned
[install.yaml for operator-v0.1.0](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/install.yaml)
with its matching image archive, metadata, and checksums below. Applying the YAML
alone is not a complete installation: import the image before bootstrap/runtime.

**Validated scope:** `operator-v0.1.0` on Linux/ARM64 k3s `v1.37.1+k3s1`.
The exact published assets have passed fresh installation, current-generation
nginx readiness, and HTTP checks through a locally forwarded Ingress entrypoint.
Other cluster versions and configurations need their own compatibility checks.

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
- Linux/ARM64 nodes wherever the Operator bootstrap Job or Deployment may
  schedule. The package image is `linux/arm64`; do not assume your terminal's
  architecture matches the nodes.
- Permission to read/create the system namespace, install cluster-scoped CRD,
  RBAC and validating-webhook resources, and install namespaced ServiceAccounts,
  Roles/RoleBindings, Job, Service and Deployment. Bootstrap also needs its
  packaged permissions to prepare target namespaces and admission TLS.
- Authorized access to each eligible node's container runtime to import the
  archive. Application images, including `nginx:latest`, must separately be
  accessible to those nodes.
- For public downloads, `curl` and either `sha256sum`
  (commonly on Linux) or `shasum` (available on macOS). Use an existing tool;
  if neither is available, stop and ask your administrator.
- All four matching package files in one fresh dedicated directory:
  `install.yaml`, `operator-image.tar`, `metadata.txt`, and `SHA256SUMS`.
  Never mix files from different packages or reuse an earlier download directory.

The package configuration is fixed: Operator namespace `paas-system`, managed
Application namespaces `phase1-acceptance`, `phase1-secondary`, and
`operator-example`, and IngressClass `traefik`. The tutorial uses
`operator-example`. A different namespace or ingress class needs an
administrator-provided matching package, not an undocumented manifest edit.

Running the minimal example needs neither external HTTP nor an Ingress
Controller. HTTP examples additionally need an installed controller handling
IngressClass `traefik`, its reachable HTTP entrypoint, and either DNS/manual
hostname mapping or the [local forwarded-entrypoint alternative](#2-add-http-access)
below. No public domain, application TLS certificate, HTTPS, or certificate
resolver is needed for these HTTP steps.
Internal admission TLS is separate and prepared during bootstrap.

### 1. Obtain and inspect the matching package

Use the published
[operator-v0.1.0 package](https://github.com/mirzawho/paas-engine/releases/tag/operator-v0.1.0):
[install.yaml](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/install.yaml),
[operator-image.tar](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/operator-image.tar),
[metadata.txt](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/metadata.txt),
and [SHA256SUMS](https://github.com/mirzawho/paas-engine/releases/download/operator-v0.1.0/SHA256SUMS).
Do not substitute an authenticated Actions artifact or mix package versions.

Run the following in a shell from a writable parent directory. The commands pin
the version rather than following a changing "latest" release. `mkdir` must
succeed: an existing directory is a reason to stop, not to merge its contents.
Stop on any download or checksum failure; do not install a partial package.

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

These pinned GitHub entrypoints have been verified anonymously: no login or token
is required. `curl -q` ignores a local curl configuration file for these downloads.
GitHub may automatically redirect to a signed, expiring asset
URL; `--location` follows it. That redirect is acceptable, but save the pinned
GitHub entrypoint, not the temporary redirect, as the download address.

Expect checksum entries for exactly `install.yaml`, `operator-image.tar`, and
`metadata.txt`, each reporting `OK`. `SHA256SUMS` is downloaded separately and
does not checksum itself. Checking the downloaded bytes against checksums from
the same release verifies package consistency, not separate publisher
authenticity. Confirm the repository, chosen version, and provenance with your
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

Keep this variable set for every later terminal step. The release
metadata includes `release_version`, `source_revision`, `platform`,
`image_reference`, `image_id`, `target_namespaces`, and `ingress_class`.
Confirm `release_version` is `operator-v0.1.0`, `source_revision` is
`3b0a3013614e54683fb6ad890e0a985a450c60b3c40d3ea21e4aa8905ea28165`,
`platform` is `linux/arm64`, and the namespaces and class match the fixed
configuration.
Inspect `install.yaml` locally: both `Job/operator-bootstrap` and
`Deployment/operator` must use the `image_reference` recorded in `metadata.txt`,
`imagePullPolicy: Never`, the three namespaces above, and
`--ingress-class=traefik`. Compare source revision and image identity with the
provider's package identity and archive contents; filenames alone do not prove
they match. If any required metadata is absent, anything differs, or provenance
cannot be established, stop. The manifest and image archive must remain
unchanged throughout import and installation.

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

Bootstrap prepares missing target namespaces without adopting existing ones,
internal TLS, and admission trust using its separate ServiceAccount. Job
completion alone does not mean the runtime webhook is reachable. The runtime
stage installs the CRD, scoped permissions, webhook Service, and Operator.
The rollout should finish with one available Operator replica. The next
Application apply also checks that an actual API request can reach admission;
an unavailable/untrusted webhook rejects creates/updates rather than bypassing
validation. Rollout readiness alone does not prove certificate trust.

## Use it: nginx from minimal to HTTP and environment

Continue only after installation is ready and you have permission to manage
Applications in `operator-example`. Save the following files in your current
working directory. These examples update **one** Application, `example-nginx`,
rather than creating three separate workloads.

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
| `metadata.namespace` | String; explicit in examples | Kubernetes namespace name in the configured managed scope; use `operator-example`. Without it, kubectl's selected namespace applies, which may not be managed. |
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
| Bootstrap or Operator not ready | Job/Pod events in `paas-system`, imported image identity on every eligible ARM64 node, RBAC, and stage ordering | Ask the administrator to correct the prerequisite; Job Complete is not runtime readiness. Do not force-replace resources. |
| Application create/update reports a webhook/TLS error | Runtime availability, webhook Service routing, certificate validity and trust | Administrator maintenance is required; do not disable fail-closed validation. |
| Application has no status/workload | Application namespace versus the three managed namespaces | Use `operator-example`; admission accepting an object does not mean an out-of-scope namespace is reconciled. |
| Operator image missing / application image pull failure | Operator archive in node runtime versus application's image tag, architecture, registry connectivity and permissions | Import the matching Operator archive where needed; fix application image availability separately. A host Docker image is insufficient. |
| Invalid Application rejected | Error field, required Quantity strings/minima, port/domain dependency, env types, base reference shape | Correct the YAML and reapply; a rejected update does not replace the previously stored Spec. |
| Ready is false or stale | Compare generations; inspect current workload events and reason/message | Wait for the latest rollout or resolve scheduling/capacity, crash, memory, or container preparation problems. A Running Pod alone is insufficient. |
| Base environment unavailable | Exact kind/name in the same namespace, existence, termination and read permissions | Restore the required source/permission; do not substitute or mutate a shared source to mask the failure. |
| Ownership conflict | Owner references on the conflicting generated resource | Ask the administrator to resolve the conflict; do not delete/adopt an unfamiliar resource. |
| Ready but HTTP fails | Host mapping, reachable entrypoint, `traefik` controller/class, Ingress host, Service port and ready backends | Correct the external prerequisite or routing; test `/` with the exact configured hostname. |
| Environment change does not change nginx page | Stock nginx does not interpret arbitrary variables as configuration | Verify intended environment wiring; use image-supported configuration for real behavior changes. |

<a id="phase1-design-decisions"></a>

## Current limitations and operating boundaries

- This Operator runs existing images with one replica. It provides no source
  build, autoscaling, manual-stop field, application health probes,
  HTTPS/certificate automation, or Gateway API configuration.
- Namespace scope and IngressClass are installation settings, not Application
  fields. Scoped reconciliation is not tenant authorization: the webhook handles
  Application creates/updates beyond the managed namespaces too. Cluster
  administrators must separately control user access.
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
