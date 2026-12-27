# Phase 1 scope

Phase 1 delivers the Application Operator and the engineering process used to build, validate, install, upgrade, and operate it. The Operator accepts an existing container image through a small, versioned Application API and manages the Kubernetes resources needed to run it. The complete requirements and delivery gates live in the [Phase 1 engineering reference](https://github.com/mirzawho/paas-engine/issues/1).

The implementation is staged: engineering foundation; a minimal installable Operator; deterministic configuration and safe rollouts; public routing and optional HTTPS; recovery, security, and diagnostics; optional monitoring; release-candidate evaluation; and an owner-authorized alpha publication. Each stage has a separate human acceptance checkpoint.

This phase does not build images, operate a Registry service, provide a Core API/MCP server, or add billing, a UI, persistent-volume backups, autoscaling, multi-domain Applications, a tenant networking platform, or automatic rollback. Those future boundaries do not create modules or services in this bootstrap.

## Proposed Application profile

The current candidate is one namespaced `paas.mhmirzaei.ir/v1alpha1` Application with one container, a required image, required string CPU/memory quantities, and a small set of optional replica, port, domain, probe, environment, and private-image fields. It is designed for trusted namespace administrators. It does not claim hostile-tenant isolation, create namespaces, or expose raw Kubernetes workload objects.

The complete field rules, JSON environment semantics, proposed defaults, generation behavior, retention limits, security boundary, and examples are in the [Application API proposal](application-api.md). The batch decisions and consequences are in [ADR 0001](../adr/0001-application-contract.md) and [ADR 0002](../adr/0002-configuration-revisions.md). **These are proposals, not owner-approved API decisions.** A merged proposal-preparation task does not approve the contract.

Task [P1-009 / issue #17](https://github.com/mirzawho/paas-engine/issues/17) must prove the candidate toolchain, CRD representation, and API-server persistence/admission behavior. In particular, absent versus explicit `null`, exact large JSON numbers, ordered duplicates, unknown-field rejection, and effective environment-key cases must be tested before the owner reviews the S01 batch. If a candidate cannot preserve an accepted invariant, record a bounded technical decision blocker rather than silently changing the contract.

The proposal intentionally keeps HTTP-only operation independent of cert-manager. TLS is opt-in through installation configuration. The phase does not add a Builder, Registry service, Core/API/MCP, UI, billing, PVC/backup system, HPA, multi-domain Applications, tenant networking platform, raw Kubernetes public knobs, or automatic rollback. Uninstall preserves CRDs, Applications, workloads, shared data, and the installation namespace; destructive purge is a separate explicit operation.
