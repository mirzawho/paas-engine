# Contributing

Contributions to PaaS Engine are welcome. The current implementation is the
Phase 1 Application Operator for existing container images.

## Before opening an issue

Search [open and closed issues](https://github.com/mirzawho/paas-engine/issues?q=is%3Aissue)
and [pull requests](https://github.com/mirzawho/paas-engine/pulls) for the same
problem or proposal. Add useful reproduction information to an existing issue
rather than opening a duplicate.

Use the **Bug report** or **Feature request** form in the
[new issue chooser](https://github.com/mirzawho/paas-engine/issues/new/choose).
For bugs, include a minimal reproduction, expected and actual behavior, version
or commit, and relevant Kubernetes/node/image context. For features, explain
the problem, value, proposed solution, alternatives, and observable success.
Discuss substantial API, architecture, or dependency changes before implementing
them so the intended scope can be agreed.

Review text, logs, YAML, screenshots, attachments, and their metadata before
posting. Remove credentials, Secret contents, kubeconfig, private infrastructure
addresses, personal paths, and user/customer data. Use synthetic reproduction
values; do not paste an entire environment or configuration dump.

## Development setup

1. Fork the repository if needed, clone your copy, and create a working branch.
2. Install Go **1.27.3** (the CI and container-builder version), Git, and Make.
   The module declares Go `1.27.0`; the Makefile sets `GOTOOLCHAIN=local`, so it
   will not automatically download a replacement Go toolchain.
3. Work from `modules/operator/`. Dependencies are pinned in
   [go.mod](modules/operator/go.mod) and [go.sum](modules/operator/go.sum).
   Dependency and tool retrieval require network access.

From the repository root:

```sh
cd modules/operator
GOTOOLCHAIN=local go version
make tools
make generate manifests
gofmt -l api cmd internal tools
make build test vet
```

`make tools` downloads the pinned controller-gen `v0.23.0`, setup-envtest
`v0.25.3`, and kustomize `v5.8.3` into ignored `bin/`. Generation updates DeepCopy
code, the CRD, and marker-derived RBAC. Review generated changes alongside their
source changes. `gofmt -l` lists formatting problems without writing files;
`make fmt` formats those source directories in place.

### Choose checks that match the change

All targets below run from `modules/operator/`; see the
[Makefile](modules/operator/Makefile) for their exact definitions.

| Command | What it checks or produces |
| --- | --- |
| `make build` | Compile the module, including tools. |
| `make test` | Run ordinary Go tests, uncached (`-count=1`). |
| `make vet` | Run Go vet. |
| `USE_EXISTING_CLUSTER=false make envtest-smoke` | Retrieve Kubernetes `1.37.0` test assets and start/stop an isolated API server and etcd. |
| `USE_EXISTING_CLUSTER=false make test-integration` | Use those isolated assets to run tests tagged `integration`. |
| `go test ./internal/acceptance/testdata/registry -count=1` | Check the test-only registry fixture, which `./...` does not traverse. |

Envtest is not a workload cluster: it does not run Pods or prove HTTP access.
The opt-in live tests use `integration,k3s` tags and explicit
`PHASE1_K3S_CONTEXT`, `PHASE1_OPERATOR_IMAGE`, and `PHASE1_RUNTIME_IMAGE`
configuration, plus compatible fixtures and an approved target. They mutate
cluster resources. Do not run them against an inferred/default context; obtain
authorization and a target-specific plan first.

For packaging work, Docker with Buildx is additionally needed. `make render`
requires an explicit `IMAGE` and produces `bin/install.yaml`; `make package`
also requires an identifiable `SOURCE_REVISION` (explicit for a dirty checkout),
runs build/unit/integration checks, builds and saves an image, and writes the
coordinated three-file package under `bin/package/`. The settings
`TARGET_NAMESPACES`, `INGRESS_CLASS`, and `PLATFORM` must match the intended
destination. Neither target publishes or installs the package. This is
development tooling, not the public release process; a local package is not a
published release. Release publication and cluster installation are separate
maintainer operations, not prerequisites for ordinary contributions.

## Submit a pull request

1. Keep the change focused and preserve unrelated work. Add or update tests for
   behavioral changes and update affected documentation/examples. For prose-only
   changes, check content, YAML where relevant, formatting, and links.
2. Run the relevant local checks above. Inspect your diff for accidental
   generated changes, confidential information, and unrelated edits.
3. Push your branch to your fork or authorized remote and open a pull request
   against `main`. Include the rationale, related issue where applicable, a
   summary of changes, validation commands/results, documentation impact, and
   any breaking changes. Explicitly list checks not run and why.
4. Respond to review findings and rerun affected checks after revisions.
   Maintainers review scope, behavior, documentation, and current-version CI
   before deciding whether to merge; opening a PR or passing local tests does
   not itself mean acceptance or merge.

The repository uses [Apache-2.0](LICENSE). Preserve applicable notices and avoid
adding unrelated licensing or contribution requirements.
