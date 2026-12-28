# Application Operator architecture

This document describes the intended design. The [Application API](specifications/application-api.md) distinguishes required behavior from proposed defaults. The repository includes a disposable schema and API-server tests in the Operator module.

## Execution model

Kubernetes stores desired state and observed status. The Operator watches namespaced Applications across existing and future namespaces. It uses the Application UID to distinguish replacements and keeps same-name applications in different namespaces independent. Users supply an existing image. Any external client can submit the same Application and observe its status.

One Deployment runs one application container per Pod. A port adds a Service. A domain adds an Ingress with a single host and a prefix route for `/`. The installation supplies the Ingress class. HTTP-only operation requires no cert-manager installation. Optional TLS uses an explicitly configured ClusterIssuer.

The Operator verifies ownership before writing, preserves unrelated fields and uses Kubernetes garbage collection where possible. Failed updates must preserve the previous healthy workload and its configuration. [Immutable configuration revisions](adr/0002-configuration-revisions.md) describe recovery after a restart. Readiness applies to the current Application generation.

The design excludes image building, a registry service, a separate deployment API, billing, a UI, persistent volumes and backups, autoscaling, multi-domain routing, tenant networking and automatic rollback. It needs no separate database or message broker.

## Security and operation

The proposed trust model assumes trusted namespace administrators. Creating an Application can launch code and consume same-namespace Secrets. Namespace scope alone cannot provide hostile-tenant isolation. Workloads must disable automatic ServiceAccount token mounting and cannot request privileged or host access through this API.

The Operator should run as a non-root identity with least-privilege RBAC. Diagnostic output must exclude environment values, Secret contents, credentials and raw objects. Metrics require authenticated access and bounded labels. Monitoring is optional. Ordinary uninstall preserves the CRD, Applications, workloads, shared data and installation namespace. Purge requires a separate explicit operation.

## Module layout

`modules/operator` is the only Go module. Its `tests/testdata/contracts` directory contains synthetic inputs and expected results. The [schema experiment](adr/0003-schema-and-admission.md) uses a temporary API server and etcd instance. The intended package responsibilities are

- `api/v1alpha1` for persisted types and scheme registration.
- `cmd/manager` for configuration, controller setup, health checks and startup.
- `internal/controller` for ownership, Kubernetes operations, desired resources and status.
- `internal/env` for deterministic normalization without Kubernetes I/O.
- `internal/config` and `internal/validation` for options and input validation.
- `config` for generated CRDs, RBAC, installation manifests and examples.

Keep unit tests with the code. Use `tests/integration` for API-server behavior and `tests/e2e` for behavior requiring a cluster, including Pods, traffic, certificates and garbage collection.
