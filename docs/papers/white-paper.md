# White Paper — PaaS Engine

**Status:** Design proposal. The repository contains experimental API-server tests but no runnable Operator. The [Yellow Paper](yellow-paper.md) distinguishes required behavior from proposed defaults and records the technical contract.

## Motivation and purpose

Running an existing container image on Kubernetes involves several resources and their lifecycles. PaaS Engine aims to offer a smaller, declarative application interface while keeping Kubernetes as the execution and state-management platform. It is intended to simplify application deployment without replacing Kubernetes, exposing arbitrary workload configuration, or introducing another state store.

## Design principles

The Application API should remain small and predictable. The Operator should use native Kubernetes ownership and reconciliation mechanisms, preserve healthy workloads during failures, and provide honest readiness and bounded diagnostics. Its security guarantees must match its documented trust model.

## Execution model

Kubernetes stores desired state and observed status. The Operator watches namespaced Applications across existing and future namespaces. It uses the Application UID to distinguish replacements and keeps same-name applications in different namespaces independent. Users supply an existing image. Any external client can submit the same Application and observe its status.

One Deployment runs one application container per Pod. A port adds a Service. A domain adds an Ingress with a single host and a prefix route for `/`. The installation supplies the Ingress class. HTTP-only operation requires no cert-manager installation. Optional TLS uses an explicitly configured ClusterIssuer.

The Operator verifies ownership before writing, preserves unrelated fields and uses Kubernetes garbage collection where possible. Failed updates must preserve the previous healthy workload and its configuration. [Immutable configuration revisions](appendices/adr/0002-configuration-revisions.md) describe recovery after a restart. Readiness applies to the current Application generation.

The design excludes image building, a registry service, a separate deployment API, billing, a UI, persistent volumes and backups, autoscaling, multi-domain routing, tenant networking and automatic rollback. It needs no separate database or message broker.

## Security and operation

The proposed trust model assumes trusted namespace administrators. Creating an Application can launch code and consume same-namespace Secrets. Namespace scope alone cannot provide hostile-tenant isolation. Workloads must disable automatic ServiceAccount token mounting and cannot request privileged or host access through this API.

The Operator should run as a non-root identity with least-privilege RBAC. Diagnostic output must exclude environment values, Secret contents, credentials and raw objects. Metrics require authenticated access and bounded labels. Monitoring is optional. Ordinary uninstall preserves the CRD, Applications, workloads, shared data and installation namespace. Purge requires a separate explicit operation.

## Further reading

The [Yellow Paper](yellow-paper.md) contains the detailed API contract, validation rules, environment precedence, failure semantics and technical evidence. See the [user guide](../guides/en/README.md) for product availability and practical usage information.
