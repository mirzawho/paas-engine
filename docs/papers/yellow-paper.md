# Yellow Paper — Application Operator technical specification

**Status: design proposal.** The repository does not yet implement this API. Required behavior and proposed defaults are distinguished below. Examples are illustrative.

The required API is a namespaced `paas.mhmirzaei.ir/v1alpha1` Application with one container, a required valid image, string CPU and memory resources with the stated minimums, an optional integer port, and at most one domain that requires a port. Absent/null/empty domain disables routing. The application API supports the simple `probe.startup` and `probe.readiness` shapes and ordered `envFrom`; the heterogeneous JSON environment semantics remain required. Replica, strategy, timing, trust, TLS, image-pull, retention, and other operational defaults remain proposals where marked below. Users provide an existing image and a small set of configuration. Kubernetes stores desired state; the Operator owns the resources needed to run it. The API does not expose raw Deployment, Service, Ingress, image pull secret, probe, or rollout objects.

## Resource identity

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
```

`metadata.name` and `metadata.namespace` are Kubernetes identity. The Operator observes Applications in all existing and future namespaces and does not create user namespaces. Same-name Applications in different namespaces are independent. The group, version, kind, namespaced scope, and one-container limit are required.

## Field table and decision state

The status column separates accepted constraints from proposed defaults. Admission errors must identify the field and a bounded reason without echoing environment values, Secret data, credentials, or the whole object. Invalid updates must be rejected before persistence and leave the prior valid object and generation unchanged.

| Field | Type and default | Contract rule | Status |
| --- | --- | --- |
| `spec.image` | Required string | Nonempty, syntactically valid image reference. Admission does not contact a registry. A syntactically valid but unavailable image is an execution failure. Use a pinned digest when reproducible bytes are required. | Required behavior. The experiment tested image parsing. |
| `spec.resources.cpu` | Required string | Parse as Kubernetes `resource.Quantity`; at least `100m`. | Accepted |
| `spec.resources.memory` | Required string | Parse as Kubernetes `resource.Quantity`; at least `64Mi`. | Accepted |
| `spec.replicas` | Optional integer; proposed default `1` | If present, positive `int32`; zero is unsupported. No autoscaling. | Proposed |
| `spec.port` | Optional integer | Range 1 through 65535. Absence means no Service and no Ingress; it is not network isolation. | Accepted |
| `spec.domain` | Optional string; absent, `null`, or empty disables routing | A nonempty domain requires `port` and identifies one host. Route `/` with `Prefix`; ingress class comes from installation configuration. No multi-domain or user path field. Host syntax validation is an implementation detail; live collisions are reported without changing a foreign Ingress. | Accepted shape; host-validation mechanism pending |
| `spec.registrySecret` | Optional Secret name | Proposed same-namespace `kubernetes.io/dockerconfigjson` Secret reference; raw `imagePullSecrets` are not exposed. The precise pre-storage versus reconcile check depends on API-server validation and reference availability. | Proposed |
| `spec.strategy` | Optional enum; proposed default `rolling` | `rolling` or `replace`. `replace` allows downtime and does not promise exactly-once execution. | Proposed |
| `spec.probe.startup.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.probe.readiness.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.envFrom` | Ordered list; optional | Supported shared-source input. Each item has exactly one `configMapRef.name` or `secretRef.name`, in the same namespace. Referenced sources and effective keys are required; an existing empty source is valid. No `optional`, prefix, or key-selection field. Read ConfigMap `Data`, never `BinaryData`. | Ordered references tested. Runtime resolution remains unimplemented. |
| `spec.env` | Ordered list; optional | Preserve absent/null/empty, exact JSON numbers, arrays/objects, duplicate order, Secret classification, and winner-only overwrite as specified below. | Required semantics. See the [API-server results](appendices/adr/0003-schema-and-admission.md). |

CPU and memory are strings so the public shape is simple and Kubernetes quantity parsing remains exact. Requests equal limits for the single container, per replica. There are no hidden resource defaults or invented business quotas. The initial minimum example uses `100m` CPU and `128Mi` memory; `64Mi` remains the minimum accepted memory.

### Proposed probe and rollout defaults

The proposed probe defaults are timeout 2 seconds and period 5 seconds. Startup failure threshold is 60. Readiness failure threshold is 3 and success threshold is 1. `minReadySeconds` is 10. The accepted public shape contains only simple startup/readiness HTTP paths; users cannot pass a Kubernetes `Probe`, port override, command, headers, or a liveness field. The proposal does not add an automatic liveness probe. A worker without `port` remains valid but cannot request these HTTP probes.

For `rolling`, the proposed Deployment settings are `maxSurge: 1`, `maxUnavailable: 0`, progress deadline 600 seconds, revision history 3, and termination grace 30 seconds. For `replace`, delete and recreate behavior may cause downtime; it does not provide an exactly-once guarantee. An image or configuration change is not considered ready merely because the previous revision is healthy.

The controller uses container and named port `app`. The container port number is `spec.port`; the Service port name and number are `app` and `spec.port`; `targetPort` is the string name `app`; an Ingress backend selects the Service port by name. This permits old and new Pods to use different numeric ports during a rollout. Changing `spec.port` does not reconfigure the image.

The image pull policy proposal is `IfNotPresent` for fixed references. Behavior for mutable tags and `latest` remains open: a smoke run must record the image ID/digest actually pulled, and the documentation must not imply that a tag is immutable. No public `imagePullPolicy` knob is proposed.

## Environment values and precedence

The accepted contract preserves raw JSON meaning until the final container environment string is produced. It must not pass a JSON number through `float64`. The [API-server experiment](appendices/adr/0003-schema-and-admission.md) covers persistence, pruning and admission limits.

| Input | Required result |
| --- | --- |
| `value` omitted | Ignore the item; it does not erase an earlier value. |
| `value: null` | String `null`. |
| `value: ""` | Empty string. |
| `value: 9007199254740993` | Exact decimal text `9007199254740993`. |
| Array or object | Stable valid JSON text. Preserve accepted JSON meaning and escape control characters in serialized structured values. |
| `secret: true` | Secret group. |
| `secret: 1` | Secret group. |
| `secret: "true"` | Secret group. |
| `secret: "1"` | Ordinary group. |
| `overwrite` omitted | `false`. |
| `overwrite` boolean | Use that boolean. |
| `overwrite` non-boolean | Reject before persistence. |

The `secret` classifier is type-sensitive. JSON boolean `true`, JSON number exactly `1`, and the exact string `"true"` select the Secret group. A string `"1"` is ordinary; other JSON values are ordinary. `secret: true` does not hide plaintext that was placed in the Application object itself.

Effective values are computed in this order:

1. Process `envFrom` entries in list order. Within each source, enumerate valid keys. The last source providing a key wins and retains the sensitivity of its source.
2. Resolve inline duplicates independently in the ordinary and Secret groups. Within a group, the last entry for a name with a present `value` wins. A missing `value` is ignored and cannot erase a preceding winner. If a Secret-group candidate exists, it wins over an ordinary-group candidate regardless of list order.
3. Use only the winning inline candidate's `overwrite` flag. If no shared baseline exists, apply the inline value. If a baseline exists, a winner with `overwrite: false` leaves the shared value and source class in place; `overwrite: true` replaces it. An earlier duplicate's flag has no effect.
4. Never modify a shared ConfigMap or Secret. Never copy a selected Secret value into a ConfigMap. Preserve source sensitivity in the immutable application snapshot and Pod references.

Direct final text must be valid UTF-8 without NUL. Structured JSON may contain control characters when their serialized text safely escapes them. The proposed environment-name and ConfigMap-key rule uses their intersection. The experiment covers the relaxed Kubernetes environment-name rule and ConfigMap keys. Reject invalid effective keys; never skip them silently.

For example, if an ordered Secret source provides `PASSWORD=synthetic-shared-secret` and the inline ordinary candidate is `PASSWORD=fallback` with `overwrite: false`, the effective value remains the shared Secret, keeps Secret sensitivity, and does not modify the source. If a ConfigMap source and a later Secret source both provide `MODE`, the later Secret wins and remains Secret-classified. The `environment-precedence.json` fixture records these cases, duplicate grouping, and a case where an earlier duplicate's `overwrite: true` must not override the final winner's `false`.

## Configuration revision proposal

An effective snapshot includes inline values and every selected shared source. Ordinary values go to immutable ConfigMaps; sensitive values go to immutable Secrets. The Application status records only an opaque pending intent at `status.pendingConfigurationRevision`, written through the single status writer. Do not put secret values, hashes of Secret values, or derived checksums in Application status, metadata, logs, metrics, or events.

The proposed operator-controlled cap is 20 retained configuration revisions. Safe garbage collection happens before allocation. If every retained revision is in use, the controller reports `RevisionLimitExceeded`, preserves the current workload and history, and defers the desired snapshot. This bounds configuration revisions, not all ReplicaSets, and is not an end-user quota. Respect Kubernetes object-size limits; report `ConfigurationTooLarge` rather than truncate values or invent a smaller business limit.

Reuse only an exactly matching retained, valid snapshot. If an old snapshot was deleted externally, reconstruct it only when its original data can be proven; otherwise report `SnapshotMissing` and do not write current data under the old identity. For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within the measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller never raises it automatically and never deletes referenced history to make room.

Concrete cap case: if 20 retained revisions are all still referenced or otherwise required for safe recovery when configuration changes, keep the 20 snapshots and current workload, set the desired revision pending, and report `RevisionLimitExceeded`. Do not delete the live snapshot or claim the requested change is active.

## Routing, TLS, and trust proposal

The accepted routing shape is one optional domain, disabled by absence/null/empty, requiring `port`, and producing one host with path `/` and `Prefix`. The ingress class is installation configuration. HTTP-only startup without cert-manager is also an accepted requirement. The following trust, collision, and TLS lifecycle details are proposals.

Accepted security constraints: workloads must disable automatic ServiceAccount token mounting, and the public API exposes no arbitrary privileged or host access. This excludes host networking, host paths, privileged mode, arbitrary security context, and other powerful Kubernetes fields. The trust profile remains proposed: Application authors are trusted namespace administrators. Creating an Application can start workloads and select same-namespace Secret data, so namespace equality is not authorization and this alpha makes no hostile-tenant isolation claim.

Domains are allocated by an administrator; there is no DNS ownership service. Detect a conflicting host, including one in an unmanaged Ingress, and leave the foreign object untouched. HTTP routing is independent of TLS.

The proposal enables TLS only through installation configuration and an explicitly configured ClusterIssuer. It does not automatically enable HTTPS or silently fall back. Redirect remains proposed off. On Application deletion, the proposal removes owned Certificate/Ingress objects but retains an issued TLS Secret by default; cleanup of that Secret is an explicit safe operation. Deleting a Certificate is not evidence that cert-manager deleted its issued Secret.

## Status, ownership, and failure behavior

Generation-correct readiness, preservation of a healthy previous revision, UID-safe ownership, and no automatic rollback are required baseline behavior. The exact status field shape and stable reason vocabulary are proposals. Application and Deployment generations are independent. `Ready=True` certifies the current accepted Application generation, coherent required owned resources, and a completed Deployment rollout after the stability interval. A healthy previous revision or stale event cannot certify a failed target generation. No-op reconciliation preserves condition transition timestamps.

For invalid input, admission rejects the request before persistence; the previous valid spec and generation remain stored. For a valid spec whose new Deployment fails, report the target generation as not ready while preserving the previous healthy revision and its configuration. Do not rewrite the Application spec, automatically roll back, or latch the controller into a permanent stopped-generation state. Retry transient errors with bounded backoff and API pressure.

Resource identity is stable for the Application UID. Use label `paas.mhmirzaei.ir/application-uid` and `app.kubernetes.io/managed-by=paas-engine-operator`; never put mutable image, environment, or generation values in selectors. Before writing any same-name resource, verify controller owner namespace, Application UID, name, kind, and API group; repeat the check after AlreadyExists or conflict. Never adopt an unowned, foreign, or old-UID object. Use UID preconditions for deletion, preserve Service allocations and unrelated metadata, and keep field ownership narrow. Prefer Kubernetes garbage collection; add a finalizer only for a documented need not covered by normal ownership.

| Stable reason | Use |
| --- | --- |
| `InvalidImage`, `InvalidResourceQuantity`, `ResourceBelowMinimum`, `InvalidReplicas`, `InvalidPort`, `DomainRequiresPort`, `InvalidDomain`, `ProbeRequiresPort`, `InvalidProbePath`, `InvalidEnvName`, `InvalidEnvValue`, `InvalidEnvFrom`, `InvalidOverwrite`, `InvalidRegistrySecret` | Field-specific request rejection. Do not echo user values or Secret contents. |
| `ReferenceNotFound` | A required same-namespace shared source or registry Secret is unavailable after admission. Include only safe source identity and field. |
| `ProgressDeadlineExceeded` | The current desired Deployment did not complete its rollout. Preserve healthy previous resources and configuration. |
| `RevisionLimitExceeded` | Every retained snapshot is in use; defer new allocation without deleting live history. |
| `ConfigurationTooLarge` | A Kubernetes object-size limit prevents a safe snapshot; do not truncate. |
| `SnapshotMissing` | The original historical snapshot cannot be proven or reconstructed. |
| `ForeignResource` | A same-name resource has no matching controller owner; do not adopt or modify it. |
| `DomainConflict` | Another Ingress already claims the host; do not modify that object. |
| `WaitingForCertificate` | Optional TLS is enabled and a current-generation certificate is not yet issued. |

Reason names are proposals for stable tests. Conditions must include the Application generation that produced the result and a concise, redacted message. They must not contain environment values, Secret data, raw CR contents, or credentials.

## Examples

`nginx:stable` is a mutable convenience tag, not a reproducible test image.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
spec:
  image: nginx:stable
  resources:
    cpu: "100m"
    memory: "128Mi"
  replicas: 1
  port: 80
  domain: web.example.test
  strategy: rolling
  probe:
    startup:
      path: /
    readiness:
      path: /
  envFrom:
    - configMapRef:
        name: shared-settings
    - secretRef:
        name: shared-credentials
  env:
    - name: APP_MODE
      value: production
      overwrite: true
```

