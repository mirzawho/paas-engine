---
name: pull-request-writing
description: Have Generator prepare or update issue-linked pull request content with evidence tied to the independently evaluated version.
---

# Pull request writing

This skill defines content preparation. The [task-execution protocol](../../protocols/task-execution.md) determines when PR creation, review, and task completion may occur. All GitHub operations follow [github-cli](../github-cli/SKILL.md); content and evidence follow the [agent security policy](../../policies/agent-security.md).

## Procedure

1. [Generator](../../profiles/generator.md) obtains the actual issue reference, acceptance criteria, diff, correct base/head, evaluated version, and [Evaluator](../../profiles/evaluator.md) report.
2. Check for an existing PR covering the same change. Update it rather than creating a duplicate when authorized.
3. Write a clear title and concise explanation of what changed and why. State scope and exclusions; do not copy lengthy issue content or transcripts.
4. Map acceptance criteria to files, tests, and evidence. Identify historical RED, final GREEN, regression checks, and independent evaluation with their correct versions. Never mark an unperformed check as passed. Follow the [TDD protocol](../../protocols/tdd.md).
5. Prepare the body with the [PR template](../../templates/pull-request.md), reviewing text, evidence, and attachments for sensitive data. If the actual repository has an applicable PR template, enrich that template with the necessary information instead of maintaining a second source of truth for the PR body.
6. Only under authorized delegation, publish with `gh`, making repository, base, head, title, and body file explicit. Re-read the PR and verify its number, target, and head. Return the actual result to [Planner](../../profiles/planner.md) through the [handoff protocol](../../protocols/handoff.md).

Use `Refs #<actual-number>` or a valid issue URL for the initial relationship. `Closes`/`Fixes` can automatically close the issue on merge; use them only under the owner's approved policy. They do not replace Planner's confirmation of `done`.

Do not claim post-publication approvals or checks in advance. Record required CI results for the **current head**, with actual run/check references, in the handoff and return to Planner for continuation or repair. PR creation/update does not complete the task: delivery follows the task-execution protocol's Required CI gate. The logical role `evaluator` is not an assignable GitHub reviewer unless a real authorized login has been supplied.

## Authorized submission example

Populate these variables from approved destinations and reviewed files. `gh pr create --dry-run` does not guarantee no push.

```bash
gh pr create -R "$repo" \
  --base "$base" --head "$head" \
  --title "$title" --body-file "$body_file"
```

Only after successful creation and extraction of the real PR number, verify it:

```bash
gh pr view "$pr_number" -R "$repo" \
  --json number,url,baseRefName,headRefName,headRefOid,state
```

Never guess the PR number. If creation fails or its outcome is ambiguous, inspect destination state before retrying a mutation. Check push authority independently, respect access restrictions and branch protection, and report the actual outcome rather than inferring success.
