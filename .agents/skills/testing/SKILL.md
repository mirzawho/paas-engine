---
name: testing
description: Choose and execute regression, integration, API-server and workload tests or verify acceptance evidence.
---

# Test the claimed behavior

Read the original issue, tests, [pinned dependencies](../../../docs/papers/appendices/dependencies.md) and [validation limits](../../../docs/papers/yellow-paper.md#scope-and-validation-limits). Record base, head, environment and clean tree. Use a disposable checkout for independent verification. Keep fixtures synthetic, deterministic and isolated.

Reproduce the defect first where practical. Check success, rejection, state after failure, retries and recovery. Run focused unit cases in the affected package. From modules/operator run `GOTOOLCHAIN=go1.27.5 go test ./tests/integration -run '^TestInputParsing$' -count=1` for parsing or `make test-integration` for API-server behavior. From the root run `python3 scripts/check-docs.py`, `make check` and `git diff --check`. Verify generated output and inspect skipped cases.

The pinned envtest server is 1.37.0. It does not prove scheduling, Pod termination, rollout, traffic or certificate issuance. Use explicit disposable cluster context and the assigned workload tests for those claims. Never target production. Report each criterion as PASS with executed evidence, FAIL with observed failure or NOT VERIFIED with the missing prerequisite. Include command, environment, result, limitations and exact revision.
