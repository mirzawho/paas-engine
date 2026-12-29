---
name: testing
description: Choose and execute regression, integration, API-server and workload tests or verify acceptance evidence.
---

# Test the claimed behavior

Read the original issue, tests, [pinned dependencies](../../../docs/papers/appendices/dependencies.md) and [validation limits](../../../docs/papers/yellow-paper.md#scope-and-validation-limits). Record base, head, environment and clean tree. Use a disposable checkout for independent verification. Keep fixtures synthetic, deterministic and isolated.

Reproduce the defect first where practical. Check success, rejection, state after failure, retries and recovery. Run focused unit cases in the affected package. From modules/operator run `GOTOOLCHAIN=go1.27.5 go test ./tests/integration -run '^TestInputParsing$' -count=1` for parsing or `make test-integration` for API-server behavior. From the root run `python3 scripts/check-docs.py`, `make check` and `git diff --check`. Verify generated output and inspect skipped cases.

The pinned envtest server is 1.37.0. It does not prove scheduling, Pod termination, rollout, traffic or certificate issuance. Use explicit disposable cluster context and the assigned workload tests for those claims. Never target production. Report each criterion as PASS with executed evidence, FAIL with observed failure or NOT VERIFIED with the missing prerequisite. Include command, environment, result, limitations and exact revision.

Prefer gotestsum short output for focused local runs. From modules/operator run `GOTOOLCHAIN=go1.27.5 gotestsum --format short -- ./tests/integration -run '^TestInputParsing$' -count=1` with the local tools on PATH. Keep package filters, build flags, timeout and environment after the separator or in the process environment as appropriate. Check the exit code and failure output. Use plain go test when unavailable. Keep make test-integration for envtest and run staticcheck ./... alongside go vet for relevant Go changes.

## Disposable workload checks

From the root, use [setup-tooling](../setup-tooling/SKILL.md) and the pinned image in [dev-versions](../../../modules/operator/Makefile). Confirm the runtime is available and supports kind. Use an isolated temporary kubeconfig, a unique name absent from `kind get clusters` and explicit context for every command. Never use a default cluster. For a synthetic probe use a trusted image already present on the verified node. No Operator installation is needed.

```sh
mkdir -p .tools
scratch=$(mktemp -d .tools/kind.XXXXXXXX)
name="paas-$(basename "$scratch" | cut -d. -f2 | tr '[:upper:]' '[:lower:]')"
export KUBECONFIG="$scratch/kubeconfig"
context="kind-$name"
image=$(make -s -C modules/operator dev-versions | grep '^kindest/node:')
kind create cluster --name "$name" --kubeconfig "$KUBECONFIG" --image "$image" --wait 120s
kind get nodes --name "$name"
kubectl --kubeconfig "$KUBECONFIG" --context "$context" version
kubectl --kubeconfig "$KUBECONFIG" --context "$context" get nodes
```

Confirm the expected node name, server version and Ready condition before deploying. In the verified context create a synthetic Deployment with a trusted image, observe scheduling and readiness, scale from one to two replicas and verify both Pods. Record failures separately. On success or failure verify the original runtime, cluster name and node identity before `kind delete cluster --name "$name" --kubeconfig "$KUBECONFIG"`. Never delete other clusters. If bootstrap fails, inspect only the disposable node and preserve redacted diagnostics. Report workload behavior as NOT VERIFIED. Future authorized workload tests must exercise actual rollout, resource allocation, ownership, recovery, Service behavior and termination.
