# ADR 0001: Application contract and Phase 1 operating profile

- **Status:** Proposed; owner decision pending at S01 acceptance.
- **Date:** 2026-12-28
- **Related work:** [Issue #1](https://github.com/mirzawho/paas-engine/issues/1), [Issue #16](https://github.com/mirzawho/paas-engine/issues/16), [Issue #17](https://github.com/mirzawho/paas-engine/issues/17).
- **Canonical proposal:** [Application API](../specifications/application-api.md).

## Context

The Application Operator needs one small, persisted contract that future Core/API/MCP clients can use without another deployment engine. The contract must preserve JSON environment semantics, reject invalid requests before storage, avoid secret leakage, and remain implementable as a structural Kubernetes API. Kubernetes is the execution state store. Phase 1 does not add a Builder, Registry service, database, broker, tenant control plane, or raw Deployment-shaped API.

Issue #1 distinguishes accepted product invariants from proposals requiring one S01 owner decision. This ADR keeps that distinction explicit. A row marked accepted records an existing constraint; it is not newly approved by this ADR. Proposed details remain unapproved. Issue #17 supplies the real schema/API-server evidence that may refine feasibility before the owner reviews the batch.

## Proposal table

| Group | Contract or proposed decision | Reason | Complexity rejected | Owner status |
| --- | --- | --- | --- | --- |
| Version and shape | Namespaced `paas.mhmirzaei.ir/v1alpha1` `Application`; one container; required valid image and string CPU/memory quantities; CPU minimum 100m, memory minimum 64Mi, no hidden resource defaults. | A stable, simple contract is suitable for direct users and future Core clients. | Multiple containers, a generic Pod template, root module, and a second deployment API. | Accepted baseline |
| Replicas, registry, strategy | Propose positive `int32` replicas default 1; optional same-namespace `registrySecret` for an existing Docker config Secret; `rolling` or `replace`, default `rolling`; proposed rolling settings are surge 1, unavailable 0, progress deadline 600 seconds, history 3, and termination grace 30 seconds. | Covers always-running web and worker workloads with bounded choices. | Scale-to-zero, autoscaling, arbitrary pull-secret arrays, and raw Deployment strategy fields. | Pending proposal |
| Port and probe shape | Optional integer port 1..65535. Startup/readiness expose only absolute HTTP `path` and use that port. A nonempty domain requires the port. The proposal rejects a probe if no port is set. | Keeps the public API compact and prevents a second port surface. | Full Kubernetes Probe objects and a probe-specific port. | Port and simple probe shapes accepted; requires-port rejection pending |
| Probe and pull defaults | Propose timeout/period 2s/5s, startup failures 60, readiness failures 3/success 1, stability 10s, and no automatic liveness. Fixed image references propose `IfNotPresent`; mutable/latest behavior needs an explicit owner decision and digest evidence. | Makes rollout and health behavior testable without hiding tag mutability. | Unexamined `latest` claims and user-controlled pull policy. | Pending proposal |
| Domain shape and HTTPS lifecycle | One optional domain requires a port and maps `/` with `Prefix`; ingress class is install configuration. HTTP-only startup without cert-manager is required. Propose administrative allocation, non-mutating foreign-host collision handling, TLS opt-in via configured ClusterIssuer, redirect off, and retention of issued TLS Secrets by default. | Separates accepted routing shape and HTTP-only operation from transport-security and lifecycle choices. | Multi-domain, user-selected Ingress classes, automatic TLS, silent fallback, and unsafe foreign Ingress repair. | Shape and HTTP-only requirement accepted; lifecycle details pending |
| Environment contract | Preserve absent/null/empty and exact JSON numbers. Resolve duplicates in ordered ordinary and Secret groups; Secret wins; only the final winner's strict boolean `overwrite` can replace a shared baseline. `envFrom` is supported and ordered; same-namespace ConfigMap/Secret sources preserve sensitivity and last-source-wins behavior. | Existing user-facing values must stay deterministic across API storage and reconciliation. | Float64 conversion, unordered map merging, shared-source mutation, and copying Secret values into ConfigMaps. | Semantics accepted; task #17 proof and edge details pending |
| Configuration revisions | Immutable effective snapshots include shared sources. Sensitive values live only in Secrets. Application status holds an opaque pending intent through one status writer; no Secret checksums are exposed. Proposed cap 20; garbage collect only safely unreferenced revisions first; otherwise defer with `RevisionLimitExceeded`. | A failed new rollout must not change the configuration used by healthy old Pods. | Mutable shared snapshots, secret-derived public hashes, truncation, automatic cap increases, and deleting live history. | Pending |
| Trust and public workload fields | Accepted: workloads do not receive an automatically mounted Kubernetes API token, and the public API exposes no arbitrary privileged or host access. Proposed: trusted namespace administrators can create Applications and thereby start workloads or consume same-namespace Secrets; there is no hostile-tenant isolation claim. | Makes the fixed workload exposure limits and proposed authority profile explicit. | A generic tenant authorization service and powerful public workload fields. | Security constraints accepted; trust profile pending |
| Operator uninstall | Normal uninstall preserves CRDs, Applications, workloads, shared data, and the installation namespace; destructive purge is a separate explicit operation. | Prevents an installation lifecycle operation from becoming an implicit workload/data deletion. | Purge coupled to ordinary uninstall. | Accepted baseline |
| Status and failures | `Ready=True` requires the current Application generation, coherent required resources, and rollout completion after the stability interval. A failed target remains not ready while healthy prior workloads/configuration are preserved. No automatic rollback or spec rewrite. | Conditions must be truthful across delayed events and failures. | Stale generation success, stopped-generation latch, and implicit rollback. | Accepted behavior; status details proposed |

## Alternatives considered

| Alternative | Reason not proposed |
| --- | --- |
| Expose native Kubernetes Deployment/Probe/Ingress fields | It widens the public API and couples users to controller implementation details. |
| Accept or prune unknown fields and reject later in reconcile | It reports invalid API input after persistence and can silently lose user data. Task #17 must prove the admission path. |
| Put shared Secret data in a ConfigMap or Application status | It increases exposure and violates source sensitivity. |
| Delete a live historical snapshot to satisfy the cap | Existing ReplicaSets and replacement Pods may still depend on it. |
| Add a broad tenant isolation layer | The current alpha explicitly targets trusted namespace administrators; this would make an unsupported security claim and add a new subsystem. |

## Open evidence and decisions

1. Task #17 must prove absent versus null, arbitrary JSON, duplicate preservation, and exact large-number round trips using create/get/update on the selected API-server target. A failed invariant creates a bounded decision blocker; the API is not silently weakened.
2. Task #17 must identify the smallest structural schema/CEL/admission path that rejects invalid opaque fields before storage, including fields that ordinary clients submit without strict field validation. If a webhook is required, its TLS, availability, bootstrap, and uninstall work is part of the design.
3. Task #17 must prove environment and ConfigMap-key edge cases, UTF-8/NUL handling, and safe serialization of structured control characters.
4. The owner must ratify or change the complete proposal table in the S01 packet. Mutable/latest image-pull behavior, registry Secret checks, host collisions, and exact API versus runtime errors must remain explicit in that decision.

## Consequences if accepted

Implementation issues use the single canonical table and examples. A change to an accepted invariant updates the table and dependent fixtures in one reviewed decision. Later tasks must not choose local defaults or claim hostile-tenant isolation. Until the owner records the batch decision, this ADR and the Application API remain proposals.
