# Yellow Paper — Application Operator technical specification

This paper defines the intended behavior of the Application Operator. The [White Paper](white-paper.md) explains its purpose. The [English guide](../guides/en/README.md) introduces the interface.

| Decision state | Meaning |
| --- | --- |
| Accepted or required | A product constraint. An implementation must satisfy it. |
| Proposed or pending | A candidate rule, default or mechanism awaiting a decision. Examples that use it do not settle the choice. |
| Experimental | A result observed for specific inputs on the disposable Kubernetes 1.37.0 API server. |
| Implemented | The repository contains synthetic fixtures, a test schema, a test admission handler and integration tests. No controller, installable API or production webhook exists. |

The API describes a single application container using an existing image. Kubernetes stores configuration and protected lifecycle intent separately. The Operator manages the resources needed to realize it. The public interface excludes raw Deployment, Service, Ingress, image pull secret, probe and rollout objects.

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
| `spec.replicas` | Optional integer; default `1` | Requested running count. Positive `int32`, minimum `1`. Reject zero, invalid types, fractions, negatives and overflow. No autoscaling. | Accepted |
| `spec.port` | Optional integer | Range 1 through 65535. Explicit `null` is invalid. Absence means no Service and no Ingress; it is not network isolation. | Accepted |
| `spec.domain` | Optional string; absent, `null`, or empty disables routing | A nonempty domain requires `port` and identifies one host. Route `/` with `Prefix`; ingress class comes from installation configuration. No multi-domain or user path field. Host syntax validation is an implementation detail. See the collision proposal below. | Accepted shape; host-validation mechanism pending |
| `spec.registrySecret` | Optional Secret name | Proposed same-namespace `kubernetes.io/dockerconfigjson` Secret reference; raw `imagePullSecrets` are not exposed. The precise pre-storage versus reconcile check depends on API-server validation and reference availability. | Proposed |
| `spec.strategy` | Optional enum; default `rolling` | `rolling` maps to `RollingUpdate` and `replace` maps to `Recreate`. | Accepted |
| `spec.probe.startup.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.probe.readiness.path` | Optional absolute HTTP path | Uses `spec.port`. The proposal rejects a probe when `port` is absent. | Accepted shape; requires-port rule and timing defaults proposed |
| `spec.envFrom` | Ordered list; optional | Supported shared-source input. Each item has exactly one `configMapRef.name` or `secretRef.name`, in the same namespace. Referenced sources and effective keys are required; an existing empty source is valid. No `optional`, prefix, or key-selection field. Read ConfigMap `Data`, never `BinaryData`. | Ordered input accepted. Source shape, required references, data selection and shared precedence proposed. Only reference persistence and shape were tested. |
| `spec.env` | Ordered list; optional | Preserve absent/null/empty, exact JSON numbers, arrays/objects, duplicate order, Secret classification, and winner-only overwrite as specified below. | Required semantics. See the [API-server results](appendices/adr/0003-schema-and-admission.md). |

CPU and memory are strings so the public shape is simple and Kubernetes quantity parsing remains exact. Requests equal limits for the single container, per replica. There are no hidden resource defaults or invented business quotas. The minimal example uses `100m` CPU and `128Mi` memory; `64Mi` remains the minimum accepted memory.

## Input validation and admission

Reject malformed input before storage. Validate the declared fields, their types and bounds, then check relationships between fields. Reject unsupported fields and requests for unavailable capabilities rather than pruning or accepting them silently. An omission and an explicit JSON null may have different meanings. Validate the request before applying defaults.

For example, a nonempty domain requires a port. A malformed image reference fails validation even if the registry is reachable. A syntactically valid reference that cannot be pulled fails during execution. Admission must leave a previously valid spec and generation intact on rejection. Availability and type checks for registry Secrets and live host collisions still need an explicit admission versus reconciliation boundary.

The [schema and admission experiment](appendices/adr/0003-schema-and-admission.md) used structural OpenAPI rules, CEL for cross-field constraints and a temporary validating webhook for opaque values and strict decoding. The API server must preserve inputs that the validator needs to inspect. The experimental handler cannot recover a pruned field. A production mechanism must provide serving trust, readiness before registration, bounded fail-closed behavior, renewal, upgrade availability and safe removal.

## Application lifecycle

The Application describes configuration. An authorized management request controls execution. The Operator must support Start and Stop in the first installable bundle. Reapplying a manifest, editing its image, resources or replica count, changing a shared source or restarting the Operator cannot authorize a start. Reject lifecycle fields, including `spec.state`, `spec.enabled`, `spec.paused`, `spec.suspended` and `spec.running`, before persistence. Labels, annotations and status never select an operational state.

The internal operations `StartApplication(ctx, identity)` and `StopApplication(ctx, identity)` take the Application namespace, name and Kubernetes UID. Verify authorization and identity, persist the requested intent and enqueue reconciliation through the control watch. Return the committed control revision. A successful write acknowledges the request. Completion requires separate workload observations. Repeating the same intent is a no-op. A newer committed request supersedes older work. Recheck both objects before mutating and after each write. There is no cross-object atomicity. A write already in flight can race a newer request. Reconcile promptly and never certify stale evidence. Future Core, REST and MCP callers must use the same authorized semantics. Exact Go placement is open.

### Proposed durable control

Use one namespaced `ApplicationControl` in `paas-engine-system` per Application instance. The proposed API group is `paas.mhmirzaei.ir` with plural `applicationcontrols`. The control is internal to the installation. Its only proposed spec fields are an immutable `applicationRef` containing namespace, name and UID, and a required `intent` of `running` or `stopped`. No default applies to a missing intent. No command history, commercial data or credentials belong here.

