# Contributing

PaaS Engine is developed through its GitHub issue graph. The assigned issue and accepted repository specifications define scope and acceptance.

## Choose and start work

1. Read the complete issue, [engineering reference](https://github.com/mirzawho/paas-engine/issues/1), and stage checkpoint.
2. Confirm the issue is eligible, its prerequisites are complete, and the previous stage is accepted. Do not select work from a later stage.
3. Move the issue through its lifecycle labels, preserving every unrelated label. Exactly one lifecycle status must remain on each managed issue.
4. Create or resume one stable task branch and one linked PR. Keep `main` unchanged except through a merged PR.

The one-time empty-repository seed exception is complete. It created the README seed on `main`; the remaining bootstrap files were merged through PR #85. No later task may write directly to `main` under that exception.

## Implement and validate

- Read relevant code, specifications, tests, generated files, and dependency decisions before editing.
- Write meaningful behavioral tests alongside behavior changes. Do not add fake suites or run empty package sets as behavioral evidence.
- Use the smallest change that satisfies the issue. Prefer standard-library and established Kubernetes mechanisms.
- Run the exact issue validation commands. Report each result as passed, failed, skipped, or not run, with a reason for skips.
- Keep documentation synchronized with actual behavior. Do not claim an Operator, install path, CI check, runtime, or production capability that has not been implemented and verified.

## Pull requests and review

Every PR describes the linked issue, scoped changes, exact tested head, commands and results, known limits, and required follow-up. Keep one PR per task and update it rather than opening duplicates.

Independent engineering review is provided by a separate Reviewer Agent execution context. The reviewer receives the complete task contract, applicable accepted specifications, actual diff, tests, security implications, and architectural context, then returns its own findings against the exact PR head SHA. A changed head invalidates prior findings. The implementation author must not submit an `APPROVED` GitHub review with the same account. Agent review is not human approval.

When a trusted review Check or equivalent is implemented and verified, the merge gate must validate its producer and exact head. Before then, record the actual separate reviewer execution and findings in the PR and follow the authorized bootstrap merge process. Never describe a missing check as successful. Merge only the reviewed, validated exact head, without bypassing branch protection.

## Issue lifecycle

| State | Use |
| --- | --- |
| `status:planned` | Work has not been selected. |
| `status:ready` | Work is authorized and all prerequisites are satisfied. |
| `status:in-progress` | Implementation is active. |
| `status:in-review` | A reviewable PR is undergoing independent review. |
| `status:blocked` | An unresolved prerequisite prevents further progress. |
| `status:human-review` | A stage acceptance packet or explicit owner decision is ready. |
| `status:done` | Required work, validation, review, merge, and evidence are verified. |

Change exactly one status at a time and preserve all other issue labels. Synchronization must read and preserve a task's current status; it must not reset active or completed issues to planned. Do not mark the whole backlog ready. A stage checkpoint remains open until the owner records acceptance.

## Blockers and handoff

Fix self-caused implementation or test failures in the current task. For an independent missing prerequisite, search existing work first and create or reuse one narrow blocker with sanitized reproduction, expected behavior, affected files, acceptance, validation, timebox, and explicit dependency links. Do not create circular dependencies or reset the execution budget through child issues.

The initial execution budget proposal for S01 is 60 minutes of active work, three combined repair/review iterations, and up to five transient retries per operation with delay capped at 30 seconds. These are proposals until recorded as accepted in the S01 decision packet. Persist consumed counts across restart and resume. External CI waits use a durable checkpoint rather than a busy loop.

## Stage boundaries

At the end of each stage, prepare its acceptance packet with exact candidate SHA and artifact identities, commands, expected and actual observations, CI/review evidence, limitations, and cleanup. Stop before selecting work from the next stage. Only the owner accepts the checkpoint and authorizes the next stage through an authenticated manual control path that the worker cannot invoke or impersonate. If the owner and worker share a GitHub identity, a comment from that account is not owner-acceptance evidence; require the owner's manual control/resume action. S01 acceptance never authorizes production cluster changes or final alpha publication.
