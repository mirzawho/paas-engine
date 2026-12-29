# ADR 0001: Application contract and operating profile

- **Status:** Accepted for the Operator Alpha. The Yellow Paper defines the contract and distinguishes it from experimental evidence.
- **Date:** 2026-12-28
- **Canonical specification:** [Application API](../../yellow-paper.md).

## Context

The Application Operator needs a small persisted contract for authorized configuration and protected control. Core owns Projects and their namespaces. Kubernetes enforces the installed policies. The contract must preserve JSON environment semantics, reject invalid requests before storage, avoid secret leakage, and remain implementable as a structural Kubernetes API. Kubernetes is the execution state store. The Operator does not add a Builder, Registry service, database, broker, tenant control plane, or raw Deployment-shaped API.

The [Yellow Paper](../../yellow-paper.md#field-table-and-decision-state) defines the fields, values and decision states. This record explains the trade-offs. The [schema and admission experiment](0003-schema-and-admission.md) records the tested representation and limitations.

## Decision table

| Area | Rationale and alternatives | Decision state |
| --- | --- | --- |
| [Application shape](../../yellow-paper.md#field-table-and-decision-state) | A single container and independent per-replica requests and limits keep the contract small for users and clients. A generic Pod template would expose an additional workload API. | Accepted |
| [Deployment and probes](../../yellow-paper.md#deployment-and-rollout) | A small set of rollout choices covers ordinary web and worker workloads. Simple HTTP paths avoid a second port surface. Image tags can change, so a real pull must establish which bytes ran. | Separate management intent, replica bounds and default, strategies, rollout settings, pull policy, port and probe shapes accepted. Registry references and the probe port requirement accepted. Registry validation, probe timing and the separate availability interval are accepted. |
| [Environment](../../yellow-paper.md#environment-values-and-precedence) | Preserving presence, number precision and ordering avoids data loss in generic maps and floating-point decoding. Keeping the winner's sensitivity protects shared Secret data. | Ordinary inline values, ordered input and external Secrets required. Shared resolution and winner-only overwrite are accepted. |
| [Configuration revisions](0002-configuration-revisions.md) | A replacement Pod must receive the configuration selected by its ReplicaSet even after a failed rollout. | Accepted immutable split snapshots and default retention cap of 20. |
| [Routing and trust](../../yellow-paper.md#routing-tls-and-trust) | Separating HTTP routing from certificate management avoids a mandatory external dependency. Same-namespace references still confer significant authority. | Routing shape, HTTP-only operation and workload restrictions accepted. The trust profile, conflict handling, opt-in TLS, redirects off and explicit issued-Secret cleanup are accepted. |
| [Status and failures](../../yellow-paper.md#status-ownership-and-failure-behavior) | A healthy previous target cannot prove the new one is ready. Automatic rollback would change the requested state without the author's consent. | Accepted generation-bound status and lifecycle conditions. Diagnostic reason names remain proposals. |
| [Uninstall](../../yellow-paper.md#security-and-operational-invariants) | Removing a controller must preserve the user's workloads and data. Purge is a distinct operation. | Accepted baseline |

## Lifecycle control

**Accepted boundary.** The [Application lifecycle](../../yellow-paper.md#application-lifecycle) separates configuration from administrative control. Keep the requested positive count while stopped. An authorized operation changes the durable intent. Reconciliation alone manages execution.

**Rejected public state.** An earlier design put `spec.state` on the Application. It preserved the requested count and supported a safe drain, but a user who could apply a manifest could reverse an administrative stop. Reapplying a saved running manifest or relying on a default could restart a workload during an unrelated edit. A user-controlled flag or annotation has the same problem. Status is an observation channel. Using it for commands would confuse intent with evidence and couple management writes to controller updates.

**Trusted provisioning.** A trusted provisioner creates the Application and then an explicitly initialized control for its actual UID. Two writes can be interrupted. Missing control always blocks activation and growth. A trusted recovery decision is required. This avoids an enrollment marker, a claim protocol and extra permission to mutate Application metadata. The Operator observes intent and removes proven orphans with preconditions. No cross-namespace ownership is used.

Restrict management to named records and verify the binding on every request. A permission to patch an object is broader than permission to change just its intent. Admission must reject all other mutations by a management identity. The [administrative procedure](../../../guides/en/administration.md) uses conditional JSON Patch and the [validation matrix](../../yellow-paper.md#required-lifecycle-validation) requires separate API and workload evidence.

## Resource and environment compatibility

Separate requests and limits allow scheduling capacity and execution bounds to differ. The four required quantities make reservations explicit across clusters. Apply the previous floors to requests only. Keeping one pair and deriving the other would hide a capacity decision. The [migration rules](../../yellow-paper.md#compatibility-and-migration) reject legacy shapes.

The removed inline classifier gave a misleading impression of confidentiality even though the value was already in the Application. Rejecting that field avoids an unintended downgrade to ordinary configuration. Keep winner-only overwrite. A future switch to unconditional inline precedence would change results for existing shared keys, including Secret-derived keys. Defer it until a separate migration and compatibility review.

## Replicas and suspension

**Decision.** The [replica contract](../../yellow-paper.md#replicas-and-scaling) requires a positive count and defaults to one. The [admission experiment](0003-schema-and-admission.md#admission) rejected zero. Only the API behavior was tested. Using zero as the public stop signal remains rejected.

| Consideration | A — positive replicas alone (earlier design) | B — zero as suspension (rejected) |
| --- | --- | --- |
| User experience | A valid workload always requests at least one copy. There is no reversible stop operation. | Users can stop a worker or pause spending on application compute without deleting the Application. |
| Kubernetes behavior | Positive scaling uses the ordinary Deployment path. | A zero count scales down the workload. The Operator must distinguish intentional suspension from a failed rollout and wait for Pods to drain. |
| Configuration and recovery | Resolve inputs for a running target and protect referenced snapshots. | Stop even if a shared source is missing. Defer activation and resolve current sources on resume. A missing dependency can keep the workload stopped. |
| Security | Running workloads retain their normal network and Secret access. | Stopping Pods removes running consumers after termination. Stored Secrets, routes and permissions remain. Resuming can activate changed shared data. |
| Operations | A minimum of one reserves compute when scheduled. | No application compute after termination. Retained objects, network infrastructure and certificates can still cost money. A route may have no ready backend. |

Positive replicas alone avoided a second recovery path but offered no reversible stop. Protected lifecycle control retains the benefit of suspension without losing the requested count. The [required validation](../../yellow-paper.md#required-lifecycle-validation) covers interrupted updates, retained snapshots, endpoint drain and safe resumption.

### Earlier alternative: zero as suspension

This historical alternative used zero as the requested count. The accepted management boundary reuses the drain and recovery rationale below. The Yellow Paper specifies the active contract. The Kubernetes `spec.paused` flag pauses rollouts while existing Pods can continue running.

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

A future commercial component can use the same authorized stop request as an administrator. This keeps policy out of reconciliation. A request can precede actual resource release by a termination grace period or a longer delay. The [billing boundary](../../yellow-paper.md#execution-and-billing-boundary) therefore uses observed completion. Condition timestamps provide evidence for accounting without establishing financial records.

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

The API table and fixtures share the same defaults and validation rules. The trust model assumes trusted namespace administrators and provides no hostile-tenant isolation.
