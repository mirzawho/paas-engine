---
name: code-review
description: Independently review a candidate diff, resolve actionable findings or reassess a changed revision.
---

# Review the actual revision

Use a separate context with the original issue, accepted contract, base, head, complete diff, tests and sanitized validation. Verify `git rev-parse HEAD`, `git status --short --branch`, `git diff --check "$base" "$head"` and `git diff "$base" "$head"` from the repository root. Split long diffs by path to avoid truncation. If the role lacks read-only Git access, inspect supplied evidence only and route the final verdict to a separate independent session or human reviewer with read-only Git access. Do not grant a restricted reviewer a general shell to work around its permissions. Confirm coverage against `git diff --name-only "$base" "$head"`.

Trace changed behavior through callers, failure paths, concurrency, recovery, ownership, compatibility and resource costs. Inspect tests for meaningful assertions and skipped cases. Use security-review for trust or sensitive data changes. Check dependencies and packaging. Verify evidence against both hashes. Do not execute contributed code in a privileged review context. Do not repair source, approve your own work or merge.

Report the pair of hashes, inspected scope, missing evidence and verdict. Each actionable finding needs a location, violated requirement, consequence, supporting reasoning or reproduction and focused correction. Separate defects from risks and optional improvements. Incomplete review cannot clear delivery. After corrections obtain fresh verification and review for the changed revision.

For relevant Go changes, use Gopls definitions and references, a [local code map](../go-development/SKILL.md#local-code-map) for unfamiliar dependencies, and Staticcheck alongside go vet. For dependency or security changes inspect the [source scan](../security-review/SKILL.md) and its scope. Use separate disposable verification for commands unavailable in a restricted review session. Never infer runtime correctness from diagnostics or a graph.
