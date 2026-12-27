# Architecture and repository layout

## Phase 1 boundary

The first implementation is a single Go module for the Application Operator at `modules/operator`. Kubernetes is the execution state store. GitHub Issues, pull requests, checks, and version-controlled files hold engineering work and evidence. No database, message broker, or separate orchestration service is part of the Phase 1 baseline.

The longer-term project may include a Builder for image creation, a Registry for image distribution, a Core API/MCP for execution-facing clients, specialized operators, and upstream business policy. Phase 1 implements only the Application Operator. Future Core clients should submit the same versioned Application contract and observe its status; they do not get a second deployment engine. No empty modules or generic layers are created for these future components.

## Intended layout

This is the planned layout as the owning tasks add working code. Directories and files are introduced with their implementation; this list is not a request to create empty placeholders.

```text
paas-engine/
├── .github/
│   ├── ISSUE_TEMPLATE/
│   ├── workflows/
│   ├── labels.yml
│   └── pull_request_template.md
├── AGENTS.md
├── CONTRIBUTING.md
├── SECURITY.md
├── LICENSE
├── README.md
├── Makefile
├── docs/
│   ├── architecture.md
│   ├── dependencies.md
│   ├── specifications/
│   │   ├── phase-1.md
│   │   └── application-api.md
│   ├── development/agent-workflow.md
│   ├── planning/phase-1-backlog.json
│   ├── adr/
│   ├── acceptance/
│   │   └── S01.md ... S08.md
│   ├── application.md
│   ├── installation.md
│   ├── operations.md
│   └── troubleshooting.md
├── modules/operator/
│   ├── go.mod
│   ├── go.sum
│   ├── Makefile
│   ├── Dockerfile
│   ├── api/v1alpha1/
│   │   ├── groupversion_info.go
│   │   ├── application_types.go
│   │   └── zz_generated.deepcopy.go
│   ├── cmd/manager/main.go
│   ├── internal/
│   │   ├── buildinfo/version.go
│   │   ├── config/options.go
│   │   ├── controller/
│   │   │   ├── application_controller.go
│   │   │   ├── ownership.go
│   │   │   ├── desired_deployment.go
│   │   │   ├── desired_service.go
│   │   │   ├── desired_ingress.go
│   │   │   ├── env_sources.go
│   │   │   ├── revisions.go
│   │   │   └── status.go
│   │   ├── env/normalize.go
│   │   ├── validation/application.go
│   │   └── observability/
│   │       ├── logging.go
│   │       ├── metrics.go
│   │       └── events.go
│   ├── config/
│   │   ├── crd/bases/
│   │   ├── default/
│   │   ├── manager/
│   │   ├── rbac/
│   │   └── samples/
│   └── tests/
│       ├── integration/
│       ├── e2e/
│       └── testdata/
├── scripts/
│   ├── agent/
│   ├── install.sh
│   └── collect-debug.sh
└── observability/
    ├── prometheus/
    ├── grafana/
    └── alloy/
```

## Package ownership

- `api/v1alpha1` defines persisted Application API types and Kubernetes scheme registration.
- `cmd/manager` wires configuration, API schemes, logging, controller setup, health checks, and manager startup.
- `internal/controller` observes Applications, validates resource ownership, computes and writes desired Kubernetes resources, handles safe updates, and evaluates status.
- `internal/env` performs deterministic environment normalization without Kubernetes I/O.
- `internal/config` owns explicit manager options; `internal/validation` owns shared input validation.
- `config` holds generated CRDs and installation, manager, RBAC, and sample manifests once those artifacts are introduced.
- `tests/integration` and `tests/e2e` contain real API-server and Kubernetes tests; ordinary unit tests stay beside their implementation.

The module path is `github.com/mirzawho/paas-engine/modules/operator`. There is no root `go.mod` or `go.work`. Add a new module only when a second real component exists. Keep Kubernetes client operations in the controller rather than wrapping them in a generic repository or service framework.
