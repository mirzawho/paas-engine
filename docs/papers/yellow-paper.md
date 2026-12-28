# Yellow Paper — Application Operator technical specification

This paper defines the intended behavior of the Application Operator. The [White Paper](white-paper.md) explains its purpose. The [English guide](../guides/en/README.md) introduces the interface.

| Decision state | Meaning |
| --- | --- |
| Accepted or required | A product constraint. An implementation must satisfy it. |
| Proposed or pending | A candidate rule, default or mechanism awaiting a decision. Examples that use it do not settle the choice. |
| Experimental | A result observed for specific inputs on the disposable Kubernetes 1.37.0 API server. |
| Implemented | The repository contains synthetic fixtures, a test schema, a test admission handler and integration tests. No controller, installable API or production webhook exists. |

The API describes a single application container using an existing image. Kubernetes stores the desired state. The Operator manages the resources needed to realize it. The public interface excludes raw Deployment, Service, Ingress, image pull secret, probe and rollout objects.

## Terminology and resource identity

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
```

`metadata.name` and `metadata.namespace` are Kubernetes identity. The Operator observes Applications in all existing and future namespaces and does not create user namespaces. Same-name Applications in different namespaces are independent. The group, version, kind, namespaced scope, and one-container limit are required.

| Term | Meaning |
| --- | --- |
| Application instance | The object with a particular Kubernetes UID. Recreating the same namespace/name creates a different instance. |
| Desired generation | The generation of the stored Application spec. A Deployment has its own independent generation. |
| Resource version | The API server concurrency token for an object. Use it to detect conflicting writes, never as a rollout counter. |
| Effective environment | The selected text and sensitivity of each key after resolving ordered sources and inline entries. |
| Configuration revision | A proposed immutable snapshot of that environment with an opaque identity. It can be shared by multiple rollouts of the same Application. |
| Target rollout | The Deployment transition to the desired Pod template, including its configuration references. A change to a shared source can change this target without changing the Application generation. |

## Field table and decision state

The status column separates accepted constraints from proposed defaults. A proposed field or rule remains pending even when the experiment exercised it. Admission errors must identify the field and a bounded reason without echoing environment values, Secret data, credentials, or the whole object. Invalid updates must be rejected before persistence and leave the prior valid object and generation unchanged.

| Field | Type and default | Contract rule | Status |
| --- | --- | --- |
| `spec.image` | Required string | Nonempty, syntactically valid image reference. Admission does not contact a registry. A syntactically valid but unavailable image is an execution failure. Use a pinned digest when reproducible bytes are required. | Required behavior. The experiment tested image parsing. |
| `spec.resources.cpu` | Required string | Parse as Kubernetes `resource.Quantity`; at least `100m`. | Accepted |
| `spec.resources.memory` | Required string | Parse as Kubernetes `resource.Quantity`; at least `64Mi`. | Accepted |
| `spec.replicas` | Optional integer; proposed default `1` | If present, positive `int32`; zero is unsupported. No autoscaling. | Proposed |
| `spec.port` | Optional integer | Range 1 through 65535. Explicit `null` is invalid. Absence means no Service and no Ingress; it is not network isolation. | Accepted |
| `spec.domain` | Optional string; absent, `null`, or empty disables routing | A nonempty domain requires `port` and identifies one host. Route `/` with `Prefix`; ingress class comes from installation configuration. No multi-domain or user path field. Host syntax validation is an implementation detail. See the collision proposal below. | Accepted shape; host-validation mechanism pending |
| `spec.registrySecret` | Optional Secret name | Proposed same-namespace `kubernetes.io/dockerconfigjson` Secret reference; raw `imagePullSecrets` are not exposed. The precise pre-storage versus reconcile check depends on API-server validation and reference availability. | Proposed |
| `spec.strategy` | Optional enum; proposed default `rolling` | `rolling` or `replace`. `replace` allows downtime and does not promise exactly-once execution. | Proposed |
| `spec.probe.startup.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.probe.readiness.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.envFrom` | Ordered list; optional | Supported shared-source input. Each item has exactly one `configMapRef.name` or `secretRef.name`, in the same namespace. Referenced sources and effective keys are required; an existing empty source is valid. No `optional`, prefix, or key-selection field. Read ConfigMap `Data`, never `BinaryData`. | Ordered input accepted. Source shape, required references, data selection and shared precedence proposed. Only reference persistence and shape were tested. |
| `spec.env` | Ordered list; optional | Preserve absent/null/empty, exact JSON numbers, arrays/objects, duplicate order, Secret classification, and winner-only overwrite as specified below. | Required semantics. See the [API-server results](appendices/adr/0003-schema-and-admission.md). |

CPU and memory are strings so the public shape is simple and Kubernetes quantity parsing remains exact. Requests equal limits for the single container, per replica. There are no hidden resource defaults or invented business quotas. The initial minimum example uses `100m` CPU and `128Mi` memory; `64Mi` remains the minimum accepted memory.

## Input validation and admission

Reject malformed input before storage. Validate the declared fields, their types and bounds, then check relationships between fields. Reject unsupported fields and requests for unavailable capabilities rather than pruning or accepting them silently. An omission and an explicit JSON null may have different meanings. Validate the request before applying defaults.

For example, a nonempty domain requires a port. A malformed image reference fails validation even if the registry is reachable. A syntactically valid reference that cannot be pulled fails during execution. Admission must leave a previously valid spec and generation intact on rejection. Availability and type checks for registry Secrets and live host collisions still need an explicit admission versus reconciliation boundary.

The [schema and admission experiment](appendices/adr/0003-schema-and-admission.md) used structural OpenAPI rules, CEL for cross-field constraints and a temporary validating webhook for opaque values and strict decoding. The API server must preserve inputs that the validator needs to inspect. The experimental handler cannot recover a pruned field. A production mechanism must provide serving trust, readiness before registration, bounded fail-closed behavior, renewal, upgrade availability and safe removal.

## Deployment and rollout

### Proposed probe and rollout defaults

The proposed probe defaults are timeout 2 seconds and period 5 seconds. Startup failure threshold is 60. Readiness failure threshold is 3 and success threshold is 1. `minReadySeconds` is 10. The accepted public shape contains only simple startup/readiness HTTP paths; users cannot pass a Kubernetes `Probe`, port override, command, headers, or a liveness field. The proposal does not add an automatic liveness probe. Under this proposal a worker without `port` remains valid but cannot request these HTTP probes.

For `rolling`, the proposed Deployment settings are `maxSurge: 1`, `maxUnavailable: 0`, progress deadline 600 seconds, revision history 3, and termination grace 30 seconds. For `replace`, terminating old Pods before creating replacements may cause downtime; it does not provide an exactly-once guarantee. An image or configuration change is not considered ready merely because the previous revision is healthy.

The controller uses container and named port `app`. The container port number is `spec.port`; the Service port name and number are `app` and `spec.port`; `targetPort` is the string name `app`; an Ingress backend selects the Service port by name. This permits old and new Pods to use different numeric ports during a rollout. Changing `spec.port` does not reconfigure the image. The named port does not guarantee atomic migration of the Service port.

The image pull policy proposal is `IfNotPresent` for fixed references. Behavior for mutable tags and `latest` remains open: a smoke run must record the image ID/digest actually pulled, and the documentation must not imply that a tag is immutable. No public `imagePullPolicy` knob is proposed.

## Environment values and precedence

Each `env` entry has a required string `name`, an optional JSON `value`, an optional JSON `secret` classifier and an optional boolean `overwrite`. Preserve order and field presence. In particular, a map keyed by name would lose duplicates.

The accepted contract preserves raw JSON meaning until the final container environment string is produced. It must not pass a JSON number through `float64`. The [API-server experiment](appendices/adr/0003-schema-and-admission.md) covers persistence, pruning and admission limits.

| Input | Required result |
| --- | --- |
| `value` omitted | Ignore the item; it does not erase an earlier value. |
| `value: null` | String `null`. |
| `value: ""` | Empty string. |
| String | Preserve the text, without adding JSON quotes. |
| Boolean | Lowercase `true` or `false`. |
| Number | Exact numeric text without a floating-point conversion. |
| `value: 9007199254740993` | Exact decimal text `9007199254740993`. |
| Array or object | Stable valid JSON text. Preserve accepted JSON meaning and escape control characters in serialized structured values. |
| `secret: true` | Secret group. |
| `secret: 1` | Secret group. |
| `secret: "true"` | Secret group. |
| `secret: "1"` | Ordinary group. |
| `overwrite` omitted | `false`. |
| `overwrite` boolean | Use that boolean. |
| `overwrite` non-boolean | Reject before persistence. |

The `secret` classifier is type-sensitive. An omitted classifier selects the ordinary group. JSON boolean `true`, JSON number exactly `1`, and the exact string `"true"` select the Secret group. A string `"1"` is ordinary; other JSON values are ordinary. `secret: true` does not hide plaintext that was placed in the Application object itself.

The accepted inline ordering and overwrite rules combine with the proposed shared-source policy as follows:

1. Process `envFrom` entries in list order. Within each source, enumerate valid keys. The last source providing a key wins and retains the sensitivity of its source.
2. Resolve inline duplicates independently in the ordinary and Secret groups. Within a group, the last entry for a name with a present `value` wins. A missing `value` is ignored and cannot erase a preceding winner. If a Secret-group candidate exists, it wins over an ordinary-group candidate regardless of list order.
3. Use only the winning inline candidate's `overwrite` flag. If no shared baseline exists, apply the inline value. If a baseline exists, a winner with `overwrite: false` leaves the shared value and source class in place; `overwrite: true` replaces it. An earlier duplicate's flag has no effect.
4. Never modify a shared ConfigMap or Secret. Never copy a selected Secret value into a ConfigMap. Preserve source sensitivity in the immutable application snapshot and Pod references.

`overwrite` only decides whether the winning inline value can replace a shared baseline. It does not block a subsequent update of the Application's own setting. Under the proposed policy, a missing required source prevents resolution. An existing empty source contributes no keys.

Direct final text must be valid UTF-8 without NUL. The exact key and text validation policy remains proposed. Structured JSON may contain control characters when their serialized text safely escapes them. The proposed environment-name and ConfigMap-key rule uses their intersection. The experiment covers the relaxed Kubernetes environment-name rule and ConfigMap keys. Reject invalid effective keys; never skip them silently. The [tested cases](appendices/adr/0003-schema-and-admission.md#admission) include leading digits and the 253-byte limit.

For example, if an ordered Secret source provides `PASSWORD=synthetic-shared-secret` and the inline ordinary candidate is `PASSWORD=fallback` with `overwrite: false`, the effective value remains the shared Secret, keeps Secret sensitivity, and does not modify the source. If a ConfigMap source and a later Secret source both provide `MODE`, the later Secret wins and remains Secret-classified. The [precedence fixture](../../modules/operator/tests/testdata/contracts/environment-precedence.json) records these cases, duplicate grouping, and a case where an earlier duplicate's `overwrite: true` must not override the final winner's `false`.

## Configuration revision proposal

An effective snapshot includes the winning inline and shared values. Ordinary values go to immutable ConfigMaps; sensitive values go to immutable Secrets. The snapshot objects belong to the Application UID and carry the revision identity. Never derive revision identifiers, object names, labels or annotations from Secret contents or their checksums. The Application status records only an opaque pending intent at `status.pendingConfigurationRevision`, written through the single status writer. Do not put secret values, hashes of Secret values, or derived checksums in Application status, metadata, logs, metrics, or events.

### Snapshot lifecycle

1. Resolve the effective environment. Compare each key, its value and sensitivity with retained valid snapshots using bounded in-memory reads. Reuse an exact match. Otherwise, check capacity and allocate a new opaque identity.
2. Persist the pending identity before activation using only the Application status subresource. Do not patch the Application spec or metadata to coordinate a rollout. Create or verify the immutable objects under that identity. Check ownership and contents before use. Do not activate a partial snapshot.
3. Point the Deployment template at the verified snapshot. Each ReplicaSet retains those references, so a replacement Pod sees the same configuration as its predecessors. A change to a shared source triggers resolution again.
4. Clear the pending intent through the same status writer after the target template is coherent and the rollout succeeds. After a restart, read the intent and owned objects again. Resume only work that can be verified. Never overwrite an existing revision with different contents.

### Retention and recovery

Before allocation, collect only revisions proven unreferenced by the Deployment template, retained owned ReplicaSets (including those scaled to zero), live Pods and pending intent. Preserve a revision whenever ownership or references are uncertain. Repeated failures can retain more ReplicaSets than the Deployment history setting suggests.

The proposed default cap is 20 retained configuration revisions per Application, controlled by the Operator. Safe garbage collection happens before allocation. If every retained revision is in use, the controller reports `RevisionLimitExceeded`, preserves the current workload and history, and defers the desired snapshot. This bounds configuration revisions, not all ReplicaSets, and is not an end-user quota. Respect Kubernetes object-size limits; report `ConfigurationTooLarge` rather than truncate values or invent a smaller business limit.

If an old snapshot was deleted externally, reconstruct it only when its original data can be proven; otherwise report `SnapshotMissing` and do not write current data under the old identity. For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within the measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller never raises it automatically and never deletes referenced history to make room.

Concrete cap case: if 20 retained revisions are all still referenced or otherwise required for safe recovery when configuration changes, keep the 20 snapshots and current workload, set the desired revision pending, and report `RevisionLimitExceeded`. Do not delete the live snapshot or claim the requested change is active.

## Routing, TLS, and trust proposal

The accepted routing shape is one optional domain, disabled by absence/null/empty, requiring `port`, and producing one host with path `/` and `Prefix`. The ingress class is installation configuration. HTTP-only startup without cert-manager is also an accepted requirement. The following trust, collision, and TLS lifecycle details are proposals.

Accepted security constraints: workloads must disable automatic ServiceAccount token mounting, and the public API exposes no arbitrary privileged or host access. This excludes host networking, host paths, privileged mode, arbitrary security context, and other powerful Kubernetes fields. The trust profile remains proposed: Application authors are trusted namespace administrators. Creating an Application can start workloads and select same-namespace Secret data, so namespace equality is not authorization and this alpha makes no hostile-tenant isolation claim.

Domains are allocated by an administrator; there is no DNS ownership service. Detect a conflicting host, including one in an unmanaged Ingress, and leave the foreign object untouched. HTTP routing is independent of TLS.

The proposal enables TLS only through installation configuration and an explicitly configured ClusterIssuer. For a routed Application, the Operator would manage a Certificate and reference the issued Secret from the Ingress. It does not automatically enable HTTPS or silently fall back. Redirect remains proposed off. On Application deletion, the proposal removes owned Certificate/Ingress objects but retains an issued TLS Secret by default; cleanup of that Secret is an explicit safe operation. Deleting a Certificate is not evidence that cert-manager deleted its issued Secret.

## Reconciliation and resource ownership

A watch event requests a fresh evaluation of a namespace/name. It is not proof of the current state. Reevaluate on changes to the Application, its owned resources and relevant dependencies. Keep reads within the Application namespace. A filtered cache miss cannot establish that a name is free. Use an authoritative read when necessary, and avoid caching unrelated Secret payloads.

Use stable, bounded, DNS-safe resource names derived from the Application name and resource role. A collision cannot be bypassed by choosing another name. The exact naming algorithm is open. Selectors use the labels `paas.mhmirzaei.ir/application-uid` and `app.kubernetes.io/managed-by=paas-engine-operator`. Mutable image, environment and generation values must never enter selectors.

Before writing a same-name object, verify its controller owner against the Application namespace, UID, name, kind and API group. Labels alone confer no authority. Never adopt an unowned, foreign or old-UID object. Use optimistic concurrency for updates. After `AlreadyExists` or a conflict, reread and repeat the ownership check. Use UID preconditions for deletion. Preserve Service allocations, unrelated metadata and fields owned by other actors.

The following ordering expresses the intended reconciliation behavior. The configuration and TLS steps depend on the proposals above.

```text
read current Application and relevant resources
if absent: stop and let Kubernetes garbage collection handle dependents
else if deleting: follow ownership-based cleanup
else:
    resolve dependencies and calculate the desired resources
    if blocked: report the current failure and preserve protected resources
    else:
        verify ownership and prepare the configuration revision
        apply only necessary changes to owned fields
        observe the target rollout and required dependencies
        publish the result for the current Application generation
