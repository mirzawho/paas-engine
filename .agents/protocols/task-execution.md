# Task Execution and Lifecycle

> Workflow contract, not an implementation or permission to change issues, create PRs, or execute the product.

## Ownership and states

The lifecycle describes **where a task is**. The [execution loop](execution-loop-and-context.md) describes **who continues and how**. Each task has exactly one of the eight states below. `RED`, `GREEN`, and `REFACTOR` are internal stages; `Accepted` and `Rejected` are evaluation outcomes, not additional states.

Planner owns coordination and evidence-based transition recording. The responsible role supplies each state's specialist output. Use one coordinated writer for shared state rather than multiple concurrent agents.

| State | Primary responsibility | Meaning and forward exit condition |
| --- | --- | --- |
| `backlog` | Planner | Recorded but not ready. Move to `ready` after requirements, acceptance criteria, and scope are clear and necessary dependencies are complete. |
| `ready` | Planner | Executable with an assigned owner and validation method. Move to `in-progress` when work actually starts. |
| `in-progress` | Planner with Test Generator and Generator | Planning, scaffolding, test implementation, RED, implementation, GREEN, and refactoring occur here. Move to `in-test` after complete output and successful Generator self-checks. |
| `in-test` | Evaluator | Independent validation of acceptance criteria and changes. Move to `verified` only with documented Accepted and successful necessary checks. |
| `verified` | Generator | Prepare the validated version and create/update the related PR. Move to `review` after the operation actually succeeds and its result is confirmed. |
| `review` | Evaluator | Review the PR, required checks, authorized approvals, and evidence validity for the merge version. Move to `done` only after actual authorized merge and Planner's final confirmation. |
| `done` | Planner | Acceptance criteria, necessary checks, and actual delivery conditions are satisfied; a PR, when required, has actually merged. |
| `blocked` | Planner | A real impediment exceeds current tools, resources, or authority. After resolution, recheck evidence and return to the appropriate execution state. |

## Transition rules

The normal path is:

```text
backlog -> ready -> in-progress -> in-test -> verified -> review -> done
```

- Multiple handoffs can occur within `in-progress`; delegation does not itself change task state.
- Rejected in `in-test` or `review` returns to Planner with reasons, and the task returns to `in-progress`. Planner delegates only the necessary repair; the task then passes through `in-test`, `verified`, and `review` again.
- A defect discovered in `verified`, or a material change after acceptance, also returns to `in-progress`. Update the existing PR after validation instead of creating a duplicate.
- PR-creation failure without a code defect leaves the task in `verified` while a repairable operational error is corrected. Only a real blocker warrants `blocked`.
- Pending checks, waiting for review or a merge queue, and session end are not by themselves `blocked`. Preserve state and a recoverable next action.
- If a necessary dependency becomes invalid before a `ready` task starts, Planner records the reason and returns it to `backlog`. Apply blocker rules only if resolution genuinely exceeds current authority or resources.
- Do not automatically reopen completed tasks. Planner/owner assesses later regressions under a new scope; `done` must not conceal unfinished work.

## Evaluation and version validity

In `in-test`, Evaluator independently executes necessary tests and inspects their sufficiency and product behavior under [TDD](tdd.md). Use proportionate validation for non-behavioral work.

In `review`, do not unnecessarily repeat the whole evaluation. Compare the current head/base and changes since evaluation. Source, test, dependency, build configuration, or behavior-affecting base changes invalidate affected checks; rerun those checks. A PR-text-only edit does not require every test to run again.

Prior acceptance must be traceable to the evaluated version. If preparing the PR only adds a commit without changing source or tests, record the snapshot-to-commit match; a new SHA alone does not imply new behavior. Historical RED is tied to the pre-implementation baseline and test-contract version; it is not expected to fail against GREEN source.

Use only an authorized identity for formal GitHub approval. If all agents use the PR author's account, logical Evaluator independence does not satisfy GitHub approval-identity restrictions. Report the limitation to Planner instead of bypassing it.

