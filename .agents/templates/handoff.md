# Handoff template

Use for delegation, result return, and session continuation. The [handoff protocol](../protocols/handoff.md) defines ordering and ownership; [execution-loop and context](../protocols/execution-loop-and-context.md) defines continuity; [TDD](../protocols/tdd.md) defines test evidence; [task execution](../protocols/task-execution.md) defines lifecycle transitions.

## Completion guidance

- Copy the block into the existing task record or approved destination. The templates directory is not a runtime report store.
- The sender completes inputs and contract; the recipient completes results. In a separate return message, the recipient is `planner`, and the original delegation is referenced.
- Role identifiers are only [planner](../profiles/planner.md), [test-generator](../profiles/test-generator.md), [generator](../profiles/generator.md), and [evaluator](../profiles/evaluator.md). Logical control returns to Planner. This template creates no new harness or role.
- Complete conditional evaluation and checkpoint sections only when applicable. Do not report unperformed work as successful.
- Reference authoritative material by an exact accessible path/URL and section rather than copying it. Use `Unknown — <decision needed>` for unresolved essentials and `Not applicable — <reason>` for irrelevant fields.
- Brief findings, decisions, and outcomes suffice. Do not transfer transcripts or step-by-step internal reasoning. Apply the [agent security policy](../policies/agent-security.md) to all fields and evidence; no separate security report/field is required.

```markdown
## Handoff: {{Unique delegation identifier in the task record}}

### Transfer metadata
- Task: {{Actual repository/issue or approved task-record path}}
- Transfer type: {{Delegation / result return / session continuation; not an issue state}}
- Previous delegation, if any: {{Identifier / path / section}}
- Sender: {{Role identifier}}
- Recipient: {{Role identifier}}
- Bounded objective and responsibility: {{Exact output required}}
- Logical task state: {{Current state under the task lifecycle}}
- Internal step: {{Actual current step, separate from task state}}
- Baseline version: {{Identifiable commit SHA or snapshot, including relevant uncommitted changes}}
- Branch / base / PR, if applicable: {{Actual references}}

### Inputs and contract
- Related acceptance criteria and expected behavior: {{Criterion/scenario reference and only necessary clarification}}
- Execution plan and effective decisions: {{References and brief rationale}}
- Interface and prerequisites: {{Necessary contract and readiness}}

| Source / file | Required section and use | Recipient authority |
|---|---|---|
| {{Accessible relative path or URL}} | {{What must be read or changed?}} | {{Read / edit within explicit scope}} |

- Constraints and exclusions: {{Architecture, security, tools, and prohibited changes}}
- Completion condition for this delegation: {{Checkable output, not a redefinition of whole-task completion}}
- Existing valid evidence: {{Reference, version, and reusable scope}}
- Unresolved question or need: {{Issue, impact, and decision owner; or None}}

### Recipient result
- Completed work and artifacts: {{Summary and exact paths}}
- Output version: {{Commit or snapshot, including relevant uncommitted changes}}
- Contract or plan changes: {{Authorization reference and change; or None}}

#### Verification evidence
- Effective time and environment: {{Actual time, relative working directory, necessary tools/versions}}

| Check / test / criterion | Actual command or method and scope | Source/artifact and test versions | Actual result / exit code and cause | Evidence reference |
|---|---|---|---|---|
| {{Check identifier; RED/GREEN only when applicable}} | {{Action actually performed}} | {{Relevant baseline}} | {{Result and necessary explanation}} | {{Accessible path / URL}} |

- Unperformed checks and reason: {{What was not checked and required action; or None}}
- Remaining problem / uncertainty and risk: {{Specific description, not an automatic blocked declaration}}
- Significant failed corrective attempt: {{Action, result, and difference from earlier attempts; or Not applicable}}
- Delegation result: {{Delegation complete / correction needed / decision needed; not an issue state}}
- Logical control returns to: planner
- Recommended next action: {{Actor and concrete action; not an unauthorized invocation of the next role}}

#### Independent report, Evaluator only
- Evaluated version and scope: {{Exact reference}}
- Evaluation result: {{Accepted or Rejected, with evidence-based rationale}}

| Criterion / evaluation aspect | Expectation or contract | Actual observation and evidence | Check result |
|---|---|---|---|
| {{AC or necessary quality/security/test aspect within the change scope, not an independent audit}} | {{Reference}} | {{Evidence}} | {{Actual result; or Not checked with reason}} |

| Finding | Related criterion and location | Expected versus observed | Evidence / authorized reproduction | Required correction |
|---|---|---|---|---|
| {{Finding identifier; or None}} | {{Path / section / behavior}} | {{Specific difference}} | {{Reference}} | {{Proposed bounded correction}} |

#### Checkpoint, session end or continuation only
- Last action with a confirmed result: {{Action and evidence without duplicating the full report}}
- Pending / uncertain delegation or operation: {{Reference and how to inspect its state before retrying}}
- Incomplete work and recovery information: {{File references and preserved state}}
- Reason for pausing and resumption condition: {{Actual reason and need, without automatically declaring blocked}}

### Planner continuation
- Result received: {{Output received and limitation identified}}
- Decision and brief rationale: {{Continue / targeted correction / delivery / blocker management}}
- Findings to track: {{Finding identifiers and responsible actors; or None}}
- Next owner and action: {{Role identifier and specific delegation; or request an owner decision}}
- Task state after decision and transition evidence, if changed: {{Authorized state and reference; or Unchanged}}
- Next delegation / continuation record: {{Identifier / path / section}}
```

An evaluation result or delegation result is not a new issue state. Completing a handoff is not task completion, and writing the next action does not prove it was executed.
