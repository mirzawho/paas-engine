---
name: release
description: Check a release candidate, immutable image, installation assets, upgrade or uninstall under explicit release authority.
---

# Verify release identity

Read the release issue, human decision, [dependency record](../../../docs/papers/appendices/dependencies.md) and current workflows. From the root use `git ls-files .github/workflows` and `gh release view "$tag" --json tagName,targetCommitish,assets,isPrerelease` for the selected version. The current repository only validates PRs. Do not invent publication commands or assets.

Check the approved version and exact source revision, trusted CI producer, immutable index and platform digests, manifests, installer and published integrity evidence. Verify each downloaded asset against the trusted release record before executing it. Test explicit context, prerequisites, repeat installation, upgrade and ordinary removal in disposable environments. Verify workload and data retention. Keep destructive purge separate.

Report the candidate identity, verification commands, observed outcomes and missing evidence. Publication requires the explicit human release decision and trusted CI. A merged PR or a passing build grants no release or production access.

For the selected candidate, run the [source vulnerability check](../security-review/SKILL.md) against modules/operator. Record the scanner, database date, scope, reachable findings and limitations. A source scan cannot certify a published binary or image. Preserve independent artifact verification and release authorization.
