# ADR 0002: Immutable effective configuration revisions

- **Status:** Proposed.
- **Date:** 2026-12-28
- **Canonical proposal:** [Application API](../../yellow-paper.md#configuration-revision-proposal).

## Context

Environment input can combine inline values with mutable same-namespace ConfigMaps and Secrets. A Deployment rollout may overlap old and new Pods, and a failed target must not make an old image read new configuration. Kubernetes is the durable state store; the controller must recover its pending work from the Application and owned resources after restart.

Content-derived public identifiers are unsafe for Secret data. Mutable shared resources are also unsuitable as the configuration of an already-created ReplicaSet. The proposal therefore gives each effective configuration an opaque revision and creates immutable owned resources before asking a Deployment to use them.

## Proposal

The [snapshot lifecycle](../../yellow-paper.md#snapshot-lifecycle) separates preparation from activation. Resolving the [effective environment](../../yellow-paper.md#environment-values-and-precedence) first allows a retained revision to be reused. Splitting ordinary and sensitive values keeps the contents within the appropriate Kubernetes resource type.

A single status writer records the pending identity before the Deployment references it. A restart can recover by reading that identity and the owned objects. An opaque name avoids publishing a fingerprint of sensitive values. A whole-object patch or a separate transaction service would add authority or state without solving the problem of a missing historical snapshot.

## Retention and safe recovery

The [retention proposal](../../yellow-paper.md#retention-and-recovery) bounds storage while preserving the configuration needed by replacement Pods. A retained ReplicaSet may still need a snapshot even when it currently has no Pods. Uncertain references favor retention. The administrator can intervene when the cap prevents a safe rollout.

## Alternatives considered

| Alternative | Reason not proposed |
| --- | --- |
| Point Pods directly at shared mutable ConfigMaps/Secrets | Existing and replacement Pods could observe different values without a controlled rollout. |
| Put all values in ConfigMaps | Sensitive values would be exposed through a less protected resource. |
| Store secret checksums in Application status or annotations | A derived value can reveal change information and becomes public coordination state. |
| Reuse an old revision identity for new current data | It breaks the guarantee that one revision identifies one immutable configuration. |
| Delete history at the cap or auto-raise the cap | This can disrupt live ReplicaSets and hide storage pressure from the administrator. |
| Add a database, broker, or custom transaction service | Kubernetes resources and one pending status intent are sufficient for this design. |

## Lifecycle interaction

The [stop and start contract](../../yellow-paper.md#starting-and-recovery) takes priority over configuration resolution. Check the current control revision before activating any prepared snapshot. A newer stop invalidates an in-flight start. An unavailable source must never prevent stopping. Preserve all referenced revisions, including zero-count ReplicaSets. Defer activation during a stop. At start, recheck current inputs and verify the target template at zero before restoring the requested count. The snapshot mechanism and retention cap remain proposals.

## Simplification assessment

Retain the proposed immutable split snapshots. Direct mutable references would let a replacement Pod for an old ReplicaSet consume new values. A single ConfigMap would expose Secret-derived data. A single Secret would broaden the sensitive surface and mix ordinary data with credentials. Empty partitions may be omitted if the same revision identity, verification and recovery rules hold. Keep the opaque pending intent and proposed cap until tests prove that a simpler approach preserves old and new Pods through failed rollouts, replacement and interruption.

## Open evidence and design decision

- Use the tested API representation for input presence and exact numbers. Verify snapshot serialization separately.
- Rollout tests must verify that healthy previous Pods retained during a failed rolling update use their original immutable snapshot. A failed replacement can leave no old Pods. For both strategies, verify that garbage collection deletes only demonstrably unreferenced revisions.
- The cap and recovery procedure need validation under repeated rollout failures. Any change must retain safe recovery, source sensitivity, and current/old workload consistency.
