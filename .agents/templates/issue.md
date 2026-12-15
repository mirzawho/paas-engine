# Issue template

[Planner](../profiles/planner.md) owns task content. Preparation and state changes follow [task execution](../protocols/task-execution.md); authorized publication follows [github-cli](../skills/github-cli/SKILL.md).

## Completion guidance

- Enter the title separately from the body. `{{...}}` denotes a text placeholder, not an executable variable.
- New tasks start logically in `backlog`. Logical roles are not GitHub logins. Select actual labels, milestones, and assignees only from approved mappings; do not create values automatically.
- Make acceptance observable and verifiable without imposing unnecessary implementation details. For technical work without a direct end user, a checkable outcome is sufficient; do not invent a user story.
- Remove conditional sections and extra rows. Use `Not applicable — <reason>` for irrelevant fields and `Unknown — <decision needed>` for unresolved necessities. Do not present an ambiguous task as ready.
- Keep the issue self-contained: include all necessary behavior, input/output contracts, constraints, and acceptance expectations in its body. References may identify actual public/authorized issues or decisions but must not substitute for the required contract. Use genuine GitHub URLs or issue references, not guessed links or inaccessible references.
- Review text and evidence under the [agent security policy](../policies/agent-security.md). Guidance links above are not part of the copyable issue body.

Suggested title: `{{Short, specific change without an invented issue number}}`

```markdown
## Goal and value
{{Problem, consumer, expected value, and why this is needed now.}}

## Task information
- Target repository: {{Confirmed OWNER/REPO; or Unknown}}
- Change type: {{Feature, bug fix, documentation, or actual work type}}
- Initial logical state: backlog
- Coordinator: planner
- Existing module / milestone / labels, if applicable: {{Approved values}}
- Relevant contracts and decisions: {{Necessary contract stated here; actual authorized references if useful}}

## Expected behavior or output
{{Inputs/conditions, observable behavior or artifact, relevant errors and side effects.}}

### User story, only if applicable
As a {{user type}}, I want {{capability}} so that {{value}}.

## Scope
### In scope
- {{Necessary behavior, documentation, or artifact change}}

### Out of scope
- {{Work deliberately excluded}}

## Acceptance criteria
- [ ] AC-1: {{Specific condition/input -> verifiable outcome and side effects}}
- [ ] AC-2: {{Error behavior, boundary, or another necessary condition, if applicable}}

## Dependencies and prerequisites
| Reference | Necessary prerequisite, not merely related work | Evidence of resolution or action needed |
|---|---|---|
| {{Actual issue or decision identifier, if available}} | {{Required dependency and necessary contract}} | {{Actual evidence or required decision}} |

## Essential constraints and contracts
- Architecture / interface: {{Necessary contract, not only a reference}}
- Security / access / tooling: {{Relevant limitation without secrets}}
- Compatibility and regression: {{Existing behavior that must remain intact}}

## Validation approach
- TDD applicability: {{Applicable; or Not applicable with reason under the project protocol}}

| Criterion | Proposed test / inspection method | Expected result |
|---|---|---|
| AC-1 | {{Behavioral scenario or artifact inspection}} | {{Result that proves the criterion}} |
| AC-2 | {{Relevant method, if applicable}} | {{Expected result}} |

- Execution prerequisites: {{Required test environment contract, tools, and authority; or Not applicable}}

## Problem evidence, bugs only
- Effective version / environment: {{Identifiable version and necessary non-sensitive environment facts}}
- Authorized reproduction: {{Minimum necessary steps}}
- Actual behavior: {{Observed result}}
- Correct behavior: {{Authoritative expectation and matching acceptance criterion}}
- Evidence: {{Reviewed error summary or accessible sanitized evidence}}

## Open questions and risks
| Topic | Effect on scope or readiness | Decision/action needed and responsible actor |
|---|---|---|
| {{Actual topic; or None}} | {{Specific impact}} | {{Who must decide what?}} |

## Execution planning, when prepared
- Execution plan and continuation record: {{Section in this task or actual authorized record; do not duplicate plans}}
- Next action and owner: {{Specific next step}}
```

Checking an acceptance box records fulfillment of that criterion with evidence; it does not by itself declare `done`. The template creates no issue and grants no authority to run the task or tools. Continue under [execution-loop and context](../protocols/execution-loop-and-context.md).
