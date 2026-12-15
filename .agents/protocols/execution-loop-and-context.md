# Execution Loops, Feedback, and Context

> Behavioral contract and harness requirements, not an implementation of a loop, session manager, or subagent system. Markdown alone cannot guarantee continuous execution.

## Two loops, one coordination owner

The [task lifecycle](task-execution.md) defines task state. The agent execution loop defines stage-ending events, control ownership, and the next action. Planner logically owns both loops; an actual harness must support dispatch and return of control.

### Task loop

1. Planner reads the issue, acceptance criteria, dependencies, actual state, and previous continuation record. Do not restart completed work.
2. Prepare the plan and validation method, then delegate only the necessary stage through a [handoff](handoff.md).
3. The recipient works within its profile, records output and evidence/failure, and returns control to Planner.
4. Planner compares the result with the **assignment's** completion condition and records the next stage, targeted correction, or blocker.
5. After independent evaluation and delivery under the lifecycle, record `done` only when actual completion conditions hold. For a real blocker, record `blocked` and return to the project loop.

A tool call ending, agent exit, handoff, report, GREEN, or Accepted is not by itself task completion. Each needs an explicit next action and owner. Planner must not infer that an invocation or operation succeeded merely because tool output returned.

### Project loop

1. Planner checks approved project/phase objectives and the authoritative task list; issue open/closed state or lack of current work is insufficient.
2. Review dependencies, blocked tasks, and backlog work that can be made ready. Respect owner-approved priorities; if none exist, record the choice and a short reason.
3. Start the task loop for ready work within authority. The simple default is one active mutating task; do not run conflicting writers on shared files or branches without coordination.
4. After a task completes or becomes blocked, reassess project state and dependencies. One blocker must not stop independent ready work.
5. If no work is ready but the objective is incomplete, record why and the preparation/unblocking action. No ready work does not mean the project is complete.

The project loop succeeds only when defined objectives are actually met and their evidence is checked. If all remaining work needs an external decision/access, report the real state and pause with a known continuation trigger and owner. Do not wait indefinitely or cycle without useful work.

## Feedback and targeted correction

Evaluator reports to Planner the violated criterion, expected versus observed behavior, file/behavior reference, version and evidence, impact, and necessary correction. Planner analyzes the finding without repeating all prior analysis.

| Problem source | Correction owner | Return path |
| --- | --- | --- |
| Incorrect plan or technical scope | Planner | Revise the affected plan and delegate only necessary consequences |
| Test scenario or ambiguous contract | Planner | Clarify the baseline; requirement changes require the owner |
| Assertion, fixture, or test implementation | Test Generator | Correct tests and revalidate RED/relevant results; return to Planner |
| Production source | Generator | Targeted repair and self-check/regression; return to Planner |
| Architecture | Planner, then Generator | Bounded technical decision; out-of-scope changes require the owner |
| Environment or access | Planner | Authorized resolution path or a documented real blocker |

Rejected returns the task to `in-progress`. A faulty function does not justify redesigning every scenario. Assign only the relevant finding. After correction, Generator self-checks and Evaluator independently performs affected validation; record closure of earlier findings too.

