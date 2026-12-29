---
name: github-task
description: Select and deliver authorized GitHub work, recover interruptions, or prepare a stage handoff.
---

# Work from GitHub

Use the owner instruction, live issue and relationships, branch, PR and accepted contract. The main agent coordinates remote writes. Use the GitHub connector with equivalent reads and guarded mutations or use gh from the repository root. Neither a label nor a local file is authority.

## Select

1. Confirm `git remote get-url origin`, `git status --short --branch`, `git worktree list` and `git rev-parse HEAD`. Check `gh api repos/mirzawho/paas-engine --jq '[.id,.default_branch]'` for 1514228696 and main. Check the authenticated stage grant, operations, starting revision and accepted contract. Fetch main and verify ancestry. Confirm preceding owner acceptance and the current open human checkpoint. A closed gate alone is insufficient.
2. List all candidates with `gh api --paginate "repos/mirzawho/paas-engine/issues?state=open&labels=stage%3A$stage&per_page=100" --jq '.[] | select(.pull_request == null) | [.number,.title,.labels[].name]'` using the authorized lowercase stage. Require successful retrieval of every page before ranking. Set `issue` to a candidate number. Read `gh issue view "$issue" --comments`, `gh api "repos/mirzawho/paas-engine/issues/$issue/parent"` and `gh api --paginate "repos/mirzawho/paas-engine/issues/$issue/dependencies/blocked_by"`. Check every prerequisite and its completion evidence. Confirm the parent and stage. Skip plans, gates, blocked, unapproved or already claimed work. Prefer resuming authorized work before a ready leaf. Rank independent candidates by priority then issue number.
3. Check `git branch -a`, `gh pr list --state all --search "$issue" --json number,headRefName,body,state` and issue links. Inspect the exact branch with `gh api --paginate "repos/mirzawho/paas-engine/pulls?state=all&head=mirzawho:$branch&per_page=100" --jq 'map(.number)'`. Use an existing branch, worktree and PR. Only for new work use `git worktree add -b "$branch" "$path" origin/main` with a stable issue-specific branch and unused path. Keep one writer. Recheck before changing labels. Replace only the lifecycle label, preserving all others. Use one status per issue. Labels are not locks.

## Implement and recover

Use the four roles proportionately. Plan briefly, implement, test locally, then independently verify and review the unchanged revision. Use the appropriate PR template from .github/PULL_REQUEST_TEMPLATE. Link the issue without closing a gate. Inspect the whole diff, staged content, ignored paths and packaging before a push. Use the existing PR or create one focused draft. After uncertain writes, reread GitHub and Git before retrying. Preserve dirty edits. Reuse valid evidence only for the same base and head.

For a failure use debugging. Reproduce and try a focused correction. Search existing blockers. Record the command, sanitized error, impact and next action. Use a new linked blocker only if independently necessary and authorized. Avoid cycles. Continue other eligible work and revisit blocked issues when prerequisites change.

## Deliver

Require a clean intended diff, every mandatory criterion satisfied or explicitly dispositioned by authorized scope, successful local checks, independent verification and review, resolved findings and current CI. Record both exact hashes and evidence. Changed head requires fresh checks and review. Reassess integration after base changes and obtain fresh evidence for the new pair. Check live prerequisites, owner scope, PR threads, protection and mergeability again. Never run contributed code with privileged credentials.

For a ready PR use the trusted copy of `python3 scripts/check-pr.py "$pr" "$base" "$head"` from a reviewed checkout. With a connector verify the same [delivery checks](../../../docs/engineering.md#delivery-checks). A failed or unavailable check blocks merge. Only with merge authority use `gh pr merge "$pr" --merge --match-head-commit "$head"` or equivalent conditional merge. No bypass or self-approval. Verify `gh pr view "$pr" --json state,mergedAt,mergeCommit,headRefOid`, merge ancestry on fetched main, linked issue completion and labels. Reconcile uncertain responses first. Never close on push.

Continue with the next eligible leaf until no authorized work remains. At the human gate provide a concise packet with the candidate, tests, limitations, review, demos and pending decisions. Keep it open for authenticated owner acceptance. Record repository, issue, authorized stage, branch/worktree, PR, revision, completed and remaining work, validation, findings, blockers and next action. Keep sensitive evidence private.
