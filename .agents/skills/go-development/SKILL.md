---
name: go-development
description: Change or review Go code, dependencies or generated artifacts in modules/operator.
---

# Work inside the Operator module

Read modules/operator/go.mod, its Makefile and the [dependency record](../../../docs/papers/appendices/dependencies.md). From the root use `cd modules/operator`, `export GOTOOLCHAIN=go1.27.5` and `go list ./...`. The current packages are experiments under tests/integration. Use actual package paths.

Keep pure conversions deterministic. Pass context into blocking operations, propagate cancellation, release resources on every path and bound goroutine lifetimes. Wrap errors with operation context and preserve causes. Never include sensitive values. Use concrete types until a caller needs a small interface. Reuse Kubernetes quantity and client APIs.

Format changed Go files with gofmt. Run `go test ./tests/integration -run '^TestInputParsing$' -count=1` for input changes and `go vet ./...`. For concurrency run a focused `go test -race` on the affected package where supported. Check `go mod tidy -diff` and `go mod verify` after dependency changes. Regenerate via `make generate` for schema edits and inspect the diff. Return the module changes, tests, actual results and known gaps.

## Inspect Go code

For unfamiliar APIs use the [Gopls setup](../setup-tooling/SKILL.md). Start with go_workspace, then use go_search, go_file_context and go_package_api for declarations, type signatures and dependencies. Use go_symbol_references before changes and go_diagnostics afterwards. Check interface satisfaction against the actual method sets and compile the affected packages. Where a client omits a tool, use go doc, go list, source inspection and tests. Diagnostics do not prove runtime behavior.

In modules/operator, with the pinned toolchain and local binaries on PATH, run `staticcheck ./...` for relevant Go changes. Investigate each result. For dependencies or security-sensitive paths use `govulncheck ./...` and record the database, scope and reachable findings. Prefer `gotestsum --format short -- ./tests/integration -run '^TestInputParsing$' -count=1` for concise output. Preserve all test flags and retain plain go test. Use [debugging](../debugging/SKILL.md) for a targeted Delve session.

## Local code map

For a cross-package question, review the exact input list first. From the root, stage only selected tracked Go source in a fresh ignored directory. The example covers three experimental files. Do not index the checkout, generated code, private records, credentials, settings or other worktrees. Reject symlinks and unexpected paths. Use a clean environment without API keys. Keep all output disposable.

```sh
mkdir -p .tools
scope=$(mktemp -d .tools/graph.XXXXXXXX)
git archive HEAD -- modules/operator/tests/integration/admission_test.go \
  modules/operator/tests/integration/schema_spike_test.go \
  modules/operator/tests/integration/v1alpha1/types.go > "$scope/input.tar"
tar -tf "$scope/input.tar"
tar -xf "$scope/input.tar" -C "$scope"
printf '%s\n' '.env*' 'kubeconfig' '*.kubeconfig' '.agents/' '.codex/' '.claude/' '.opencode/' '.tools/' 'graphify-out/' 'graphify-cache/' > "$scope/.graphifyignore"
GRAPHIFY_BACKEND=none graphify extract "$scope/modules/operator/tests/integration" --code-only --out "$scope"
GRAPHIFY_BACKEND=none graphify query TestSchemaSpike --graph "$scope/graphify-out/graph.json"
```

Confirm the input count and zero document or image extraction. Treat edges as hints. Check relevant relationships against source and Go APIs. Refresh only after relevant changes. Never enable semantic extraction, cloud storage, hooks or a watcher.