CI failure is feedback in the same loop. Under the [required CI gate](task-execution.md#required-ci-gate-for-pull-requests), Planner returns it to the agent responsible for the change and withholds final delivery until a valid new-version result exists. Record waiting for CI or missing push/network authority as a recoverable state and next action, not `done`; real-blocker rules still apply.

Test correction must not accommodate an incorrect implementation. Planner checks the contract against acceptance criteria. If evaluation feedback contradicts valid requirements, clarify the baseline and return for corrected evaluation; Planner does not issue Accepted unilaterally.

### Progress and stopping

Each attempt records a corrective hypothesis, action, result, and what differs from the previous attempt; lengthy internal reasoning is unnecessary. Do not repeat a failed method without new information or a changed hypothesis.

Continue until actual acceptance or a valid stopping condition. If reasonable attempts make no progress, Planner examines the cause and need for new authority/information. A count of failures alone does not create `blocked`; document a real blocker or record a resumable pause for an owner's decision.

Token, cost, time, and retry limits have not been determined; do not invent numbers. Before prolonged autonomous execution, the owner must define budgets and stopping behavior. Budget exhaustion or a stop instruction ends the session with a checkpoint, not task `done`; use `blocked` only under lifecycle rules.

## Minimum sufficient context

- Start with the short [entry guide](../../AGENTS.md), its shared policy, only the active role profile, and the current handoff. Follow general handoff/context rules; load TDD, GitHub, and PR details when applicable.
- The issue is authoritative for requirements, project documentation for architecture, and test files for the test contract. Reference relevant paths/sections rather than duplicating their full text in several reports.
- Use just-in-time retrieval. A link does not provide sufficient context if the recipient cannot read its target.
- Reuse valid prior research and decisions with their source and applicability. Research again for a new issue, contradiction, or changed baseline, not by default.
- Use structured notes: results, consequential decisions, evidence, ambiguity, and next action in the task record rather than a full transcript.
- Compact repetition and low-value tool output while retaining acceptance criteria, confidentiality/architecture constraints, the test contract, and open findings.
- A fresh session with a checkpoint may help with degraded context or a genuine need. Resetting after every handoff is not required; automatic recovery depends on the selected harness.
- Each role needs enough information for its decision. Do not manufacture Evaluator independence by withholding requirements or concealing producer failures.

### Context security and recovery

Follow the [shared policy](../policies/agent-security.md). Do not store or restore secret values or raw transcripts in a next-role context, notes, compaction, or checkpoints. Retain only access restrictions, decisions, sanitized evidence, and necessary non-sensitive references. Compaction does not erase confidentiality restrictions; a fresh session does not authorize reloading sensitive historical data.

Provide enough information to continue with minimum data, not by omitting material failures. Identify references accessible only to authorized recipients. Return new access needs to Planner/owner rather than loading unrelated private documents or the host's full environment.

### Evidence reuse

Tie every result to its relevant source/test version and environment under the [handoff protocol](handoff.md). GREEN or evaluation for another version does not automatically validate the current one.

Planner and Evaluator identify the impact of source, test, dependency, build configuration, base, and relevant environment changes. Reuse only evidence outside that impact with an explicit reason. Initial independent evaluation still requires independent execution of necessary checks; reuse during `review` is not a substitute.

RED is a deliberately historical exception: trace it to the pre-implementation baseline and test contract, not an arbitrary version. A changed test or contract requires reconsidering previous RED under [TDD](tdd.md).

## Session end and recovery

Before stopping or material compaction, update the existing task record with:

- Task, lifecycle state, internal stage, and coordination owner (`planner`).
- Latest assignment, active role or awaited result, and received or uncertain outputs.
- Plan reference, changed files, branch/commit, and a distinguishable snapshot of uncommitted work.
- Evidence and its validity scope, important decisions, open findings/blockers, and significant failed attempts.
- Exact next action, owner, continuation condition, and the known/unknown result of the latest external operation.

This checkpoint is a short section in the existing task record/handoff, not a new memory system. On resumption, Planner first reconciles it with actual files and, when authorized, GitHub state. Query uncertain operations before retrying; do not create duplicate issues, PRs, or commits or restart partially completed work from scratch.

Session interruption is not itself a project blocker. If a dispatched role does not return, the harness must report interruption/failure to Planner; silence is not success. Preserve unfinished and user work and do not falsify the state before stopping.

## Harness requirements

The following are requirements, not implemented capabilities:

- Dispatch the assigned role with bounded context and tools; invoke subagents only with actual support and authority.
- Durably retain the plan, assignments, results, and checkpoint; recover after interruption.
- Detect role completion/failure, return control to Planner, and start the next stage without relying on user guesswork.
- Prevent duplicate assignment execution and conflicting writes to shared files, branches, or state.
- Enforce authority, approved budgets, and safe stopping. Limit files, tools, and credentials to assignment needs; assess whether tools can use credentials without placing their values in context or logs under the security policy.
- Detect waits for review, checks, or external decisions and resume through events or a supported mechanism without purposeless polling.

Until a harness is selected and evaluated, do not claim continuous execution, automatic memory, automatic resume, or safe parallel execution. These contracts identify decisions and responsibilities; they do not guarantee their execution.
