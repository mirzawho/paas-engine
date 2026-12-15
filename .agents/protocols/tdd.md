# Test-Driven Development Protocol

> The shared test-driven workflow contract. This document does not itself authorize code generation or test execution.

## Scope and contract

For a change to executable behavior, derive expected behavior from acceptance criteria and apply a small **Red–Green–Refactor** cycle to one behavior or coherent slice. Do not generate and implement all project tests at once. Planner defines scenarios and their order. These stages are not issue states and normally occur within `in-progress`.

| Stage | Owner | Output and gate |
| --- | --- | --- |
| Behavior and scenarios | Planner | Relevant criterion, inputs, result/side effects, necessary errors and boundaries, essential interfaces, and execution method are clear. |
| Scaffold | Planner using [TestGen](../skills/testgen/SKILL.md) | Named/described scenarios exist in inspected native test files; these are not real tests yet. |
| Test implementation | Test Generator | Setup, real calls, assertions, test data, and necessary fixtures are ready. |
| RED | Test Generator | A real test was executed and failed because the target behavior is missing or incorrect; cause and baseline are recorded. |
| GREEN | Generator | The smallest correct implementation passes the behavioral test without weakening the contract; focused and relevant regression checks actually ran. |
| REFACTOR | Generator; test changes through Test Generator coordinated by Planner | Improve structure within scope, preserve behavior, and rerun affected checks successfully. If refactoring is unnecessary, record a short reason. |
| Independent evaluation | Evaluator | Independently assess behavioral correctness, test sufficiency, RED/GREEN validity, and regression; return the result to Planner. |

After each slice, Planner chooses the necessary continuation. Independent evaluation is the task delivery gate, not a mandatory Evaluator invocation after every assertion. Resolve ambiguous test contracts before coding.

## Valid behavioral RED

All of the following are required:

- The named target test was discovered and actually executed. Name filters, build tags, and caching must not produce misleading evidence.
- The test measures behavior with meaningful assertions, not a constant failure or placeholder.
- The observed failure is explained by the difference between expected and existing behavior, not by broken test code or environment setup.
- Record the command, target test, actual result/exit code, necessary diagnostic output, source baseline, and test version.

A TestGen scaffold's `test not implemented` failure, syntax/compile error, missing import/dependency, environment startup error, unrelated timeout, or zero executed tests is **not by itself behavioral RED**. TestGen does not execute tests or establish RED.

Planner assigns test-code defects to Test Generator. For environment failures, Planner determines an authorized correction or a real blocker. Do not confuse environment failure with a product defect.

## Missing interfaces

1. Test Generator reports the precise missing interface preventing compilation or meaningful execution to Planner. Do not confirm RED.
2. Planner identifies the minimum types, signatures, or structure required by the project contract and delegates only that prerequisite to Generator.
3. Generator creates the minimal prerequisite and returns to Planner. This is not permission for full behavioral implementation.
4. Planner returns the test to Test Generator for execution and verification of a real behavioral failure before assigning GREEN implementation.

A minimal contract must not replace behavioral assertions with an artificial failure. If behavior still cannot be observed, report why instead of fabricating passage through RED.

## Tests that pass initially

Test Generator checks whether the behavior already exists, whether the test actually ran, whether assertions are effective, and whether the inputs exercise the target. Repair ineffective tests within the contract and return scenario ambiguity to Planner.

If existing behavior is already correct, Planner records evidence and assigns only remaining necessary work. Do not invent an unobserved RED or break correct production code to force failure. This is a documented exception to expected RED, not a general waiver of TDD. Evaluator verifies test sufficiency and the reason no behavior change is needed.

## GREEN, refactoring, and independence

- Generator runs focused tests and relevant regression checks personally. Exit code zero without test discovery/execution is insufficient.
- Run checks after the final relevant refactor. Define regression scope from impact, explicitly record essential checks not performed, and withhold acceptance until they are provided.
- Generator may not weaken assertions, remove/skip tests, or change expected behavior to obtain GREEN.
- Planner owns scenario changes grounded in valid requirements; Test Generator owns test implementation changes. Changes to approved behavior require the owner, not producer agreement to simplify testing.
- Evaluator independently executes necessary checks on the delivered version and verifies expected behavior beyond producer claims. Return the result to Planner under the [lifecycle](task-execution.md).

Local GREEN and the end of TDD do not complete PR delivery. The [required CI gate](task-execution.md#required-ci-gate-for-pull-requests) applies independently. When CI exposes a production or test defect, Planner delegates according to these ownership boundaries; behavioral corrections still require TDD and independent evaluation.

## Evidence and versions

Use the [handoff protocol](handoff.md) for evidence rules and the [handoff template](../templates/handoff.md) for output structure. Tie RED to the pre-implementation snapshot and the corresponding test contract; tie GREEN and evaluation to the final snapshot. If tests change, reassess whether earlier RED proves the new contract, and revalidate RED against a valid baseline when necessary. Unrelated historical output is not evidence for a new version.

Replay historical baselines only in an isolated, authorized environment without overwriting or losing current work. Report missing evidence honestly; do not roll back code on your own.

Keep fixtures, example environment settings, and reproduction data synthetic under the [security policy](../policies/agent-security.md). Transfer only necessary sanitized test evidence and logs. This does not create a separate audit or security-test stage for every task.

## Non-behavioral tasks

For documentation, directory structure, or metadata changes that do not alter executable behavior, Planner records why TDD does not apply. Invoke TestGen and Test Generator only if real tests are needed.

Validation may include structural/content comparison, link/reference checks, and acceptance-criteria review. Independent validation still occurs in `in-test`; fabricated RED/GREEN is unnecessary. Configuration affecting build or runtime is not exempt merely because it is labeled documentation or configuration.

Principle reference: [Martin Fowler — Test-Driven Development](https://martinfowler.com/bliki/TestDrivenDevelopment.html). Separating test implementation from production implementation is specific to this workflow.
