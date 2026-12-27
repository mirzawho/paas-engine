# Phase 1 scope

Phase 1 delivers the Application Operator and the engineering process used to build, validate, install, upgrade, and operate it. The Operator accepts an existing container image through a small, versioned Application API and manages the Kubernetes resources needed to run it. The complete requirements and delivery gates live in the [Phase 1 engineering reference](https://github.com/mirzawho/paas-engine/issues/1).

The implementation is staged: engineering foundation; a minimal installable Operator; deterministic configuration and safe rollouts; public routing and optional HTTPS; recovery, security, and diagnostics; optional monitoring; release-candidate evaluation; and an owner-authorized alpha publication. Each stage has a separate human acceptance checkpoint.

This phase does not build images, operate a Registry service, provide a Core API/MCP server, or add billing, a UI, persistent-volume backups, autoscaling, multi-domain Applications, a tenant networking platform, or automatic rollback. Those future boundaries do not create modules or services in this bootstrap.

The detailed Application API and production choices are still being prepared for review in [P1-008 / issue #16](https://github.com/mirzawho/paas-engine/issues/16). Compatibility experiments and dependency locking are tracked by [P1-009 / issue #17](https://github.com/mirzawho/paas-engine/issues/17). Their proposals are not treated here as accepted API decisions.