Hash the exact UTF-8 Application UID with SHA-256. Encode the full digest in lowercase hexadecimal. For digest `d`, use the DNS subdomain name `app-<first 32 characters of d>.<last 32 characters of d>`. Verify the full reference on every read and write. A collision, duplicate, malformed record or mismatched UID blocks activation. Only a record at the canonical name in the installation namespace is eligible. Reject noncanonical records at admission. Never adopt a record by name alone. Do not set a cross-namespace owner reference.

Watch controls only in the installation namespace. Map events to the referenced Application and verify the live UID. Reconcile from authoritative reads after cache misses, conflicts, restarts or failover. Handle control deletion events and resync existing Applications. Startup must wait for the required watches and authorization checks. Keep ordinary workload and Secret reads within the Application namespace.

### Registration, loss and cleanup

The proposed registration guard uses two mutually exclusive, protected Application finalizers. A trusted create admission step adds a one-use enrollment marker. The Operator replaces it with a cleanup finalizer before creating the control. Neither marker contains an operational state. Only the cleanup finalizer persists after enrollment. Require fail-closed admission to reserve these markers, including on create, update and patch. Only trusted create admission may issue the enrollment marker. Only the Operator may exchange it or finish cleanup. An ordinary writer must be unable to supply, add, remove or replace either marker. Reject unauthorized ownership metadata or lifecycle overrides. If that protection cannot be established, automatic registration is unsafe.

1. Admit new instances through trusted registration. Limit creation and deletion to trusted identities where an administrative stop must survive attempts to replace an Application. Only a fresh instance with the protected enrollment marker may initialize automatically. Reject client-supplied markers on create. An unmarked instance has no proof of first enrollment. Existing or imported objects of uncertain origin require explicit trusted enrollment. An empty cache, missing status or absent Deployment is insufficient evidence.
2. On first enrollment, verify the live, non-deleting UID, absence of prior control and absence of conflicting owned workloads. Claim registration once by atomically exchanging the enrollment marker for the cleanup finalizer on the Application with a resource-version precondition. Only the successful claimant may create the initial control with explicit `running` intent. Recheck the instance and use create-only semantics. Never overwrite an existing control. No workload may start until the persisted binding and cleanup finalizer are verified. If an initial create races deletion, reject the stale binding and clean up the orphan.
3. If the cleanup finalizer is present and the control is missing, including after interrupted initialization, fail closed. Do not recreate a running record. If neither marker is present or the markers conflict, require trusted recovery. Preserve evidence and report the uncertainty. A trusted administrator must verify identity and prior intent independently before restoring a record. Restore the protected cleanup binding through an authorized recovery procedure. Never reissue an enrollment marker. If intent is unknown, require an explicit authorized decision. A new record has a new UID and invalidates earlier status. Require an explicit intent even during recovery.
4. With missing, inaccessible or inconsistent control, block creation, scale-up, template activation and positive-count writes. Keep zero at zero. Preserve existing running capacity without an automatic shutdown. Do not declare current readiness or a confirmed stop. Kubernetes can still replace Pods or continue a previously submitted rollout. Report that limitation and require operator intervention. Recheck before every workload mutation.
5. On deletion, block new work. Release an unused enrollment marker only after verifying that no control was created. Verify the exact binding and delete only its control with UID preconditions. Confirm absence before releasing the cleanup finalizer. Never remove unrelated finalizers. A late create or interrupted cleanup can leave an orphan. Recheck against the live Application and remove only a proven orphan, after authoritative absence or a different UID. Never infer absence from a read failure. Quarantine ambiguous records. Normal uninstall preserves controls, registration protection and the installation namespace.

### Lifecycle authorization

Kubernetes RBAC must separate configuration writers, management identities and the Operator. Restrict ordinary authors to permitted Application configuration. Deny control writes, status writes, registration changes, access to Operator credentials and direct managed workload mutations. Reject lifecycle aliases and attempts to change protected metadata through admission. A namespace administrator with broader rights remains trusted. Do not promise protection against direct Deployment edits, control access, privilege escalation or cluster administration.

Grant the Operator only required Application reads, protected registration updates, status writes, owned workload operations and namespaced control reads, watches, creation and cleanup. Restrict its Application updates to the registration markers through admission. Never grant ordinary authors permission to replace a stopped instance by deleting and recreating it. Restrict management to `get` and `patch` on authorized control names in `paas-engine-system`. Enforce immutable references and allow only intent changes through admission. Do not grant management create, delete or general access to the namespace. Restrict privileged recovery separately. Kubernetes RBAC cannot limit top-level creation by resource name or restrict a patch to one field. Validate the actual permissions and admission behavior with separate identities. Future commercial authorization must decide who may request an operation before using these Kubernetes permissions.

