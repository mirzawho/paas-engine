---
name: setup-tooling
description: Inspect, install, configure, verify and repair portable development tools on a new machine, fresh clone, worktree or harness switch.
---

# Set up the development tools

Execute the setup and report the results. Use the [tool definitions](../../../modules/operator/Makefile), [dependency guide](../../../docs/papers/appendices/dependencies.md) and [engineering workflow](../../../docs/engineering.md). A missing optional tool does not block unrelated work. Never alter product dependencies or bypass an approval.

## Inspect and install

1. From the repository root check `git remote get-url origin`, `git status --short --branch`, `git worktree list` and `git ls-files '*go.mod' '*go.work'`. Identify OS, architecture, executable locations, available package managers, installed harness versions and active project settings. Check `go version`, `go env GOWORK GOPROXY GOSUMDB` and the pinned toolchain. Check the container runtime and kubectl client without contacting a default cluster.
2. Inspect existing binary versions and Go build metadata with `go version -m`. Reuse compatible installations. Run `make -C modules/operator dev-tools` for the six Go tools. It checks the local package path and version and installs missing or mismatched tools into .tools/bin using versioned Go installs with checksum verification. The target continues with independent installations, reports each failed package and exits nonzero if any failed. Record those failures. Continue with Graphify and verification of available tools even when the target fails. Skip only dependent checks and mark them NOT VERIFIED. Preserve unrelated tools. The installer refuses an occupied path unless it is an executable of the expected Go package with version metadata. Report collisions and leave unknown files, directories and links in place. Use a separate empty installation directory if necessary. For an interrupted install, inspect the error and resume only missing work. Do not disable integrity checks. To check installer changes, run `python3 -B scripts/test-dev-tools.py` from the repository root.
3. Use the repository-local binaries explicitly or prepend .tools/bin to the current session PATH. Check gopls version and help mcp, staticcheck -version, govulncheck -version, kind version, gotestsum --version and dlv version. For Graphify check `graphify --version` and the isolated distribution. If missing, use the pinned command in the dependency guide. Do not run Graphify install, hooks, watchers or its MCP server.

## Register Gopls

Use the [official stdio server](https://go.dev/gopls/features/mcp). The shared launcher runs gopls mcp from modules/operator. Start sessions at the repository root. Check for a matching server first. Preserve unrelated entries. Repair only the project's own registration. Never overwrite an existing server with a different purpose or change global trust and telemetry.

- [Claude Code](https://code.claude.com/docs/en/mcp) uses `claude mcp get gopls`. If absent run `claude mcp add --scope local --transport stdio gopls -- python3 scripts/gopls-mcp.py`.
- [Codex](https://developers.openai.com/codex/mcp/) uses the project-local .codex/config.toml. Add the table below only if absent. For an existing project registration using this launcher, set required to false. Leave unrelated servers alone. Gopls is optional and an unavailable server must not prevent ordinary sessions. Check `codex mcp get gopls` and a fresh session. If project discovery is unavailable, pass the same settings explicitly for that session using `codex -c 'mcp_servers.gopls.command="python3"' -c 'mcp_servers.gopls.args=["scripts/gopls-mcp.py"]' -c mcp_servers.gopls.required=false -c mcp_servers.gopls.startup_timeout_sec=60`. The CLI's global registration is unnecessary.
- [OpenCode](https://opencode.ai/docs/mcp-servers/) uses `opencode mcp list`. For V2 check the project configuration under mcp.servers in opencode.json or opencode.jsonc before running `opencode mcp add gopls -- python3 scripts/gopls-mcp.py`. Do not use --global. If initialization is duplicated, use the documented legacy protocol for this server only.
- Other clients can register the same stdio command through their documented project mechanism. Adapt the Python executable to the installed environment. No network listener is needed.

```toml
[mcp_servers.gopls]
command = "python3"
args = ["scripts/gopls-mcp.py"]
required = false
startup_timeout_sec = 60
```

Verify available servers in a new session. If Gopls is missing or fails, record the failure, continue unrelated work and use the Go fallbacks below. A tool listing may be incomplete. Confirm actual calls. Call go_workspace for modules/operator, then go_package_api on github.com/mirzawho/paas-engine/modules/operator/tests/integration/v1alpha1. Check the actual type declaration or references. If the client cannot see the server, inspect its config and connection state before retrying. Respect pending trust or permission prompts. Report direct stdio and native invocation separately. Use go doc, go list, source, go test and go vet as fallbacks.

## Verify and report

Use [go-development](../go-development/SKILL.md) for a bounded local Graphify query. Use [testing](../testing/SKILL.md) for gotestsum and the disposable kind procedure, [security-review](../security-review/SKILL.md) for the source scan and [debugging](../debugging/SKILL.md) for a disposable Delve probe. Run staticcheck ./... and govulncheck ./... from modules/operator with the pinned Go toolchain. Check actual failures and scanner scope. Do not repeat expensive tests without a changed input.

Report each tool's version, location, installation, configuration and operation as PASS, FAIL or NOT VERIFIED with evidence and limitations. Include missing services, permissions and unresolved findings. Keep logs and credentials out of Git. A setup result grants no product task, release or stage authority.