```

Recheck the instance and target before publishing success. If the input changed during processing, evaluate the new state. Repeating reconciliation with unchanged inputs and equivalent resources must cause no new rollout, redundant write or condition timestamp change. Independent API writes may succeed partially. A later pass must verify what exists and converge without assuming a transaction across resources.

Prefer Kubernetes garbage collection for owned resources. Add a finalizer only for a documented need beyond normal ownership. Removing a port or domain removes the corresponding owned networking resources. Shared inputs and foreign resources remain untouched.

## Status, ownership, and failure behavior

Generation-correct readiness, preservation of a healthy previous revision, UID-safe ownership, and no automatic rollback are required baseline behavior. The exact status field shape and stable reason vocabulary are proposals. Application and Deployment generations are independent. `Ready=True` certifies the current accepted Application generation, coherent required owned resources, and a completed Deployment rollout after the stability interval. A healthy previous revision or stale event cannot certify a failed target generation. No-op reconciliation preserves condition transition timestamps.

For invalid input, admission rejects the request before persistence; the previous valid spec and generation remain stored. For a failed target, report the target generation as not ready and preserve any previous healthy revision and its configuration. Do not rewrite the Application spec, automatically roll back, or latch the controller into a permanent stopped-generation state. Retry transient errors with bounded backoff and API pressure.

The proposed status includes `observedGeneration` and conditions. Match the observed Deployment generation to the desired template and check the rollout for that Deployment. Matching the Application generation alone cannot prove convergence after a shared input changes. Readiness describes observed resources and rollout completion. It does not guarantee external DNS, end-to-end traffic or uninterrupted availability.

| Observation | Required outcome or proposed detail |
| --- | --- |
| Invalid request | Reject before storage. Keep the previous accepted state. |
| New generation or changed effective inputs | Evaluate the new target. A previous success is insufficient. |
| Missing dependency, ownership conflict or incomplete snapshot | Report the current obstacle. Do not activate an incomplete target or mutate foreign resources. |
| Rollout in progress or waiting for a required certificate | Withhold success until all required resources and the target rollout are coherent. |
| Target rollout fails | Report failure for the target. Preserve any healthy previous revision and its configuration. The proposed replace strategy may already have terminated previous Pods. |
| Target complete and stable | Report `Ready=True` for the current generation when required resources are coherent. |
| Dependency restored or corrected spec received | Recompute from current inputs. A past failure cannot permanently stop reconciliation. |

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

## Security and operational invariants

- Run the Operator as a non-root identity with narrow filesystem access, capabilities and RBAC. Grant only the required verbs and resources. Runtime ownership checks remain necessary even with RBAC.
- Disable automatic ServiceAccount token mounting in workloads. Exclude privileged and host access from the public API. Restrict references to the Application namespace. The proposed administrator trust model must account for the ability to run code and read Secret data.
- Keep environment values, Secret contents, credentials, sensitive annotations and complete objects out of diagnostics. Use bounded reasons and safe correlation fields in structured logs. Deduplicate and rate-limit events. Read-only diagnostic bundles use an explicit field allowlist and exclude application logs and last-applied annotations by default.
- Keep metrics disabled until authenticated HTTPS access and a reader policy are available. Use a bounded set of labels. Exclude application names, UIDs, domains, image references, generations and error text. Disable profiling endpoints by default. Monitoring is optional.
- Ordinary uninstall preserves CRDs, Applications, workloads, shared data and the installation namespace. Purge requires a separate explicit action.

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

The [dependency appendix](appendices/dependencies.md) distinguishes Kubernetes client modules v0.37.4 from the tested 1.37.0 API server. Kubernetes 1.37.4 remains untested. The disposable server has no kubelet or controller manager. It cannot establish workload execution, garbage collection, network traffic, certificate issuance or production availability.

| Question | Required evidence or decision |
| --- | --- |
| Which JSON values survived API-server storage? | On Kubernetes 1.37.0, ordinary JSON requests preserved omitted values, explicit null, empty strings, booleans, nested arrays and objects, ordered duplicates, and the integer `9007199254740993`. Arbitrary-precision decimals, other encodings and typed controller decoding remain unverified. |
| Which environment values and ConfigMap keys passed validation? | The test webhook rejected direct NUL and invalid keys. Escaped controls inside structured JSON survived storage. Kubernetes normalized malformed UTF-8 to U+FFFD before admission. The handler cannot distinguish replacement from literal U+FFFD. Strict raw-byte rejection requires a boundary before Kubernetes decoding. See the [tested key cases](appendices/adr/0003-schema-and-admission.md#admission). |
| Which mechanism rejects unknown or otherwise invalid opaque fields before storage? | The experiment used a structural schema, CEL and a temporary validating webhook. Production deployment requires TLS, bootstrap and availability checks. |
| How are registry Secret existence/type and domain collisions surfaced? | Define the admission and runtime boundary, preserving pre-storage rejection of malformed fields and no mutation of foreign objects. |
| What is the image pull policy for mutable tags and `latest`? | Check the digest from an actual image pull. |
| Are rolling/replace, replica, TLS redirect, and retained issued-Secret proposals acceptable? | Validate rollout, routing and certificate cleanup behavior in a disposable cluster. |

## Module layout and verification

`modules/operator` is the only Go module. Its `tests/testdata/contracts` directory contains synthetic inputs and expected results. The [schema experiment](appendices/adr/0003-schema-and-admission.md) uses a temporary API server and etcd instance. The following package responsibilities describe the intended layout.

- `api/v1alpha1` for persisted types and scheme registration.
- `cmd/manager` for configuration, controller setup, health checks and startup.
- `internal/controller` for ownership, Kubernetes operations, desired resources and status.
- `internal/env` for deterministic normalization without Kubernetes I/O.
- `internal/config` and `internal/validation` for options and input validation.
- `config` for generated CRDs, RBAC, installation manifests and examples.

Unit tests belong with deterministic logic. The existing `tests/integration` suite exercises API-server behavior. Real-cluster tests in `tests/e2e` are needed for Pods, traffic, certificates and garbage collection.

## Technical appendices

- [ADR 0001 — Application contract and operating profile](appendices/adr/0001-application-contract.md)
- [ADR 0002 — Immutable effective configuration revisions](appendices/adr/0002-configuration-revisions.md)
- [ADR 0003 — Application schema and admission](appendices/adr/0003-schema-and-admission.md)
- [Pinned dependencies and reproducible verification](appendices/dependencies.md)

The [White Paper](white-paper.md) explains the product's motivation and high-level design. These appendices preserve the design rationale and experimental evidence; they do not imply that the proposed runtime capabilities have been implemented.
