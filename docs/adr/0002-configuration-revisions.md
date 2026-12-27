# ADR 0002: Immutable effective configuration revisions

- **Status:** Proposed; owner decision pending at S01 acceptance.
- **Date:** 2026-12-28
- **Related work:** [Issue #1](https://github.com/mirzawho/paas-engine/issues/1), [Issue #16](https://github.com/mirzawho/paas-engine/issues/16), [Issue #17](https://github.com/mirzawho/paas-engine/issues/17).
- **Canonical proposal:** [Application API](../specifications/application-api.md#configuration-revision-proposal).

## Context

Environment input can combine inline values with mutable same-namespace ConfigMaps and Secrets. A Deployment rollout may overlap old and new Pods, and a failed target must not make an old image read new configuration. Kubernetes is the durable state store; the controller must recover its pending work from the Application and owned resources after restart.

Content-derived public identifiers are unsafe for Secret data. Mutable shared resources are also unsuitable as the configuration of an already-created ReplicaSet. The proposal therefore gives each effective configuration an opaque revision and creates immutable owned resources before asking a Deployment to use them.

## Proposal

1. Resolve the effective environment from the selected ordered `envFrom` sources and inline values according to the precedence in `application-api.md`. Keep each value's source class and sensitivity.
2. Store ordinary values only in an immutable ConfigMap and sensitive values only in an immutable Secret. A revision may refer to both resources. Never copy a Secret-selected value to a ConfigMap.
3. Give the pair a generated opaque revision identity. Do not derive its public name, labels, annotations, status, logs, metrics, or events from a Secret value or checksum. Application identity and revision identity are metadata only; they contain no environment contents.
4. Persist the desired opaque intent at `Application.status.pendingConfigurationRevision` through the one status writer before activation. Do not patch the whole Application spec or metadata to coordinate a rollout.
5. Create or verify immutable snapshot objects with the Application UID ownership and revision identity. Point the desired Deployment template at those immutable object names. A replacement Pod must resolve exactly the snapshot selected by its ReplicaSet.
6. When the target generation has a coherent Deployment template and the rollout succeeds, clear the pending intent through the same status writer. Status Conditions remain tied to the Application generation and must not report the old workload as ready for a failed new generation.
7. If a desired snapshot exactly matches a retained valid revision, reuse it. Compare only through bounded in-memory reads needed by reconciliation; do not emit values or derived checksums in diagnostics.

The status field is an opaque intent, not a content digest or an environment projection. The controller does not need a database or message broker. It reconstructs work by reading the Application status and owned Kubernetes resources.

## Retention and safe recovery

The proposed default cap is 20 retained effective configuration revisions per Application. It is an Operator storage/recovery control, not an end-user quota. It applies to snapshots and does not claim a hard bound on Deployment ReplicaSets.

Before allocation, the controller may garbage-collect only a revision that is proven unreferenced by the current Deployment template, retained owned ReplicaSets, live Pods, and pending intent. If ownership or reference state is uncertain, preserve the snapshot. If all revisions at the cap are still needed, report `RevisionLimitExceeded`, preserve the existing workload and all referenced history, and defer allocation. Never delete a healthy live revision to make room.

Kubernetes object-size limits are respected. If the effective configuration cannot be represented within the platform's object limits, report `ConfigurationTooLarge`; do not truncate values or introduce an arbitrary business quota.

If an owned historical snapshot is missing, reconstruct it only when its original data can be proved from retained authoritative state. Otherwise report `SnapshotMissing`; never write current values under the missing revision's old identity. A failed new rollout retains the previous healthy Deployment and its referenced snapshot.

For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within a measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller must not raise the cap automatically.

## Alternatives considered

| Alternative | Reason not proposed |
| --- | --- |
| Point Pods directly at shared mutable ConfigMaps/Secrets | Existing and replacement Pods could observe different values without a controlled rollout. |
| Put all values in ConfigMaps | Sensitive values would be exposed through a less protected resource. |
| Store secret checksums in Application status or annotations | A derived value can reveal change information and becomes public coordination state. |
| Reuse an old revision identity for new current data | It breaks the guarantee that one revision identifies one immutable configuration. |
| Delete history at the cap or auto-raise the cap | This can disrupt live ReplicaSets and hide storage pressure from the administrator. |
| Add a database, broker, or custom transaction service | Kubernetes resources and one pending status intent are sufficient for this stage. |

## Open evidence and owner decision

- Task #17 must prove the API representation needed to preserve null/absent and exact JSON values before any snapshot implementation begins.
- S02/S03 implementation tests must prove a failed target leaves the prior healthy workload on its original immutable snapshot, and that GC only deletes demonstrably unreferenced revisions.
- The owner must ratify the cap and recovery procedure in the S01 batch. Any change must retain safe recovery, source sensitivity, and current/old workload consistency.
