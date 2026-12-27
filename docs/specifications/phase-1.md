# Phase 1 scope

Phase 1 delivers the Application Operator and the engineering process used to build, validate, install, upgrade, and operate it. The Operator accepts an existing container image through a small, versioned Application API and manages the Kubernetes resources needed to run it. The complete requirements and delivery gates live in the [Phase 1 engineering reference](https://github.com/mirzawho/paas-engine/issues/1).

The implementation is staged: engineering foundation; a minimal installable Operator; deterministic configuration and safe rollouts; public routing and optional HTTPS; recovery, security, and diagnostics; optional monitoring; release-candidate evaluation; and an owner-authorized alpha publication. Each stage has a separate human acceptance checkpoint.

This phase does not build images, operate a Registry service, provide a Core API/MCP server, or add billing, a UI, persistent-volume backups, autoscaling, multi-domain Applications, a tenant networking platform, or automatic rollback. Those future boundaries do not create modules or services in this bootstrap.

## Proposed Application profile

The accepted baseline is one namespaced `paas.mhmirzaei.ir/v1alpha1` Application with one container, a required image, required string CPU/memory quantities, and a small set of optional fields. The current proposal targets trusted namespace administrators and makes no hostile-tenant isolation claim; this trust profile remains pending owner review. The Operator does not create namespaces or expose raw Kubernetes workload objects.

The [Application API document](application-api.md) consolidates the accepted baseline, proposed defaults, generation behavior, retention, security boundaries, and examples. [ADR 0001](../adr/0001-application-contract.md) and [ADR 0002](../adr/0002-configuration-revisions.md) record proposal choices and consequences. Each document labels accepted invariants separately from proposals. Proposed details remain unapproved; merging proposal-preparation work does not approve the contract.

Task [P1-009 / issue #17](https://github.com/mirzawho/paas-engine/issues/17) must prove the candidate toolchain, CRD representation, and API-server persistence/admission behavior. In particular, absent versus explicit `null`, exact large JSON numbers, ordered duplicates, unknown-field rejection, and effective environment-key cases must be tested before the owner reviews the S01 batch. If a candidate cannot preserve an accepted invariant, record a bounded technical decision blocker rather than silently changing the contract.

The accepted baseline requires HTTP-only startup to work without cert-manager. TLS is an optional proposal controlled through installation configuration and an explicitly configured issuer. The phase does not add a Builder, Registry service, Core/API/MCP, UI, billing, PVC/backup system, HPA, multi-domain Applications, tenant networking platform, raw Kubernetes public knobs, or automatic rollback. Normal uninstall preserves CRDs, Applications, workloads, shared data, and the installation namespace; destructive purge is a separate explicit operation.