See the [administrative procedure](../guides/en/administration.md) for conditional native Kubernetes requests and the [decision record](appendices/adr/0001-application-contract.md#lifecycle-control) for rationale.

### Stopping and termination evidence

1. After committing stopped intent, read the current control revision, Application UID and generation. Verify ownership before modifying the Deployment. Reject foreign objects and report conflicts. Process deletion separately.
2. Before resolving workload inputs, set only the existing owned Deployment's replica count to zero. Preserve the template, selector, UID and configuration references. Let Kubernetes scale down every active ReplicaSet, including both sides of an interrupted rollout. Allow graceful termination. Never delete Pods directly. If stopped before initial workload creation, create no Deployment, ReplicaSet or Pod. Reconcile required networking independently.
3. Observe the actual drain. Require the current zero-count Deployment generation to be observed, zero desired and observed replicas on every owned ReplicaSet, and no remaining owned Pods, including terminating Pods. Check the ownership chain and investigate missing parents or orphaned descendants. For an initially stopped Application, verify absence of the workload. A missing object or filtered cache miss alone cannot prove termination.
4. Recheck the current control, Application and workload before reporting `Stopped`. Pending termination, missing evidence or conflicting identities keep the stop unconfirmed. Reconcile an external scale-up back to zero and invalidate the stopped observation while capacity exists. Repeated stops at zero must not restart Pods or rewrite the template.

Stopping requires no registry access, successful pull, health check, shared ConfigMap or Secret, new snapshot or certificate issuance. Report independent resource errors separately. While stopped, the Operator must never request positive replicas or activate a new workload template. An external writer or an in-flight Kubernetes action can temporarily create Pods before reconciliation converges. Observe and correct that drift. Restrict write access to managed resources.

Kubernetes observations establish the state visible to the control plane. A disconnected node, a forced deletion or a lost ownership chain can leave a process running after its Pod disappears. With known uncertainty, report an unconfirmed stop and the reason until reliable evidence resolves it. Never infer physical process exit from object disappearance alone. Even a confirmed Kubernetes stop is not a fencing guarantee.

### Resources retained while stopped

| Resource | Required behavior |
| --- | --- |
| Application | Keep the same instance and the latest valid spec. |
| Deployment and ReplicaSets | Retain an existing Deployment at zero and respect the normal history policy. Keep references needed by retained ReplicaSets. |
| Pods and compute | Terminate gracefully. CPU and memory requests remain allocated during termination until Kubernetes releases them. No application Pods should remain after drain. |
| Service and Ingress | Retain resources required by the current routing configuration. Preserve existing Service allocations where possible. After endpoint propagation there are no ready application backends. |
| Configuration | Protect referenced snapshots and pending intent under the safe retention rules. Preserve shared ConfigMaps and Secrets untouched. |
| TLS | Retain configured certificates and protect issued Secrets under the applicable TLS policy. Issuance must not block stopping. |
| Storage | Future persistent storage must survive stopping. Persistent volume management is outside this phase. Container filesystems and temporary Pod storage may be lost. |

Stopping does not delete the Application, uninstall the Operator, purge data, revoke credentials or isolate the network. Explicit routing changes still follow the normal ownership and cleanup rules.

### Starting and recovery

While stopped, validate and store changes to image, CPU, memory, replicas, probes and inline configuration. Watch relevant shared sources without activating a new template or allocating a new snapshot. Retain the last Deployment template and its protected references. Resolve the latest inputs on start.

1. After committing running intent, read the latest valid spec. If a stop has been applied, wait for the full drain even when a start arrives during termination. A superseded stop that never reached the workload need not interrupt it. If there is no prior workload, verify absence and use ordinary initial creation after successful preparation.
2. Resolve current dependencies, image policy and effective configuration. Check ownership and verify any pending snapshot against the latest inputs. Never activate stale or incomplete data. If a required input is unavailable, keep the drained workload at zero and report the obstacle.
3. For an existing zero-count Deployment, apply the current strategy and verified template **at zero**. Wait for Kubernetes to observe that generation and identify the owned target ReplicaSet matching the template at zero. Confirm every old ReplicaSet remains at zero and no owned Pods remain. This prevents proportional scaling from reviving an obsolete revision.
4. Recheck the control UID, revision and intent, Application UID and generation, effective inputs and target. If anything changed, reassess before scaling. Update only the count to the latest requested value using optimistic concurrency. On conflict, reread and retry. Observe convergence before reporting readiness.

A registry outage may first appear when a Pod attempts a pull. Report the actual failure and allow Kubernetes to retry. Do not rewrite the spec, roll back or automatically stop. A restored dependency or corrected spec must allow convergence.

After restart, reconstruct progress from the control, Application, owned resources and verified configuration intent. A zero-count Deployment with a running request must pass the same drain and preparation checks. Repeated starts on a converged workload are no-ops. A newer stop supersedes pending start work. A newer start must honor any drain already applied. Recheck before each mutation and before publishing status. Kubernetes has no transaction across the Application and Deployment. Reconcile races promptly and never certify a superseded target.

## Execution and billing boundary

The Operator executes the protected intent and reports workload observations. A future Core or billing component may request Stop through the authorized management interface when credit runs out. The execution path is independent of the commercial reason. The Operator does not manage wallets, balances, pricing, payments, subscriptions, credit decisions, billing calculations or financial transactions.

While running, resource charges follow the PaaS billing policy. A stop request alone does not establish completion. Once stopping completes, the future customer policy is as follows.

| Resource | Customer charge after completed stop |
| --- | --- |
| CPU, RAM and network | No ongoing charge |
| Retained persistent disk | Charge continues |

Retained routes and shared infrastructure can still incur provider costs and network activity. Disk charges concern retained persistent storage. Future billing determines accounting boundaries, usage, charges and financial records. An observed transition is an input to that system, never an authoritative financial transaction or ledger. No billing service, database, broker or commercial API is part of the Operator.

## Replicas and scaling

The optional `spec.replicas` is a JSON integer in the signed 32-bit range 1 through 2,147,483,647. Omission selects one replica. Reject zero, explicit `null`, strings such as `"3"`, booleans, fractional values, negatives and overflow before storage. Rejection preserves the stored spec and generation. The upper bound is independent of cluster capacity.

The [admission experiment](appendices/adr/0003-schema-and-admission.md#admission) rejected zero. [ADR 0001](appendices/adr/0001-application-contract.md#replicas-and-suspension) records the rationale for positive replicas and the rejected zero-as-suspension alternative. The first installable Operator requires [protected Stop and Start](#application-lifecycle).

While running, set only the desired Deployment replica count when scaling alone. Keep the Pod template, selector, Service and configuration references stable. No new rollout or configuration revision is needed. Kubernetes adds Pods on scale-up and selects excess Pods for termination on scale-down. During an active rolling update, Kubernetes can distribute a scaling change across active ReplicaSets. Reevaluate readiness against the new count and target template. Never scale to zero as a response to failure. Autoscaling is outside scope.

### Resource requirements

For a running workload with one application container per Pod, multiply each per-replica request by the desired count. Limits equal requests. With `cpu: "500m"` and `memory: "256Mi"`, the application containers require the following totals. These figures exclude cluster overhead and other workloads.

| Replicas | CPU requests and limits | Memory requests and limits |
| ---: | ---: | ---: |
| 1 | 500m (0.5 CPU) | 256Mi |
| 3 | 1500m (1.5 CPU) | 768Mi |
| 4 | 2000m (2 CPUs) | 1024Mi (1Gi) |

For a rolling update of three replicas with unchanged resources, one surge Pod requires another 500m and 256Mi on a suitable node. Four non-terminating Pods request 2000m and 1024Mi. The scheduler evaluates requests against node capacity and existing allocations. Even sufficient aggregate headroom can be split across nodes so that no node fits the new Pod.

If the surge Pod cannot be scheduled, it stays pending. With three available old Pods and zero planned unavailability, the controller cannot deliberately remove one to make room. Report the scheduling constraint and keep the requested count and resources. A terminating Pod may still consume resources during its grace period. Four non-terminating Pods plus one terminating Pod can temporarily account for 2500m and 1280Mi in container requests and limits. Actual usage varies. `maxSurge` is not a hard resource ceiling. If requests change, sum the old, new and terminating Pods using their respective templates.

## Deployment and rollout

Both accepted strategies use one owned Deployment for a running workload. Kubernetes manages ReplicaSets, scheduling and Pod replacement. The Operator reconciles the desired template and reports the observed result. The public API exposes only `rolling` and `replace`. Omission selects `rolling`.

### Probe and rollout defaults

The probe timing and stability interval remain proposed. The defaults are timeout 2 seconds and period 5 seconds. Startup failure threshold is 60. Readiness failure threshold is 3 and success threshold is 1. `minReadySeconds` is 10. The accepted public shape contains only simple startup/readiness HTTP paths; users cannot pass a Kubernetes `Probe`, port override, command, headers, or a liveness field. The proposal does not add an automatic liveness probe. Under this proposal a worker without `port` remains valid but cannot request these HTTP probes.

Both strategies use the accepted settings `progressDeadlineSeconds: 600` and `revisionHistoryLimit: 3` on the Deployment and `terminationGracePeriodSeconds: 30` on its Pod template. A new Pod must remain ready for the configured stability interval before it counts as available. Without an application readiness probe, Pod readiness cannot establish HTTP health. A progress deadline measures lack of progress, not the total duration of every rollout. Kubernetes reports `ProgressDeadlineExceeded` and continues reconciling. The Operator reports the stalled target without reverting it.

The controller uses container and named port `app`. The container port number is `spec.port`; the Service port name and number are `app` and `spec.port`; `targetPort` is the string name `app`; an Ingress backend selects the Service port by name. This permits old and new Pods to use different numeric ports during a rollout. Changing `spec.port` does not reconfigure the image. The named port does not guarantee atomic migration of the Service port.

### Rollout triggers

For a running Application, Kubernetes starts a new Deployment rollout when `.spec.template` changes. Compare the effective desired template with the owned template before writing. Preserve the Deployment UID, selector, Service allocations and unrelated metadata. Never put the Application generation or a reconcile timestamp in the Pod template.

| Change | Effect while running |
| --- | --- |
| Initial creation | Create the Deployment and let Kubernetes start the requested count. There is no previous revision to protect. |
| Image reference, per-container resources, named port, probes or configuration references change | Update the Pod template and observe a rollout. A shared source change can do this without changing the Application generation. |
| Only the count changes | Scale the existing Deployment. Do not create a new template revision. |
| Only the strategy changes | Update the strategy on the same Deployment. This alone does not trigger a new rollout. The selected strategy governs subsequent template changes and can affect a rollout already in progress. |
| Only routing changes | Reconcile the affected networking resources. A domain change alone does not require new Pods. |
| Reapply equivalent inputs | Preserve the existing template and snapshot. Equivalent resource quantities and unchanged effective values must not produce a new rollout. |
| Registry bytes change under the same tag | No Application change, new Deployment revision or automatic Pod restart. |

### Rolling updates

Map `rolling` to Kubernetes `RollingUpdate` with Operator-controlled `maxSurge: 1` and `maxUnavailable: 0`. These accepted settings are internal defaults. They aim to maintain the desired available count during a planned update when the starting workload is healthy.

For three healthy replicas, Kubernetes can start a fourth Pod with the new image, resources or snapshot. When it becomes available, the controller can reduce the old ReplicaSet and continue until the new template supplies all three replicas. The old and new versions may run together. Use this strategy for applications that tolerate overlap and have sufficient capacity.

If the first new Pod cannot pull its image, cannot be scheduled or fails readiness, healthy old Pods can continue serving. If the rollout advanced before failing, some old Pods may already have been removed. The Operator must preserve the configuration of retained revisions and must not deliberately remove healthy old capacity to force progress. A failing node, lost readiness, an incompatible application change or insufficient capacity can still interrupt service. Neither the strategy nor the replica count guarantees uninterrupted traffic.

### Replacement updates

Map `replace` to Kubernetes `Recreate` and omit the `rollingUpdate` subobject. Patch the existing Deployment. On a template update, Kubernetes terminates old Pods and waits for their removal before creating Pods for the new revision. For a serving application, expect downtime while the old Pods stop and the replacements start and become ready.

If the replacement image fails after termination, the old workload may be gone. Report the failed target and loss of available capacity. Keep the desired spec and protect retained configuration history. A corrected spec or restored dependency can allow recovery. The Operator must not recreate the old workload automatically.

Replacement suits applications that cannot tolerate mixed versions during an upgrade and can tolerate interruption. It does not enforce mutual exclusion or exactly-once work. For example, a ReplicaSet can replace a manually deleted Pod while its predecessor is still terminating. Applications that need exclusive execution must enforce it independently.

### Image pull policy

Derive the policy from the parsed image reference whenever building the desired Pod template. Set the Kubernetes container field explicitly. Kubernetes defaults it at object creation and does not recompute it on later image changes. The Application API exposes no `imagePullPolicy` field.

| Image reference | Example | Accepted policy |
| --- | --- | --- |
| No tag or digest | `nginx` | `Always` |
| Explicit `latest` without digest | `nginx:latest` | `Always` |
| Other explicit tag without digest | `nginx:stable` | `IfNotPresent` |
| Digest, with or without a tag | `nginx@sha256:…` or `nginx:latest@sha256:…` | `IfNotPresent` |

Digest examples abbreviate the digest for readability. Check for a digest first. A digest takes precedence over any tag, including `latest`, for image identity and policy. A digest pins the referenced content, which can be a multi-platform image index. A version tag can be reassigned.

`Always` asks the container runtime to resolve the image on each container launch. Cached layers can still be reused. `IfNotPresent` can use a locally cached image. With mutable tags, different Pods can therefore run different bytes. Neither policy watches the registry. Publishing new bytes under the same tag does not restart a running Pod or trigger a rollout.

Verify a rollout using the actual target Pods, their readiness and the image IDs reported by the runtime. Record the observed image ID or digest in workload tests, including the platform when an index is used. A tag alone cannot prove identical bytes. The disposable API-server experiment did not pull images or run workloads.

The Kubernetes behavior described here follows the upstream references for [Deployments](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/), [manual scaling](https://kubernetes.io/docs/tasks/run-application/scale-deployment/), [resource requests](https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/) and [images](https://kubernetes.io/docs/concepts/containers/images/).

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
3. Point the Deployment template at the verified snapshot. Each ReplicaSet retains those references, so a replacement Pod sees the same configuration as its predecessors. A change to a shared source triggers resolution again while running. While stopped, defer activation until starting with current inputs.
4. Clear the pending intent through the same status writer after the target template is coherent and the rollout succeeds. After a restart, read the intent and owned objects again. Resume only work that can be verified. Never overwrite an existing revision with different contents.

### Retention and recovery

Before allocation, collect only revisions proven unreferenced by the Deployment template, retained owned ReplicaSets (including those scaled to zero), live Pods and pending intent. Preserve a revision whenever ownership or references are uncertain. Repeated failures can retain more ReplicaSets than the Deployment history setting suggests.

The proposed default cap is 20 retained configuration revisions per Application, controlled by the Operator. Safe garbage collection happens before allocation. If every retained revision is in use, the controller reports `RevisionLimitExceeded`, preserves the current workload and history, and defers the desired snapshot. This bounds configuration revisions, not all ReplicaSets, and is not an end-user quota. Respect Kubernetes object-size limits; report `ConfigurationTooLarge` rather than truncate values or invent a smaller business limit.

If an old snapshot was deleted externally, reconstruct it only when its original data can be proven; otherwise report `SnapshotMissing` and do not write current data under the old identity. For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within the measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller never raises it automatically and never deletes referenced history to make room.

Concrete cap case: if 20 retained revisions are all still referenced or otherwise required for safe recovery when configuration changes, keep the 20 snapshots and current workload, set the desired revision pending, and report `RevisionLimitExceeded`. Do not delete the live snapshot or claim the requested change is active.

## Routing, TLS, and trust proposal

The accepted routing shape is one optional domain, disabled by absence/null/empty, requiring `port`, and producing one host with path `/` and `Prefix`. The ingress class is installation configuration. HTTP-only startup without cert-manager is also an accepted requirement. The following trust, collision, and TLS lifecycle details are proposals.

Accepted security constraints: workloads must disable automatic ServiceAccount token mounting, and the public API exposes no arbitrary privileged or host access. This excludes host networking, host paths, privileged mode, arbitrary security context, and other powerful Kubernetes fields. The trust profile remains proposed. Namespace administrators are trusted. A restricted configuration author must have narrower rights than a namespace administrator. Creating an Application can start workloads and select same-namespace Secret data, so namespace equality is not authorization and this alpha makes no hostile-tenant isolation claim.

Domains are allocated by an administrator; there is no DNS ownership service. Detect a conflicting host, including one in an unmanaged Ingress, and leave the foreign object untouched. HTTP routing is independent of TLS.

The proposal enables TLS only through installation configuration and an explicitly configured ClusterIssuer. For a routed Application, the Operator would manage a Certificate and reference the issued Secret from the Ingress. It does not automatically enable HTTPS or silently fall back. Redirect remains proposed off. On Application deletion, the proposal removes owned Certificate/Ingress objects but retains an issued TLS Secret by default; cleanup of that Secret is an explicit safe operation. Deleting a Certificate is not evidence that cert-manager deleted its issued Secret.

## Reconciliation and resource ownership

A watch event requests a fresh evaluation of a namespace/name. It is not proof of the current state. Reevaluate on changes to the Application, its owned resources and relevant dependencies. Keep application data reads within the Application namespace. Use the dedicated installation namespace only for the protected control and installation resources. A filtered cache miss cannot establish that a name is free. Use an authoritative read when necessary, and avoid caching unrelated Secret payloads.

Use stable, bounded, DNS-safe resource names derived from the Application name and resource role. A collision cannot be bypassed by choosing another name. The exact naming algorithm is open. Selectors use the labels `paas.mhmirzaei.ir/application-uid` and `app.kubernetes.io/managed-by=paas-engine-operator`. Mutable image, environment and generation values must never enter selectors.

Before writing a same-name object, verify its controller owner against the Application namespace, UID, name, kind and API group. Labels alone confer no authority. Never adopt an unowned, foreign or old-UID object. Use optimistic concurrency for updates. After `AlreadyExists` or a conflict, reread and repeat the ownership check. Use UID preconditions for deletion. Preserve Service allocations, unrelated metadata and fields owned by other actors.

The following ordering expresses the intended reconciliation behavior. The configuration and TLS steps depend on the proposals above.

```text
read current Application and relevant resources
if absent: stop and let Kubernetes garbage collection handle dependents
else if deleting: follow ownership-based cleanup, including control cleanup
else if proven first registration: initialize protected control and reread
else if control is missing or uncertain: block activation and report uncertainty
else if control intent is stopped:
    verify ownership and enforce zero before resolving workload inputs
    reconcile retained routing independently and observe termination
    publish the current stop evidence and resource conditions
else if an existing Deployment is at zero:
    verify drain and prepare the current target at zero before scaling up
    observe convergence and publish the current result
else:
    resolve dependencies and calculate the desired resources
    if blocked: report the current failure and preserve protected resources
    else:
        verify ownership and prepare the configuration revision
        apply only necessary changes to owned fields
        observe the target rollout and required dependencies
        publish the result for the current Application generation
```

Recheck the instance, control revision and target before publishing success. If the input changed during processing, evaluate the new state. Repeating reconciliation with unchanged inputs and equivalent resources must cause no new rollout, redundant write or condition timestamp change. Independent API writes may succeed partially. A later pass must verify what exists and converge without assuming a transaction across resources.

Prefer Kubernetes garbage collection for owned resources. Add a finalizer only for a documented need beyond normal ownership. Removing a port or domain removes the corresponding owned networking resources. Shared inputs and foreign resources remain untouched.

## Status, ownership, and failure behavior

Generation-correct readiness, UID-safe ownership, protecting healthy previous capacity where the strategy allows it, and no automatic rollback are required. The exact status fields and reason names remain proposals. No failed target may be certified by an old healthy revision. Preserve prior configuration while it is needed by existing or replacement Pods. A new generation or a change to effective inputs requires a new assessment. Withhold running readiness while the target is incomplete or a required certificate is pending.

The proposed status includes `observedGeneration` and conditions. Application and Deployment generations are independent. Compare the observed Deployment generation with its current generation, verify the desired template and owned resources, and evaluate current counters. A shared input can change the target without changing the Application generation. A Deployment `Progressing=True` condition alone is insufficient because it can persist after availability drops.

For a running control intent with desired count `N`, report `Ready=True` only when all of the following hold.

- The Application UID and generation and the control UID and generation still match the assessment. Required owned resources and the current desired template, including the selected configuration, are coherent.
- The Deployment controller has observed the current Deployment generation. Its non-terminating total, updated, ready and available replica counts each equal `N`. No old or surplus active replicas remain in the rollout. Availability includes the stability interval.
- The target belongs to the current ownership chain. A delayed event or an old ReplicaSet cannot establish success. Required routing and certificate operations have converged when applicable.

Readiness does not certify external DNS, uninterrupted traffic or identical image bytes behind a mutable tag. Preserve condition transition timestamps on a semantic no-op.

### Observed lifecycle and conditions

The four observed states are required. The following condition mapping is proposed within the existing generation-aware status model. Derive the state from current observations and the control intent. No separate phase field is needed.

| Observation | Evidence | Readiness |
| --- | --- | --- |
| `Starting` | Running requested, initial creation or restart awaiting the current target. Include blocked preparation, pull failures and partial convergence. | False until current readiness evidence passes. |
| `Running` | Current workload has converged. During an update, report Running with a separate rollout condition if an established workload remains active. Distinguish progress from degradation. | True only for the current converged target. A degraded rollout is unready. |
| `Stopping` | Stop requested, drain pending, drift detected or termination unconfirmed. | False. Report uncertainty or failure separately from an ordinary drain. |
| `Stopped` | Stop requested and verified termination evidence holds for the current instance. | False by intent. No application failure is implied. |

The proposed `status.observedControl` contains only `uid` and `generation` from the control metadata. Record the pair actually assessed alongside the Application's `observedGeneration` and conditions. A control spec change increments its generation without changing the Application generation. Recreating a control changes its UID even if the generation repeats. Treat resource versions as opaque write preconditions. Never compare generations across objects.

Require matching Application UID and generation, control UID and generation, current intent, owned workload and target evidence before accepting completion. Recheck both objects before publishing. If control is missing or uncertain, clear the current correlation, report the obstacle and withhold success. Consumers must compare observations with the current control. A stale status write cannot certify a newer command.

Use a dedicated `Stopped` condition for verified termination under a stopped intent. Set it false for a running intent or an observed active workload and unknown for insufficient evidence. During a start, distinguish a still-drained workload from an authorized stop. Keep readiness and bounded failure reasons separate so a missing source or pending certificate cannot mask completed termination. Status is read-only evidence for authors and never a command channel.

Use the condition's `lastTransitionTime` for the observed change into or out of a verified stop. Preserve it across repeated reconciles and edits that leave the condition unchanged. Recheck evidence and advance the observed configuration or control revision even when the transition time stays unchanged. Correlate observations with the Application UID and generation and, where present, the Deployment UID, observed generation and target revision. Keep configuration identities opaque. The timestamp records observation, not exact process exit. A current condition is not a history of all transitions.

### Failure and recovery scenarios

Retry transient errors with bounded backoff and limit API pressure. The following table describes intended runtime outcomes. Reason names are proposed. Use current observations from the owned Deployment, ReplicaSets and Pods. Report bounded, redacted messages. Never rewrite the user's spec, change the requested replica count to recover, automatically roll back or permanently stop processing a failed generation.

| Scenario | Expected outcome |
| --- | --- |
| Initial image cannot be pulled | Report the target as unready with the observed pull failure, such as `ErrImagePull` or `ImagePullBackOff`. There is no previous capacity. Kubernetes retries with backoff. Reconcile again when access or the requested image changes. |
| Broken image or failed readiness during a rolling update | Report the new target as unready. Preserve remaining healthy capacity where possible and protect the configuration of retained ReplicaSets. A partially advanced rollout may have fewer old Pods than it started with. |
| Replacement image fails | Report the unavailable target and any loss of service. Old Pods may already have terminated. A later successful pull or corrected spec can restore capacity. |
| Surge Pod cannot be scheduled | Report pending placement and a safe reason such as insufficient CPU or memory. Preserve the requested count and resources. If progress stalls, report `ProgressDeadlineExceeded` when observed. A pending Pod alone does not establish permanent failure. |
| Stop with failed rollout or missing inputs | Drain the owned workload before resolving dependencies. Report stopping until verified. Retain the requested count and protected resources. |
| Start during drain or with a missing dependency | Wait for termination and a verified target. Report the obstacle. Do not scale stale replicas or change the request. |
| User increases replicas while running | Scale the same Deployment. Withhold readiness until the additional target replicas are available. No replacement of healthy Pods is required solely for the count change. |
| User decreases replicas while running | Let Kubernetes select excess Pods for termination. Reevaluate the new count without manually deleting Pods or rewriting the template. |
| Same effective configuration submitted again | Reuse the valid matching snapshot. Avoid redundant writes, rollouts and condition transitions. |
| Registry tag changes without an Application update | Do not start a rollout. A later container launch follows the selected pull policy and may use different bytes. |
| Operator restarts during rollout | Read the current control, Application, owned Deployment, active ReplicaSets, Pods and snapshot intent from Kubernetes. Recompute the target and status. Continue only necessary work. Do not restart healthy Pods or assume the previous result is current. |
| Invalid request or unresolved dependency | Reject malformed input before persistence. For a valid request with a missing dependency or incomplete snapshot, report the obstacle and leave protected resources intact. Resume when the dependency is restored. |

The following proposed reason names distinguish request rejection from runtime observations.

| Stable reason | Use |
| --- | --- |
| `InvalidImage`, `InvalidResourceQuantity`, `ResourceBelowMinimum`, `InvalidReplicas`, `InvalidPort`, `DomainRequiresPort`, `InvalidDomain`, `ProbeRequiresPort`, `InvalidProbePath`, `InvalidEnvName`, `InvalidEnvValue`, `InvalidEnvFrom`, `InvalidOverwrite`, `InvalidRegistrySecret` | Field-specific request rejection. Do not echo user values or Secret contents. |
| `ReferenceNotFound` | A required same-namespace shared source or registry Secret is unavailable after admission. Include only safe source identity and field. |
| `ImagePullBackOff`, `ErrImagePull` | A target container is waiting for an image. Report a safe observation without registry credentials or raw provider errors. |
| `Unschedulable` | A target Pod cannot be placed. Report the observed constraint without claiming permanent failure. |
| `ProgressDeadlineExceeded` | The Deployment reported stalled progress. Preserve remaining healthy resources and required configuration. Continue observing recovery. |
| `RevisionLimitExceeded` | Every retained snapshot is in use; defer new allocation without deleting live history. |
| `ConfigurationTooLarge` | A Kubernetes object-size limit prevents a safe snapshot; do not truncate. |
| `SnapshotMissing` | The original historical snapshot cannot be proven or reconstructed. |
| `ForeignResource` | A same-name resource has no matching controller owner; do not adopt or modify it. |
| `DomainConflict` | Another Ingress already claims the host; do not modify that object. |
| `WaitingForCertificate` | Optional TLS is enabled and a current-generation certificate is not yet issued. |

Conditions must include the Application generation that produced the result and a concise, redacted message. They must not contain environment values, Secret data, raw CR contents, or credentials.

## Security and operational invariants

- Run the Operator as a non-root identity with narrow filesystem access, capabilities and RBAC. Grant only the required verbs and resources. Runtime ownership checks remain necessary even with RBAC.
- Disable automatic ServiceAccount token mounting in workloads. Exclude privileged and host access from the public API. Restrict references to the Application namespace. The proposed administrator trust model must account for the ability to run code and read Secret data.
- Keep environment values, Secret contents, credentials, sensitive annotations and complete objects out of diagnostics. Use bounded reasons and safe correlation fields in structured logs. Deduplicate and rate-limit events. Read-only diagnostic bundles use an explicit field allowlist and exclude application logs and last-applied annotations by default.
- Keep metrics disabled until authenticated HTTPS access and a reader policy are available. Use a bounded set of labels. Exclude application names, UIDs, domains, image references, generations and error text. Disable profiling endpoints by default. Monitoring is optional.
- Ordinary uninstall preserves CRDs, Applications, protected controls, registration markers, workloads, shared data and the installation namespace. Preserve admission protection across removal and reinstall. Purge requires a separate explicit action.

## Examples

This illustrative configuration uses the proposed registry Secret and routing settings. The application must already listen on port 3000 and serve the indicated health paths.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: my-backend
  namespace: demo
spec:
  image: ghcr.io/example/my-backend:1.0.0
  registrySecret: registry-credentials
  replicas: 3
  strategy: rolling
  resources:
    cpu: "500m"
    memory: "256Mi"
  port: 3000
  domain: api.example.test
  probe:
    startup:
      path: /health/startup
    readiness:
      path: /health/ready
```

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
  replicas: 3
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

The minimum Application has only identity, image, and resources. Trusted registration initializes running intent. Omitting replicas requests one.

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

The [English guide](../guides/en/README.md#how-many-copies-would-run) shows a three-replica configuration and how to scale it to four.

The [no-port fixture](../../modules/operator/tests/testdata/contracts/worker.yaml) uses a pinned image digest and omits HTTP probes. It illustrates the worker manifest shape using nginx as a schema example. The [precedence examples](../../modules/operator/tests/testdata/contracts/environment-precedence.json) include expected results for synthetic inputs.

## Scope and validation limits

The [dependency appendix](appendices/dependencies.md) distinguishes Kubernetes client modules v0.37.4 from the tested 1.37.0 API server. Kubernetes 1.37.4 remains untested. The disposable server has no kubelet or controller manager. It cannot establish workload execution, garbage collection, network traffic, certificate issuance or production availability.

| Question | Required evidence or decision |
| --- | --- |
| Which JSON values survived API-server storage? | On Kubernetes 1.37.0, ordinary JSON requests preserved omitted values, explicit null, empty strings, booleans, nested arrays and objects, ordered duplicates, and the integer `9007199254740993`. Arbitrary-precision decimals, other encodings and typed controller decoding remain unverified. |
| Which environment values and ConfigMap keys passed validation? | The test webhook rejected direct NUL and invalid keys. Escaped controls inside structured JSON survived storage. Kubernetes normalized malformed UTF-8 to U+FFFD before admission. The handler cannot distinguish replacement from literal U+FFFD. Strict raw-byte rejection requires a boundary before Kubernetes decoding. See the [tested key cases](appendices/adr/0003-schema-and-admission.md#admission). |
| Which mechanism rejects unknown or otherwise invalid opaque fields before storage? | The experiment used a structural schema, CEL and a temporary validating webhook. Production deployment requires TLS, bootstrap and availability checks. |
| How are registry Secret existence/type and domain collisions surfaced? | Define the admission and runtime boundary, preserving pre-storage rejection of malformed fields and no mutation of foreign objects. |
| Does the accepted image pull policy work on creation and update? | Verify the template policy and actual image IDs on a real cluster for each reference form. |
| Do scaling and rollout behavior match the accepted contract? | Exercise scaling, surge constraints, readiness, interrupted rollouts and replacement in a disposable cluster. Verify stable identity, protected configuration, failure reporting and recovery after restart. |
| Are the TLS redirect and issued-Secret proposals acceptable? | Validate routing and certificate cleanup behavior in a disposable cluster. |

### Required lifecycle validation

These are future implementation tests. Use ordinary API-server create and update requests to verify positive integer bounds, omission, explicit null and rejection of lifecycle fields without changing the prior generation. Test immutable control identity, intent validation, conditional patches, admission protection and RBAC with distinct credentials and authorization enabled. Verify enrollment marker issuance on trusted create, an atomic exchange and rejection of forged or removed markers. Check denied writes to the control, status, registration metadata and managed Deployments. Test authorized writes and stale preconditions. A default privileged envtest client cannot prove these boundaries. The existing experiment did not test `spec.state`. It cannot prove Pod behavior.

Use a disposable cluster with a real controller, scheduler and kubelets. Record the Operator image, Kubernetes version, Application and control UIDs and generations, Deployment UID and observed generation, ReplicaSet and Pod identities, requests and conditions. Use bounded waits and redacted diagnostics. Exercise the baseline on the first installable bundle. Repeat it with the complete configuration and networking features on the release candidate and verify the published release.

| Scenario | Required observations |
| --- | --- |
| Register and start | A new trusted registration starts one replica by default. A positive count converges. An authorized stop before workload creation prevents startup. Watch for transient Pods across restart. |
| Stop a healthy or unhealthy workload | Keep the spec and Service identity. Observe termination, zero owned ReplicaSet counts, no owned Pods and released CPU and memory requests in scheduler accounting. Check the stopped transition and absence of ready application endpoints after propagation. |
| Stop during a failed or interrupted rollout | Drain all revisions despite failed pulls, readiness or missing shared sources. Protect referenced snapshots. Start during drain and verify that no obsolete revision scales up. |
| Edit while stopped | Reapply the manifest and change image, CPU, memory, replicas, inline and shared inputs. Attempt user-controlled metadata overrides. Confirm no new Pods or snapshot activation. Restart the Operator and repeat the stop. Externally scale the Deployment and verify correction. |
| Start and recover | Verify the latest requested count, actual image IDs, resources and effective configuration on every new Pod. Test unavailable dependencies, failed pulls, recovery, repeated requests, superseded generations and restarts during both transitions. Verify stable identities and no spec rewrite. |
| Authorization and durable control | Use the native management procedure. Deny an ordinary author a control patch, registration change, status write and direct scale operation. Restart or fail over the controller. Remove a control in an isolated fault test and verify no automatic start or scale-up. Preserve existing running capacity. |
| Identity and supersession | Delete and recreate an Application with the same name. An old UID or orphan cannot govern its replacement. Interrupt initialization after the claim and before control creation. Verify that recovery cannot silently start. Interrupt cleanup and check UID-safe orphan handling. Race lifecycle requests and configuration updates. Verify stale control evidence cannot certify a newer command even with an unchanged Application generation. |
| Uncertain termination | Exercise node loss and forced deletion in an isolated fault test. Verify honest uncertainty reporting and no claim of physical fencing. Check condition timestamps, generation correlation and absence of secret material. |

Verify that the Operator contains no pricing, credit, payment or accounting logic. Record actual authorization and workload evidence separately.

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

The [White Paper](white-paper.md) explains the product's motivation and high-level design. These appendices preserve design rationale and experimental evidence. The runtime capabilities described here remain unimplemented.
