---
name: go-development
description: Change or review Go code, dependencies or generated artifacts in modules/operator.
---

# Work inside the Operator module

Read modules/operator/go.mod, its Makefile and the [dependency record](../../../docs/papers/appendices/dependencies.md). From the root use `cd modules/operator`, `export GOTOOLCHAIN=go1.27.5` and `go list ./...`. The current packages are experiments under tests/integration. Use actual package paths.

Keep pure conversions deterministic. Pass context into blocking operations, propagate cancellation, release resources on every path and bound goroutine lifetimes. Wrap errors with operation context and preserve causes. Never include sensitive values. Use concrete types until a caller needs a small interface. Reuse Kubernetes quantity and client APIs.

Format changed Go files with gofmt. Run `go test ./tests/integration -run '^TestInputParsing$' -count=1` for input changes and `go vet ./...`. For concurrency run a focused `go test -race` on the affected package where supported. Check `go mod tidy -diff` and `go mod verify` after dependency changes. Regenerate via `make generate` for schema edits and inspect the diff. Return the module changes, tests, actual results and known gaps.
