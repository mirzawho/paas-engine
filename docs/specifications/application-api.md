# Application API proposal

**S01 status: proposal; batch decision pending.** This document records both the already accepted baseline and production proposals for the owner. It does not record acceptance of the proposals. Task [P1-009 / issue #17](https://github.com/mirzawho/paas-engine/issues/17) must record schema and API-server evidence before the owner reviews this batch. Implementation tasks must preserve accepted invariants and must not invent defaults for pending proposals.

The accepted baseline is a namespaced `paas.mhmirzaei.ir/v1alpha1` Application with one container, a required valid image, string CPU and memory resources with the stated minimums, an optional integer port, and at most one domain that requires a port. Absent/null/empty domain disables routing. The application API supports the simple `probe.startup` and `probe.readiness` shapes and ordered `envFrom`; the heterogeneous JSON environment semantics remain required. These accepted invariants are not part of the pending decision. Replica, strategy, timing, trust, TLS, image-pull, retention, and other operational defaults remain proposals where marked below. Users provide an existing image and a small set of configuration. Kubernetes stores desired state; the Operator owns the resources needed to run it. The API does not expose raw Deployment, Service, Ingress, image pull secret, probe, or rollout objects.

## Resource identity

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
```

`metadata.name` and `metadata.namespace` are Kubernetes identity. The Operator observes Applications in all existing and future namespaces and does not create user namespaces. Same-name Applications in different namespaces are independent. The group, version, kind, namespaced scope, and one-container limit are accepted Phase 1 baseline requirements.

## Field table and decision state

The status column separates accepted constraints from proposed defaults. Any proposed value must remain visibly proposed until the owner records the S01 batch decision. Admission errors must identify the field and a bounded reason without echoing environment values, Secret data, credentials, or the whole object. Invalid updates must be rejected before persistence and leave the prior valid object and generation unchanged.

| Field | Type and default | Contract rule | Status |
| --- | --- | --- |
| `spec.image` | Required string | Nonempty, syntactically valid image reference. Admission does not contact a registry. A syntactically valid but unavailable image is an execution failure. Use a pinned digest when reproducible bytes are required. Task #17 proves parser cases. | Accepted behavior; parser implementation pending evidence |
| `spec.resources.cpu` | Required string | Parse as Kubernetes `resource.Quantity`; at least `100m`. | Accepted |
| `spec.resources.memory` | Required string | Parse as Kubernetes `resource.Quantity`; at least `64Mi`. | Accepted |
| `spec.replicas` | Optional integer; proposed default `1` | If present, positive `int32`; zero is unsupported. No autoscaling. | Proposed |
| `spec.port` | Optional integer | Range 1 through 65535. Absence means no Service and no Ingress; it is not network isolation. | Accepted |
| `spec.domain` | Optional string; absent, `null`, or empty disables routing | A nonempty domain requires `port` and identifies one host. Route `/` with `Prefix`; ingress class comes from installation configuration. No multi-domain or user path field. Host syntax validation is an implementation detail; live collisions are reported without changing a foreign Ingress. | Accepted shape; host-validation mechanism pending |
| `spec.registrySecret` | Optional Secret name | Proposed same-namespace `kubernetes.io/dockerconfigjson` Secret reference; raw `imagePullSecrets` are not exposed. The precise pre-storage versus reconcile check must follow task #17 evidence and remain visible in the decision packet. | Proposed |
| `spec.strategy` | Optional enum; proposed default `rolling` | `rolling` or `replace`. `replace` allows downtime and does not promise exactly-once execution. | Proposed |
| `spec.probe.startup.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.probe.readiness.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.envFrom` | Ordered list; optional | Supported shared-source input. Each item has exactly one `configMapRef.name` or `secretRef.name`, in the same namespace. Referenced sources and effective keys are required; an existing empty source is valid. No `optional`, prefix, or key-selection field. Read ConfigMap `Data`, never `BinaryData`. | Supported feature accepted; edge-case representation must be proved |
| `spec.env` | Ordered list; optional | Preserve absent/null/empty, exact JSON numbers, arrays/objects, duplicate order, Secret classification, and winner-only overwrite as specified below. | Required semantics accepted; API-server proof pending |

CPU and memory are strings so the public shape is simple and Kubernetes quantity parsing remains exact. Requests equal limits for the single container, per replica. There are no hidden resource defaults or invented business quotas. The initial minimum example uses `100m` CPU and `128Mi` memory; `64Mi` remains the minimum accepted memory.

### Proposed probe and rollout defaults

The proposed probe defaults are timeout 2 seconds and period 5 seconds. Startup failure threshold is 60. Readiness failure threshold is 3 and success threshold is 1. `minReadySeconds` is 10. The accepted public shape contains only simple startup/readiness HTTP paths; users cannot pass a Kubernetes `Probe`, port override, command, headers, or a liveness field. The proposal does not add an automatic liveness probe. A worker without `port` remains valid but cannot request these HTTP probes.

For `rolling`, the proposed Deployment settings are `maxSurge: 1`, `maxUnavailable: 0`, progress deadline 600 seconds, revision history 3, and termination grace 30 seconds. For `replace`, delete and recreate behavior may cause downtime; it does not provide an exactly-once guarantee. An image or configuration change is not considered ready merely because the previous revision is healthy.

The controller uses container and named port `app`. The container port number is `spec.port`; the Service port name and number are `app` and `spec.port`; `targetPort` is the string name `app`; an Ingress backend selects the Service port by name. This permits old and new Pods to use different numeric ports during a rollout. Changing `spec.port` does not reconfigure the image.

The image pull policy proposal is `IfNotPresent` for fixed references. Behavior for mutable tags and `latest` remains an owner decision: a smoke run must record the image ID/digest actually pulled, and the documentation must not imply that a tag is immutable. No public `imagePullPolicy` knob is proposed.

## Environment values and precedence

The accepted contract preserves raw JSON meaning until the final container environment string is produced. It must not pass a JSON number through `float64`. Task #17 must prove the representation in an API server; the experiment cannot weaken these semantics.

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

Direct final text must be valid UTF-8 without NUL. Structured JSON may contain control characters when their serialized text safely escapes them. The proposed environment-name and ConfigMap-key validation rule is their intersection; task #17 must prove exact cases, and owner acceptance remains pending. Reject invalid effective keys; never skip them silently. The exact edge cases must be recorded with API-server fixtures before S01 acceptance.

For example, if an ordered Secret source provides `PASSWORD=synthetic-shared-secret` and the inline ordinary candidate is `PASSWORD=fallback` with `overwrite: false`, the effective value remains the shared Secret, keeps Secret sensitivity, and does not modify the source. If a ConfigMap source and a later Secret source both provide `MODE`, the later Secret wins and remains Secret-classified. The `environment-precedence.json` fixture records these cases, duplicate grouping, and a case where an earlier duplicate's `overwrite: true` must not override the final winner's `false`.

## Configuration revision proposal

An effective snapshot includes inline values and every selected shared source. Ordinary values go to immutable ConfigMaps; sensitive values go to immutable Secrets. The Application status records only an opaque pending intent at `status.pendingConfigurationRevision`, written through the single status writer. Do not put secret values, hashes of Secret values, or derived checksums in Application status, metadata, logs, metrics, or events.

The proposed operator-controlled cap is 20 retained configuration revisions. Safe garbage collection happens before allocation. If every retained revision is in use, the controller reports `RevisionLimitExceeded`, preserves the current workload and history, and defers the desired snapshot. This bounds configuration revisions, not all ReplicaSets, and is not an end-user quota. Respect Kubernetes object-size limits; report `ConfigurationTooLarge` rather than truncate values or invent a smaller business limit.

Reuse only an exactly matching retained, valid snapshot. If an old snapshot was deleted externally, reconstruct it only when its original data can be proven; otherwise report `SnapshotMissing` and do not write current data under the old identity. For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within the measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller never raises it automatically and never deletes referenced history to make room.

Concrete cap case: if 20 retained revisions are all still referenced or otherwise required for safe recovery when configuration changes, keep the 20 snapshots and current workload, set the desired revision pending, and report `RevisionLimitExceeded`. Do not delete the live snapshot or claim the requested change is active.

## Routing, TLS, and trust proposal

The accepted routing shape is one optional domain, disabled by absence/null/empty, requiring `port`, and producing one host with path `/` and `Prefix`. The ingress class is installation configuration. HTTP-only startup without cert-manager is also an accepted requirement. The following trust, collision, and TLS lifecycle details are proposals for the S01 batch.

Accepted security constraints: the Operator service account must not automatically mount its token into workloads, and the public API exposes no arbitrary privileged or host access. This excludes host networking, host paths, privileged mode, arbitrary security context, and other powerful Kubernetes fields. The trust profile remains proposed: Application authors are trusted namespace administrators. Creating an Application can start workloads and select same-namespace Secret data, so namespace equality is not authorization and this alpha makes no hostile-tenant isolation claim.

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

The canonical user-facing application shape follows the issue's accepted example. `nginx:stable` is a mutable convenience tag, not a reproducible test image.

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

The worker example intentionally has no port and no HTTP probe. A separate pinned digest fixture is under `modules/operator/tests/testdata/contracts/` for deterministic compatibility tests. Pinned image evidence is tied to the exact digest in that fixture, not to the moving tag above.

## Fixed boundaries and unresolved owner decisions

The accepted contract is one container, one optional port, one optional domain, and one namespaced Application. It does not include Builder, Registry service, Core/API/MCP, UI, billing, PVC/backup, HPA, multi-domain routing, tenant network policy, raw Kubernetes knobs, or automatic rollback. HTTP-only startup does not depend on cert-manager. A valid reference that cannot be pulled is reported as an execution error, not an admission format error. Normal Operator uninstall preserves CRDs, Applications, workloads, shared data, and the installation namespace; destructive purge is a separate explicit operation.

The following remain visibly proposed until evidence and owner action settle them:

| Question | Required evidence or decision |
| --- | --- |
| Can the real schema preserve absent, explicit null, arbitrary JSON, duplicates, and exact large numbers? | Task #17 create/get/update experiments and generation/schema inspection; otherwise a bounded decision blocker before implementation. |
| Which env and ConfigMap-key inputs are accepted, including UTF-8, NUL, and escaped controls? | The value semantics remain accepted; task #17 must prove the exact representable input cases against the locked API-server version. |
| Which mechanism rejects unknown or otherwise invalid opaque fields before storage? | Task #17 structural-schema/CEL proof; a narrow validating webhook only where proved necessary, with TLS/bootstrap/availability consequences. |
| How are registry Secret existence/type and domain collisions surfaced? | Owner ratification of the admission-versus-runtime boundary, preserving pre-storage rejection of malformed fields and no mutation of foreign objects. |
| What is the image pull policy for mutable tags and `latest`? | Owner decision after a real image pull smoke run records the digest. |
| Are rolling/replace, replica, TLS redirect, and retained issued-Secret proposals acceptable? | Batch owner acceptance in the S01 packet. |

No proposal in this file permits an implementation task to weaken an invariant, copy shared Secret data, claim hostile-tenant isolation, or make an unsupported production claim.
