# Portable engineering workflow

Start with a normal clone or Git worktree. For a first contribution, follow the [local checks](../CONTRIBUTING.md#local-checks). This page explains how agents share the work and how maintainers verify delivery. Open the repository root in a trusted session. Read [AGENTS.md](../AGENTS.md) first. Use [github-task](../.agents/skills/github-task/SKILL.md) for issue selection and delivery. The four files in `.agents/roles` describe the project roles. Agent Skills use the shared SKILL.md format. No local service, shared checkout or database is required.

For writing or translating, use [technical-writing](../.agents/skills/technical-writing/SKILL.md) with the [contribution guide](../CONTRIBUTING.md). Load [readme-writing](../.agents/skills/readme-writing/SKILL.md) only for the root README and its language editions.

Use [setup-tooling](../.agents/skills/setup-tooling/SKILL.md) to install optional developer tools and register Gopls locally. Keep per-checkout configuration and generated files outside commits.

## Native adapters

| Harness | Discovery and invocation | Permission boundary |
| --- | --- | --- |
| Claude Code | CLAUDE.md imports AGENTS.md. Use the named agents in .claude/agents and invoke a relevant skill by name. Relative directory links under .claude/skills expose the canonical skills. | Planner and Reviewer have inspection tools. Verifier can run Bash. Use a disposable checkout for verification. Tool lists do not provide filesystem isolation. |
| Codex | AGENTS.md and .agents/skills are project inputs. Ask for the named role in .codex/agents. If unavailable, use a separate execution with explicit instructions to read the canonical role. | Subagents inherit the parent sandbox. Use a separate read-only session for review, such as `codex exec --sandbox read-only --no-subagents`. TOML instructions do not grant or enforce isolation. |
| OpenCode | Use AGENTS.md, .agents/skills and the subagents in .opencode/agents. Request the role by name in the main session. | V2 permissions deny edits and shell for Planner and Reviewer. Verifier denies edit tools but can run shell tests in a disposable checkout. Check effective rules before relying on them. |

Adapters only identify the role, point to its shared instructions and narrow tools where supported. Verify discovery in the installed client. If links or native skills are unavailable, read the named SKILL.md directly. Claude Code and OpenCode reviewers without shell can inspect supplied source and evidence. For the final verdict use a separate independent reviewer with read-only Git access, either a sandboxed session or a human reviewer. That reviewer must inspect the actual checkout and complete diff. A supplied diff alone cannot establish its revision. Use only trusted credentials and never pass private evidence to an unapproved provider. Keep privileged publication separate from contributed code.

## Authority and continuity

The authenticated owner instruction names the stage, accepted contract, starting commit and permitted operations. Retain the original instruction through the trusted channel. Check the live gate and ancestry on resume. A shared account, copied note or locally generated digest cannot authenticate the owner. If the original grant cannot be verified, pause mutations. Do not ask again for ordinary choices within a verified grant.

GitHub holds task scope, parents, dependencies and lifecycle labels. Git holds history. Use the issue and PR for public progress. Keep private evidence outside the checkout. A handoff needs the repository, issue, authorized stage, branch and worktree, PR, revision, completed and remaining work, checks, findings, blockers and next action. Inspect live state before retrying an uncertain operation.

## Delivery checks

Use [testing](../.agents/skills/testing/SKILL.md) and [code-review](../.agents/skills/code-review/SKILL.md). Require independent reports for the exact base and head. Record the execution context, coverage, skipped cases and resolved findings. A changed pair requires fresh evidence. An agent report is not a human GitHub approval.

Run `python3 scripts/check-pr.py PR BASE HEAD` from the trusted checkout. Replace `PR` with the pull request number and `BASE` and `HEAD` with the full reviewed commit IDs. Use the helper only for a ready pull request. Verify the applicable authorization before any mutation.

For authorized delivery, recheck the current issue, completed prerequisites, permission to merge, local checks, independent evidence, intended diff, sensitive-data exclusions and any outstanding owner decisions. Inspect the live PR and verify the following using GitHub or the read-only check in scripts/check-pr.py from a trusted checkout.

- Repository 1514228696, same-repository branch, open non-draft PR targeting main, exact base and head, clean mergeability, no outstanding change requests or unresolved threads.
- Protected main still matches the reviewed base. Require strict checks, enforced administration, no force pushes, deletions or bypass. Verify that the configured required check is Validate product files from GitHub Actions app 15368.
- Require the matching pull_request run for workflow 471318349 at .github/workflows/ci.yml. Read every page of runs and checks. Reject incomplete or duplicate records. Use the highest workflow run number for that PR and head, and its current attempt. Match the repository, branch, recorded base and head, attempt, check suite, job and check URLs. Ignore superseded runs and checks. Never fall back to an older success when the latest run is pending, cancelled or failed. Reject a run for an earlier base even if the head matches. Compare the head workflow bytes with the trusted SHA-256 in scripts/check-pr.py. Inspect the actual commands, pinned actions and any changed test entry points. Review a changed workflow independently before updating the trusted digest. Require successful checkout, Python setup, Go setup and proposed revision validation. Reject missing, skipped, failed, stale or ambiguous evidence. A cached module or build is not a test result.

Check any additional task-specific workflows and acceptance evidence separately. The helper verifies remote facts only. It does not authorize work, identify a reviewer or perform merges. Shared owner credentials cannot enforce independent review server-side. Use the expected-head operation in github-task and read back the result. Follow the release skill for separately authorized publication.

## References

[AGENTS.md](https://agents.md/) · [Agent Skills](https://agentskills.io/specification) · [Claude Code instructions](https://code.claude.com/docs/en/memory) · [Claude Code skills](https://code.claude.com/docs/en/skills) · [Claude Code agents](https://code.claude.com/docs/en/sub-agents) · [Codex agents](https://developers.openai.com/codex/subagents/) · [Codex skills](https://developers.openai.com/codex/skills/) · [OpenCode agents](https://opencode.ai/docs/agents/) · [OpenCode skills](https://opencode.ai/docs/skills/) · [OpenCode permissions](https://opencode.ai/docs/permissions/) · [GitHub dependencies](https://docs.github.com/en/rest/issues/issue-dependencies) · [Protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches) · [Expected-head merge](https://cli.github.com/manual/gh_pr_merge)
