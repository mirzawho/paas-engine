# Agent development workflow

This document defines the issue-to-PR process. It is a contributor contract; the worker, reviewer check producer, and durable resume implementation are delivered by later S01 tasks. Do not infer that Markdown alone runs or enforces the workflow.

## Roles

| Role | Responsibility | Access boundary |
| --- | --- | --- |
| Developer Agent | Select an eligible issue, inspect its contract, implement the scoped change and tests, run validation, and prepare one task branch/PR. | May edit the task branch. Must not receive merge or release credentials through PR code. |
| Reviewer Agent | Independently inspect the complete task contract, accepted specifications, actual diff, tests, security implications, architecture, and sanitized CI evidence; return its own findings. | Separate execution context with read-only inputs. It does not edit the implementation branch or submit a GitHub approval. |
| CI | Run deterministic checks for the exact proposed commit and publish their actual results. | Unprivileged PR execution; it does not review product semantics or merge. |
| Merge Gate | Verify current task/stage authorization, exact-head validation and review, repository policy, and expected-head merge. | Privileged policy comes from the trusted base. It must not execute untrusted PR code with merge/release credentials. |
| Owner | Accept or request changes at human stage checkpoints and authorize the next stage. | Human stage acceptance is never delegated to the worker or reviewer. |

Agent review is an independent engineering assessment, not a human GitHub approval. Never use the PR author's account to submit an `APPROVED` review. A second GitHub user account is not a prerequisite for agent review.

## Source of truth and eligibility

Read the complete assigned issue, Issue #1, applicable stage checkpoint, accepted API specifications, ADRs, current source, and tests. Current owner-approved decisions and stage authorization take precedence, followed by accepted version-controlled specifications/ADRs, the full task issue, repository instructions, and implementation details.

Before a task starts, verify the repository ID, actual issue state and labels, dependency graph, active stage, preceding accepted gate, existing branch/PR, and completion evidence for each prerequisite. Issue numbers do not define execution order. A task may belong to a stage checkpoint without depending on that same checkpoint; it must depend on the preceding accepted stage where applicable.

## Lifecycle labels

Every managed issue has exactly one lifecycle status. Preserve all non-status labels when changing status.

| Label | Color | Description |
| --- | --- | --- |
| `status:planned` | `9CA3AF` | Planned work that has not been selected for execution |
| `status:ready` | `0D9488` | Authorized work with satisfied prerequisites |
| `status:in-progress` | `2563EB` | Implementation is actively in progress |
| `status:in-review` | `CA8A04` | Implementation is undergoing independent review |
| `status:blocked` | `DC2626` | Work cannot continue because of an unresolved blocker |
| `status:human-review` | `9333EA` | Stage acceptance or an explicitly required owner decision |
| `status:done` | `16A34A` | Completed work with verified acceptance evidence |

Transitions are `planned → ready → in-progress → in-review → done`; an unresolved blocker moves to `blocked` and returns to the appropriate active state after resolution. Set a stage checkpoint to `human-review` only when its acceptance packet is actually ready. New imported work defaults to planned. Sync must preserve an existing active/completed status rather than resetting it.

The status names exist in GitHub. Their requested colors and descriptions are not yet verified: the connected GitHub integration lacks a label-definition write operation, and the local GitHub CLI cannot currently reach GitHub. Issue #12 records the exact blocker and next action. Do not claim the label definitions are fully configured until GitHub readback confirms all seven values.

## Task execution

1. Fetch the complete issue and verify prerequisites and stage authorization.
2. Transition to ready only when authorized prerequisites are complete, then to in-progress when work starts.
3. Create or resume one stable task branch and one PR. Never duplicate a lost branch/PR after an uncertain API response; read GitHub state first.
4. Inspect existing implementation and accepted specifications before changing files. Add behavior tests with behavior changes; do not create placeholder suites.
5. Run required checks and record exact commands, environment, SHA, outcomes, skips, and limitations.
6. When the scoped implementation and validation are ready, move the issue to in-review and request a separate Reviewer Agent execution.
7. Resolve actionable findings. If any change affects the diff or behavior, rerun affected checks and review the new exact head.
8. Merge only after validation and review for the current head. Use an expected-head guard. Verify merge SHA and branch readback, then mark the leaf done and close it as completed with evidence.

## Revision-bound review

The Reviewer Agent receives the full issue, accepted specifications/ADRs, complete current PR diff, tests, and sanitized CI result for the head SHA. It independently reports:

- repository and PR identity plus exact head SHA;
- requirement and acceptance gaps;
- actionable correctness, security, data-handling, and architecture findings with file/line evidence;
- checks it actually ran and checks it did not run;
- an explicit no-findings result when appropriate.

The Developer Agent must not supply a conclusion for the reviewer to repeat. The reviewer does not edit or approve the PR. Any new commit invalidates the prior report. Record the separate execution identifier and findings against the reviewed SHA in the PR. Once a trusted GitHub Check or equivalent revision-bound producer exists, the Merge Gate verifies its producer identity and head. A same-credential comment is not a trusted check by itself.