## Required CI gate for pull requests

Before merging or confirming `done` for a task with a PR, every required CI check under the repository's applicable requirements must have a recorded successful result for the **latest commit/current PR version**. Planner coordinates evidence; Evaluator independently verifies the version/result match. Local GREEN, Accepted, approval, and success for an older commit do not substitute for this gate.

`pending`, `queued`, `running`/`in_progress`, `cancelled`, unknown, and unchecked outcomes are not success. `skipped` and `neutral` are not evidence of successful execution either. Do not treat a missing or unexecuted required check as successful. Waiting alone is not `blocked`; keep the task incomplete and record its continuation owner and condition.

A CI failure returns to Planner for targeted assignment to the **agent responsible for the change**: production source to Generator, test code to Test Generator, and environment/access problems through an authorized resolution path. A repairable failure is neither completion nor sufficient reason for `blocked`. Continue through `in-progress` and independent validation. Do not remove or weaken tests or required checks to make CI green.

After a correction and authorized push, required CI must succeed for the new version. Success for an earlier commit does not transfer, even where some local evidence can be reused under version-validity rules. Match evidence to the current head and any required integration-test or merge-queue version. More specific branch-protection and destination-branch requirements still apply.

This gate does not authorize pushes, network access, workflow reruns, merge, or greater access. When tools or authority are missing, report the actual state, any authorized local correction, unchecked results, remaining need, and next owner. Do not declare merge or `done` until the need is resolved and the new result verified. Merge still requires the owner's authorization.

Do not invent a check or blocker for work without a PR or without applicable CI requirements. Acceptance criteria, proportionate necessary validation, and stricter existing requirements still apply.

## Actual completion

Before recording `done`, Planner verifies evidence that:

- Every acceptance criterion within the approved scope is satisfied.
- Independent evaluation is Accepted, and every necessary check succeeds for its relevant version; no essential unperformed validation remains. For PR work, the required CI gate is satisfied for the latest version.
- The PR is linked to the correct issue, approvals and branch protection are respected, and an authorized party has **actually merged it**. Requesting auto-merge or entering a queue is insufficient.
- The merge result contains the evaluated changes. If merge introduces material changes, affected checks and destination-branch requirements have been confirmed.
- Required documentation and delivery conditions are complete. If deployment is an acceptance criterion, do not claim completion without the required policy, authority, and evidence.

For an explicitly non-repository task without a PR, Planner records before execution why no PR is needed and what alternative delivery evidence applies. After `verified`, that delivery receives independent `review`, then Planner confirms `done`. No additional lifecycle state is introduced.

PR approval, automatic issue closure on merge, GREEN, or agent termination alone is not logical `done`. If GitHub's technical state conflicts with this contract, Planner reports and reconciles it within authority rather than fabricating completion.

## Real blockers

Investigate the cause and attempt reasonable authorized actions before using `blocked`. Test failure, a correction request, or a repairable error is not itself a blocker. Unavailable access, an essential requirement awaiting the owner's decision, or an indispensable environment that cannot be provided may be real blockers.

Record the cause and evidence, attempted actions and outcomes, resolution need and owner, last execution state, current files and version, and action after resolution. Planner rechecks entry conditions for the appropriate stage after resolution; do not rely on invalid prior acceptance. Do not stop unrelated ready work without cause.

## GitHub boundaries and open configuration

Use the [GitHub CLI skill](../skills/github-cli/SKILL.md) for authorized operations and [PR writing skill](../skills/pull-request-writing/SKILL.md) for PR text. A logical assignment such as `Assignee: planner` is a role, not a GitHub login.

GitHub issues do not natively expose these eight states. Their mapping to labels or project fields, including exact names, remains an owner decision. Do not create labels from illustrative `status:*` names. Merge authority also remains an owner decision; no role has default permission to merge, and the authorized merger is not a fifth primary agent role.
