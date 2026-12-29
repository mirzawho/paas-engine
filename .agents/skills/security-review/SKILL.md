---
name: security-review
description: Review Kubernetes authorization, sensitive data, dependency integrity or installation and removal risks.
---

# Trace enforcement

Read the [security invariants](../../../docs/papers/yellow-paper.md#security-and-operational-invariants), [security policy](../../../.github/SECURITY.md), applicable issue and actual enforcement code. From the root inspect `git diff "$base" "$head"` and `git ls-files .github/workflows` for the reviewed revisions.

Trace each identity from request to authorization, admission, reconciliation and cleanup. Test allowed and forbidden operations with distinct credentials in a disposable environment. RBAC cannot restrict an arbitrary patch to one field. Namespace equality is not tenant isolation. Check owner UID, status writes, host access, credentials, privilege escalation, fail-closed installation and safe removal. Preserve workload and data on ordinary uninstall. Review logs, Events, artifacts and diagnostics for sensitive content.

Review module changes with `GOTOOLCHAIN=go1.27.5 go mod verify` inside modules/operator. Use `govulncheck ./...` when available for dependency or release review. Check pinned actions, image digests, integrity and publication authority. A policy statement is not enforcement. Report observed defects, exposure, reproduction and focused fixes separately from risks and unverified controls. Use private vulnerability reporting.

Use the [pinned scanner](../setup-tooling/SKILL.md) with the module's Go toolchain. Record `govulncheck -version`, `govulncheck ./...`, exit status, database date and scope. Distinguish reachable calls from module-only findings. Default source scans exclude test files. Use `govulncheck -test ./...` when test dependencies matter. A failed or incomplete scan is unverified. Do not upgrade unrelated dependencies to hide a finding.
