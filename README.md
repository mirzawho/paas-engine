# PaaS Engine

PaaS Engine is an open-source Kubernetes execution foundation for running application containers. Its long-term design separates image building, image distribution, an execution-facing Core API/MCP, specialized operators, and upstream business policy.

## Current status

This repository is at the engineering bootstrap stage. The Application Operator is not implemented, and there is no install command, runnable image, or production-ready release yet.

## Phase 1

Phase 1 delivers one Application Operator. A user provides an existing container image and a small Application manifest; the Operator will maintain the corresponding Kubernetes resources, apply valid updates, report readiness for the current generation, recover after interruptions, and support a reproducible installation and upgrade path.

Phase 1 does not include an image Builder, a Registry service, a Core server, a UI, billing, persistent volumes or backups, autoscaling, multi-domain Applications, a tenant networking platform, or automatic rollback. These boundaries are summarized in the [Phase 1 specification](docs/specifications/phase-1.md) and the [engineering reference](https://github.com/mirzawho/paas-engine/issues/1).

## Development

The Operator will be the first component and lives in `modules/operator`, with module path `github.com/mirzawho/paas-engine/modules/operator`. The [architecture document](docs/architecture.md) describes the intended package ownership and how later components remain separate.

Run `make help` to see the commands available in this bootstrap. Build and test commands will be added when executable Operator code and the corresponding suites exist.
