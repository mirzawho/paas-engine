# PaaS Engine

PaaS Engine is a Kubernetes Application Operator under development. It aims to make running an existing container image on Kubernetes simpler, with a small Application API for resources, configuration and optional networking.

**Current status.** This repository contains the baseline Go APIs and generated CRDs, design documents, contract fixtures and integration tests. The manager serves admission and reconciles a single-replica Deployment when a protected control requests running. CI builds test images. A supported installation and release are still in development.

The planned Alpha separates Kubernetes execution from project provisioning, commercial decisions and protected lifecycle requests. The [administrative guide](docs/guides/en/administration.md) describes the administrative procedure for the planned Operator.

## Documentation

- [User guide (English)](docs/guides/en/README.md) — getting started and product availability.
- [White Paper](docs/papers/white-paper.md) — purpose, architecture and design boundaries.
- [Yellow Paper](docs/papers/yellow-paper.md) — precise Application API and technical behavior.
- [Documentation index](docs/README.md) — browse the guides and technical papers.

For source validation and contributions, see [Contributing](CONTRIBUTING.md). The Operator module lives in `modules/operator`.

Licensed under the [Apache License 2.0](LICENSE).
