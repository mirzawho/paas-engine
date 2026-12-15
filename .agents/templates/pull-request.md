# Pull request template

[Generator](../profiles/generator.md) owns PR content. Follow [pull-request writing](../skills/pull-request-writing/SKILL.md) for preparation, [github-cli](../skills/github-cli/SKILL.md) for authorized operations, and [task execution](../protocols/task-execution.md) for review and completion gates.

## Completion guidance

- Enter the title separately; copy the block below for the body. Fill placeholders manually. This template executes or approves nothing.
- The issue remains the acceptance contract. Reference criterion identifiers and evidence rather than maintaining a second requirements specification in the PR.
- Tie RED to the pre-implementation baseline and test contract. GREEN and evaluation must identify the relevant final version. For non-behavioral work, record appropriate validation and why [TDD](../protocols/tdd.md) does not apply.
- Do not present an unperformed or unknown check as passed. Remove irrelevant sections/rows or write `Not applicable — <reason>`. Complete every essential field before submission.
- Use genuine URLs, non-sensitive relative paths, and actual identifiers. Evidence must be accessible to its authorized recipient. Apply the [agent security policy](../policies/agent-security.md) to body, attachments, and evidence. Guidance links are not part of the copyable body.

Suggested title: `{{Clear summary of the change and its scope}}`

```markdown
## Summary
{{What changed, why it was needed, and the principal effect.}}

## Related task
Refs {{Actual #issue-number or valid issue URL}}

## Version and scope
- Repository: {{Confirmed OWNER/REPO}}
- Head: {{Actual branch and commit SHA}}
- Base: {{Branch and baseline version used for review}}
- Evaluated snapshot, if needed: {{Reference and relationship to current head}}
- Main changes: {{Paths and concise summary, not a copy of the entire diff}}
- Out of scope: {{Work intentionally not performed}}
- Effective technical decision: {{Actual reference and brief rationale, if applicable}}

## Acceptance coverage
| Issue criterion | Related change / test | Evidence and actual result | Remaining gap |
|---|---|---|---|
| AC-1 | {{Path or test identifier}} | {{Evidence reference and result}} | {{None; or specific gap}} |
| AC-2 | {{If applicable}} | {{Evidence reference and result}} | {{None; or specific gap}} |

## Validation
- TDD applicability: {{Applicable; or Not applicable with reason}}
- Effective check time and environment: {{Actual time and necessary tool/environment versions}}

| Stage / check | Relevant version and test-contract reference | Command / method and scope | Actual result / exit code | Evidence |
|---|---|---|---|---|
| RED, if applicable | {{Pre-implementation baseline + test version}} | {{Target test}} | {{Behavioral failure and cause; or documented exception}} | {{Reference}} |
| GREEN after the latest relevant change | {{Final version}} | {{Tests actually run}} | {{Actual result}} | {{Reference}} |
| Regression / build / related check | {{Version}} | {{Actual scope}} | {{Actual result}} | {{Reference}} |
| Non-behavioral validation, if applicable | {{Artifact version}} | {{Content / structure / reference inspection}} | {{Actual result}} | {{Reference}} |

- Refactoring: {{Work performed or why unnecessary; evidence of checks after it}}
- Unperformed checks / limitations: {{What was not checked, why, and action needed; or None}}
- Changes since previous evaluation: {{Changes and evidence revalidated; or None}}

## Independent evaluation
- Evaluator report and evaluated version: {{Actual reference; or Not yet performed}}
- Report result: {{Accepted / Rejected only if issued; otherwise Not issued}}
- Open finding / completed correction: {{Reference and correction verification; or None}}

## Checks and review status
- Observation time: {{Actual query time}}
- Required checks: {{Names / URLs and actual result for each; or Not yet checked}}
- Required formal review: {{Reference and actual status, not only the logical Evaluator result}}
- Remaining action: {{Required check, approval, or decision; or None}}

## Risks and review focus
- Security / compatibility / side effects: {{Actual risk and mitigation; or Not applicable with reason}}
- Reviewer focus: {{Specific area requiring attention}}
- Related documentation: {{Updated path / URL; or why unnecessary}}
- Migration / deployment / rollback, only if applicable: {{Plan reference and required authority; or Out of scope}}
```

Generator references existing [Evaluator](../profiles/evaluator.md), CI, and approval results; it does not issue them itself. An Accepted report, approval, or auto-merge request is not proof of an actual merge or `done`. `Closes`/`Fixes` instead of `Refs` requires the owner's approved policy. Return actual results to [Planner](../profiles/planner.md) using the [handoff template](handoff.md).
