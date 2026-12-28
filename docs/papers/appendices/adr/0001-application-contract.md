# ADR 0001: Application contract and operating profile

- **Status:** Proposed.
- **Date:** 2026-12-28
- **Canonical proposal:** [Application API](../../yellow-paper.md).

## Context

The Application Operator needs one small, persisted contract that future Core/API/MCP clients can use without another deployment engine. The contract must preserve JSON environment semantics, reject invalid requests before storage, avoid secret leakage, and remain implementable as a structural Kubernetes API. Kubernetes is the execution state store. The Operator does not add a Builder, Registry service, database, broker, tenant control plane, or raw Deployment-shaped API.

The [Yellow Paper](../../yellow-paper.md#field-table-and-decision-state) defines the fields, values and decision states. This record explains the trade-offs. The [schema and admission experiment](0003-schema-and-admission.md) records the tested representation and limitations.

## Proposal table

| Area | Rationale and alternatives | Decision state |
| --- | --- | --- |
| [Application shape](../../yellow-paper.md#field-table-and-decision-state) | A single container and explicit per-replica resources keep the contract small for users and clients. A generic Pod template would expose an additional workload API. | Baseline accepted |
| [Deployment and probes](../../yellow-paper.md#deployment-and-rollout) | A small set of rollout choices covers ordinary web and worker workloads. Simple HTTP paths avoid a second port surface. Image tags can change, so a real pull must establish which bytes ran. | Port and probe shapes accepted. Replica, registry, strategy, timing, requires-port and pull choices pending. |
| [Environment](../../yellow-paper.md#environment-values-and-precedence) | Preserving presence, number precision and ordering avoids data loss in generic maps and floating-point decoding. Keeping the winner's sensitivity protects shared Secret data. | Inline semantics and ordered input required. Shared resolution policy pending. |
| [Configuration revisions](0002-configuration-revisions.md) | A replacement Pod must receive the configuration selected by its ReplicaSet even after a failed rollout. | Snapshot mechanism and retention pending |
| [Routing and trust](../../yellow-paper.md#routing-tls-and-trust-proposal) | Separating HTTP routing from certificate management avoids a mandatory external dependency. Same-namespace references still confer significant authority. | Routing shape, HTTP-only operation and workload restrictions accepted. Trust, collision and TLS lifecycle pending. |
| [Status and failures](../../yellow-paper.md#status-ownership-and-failure-behavior) | A healthy previous target cannot prove the new one is ready. Automatic rollback would change the requested state without the author's consent. | Behavior accepted. Status details pending. |
| [Uninstall](../../yellow-paper.md#security-and-operational-invariants) | Removing a controller must preserve the user's workloads and data. Purge is a distinct operation. | Accepted baseline |

## Alternatives considered

| Alternative | Reason not proposed |
| --- | --- |
| Expose native Kubernetes Deployment/Probe/Ingress fields | It widens the public API and couples users to controller implementation details. |
| Accept or prune unknown fields and reject later in reconcile | It reports invalid API input after persistence and can silently lose user data. Test ordinary clients for silent pruning. |
| Put shared Secret data in a ConfigMap or Application status | It increases exposure and violates source sensitivity. |
| Delete a live historical snapshot to satisfy the cap | Existing ReplicaSets and replacement Pods may still depend on it. |
| Add a broad tenant isolation layer | The proposed profile targets trusted namespace administrators; this would make an unsupported security claim and add a new subsystem. |

## Validation and open decisions

1. The disposable API server preserved absent versus null, ordered duplicates, nested JSON and the tested large integer across create, get and update.
2. The test webhook rejected invalid opaque inputs and unknown fields in ordinary JSON requests. A production webhook needs TLS, availability, bootstrap and uninstall coverage.
3. The experiment covers environment and ConfigMap-key edge cases, NUL handling and escaped controls. Malformed UTF-8 wire bytes can be replaced before admission.
4. Mutable/latest image-pull behavior, registry Secret checks, host collisions, and exact API versus runtime errors must remain explicit in the final contract.

## Consequences if accepted

The API table and fixtures should share the same defaults and validation rules. The proposed trust model assumes namespace administrators and provides no hostile-tenant isolation.