During bootstrap before that trusted check exists, use a separate Reviewer Agent execution and record its actual findings against the exact head. Use the explicitly authorized bootstrap merge procedure without claiming that the future check ran. The one-time direct seed initialization exception is consumed; all subsequent changes go through a branch and PR.

## Validation and merge decisions

For each required check, report `passed`, `failed`, `skipped`, or `not run`. A required skipped, missing, cancelled, neutral, stale-head, or wrong-producer check does not pass. Use the issue's validation plan; do not make up a required check for an unimplemented capability. No CI workflow existed at the initial S01 bootstrap, so PR #85 correctly reported no CI checks rather than inventing a pass.

The Merge Gate verifies the live PR head again immediately before merge and supplies that exact SHA as the expected head. A race or mismatch leaves the PR open. Do not bypass repository protection or required checks. A task PR never accepts a stage checkpoint or authorizes production deployment, release publication, or a later stage.

## Blocker decisions

| Situation | Action |
| --- | --- |
| Compile, test, or behavior regression introduced by this change | Repair it within the current issue and budget. |
| Transient network/API failure | Retry within the configured limit, preserving consumed attempts, then record sanitized evidence. |
| Independent missing prerequisite or capability | Search existing issues. Reuse or create one narrow blocker with reproduction, SHA/version, affected files, acceptance, validation, non-goals, timebox, parent, blocks edge, and next action. |
| Accepted Application API cannot be represented by the candidate CRD or real API server | Run a bounded persistence/admission experiment and create a bounded decision blocker with the accepted contract, reproduction, exact versions/SHA, observed result, affected paths, alternatives, acceptance, and validation. Preserve accepted semantics such as absent versus explicit `null`; do not silently prune an accepted field or move rejection from admission into reconcile. Stop only dependent work until the reviewed decision is resolved. |
| Other uncertain API/library behavior | Run a bounded experiment and record the result and decision. |
| Public API, trust, architecture, or release-policy change | Follow the reviewed ADR/owner-decision path; do not silently weaken acceptance. |
| Missing credential, permission, runtime, or review/check producer | Block only dependent work and state the exact failed operation and recovery action. Continue independent eligible work. |

Never add a dependency from a blocker to the parent it must unblock, create circular edges, or recursively decompose work to reset budgets.

### Example: lifecycle label definition access

Issue #12 records the current reproduction: `gh auth status --hostname github.com` reports an invalid configured token and `lookup api.github.com: no such host`; `git ls-remote origin` reports `Could not resolve host: github.com`. The connected GitHub integration can attach label names but cannot set repository label colors or descriptions, so readback showed default `ededed` colors and empty descriptions. Completion is measurable: an authorized label-definition write succeeds, all seven requested names/colors/descriptions read back exactly, and all 84 managed issues have exactly one lifecycle label with unrelated labels preserved. The blocker applies to that operation only; independent eligible tasks can continue.

## Budgets, pause, and resume

The S01 proposal is 60 minutes of active agent work per task session, three combined repair/review iterations, and up to five transient retries per operation with a delay cap of 30 seconds. S01 owner acceptance must ratify or amend these values before they are treated as accepted policy. Long external CI jobs have separate wall-clock deadlines and a durable waiting checkpoint.

On resume, refetch the issue, status labels, branch, PR, head, checks, review record, and merge state. Reuse the same branch/PR. Preserve elapsed budget and attempt counts. A changed head invalidates review and head-bound checks. Pause prevents subsequent mutations; it does not undo a completed GitHub write. Human stage acceptance remains an owner action.

## Stage acceptance

At the end of each stage, prepare `docs/acceptance/Sxx.md` with candidate SHA and artifact identities, exact commands, expected and observed behavior, applicable CI and reviewer evidence, known limitations/blockers, and cleanup instructions. Move the stage issue to `status:human-review` only when that packet is complete. Stop scheduling later-stage work. The owner records accept or request-changes against the exact candidate through an authenticated manual control/resume path that the worker cannot invoke or impersonate, then authorizes the next stage. If owner and worker share a GitHub identity, a comment from that account is not owner-acceptance evidence; require an owner-initiated manual control action outside the worker's GitHub authority. The worker must not simulate that action. Never infer acceptance from a checkbox, issue closure, mutable label, agent review, or a worker-authored comment.

Stage acceptance does not authorize production-cluster deployment or S08 publication. S07 explicitly controls publication authorization.

## Runtime status

This document does not claim the autonomous loop already exists. P1-004 supplies CI and the bootstrap review path; P1-005 supplies the serial Developer Agent worker; P1-006 supplies the trusted revision-bound review and merge gate; P1-007 supplies durable pause/resume and stage handoff. Until each task is merged and verified, use the actual available tools and report missing capabilities honestly.