This example requires the `demo` namespace and referenced sources. `example.test` is documentation data, not a public DNS name or certificate promise.

The minimum Application has only identity, image, and resources:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
spec:
  image: nginx:stable
  resources:
    cpu: "100m"
    memory: "128Mi"
```

The [no-port fixture](../../modules/operator/tests/testdata/contracts/worker.yaml) uses a pinned image digest and omits HTTP probes. It illustrates the worker manifest shape using nginx as a schema example. The [precedence examples](../../modules/operator/tests/testdata/contracts/environment-precedence.json) include expected results for synthetic inputs.

## Scope and validation limits

The Operator manages one container per Pod with one optional port and one optional domain. The [architecture](white-paper.md) describes the security and lifecycle boundaries. A normal uninstall must preserve CRDs, Applications, workloads, shared data and the installation namespace.

| Question | Required evidence or decision |
| --- | --- |
| Which JSON values survived API-server storage? | On Kubernetes 1.37.0, ordinary JSON requests preserved omitted values, explicit null, empty strings, booleans, nested arrays and objects, ordered duplicates, and the integer `9007199254740993`. Arbitrary-precision decimals, other encodings and typed controller decoding remain unverified. |
| Which environment values and ConfigMap keys passed validation? | The test webhook rejected direct NUL and invalid keys. Escaped controls inside structured JSON survived storage. Kubernetes replaced malformed UTF-8 bytes before admission. See the [tested key cases](appendices/adr/0003-schema-and-admission.md#admission). |
| Which mechanism rejects unknown or otherwise invalid opaque fields before storage? | The experiment used a structural schema, CEL and a temporary validating webhook. Production deployment requires TLS, bootstrap and availability checks. |
| How are registry Secret existence/type and domain collisions surfaced? | Define the admission and runtime boundary, preserving pre-storage rejection of malformed fields and no mutation of foreign objects. |
| What is the image pull policy for mutable tags and `latest`? | Check the digest from an actual image pull. |
| Are rolling/replace, replica, TLS redirect, and retained issued-Secret proposals acceptable? | Validate rollout, routing and certificate cleanup behavior in a disposable cluster. |

## Implementation organization

`modules/operator` is the only Go module. Its `tests/testdata/contracts` directory contains synthetic inputs and expected results. The [schema experiment](appendices/adr/0003-schema-and-admission.md) uses a temporary API server and etcd instance. The intended package responsibilities are

- `api/v1alpha1` for persisted types and scheme registration.
- `cmd/manager` for configuration, controller setup, health checks and startup.
- `internal/controller` for ownership, Kubernetes operations, desired resources and status.
- `internal/env` for deterministic normalization without Kubernetes I/O.
- `internal/config` and `internal/validation` for options and input validation.
- `config` for generated CRDs, RBAC, installation manifests and examples.

Keep unit tests with the code. Use `tests/integration` for API-server behavior and `tests/e2e` for behavior requiring a cluster, including Pods, traffic, certificates and garbage collection.

## Technical appendices

- [ADR 0001 — Application contract and operating profile](appendices/adr/0001-application-contract.md)
- [ADR 0002 — Immutable effective configuration revisions](appendices/adr/0002-configuration-revisions.md)
- [ADR 0003 — Application schema and admission](appendices/adr/0003-schema-and-admission.md)
- [Pinned dependencies and reproducible verification](appendices/dependencies.md)

The [White Paper](white-paper.md) explains the product's motivation and high-level design. These appendices preserve the design rationale and experimental evidence; they do not imply that the proposed runtime capabilities have been implemented.
