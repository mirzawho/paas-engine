---
name: code-review
description: Independently review a candidate diff, resolve actionable findings or reassess a changed revision.
---

# Review the actual revision

Use a separate context with the original issue, accepted contract, base, head, complete diff, tests and sanitized validation. Verify `git rev-parse HEAD`, `git status --short --branch`, `git diff --check "$base" "$head"` and `git diff "$base" "$head"` from the repository root. Split long diffs by path to avoid truncation. Confirm coverage against `git diff --name-only "$base" "$head"`.

Trace changed behavior through callers, failure paths, concurrency, recovery, ownership, compatibility and resource costs. Inspect tests for meaningful assertions and skipped cases. Use security-review for trust or sensitive data changes. Check dependencies and packaging. Verify evidence against both hashes. Do not execute contributed code in a privileged review context. Do not repair source, approve your own work or merge.

Report the pair of hashes, inspected scope, missing evidence and verdict. Each actionable finding needs a location, violated requirement, consequence, supporting reasoning or reproduction and focused correction. Separate defects from risks and optional improvements. Incomplete review cannot clear delivery. After corrections obtain fresh verification and review for the changed revision.
