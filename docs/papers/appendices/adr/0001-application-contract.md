# ADR 0001: Application contract and operating profile

- **Status:** Accepted for the Operator Alpha. The S02 correction of 2027-01-01 supersedes the protected-control and positive-only replica decisions. The Yellow Paper specifies the replacement.
- **Date:** 2026-12-28
- **Canonical specification:** [Application API](../../yellow-paper.md).

## Context

The standalone Operator needs a small persisted contract for authorized execution. Kubernetes stores desired and observed state and enforces installed policies. The contract must preserve JSON environment semantics, reject invalid requests before storage, avoid secret leakage and remain implementable as a structural Kubernetes API.

The [Yellow Paper](../../yellow-paper.md#field-table-and-decision-state) defines the fields, values and decision states. This record explains the trade-offs. The [schema and admission experiment](0003-schema-and-admission.md) records the tested representation and limitations.

## Decision table

| Area | Rationale and alternatives | Decision state |
| --- | --- | --- |
| [Application shape](../../yellow-paper.md#field-table-and-decision-state) | A single container and independent per-replica requests and limits keep the contract small for users and clients. A generic Pod template would expose an additional workload API. | Accepted |
| [Deployment and probes](../../yellow-paper.md#deployment-and-rollout) | A small set of rollout choices covers ordinary web and worker workloads. Simple HTTP paths avoid a second port surface. Image tags can change, so a real pull must establish which bytes ran. | Native scaling, replica bounds and default, strategies, rollout settings, pull policy, port and probe shapes accepted. Registry references and the probe port requirement accepted. Registry validation, probe timing and the separate availability interval are accepted. |
| [Environment](../../yellow-paper.md#environment-values-and-precedence) | Preserving presence, number precision and ordering avoids data loss in generic maps and floating-point decoding. Keeping the winner's sensitivity protects shared Secret data. | Ordinary inline values, ordered input and external Secrets required. Shared resolution and winner-only overwrite are accepted. |
| [Configuration revisions](0002-configuration-revisions.md) | A replacement Pod must receive the configuration selected by its ReplicaSet even after a failed rollout. | Accepted immutable split snapshots and default retention cap of 20. |
| [Routing and trust](../../yellow-paper.md#routing-tls-and-trust) | Separating HTTP routing from certificate management avoids a mandatory external dependency. Same-namespace references still confer significant authority. | Routing shape, HTTP-only operation and workload restrictions accepted. The trust profile, conflict handling, opt-in TLS, redirects off and explicit issued-Secret cleanup are accepted. |
| [Status and failures](../../yellow-paper.md#status-ownership-and-failure-behavior) | A healthy previous target cannot prove the new one is ready. Automatic rollback would change the requested state without the author's consent. | Accepted generation-bound status and lifecycle conditions. Diagnostic reason names remain proposals. |
| [Uninstall](../../yellow-paper.md#security-and-operational-invariants) | Removing a controller must preserve the user's workloads and data. Purge is a distinct operation. | Accepted baseline |

## Lifecycle control

**Accepted correction.** The [Application lifecycle](../../yellow-paper.md#application-lifecycle) uses the stored replica count as the sole execution request. A writer can submit one manifest. Kubernetes RBAC governs access to the Application and its scale subresource. The Operator reconciles that request and reports observations. Commercial services decide customer eligibility outside the cluster execution contract.

**Superseded decision.** The [original record](https://github.com/mirzawho/paas-engine/blob/dab50685b751a02926def0c9a1fc71be88e78d32d86921aef83a54fd25298030/docs/papers/appendices/adr/0001-application-contract.md#lifecycle-control) kept a positive count and required a separate UID-bound ApplicationControl. A provisioner created both objects. A named management identity changed intent. Configuration edits could never reverse a stop. Missing control blocked activation and growth. Interrupted provisioning required a trusted recovery decision. The two writes and custom group checks made ordinary Kubernetes access insufficient. In the owner’s evaluation, admission rejected a cluster administrator’s plain apply with `writer role required`.

**Rationale.** A Kubernetes user with Application write access can now change replicas, including through apply. A narrow scale grant permits changing the count alone. This removes the need for enrollment, binding, command history and orphan control cleanup. A saved positive count can resume a workload. Users who intend to keep it stopped should specify zero. A public state switch, lifecycle annotation or status command would introduce another source of desired state.

## Resource and environment compatibility

Separate requests and limits allow scheduling capacity and execution bounds to differ. The four required quantities make reservations explicit across clusters. Apply the previous floors to requests only. Keeping one pair and deriving the other would hide a capacity decision. The [migration rules](../../yellow-paper.md#compatibility-and-migration) reject legacy shapes.

The removed inline classifier gave a misleading impression of confidentiality even though the value was already in the Application. Rejecting that field avoids an unintended downgrade to ordinary configuration. Keep winner-only overwrite. A future switch to unconditional inline precedence would change results for existing shared keys, including Secret-derived keys. Defer it until a separate migration and compatibility review.

## Replicas and suspension

**Decision.** The [replica contract](../../yellow-paper.md#replicas-and-scaling) accepts zero through the maximum signed 32-bit integer and defaults an omitted count to one. A positive count starts execution. The [admission experiment](0003-schema-and-admission.md#admission) rejected zero under the earlier schema. Its findings remain historical.

| Consideration | A — positive replicas alone (earlier design) | B — zero as suspension (accepted) |
| --- | --- | --- |
| User experience | A valid workload always requests at least one copy. There is no reversible stop operation. | Users can stop a worker without deleting the Application. |
| Kubernetes behavior | Positive scaling uses the ordinary Deployment path. | A zero count scales down the workload. The Operator must distinguish intentional suspension from a failed rollout and wait for Pods to drain. |
| Configuration and recovery | Resolve inputs for a running target and protect referenced snapshots. | Stop even if a shared source is missing. Defer activation and resolve current sources on resume. A missing dependency can keep the workload stopped. |
| Security | Running workloads retain their normal network and Secret access. | Stopping Pods removes running consumers after termination. Stored Secrets, routes and permissions remain. Resuming can activate changed shared data. |
| Operations | A minimum of one reserves compute when scheduled. | Application Pods release scheduled requests after termination. Retained objects, network infrastructure and certificates still use resources. A route may have no ready backend. |

The earlier design used a separate control to retain the requested count. Native scale makes the next count explicit. The [required validation](../../yellow-paper.md#required-lifecycle-validation) covers interrupted updates, retained snapshots, endpoint drain and safe resumption.

### Earlier alternative: zero as suspension

The following historical proposal explains the drain and recovery rationale adopted in S02. The Yellow Paper specifies the active contract. The Kubernetes `spec.paused` flag pauses rollouts while existing Pods can continue running.

| Event | Proposed behavior under alternative B |
| --- | --- |
| Request zero, including during an interrupted rollout | Set the existing owned Deployment to zero before resolving new dependencies. Let Kubernetes scale down all active ReplicaSets. Keep the Deployment and its last template. Never delete Pods directly. An Application created at zero starts no Pods. Defer creating its Deployment until there is a positive target. |
| Pods are terminating | Report the current generation as unready and stopping. Keep all referenced snapshots. A zero desired count alone does not establish that processes have exited. |
| No owned Pods remain | Report suspended with `Ready=False`. Never treat zero available out of zero desired as a successful rollout. Do not report a rollout deadline failure for an intentionally stopped workload. |
| Service and Ingress | Retain resources required by the routing spec and preserve Service allocations. Once endpoints drain, there are no ready backends. Routes and certificates can remain visible and may still incur costs. Suspension is not network isolation or an access revocation mechanism. |
| Image, inline configuration or shared inputs change | Validate and store spec updates normally. Keep the workload at zero. Defer activation and new snapshot allocation. Shared changes are resolved from current sources on resume. Preserve existing immutable snapshots and any pending intent until safe cleanup is proven. |
| Resume at a positive count | For an existing Deployment, keep the workload at zero until the drain and template checks below pass. Report the new generation as unready while waiting. A missing dependency keeps the workload stopped. |

An Application created at zero with no Deployment could use ordinary initial creation after successful dependency resolution because it has no old ReplicaSets to scale.

**Resume after scaling to zero.** A positive request can arrive while a suspended rollout is still draining. Once the Deployment has been set to zero, use the following sequence even if the Operator restarts. A zero request superseded before any scale-down was applied need not interrupt the running workload.

1. Wait until the Deployment controller has observed the zero-count generation, all owned ReplicaSets have zero desired and observed replicas and no owned Pods remain, including terminating Pods. Check the ownership chain and current state. An old ReplicaSet that is still active could receive replicas during proportional scaling.
2. Resolve the latest image policy and effective environment. Verify dependencies, snapshot ownership and contents. Recheck pending intent against the current inputs. Never activate an obsolete or incomplete snapshot. Apply the desired strategy and template with the count still at zero.
3. Wait for Kubernetes to observe the current Deployment generation and identify the owned ReplicaSet matching the desired template at zero. Confirm the drain still holds. Recheck the Application, inputs and template. If the target changed, repeat resolution at zero. If any check fails, keep zero and report the obstacle.
4. Update only the Deployment count using the verified resource version. On conflict, reread and reassess. Observe the resulting workload before reporting readiness. Once scaling succeeds, ordinary reconciliation handles later changes.

A suspended workload consumes no application-container CPU or memory after its Pods terminate. The Application, Deployment, retained ReplicaSets, configuration objects and any configured networking or certificate resources still consume storage or infrastructure. Secrets remain subject to the same access controls. A restart during suspension must recover the zero target from Kubernetes and must not activate a stale pending revision.

The accepted design must test a start request during drain after a shared input change. Verify the snapshot of every Pod started after resume, including across an Operator restart.

## Execution and accounting

A future commercial component can submit an authorized scale request through Kubernetes. The [execution boundary](../../yellow-paper.md#execution-and-billing-boundary) keeps policy out of reconciliation. Observed drain can follow the request by a termination grace period or longer. Condition timestamps record observations for external consumers.

## Deployment and image choices

The [rollout contract](../../yellow-paper.md#deployment-and-rollout) defaults to rolling. A single surge slot allows progress without planned loss of available capacity. Native [Deployment strategies](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#strategy) preserve resource identity. Rolling updates trade extra capacity for overlap. Recreate trades availability for separation of versions during an upgrade. Neither strategy controls every Pod replacement. Test a strategy change alone separately from a template change.

The accepted [image policy](../../yellow-paper.md#image-pull-policy) follows Kubernetes [image reference semantics](https://kubernetes.io/docs/concepts/containers/images/#image-pull-policy). Recompute it on each template build because creation-time defaulting can leave the old policy in place. A digest takes precedence over a tag. Verify the actual runtime image in workload tests.

## Alternatives considered

| Alternative | Reason not proposed |
| --- | --- |
| Expose native Kubernetes Deployment/Probe/Ingress fields | It widens the public API and couples users to controller implementation details. |
| Accept or prune unknown fields and reject later in reconcile | It reports invalid API input after persistence and can silently lose user data. Test ordinary clients for silent pruning. |
| Put shared Secret data in a ConfigMap or Application status | It increases exposure and violates source sensitivity. |
| Delete a live historical snapshot to satisfy the cap | Existing ReplicaSets and replacement Pods may still depend on it. |
| Add a broad tenant isolation layer | The profile targets trusted namespace administrators; this would make an unsupported security claim and add a new subsystem. |

## Validation and remaining evidence

1. The disposable API server preserved absent versus null, ordered duplicates, nested JSON and the tested large integer across create, get and update.
2. The test webhook rejected invalid opaque inputs and unknown fields in ordinary JSON requests. A production webhook needs TLS, availability, bootstrap and uninstall coverage.
3. The experiment covers environment and ConfigMap-key edge cases, NUL handling and escaped controls. Malformed UTF-8 wire bytes can be replaced before admission.
4. Verify actual image IDs and pull policy on creation and update. Verify pre-storage syntax checks and runtime reporting of missing or wrong-type registry Secrets and host collisions.

## Consequences

The S02 correction requires the live schema and fixtures to adopt the revised defaults and validation rules together. The trust model assumes trusted namespace administrators and provides no hostile-tenant isolation.
