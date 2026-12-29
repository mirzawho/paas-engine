---
name: debugging
description: Investigate a failing build, test, CI job, reconciliation path or interrupted operation.
---

# Isolate the failure

Start with the failing command, revision, environment, expected behavior and actual error. Check `git status --short --branch`, `git diff --stat` and the relevant test. From modules/operator use `GOTOOLCHAIN=go1.27.5 go test ./tests/integration -run '^TestInputParsing$' -count=1 -v` for parser failures. For CI use `gh run view "$run" --log-failed` with the actual run ID. Inspect the failing step before broader logs.

Use one hypothesis and a small experiment that distinguishes it from alternatives. Compare versions, generated files, missing inputs, authorization and stale state. For workload failures inspect current conditions and bounded Events using `kubectl --context "$context" -n "$namespace" get events --sort-by=.metadata.creationTimestamp` only in the authorized disposable environment. Redact sensitive payloads. Do not copy raw logs into issues.

Avoid identical retries without new evidence. Reconcile uncertain writes before retrying. Fix the cause and re-run the original reproduction and relevant checks. Return the smallest reproduction, diagnosis, correction, observed result and remaining blocker. Continue unrelated eligible work when external access is unavailable.
