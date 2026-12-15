# Handoff Protocol

> Responsibility-transfer and result-recording contract. Writing a file does not invoke an agent or automatically resume execution.

## Purpose and ownership

Transfer the minimum **sufficient** information for correct continuation, not entire context, conversations, tool output, or step-by-step reasoning. Record the decision and a short rationale. Reference the issue, test contract, and authoritative documentation; the recipient must be able to access them.

Planner prepares assignments and receives results. Every recipient returns output, evidence, ambiguity, and next-action information to Planner. Planner owns the next delegation; returning a result is not direct delegation to another specialist.

| Logical route | Main content |
| --- | --- |
| Planner -> Test Generator | Target behavior, test scope, scaffolds, and prerequisites |
| Test Generator -> Planner | Completed tests, RED evidence, or the reason RED was not established |
| Planner -> Generator | Plan, contract, and valid tests; or a minimal-interface-only assignment |
| Generator -> Planner | Changes and GREEN; a minimal prerequisite; or the actual PR-operation result |
| Planner -> Evaluator | Evaluated version, acceptance criteria, evidence, and review scope |
| Evaluator -> Planner | Accepted/Rejected report, findings, and checks not performed |

## Procedure

1. Identify the repository/issue or approved task record, sender and recipient, bounded objective, allowed files, and the completion condition for this assignment.
2. Reference the necessary source paths and sections. Briefly record new decisions, constraints, expected behavior, and information not already recorded elsewhere.
3. Record baseline version, available evidence, unresolved issues, and the next action. If something was not run, say so rather than guessing its result.
4. The recipient verifies the task/version match, authority, and input accessibility. Return material ambiguity to Planner instead of making hidden assumptions.
5. After work, update the result section with output version and evidence; return control to Planner.
6. Planner records receipt and the next assignment or blocker. Until then, the task loop still needs continuation.

## Storage and evidence validity

The [handoff template](../templates/handoff.md) is the reference structure. The template directory stores output examples, not execution reports. Put handoffs in the existing approved task record. If a separate file is necessary, use an approved existing location and reference it from the task record; do not create a second source of truth. The final repository storage convention remains an owner decision. This protocol does not create an execution record merely by being added to the repository.

Give every assignment a distinguishable section/identifier to prevent overwriting cited results. Do not replace an earlier relied-upon report with a new assignment. Use one writer per shared section/file.

Execution evidence must include at least:

- Action/command, repository-relative working directory, and target tests/criteria.
- Baseline and output version: commit SHA when available; for uncommitted work, a distinguishable snapshot such as a base SHA plus diff and content identifiers for relevant files.
- Time, relevant tool/environment characteristics, actual result and exit code, and necessary diagnostics or an accessible report reference. Environment details must be necessary and authorized under the security policy, not personal host information.
- Validation scope and what was not checked. Earlier evidence, including RED, must map to its relevant version and contract.

For PR delivery or correction, record the PR number/URL and current head SHA, CI test version when different, required check names and run/check references, actual statuses/results, and unchecked items in the same task record. On failure or waiting, specify the correction/continuation owner and any need for push, network, or additional authority. Never present an old result as evidence for a new version. Apply the [required CI gate](task-execution.md#required-ci-gate-for-pull-requests); do not demand PR/CI fields for unrelated work.

Use the [execution and context protocol](execution-loop-and-context.md#evidence-reuse) for evidence reuse and invalidation.

## Security

The [shared policy](../policies/agent-security.md) applies even to private role-to-role handoffs.

- Limit commands, diffs, logs, and evidence references to non-sensitive values before recording. Do not include credential values, real customer data, unapproved private content, or personal host paths in inputs, results, or attachments. Replace sensitive values with placeholders while preserving the actual version, exit code, sanitized failure cause, and next action.
- State the recipient's access need by resource type and authority scope, not by transmitting a secret or kubeconfig. Handoff grants no new access. A private-resource reference is appropriate only for an authorized recipient and without sensitive data in the path/URL.
- Do not copy sensitive evidence to make a report appear complete. Use a sanitized summary or authorized reference. If evidence cannot be provided, explicitly record that limitation; do not invent validation. Do not store a new raw report elsewhere to bypass transfer restrictions.

## Output structure and session continuation

Use the [handoff template](../templates/handoff.md) for assignment inputs, returned results, the independent evaluation report, and Planner continuation. The template defines structure only; this protocol remains the authority for transfer and evidence rules.

Handoffs also support session-end checkpoints. Recovery requirements and the distinction between a session interruption and a project blocker are defined in [execution loops and context](execution-loop-and-context.md#session-end-and-recovery).
