# PaaS Engine

PaaS Engine is a Kubernetes Application Operator under development. Its proposed API describes how to run an existing container image with resource limits, optional networking and application configuration.

**Current status.** The repository contains design documents, synthetic contract fixtures and Go integration tests. There is no runnable controller, installable CRD, image or release. The examples describe the intended API.

- [Application API](docs/specifications/application-api.md) covers fields, validation, configuration precedence and examples.
- [Architecture](docs/architecture.md) covers reconciliation, security and resource ownership.
- [API-server experiments](docs/adr/0003-schema-and-admission.md) report observed persistence and validation behavior.
- [Contributing](CONTRIBUTING.md) explains how to inspect and validate the current files.

Run `make help` at the repository root. The Operator module lives in `modules/operator`.

Licensed under the [Apache License 2.0](LICENSE).
