---
name: testgen
description: Have Planner generate and inspect Go test scaffolds from prepared scenarios, then hand them to Test Generator before assertions or product implementation.
---

# TestGen

[TestGen](https://github.com/agentiswho/testgen) is a local, deterministic CLI that creates initial Go `*_test.go` structures from test names and expected-behavior descriptions. It does not select scenarios, implement test logic/assertions or product code, execute tests, or call a language model or network service during generation.

[Planner](../../profiles/planner.md) is the primary skill consumer. [Test Generator](../../profiles/test-generator.md) completes tests, [Generator](../../profiles/generator.md) implements the product, and [Evaluator](../../profiles/evaluator.md) assesses it independently. This skill does not redefine [TDD](../../protocols/tdd.md) or the [task lifecycle](../../protocols/task-execution.md).

## Locate the tool

Search in order:

1. Beside this `SKILL.md`.
2. The command environment's `PATH`.
3. If unavailable and installation is explicitly authorized, obtain a validated release from the official repository; otherwise report the limitation to Planner.

For a trusted binary, inspect the version and available commands:

```bash
testgen --version
testgen --help
```

Use the binary's actual path if it is not on `PATH`. Do not repeat discovery and version checks before every invocation while the findings remain valid. Apply [environment inspection](../environment-inspection/SKILL.md) to effective environment changes.

## Authorized installation only

Download the appropriate release from <https://github.com/agentiswho/testgen/releases> only with explicit installation and network authorization.

| Operating system | Architecture | Asset |
|---|---|---|
| Linux | AMD64 | `testgen-linux-amd64` |
| Linux | ARM64 | `testgen-linux-arm64` |
| macOS | AMD64 | `testgen-darwin-amd64` |
| macOS | ARM64 | `testgen-darwin-arm64` |
| Windows | AMD64 | `testgen-windows-amd64.exe` |
| Windows | ARM64 | `testgen-windows-arm64.exe` |

1. Determine the actual shell environment's operating system and architecture.
2. Select the project-designated release or an approved stable release.
3. Download the binary and `checksums.txt` for the same exact approved release tag from the official source.
4. Compare the binary's SHA-256 with the entry in that checksum file.
5. Install only after successful validation.
6. Enable execution permission on Linux/macOS.
7. Place the binary beside this `SKILL.md` (`testgen.exe` on Windows).
8. Check its version and basic operation.

```text
.agents/skills/testgen/
├── SKILL.md
└── testgen
```

Do not mix release versions. A release's own checksum establishes file consistency, not independent publisher identity. Require HTTPS, a trusted GitHub host, network permission, and a trusted destination; never silently overwrite an existing file or symlink or bypass environment restrictions. Do not update a working version without need, execute an unvalidated binary, or commit a binary without permission.

If the package directory is absent, do not create it without authorization. If the tool is absent, installation is forbidden, or execution is unavailable, report the actual result and need to Planner. Do not substitute hand-written scaffolds without authorization or claim TestGen ran.

## Prepare scenarios

Planner derives scenarios and expected behavior from authoritative requirements using the TDD protocol before invoking the tool. Inspect existing related tests to avoid duplicates. Specify for each scenario:

- Test name.
- Expected behavior clearly enough for Test Generator to implement without guessing.
- Test-file path.
- Package, where needed.

Do not invent scenarios beyond task requirements.

## Invocation contract

```bash
testgen \
  --test "Test name" \
  --comment "Expected behavior" \
  path/to/file_test.go
```

Run from the real destination project working directory or use a valid absolute destination. The skill directory is not the product root. Quote names/descriptions as arguments; never evaluate them as shell code. Check the destination against the authorized write scope. TestGen may create missing parent directories: if directory creation is forbidden and the parent is absent, do not invoke a writing command.

Test name and file path are required; `--lang go` is optional. Other options include `--comment`, `--package`, and `--dry-run`. Confirm these against the installed version's help. Exit codes: `0` success, `1` generation/file error, `2` incorrect CLI usage.

The following are illustrative scenarios, not additional product requirements:

```bash
testgen \
  --test "Reject invalid password" \
  --comment "Password must contain at least 8 characters." \
  internal/auth/password_test.go

testgen \
  --package auth \
  --test "Reject expired token" \
  --comment "An expired token must be rejected." \
  internal/auth/token_test.go

testgen \
  --test "Reject duplicate email" \
  --comment 'Given: A user with an existing email.
When: Another user registers with the same email.
Then: Registration fails with a duplicate email error.
And: No new user is created.' \
  internal/auth/user_test.go
```

Preview without modifying project files:

```bash
testgen --dry-run \
  --test "Reject invalid password" \
  --comment "Password must contain at least 8 characters." \
  internal/auth/password_test.go
```

Dry-run previews output; it neither creates the file nor establishes write authorization.

## Batch generation

Group related scenarios into one Bash invocation. Serialize all writes to a shared file:

```bash
set -euo pipefail
testgen --test "Accept valid password" \
  --comment "Accept passwords that meet the requirements." \
  internal/auth/password_test.go
testgen --test "Reject short password" \
  --comment "Reject passwords shorter than 8 characters." \
  internal/auth/password_test.go
testgen --test "Reject empty password" \
  --comment "An empty password must be rejected." \
  internal/auth/password_test.go
```

On failure, stop later commands, diagnose the cause, and inspect files already created before retrying. Do not write the same file concurrently.

## Generated output and inspection

An illustrative scaffold is:

```go
package auth

import "testing"

// TestRejectInvalidPassword describes: Reject invalid password
//
// Password must contain at least 8 characters.
func TestRejectInvalidPassword(t *testing.T) {
    // TODO: Implement test.
    t.Fatal("test not implemented")
}
```

The deliberate `t.Fatal("test not implemented")` prevents an incomplete scaffold from appearing successful. This placeholder failure is **not** valid TDD RED evidence.

After generation, verify command success, correct paths/names, complete behavior comments, correct package/file structure, no duplicate tests, and no unjustified changes to existing tests or product code. If generation fails, diagnose rather than silently replacing it manually.

## Handoff and limits

After inspection, Planner hands Test Generator the file paths, test names, authoritative behavior reference, tool version, and actual generation result using the [handoff protocol](../../protocols/handoff.md) and [template](../../templates/handoff.md). TestGen does not guarantee scenario correctness or completeness. Test Generator replaces placeholders with real behavioral tests.

Do not implement assertions or production code during scaffolding, remove/disable valid existing tests, report placeholder failure as RED, or treat scaffold generation as task completion. The endpoint is an inspected scaffold ready for delegation. Continue the task under the [execution-loop and context protocol](../../protocols/execution-loop-and-context.md). Apply the [agent security policy](../../policies/agent-security.md) to descriptions, generated files, and evidence.
