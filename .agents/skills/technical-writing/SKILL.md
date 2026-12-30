---
name: technical-writing
description: Write, edit, review or translate PaaS Engine documentation, tutorials, how-to guides, explanations, READMEs, contribution guides, issues, pull requests and release notes. Use for clarity, technical accuracy, terminology and localized user guides.
---

# Write for the reader

1. Identify the reader, their Kubernetes knowledge and the decision or task that brought them here. Read the [writing guide](../../../docs/writing-style.md). Choose a tutorial, how-to guide, reference or explanation that fits the goal.
2. Check the current source, schema, examples, tests and delivery evidence for the revision described. Compare with the [Yellow Paper](../../../docs/papers/yellow-paper.md) and relevant decisions. Separate tested behavior from accepted design, experiments, plans and unknowns.
3. Lead with the outcome. Explain unfamiliar concepts at first use. Give prerequisites, permissions and context before commands. Use real inputs, observable results and safe recovery steps. Preserve authorization and identity checks.
4. Check the [glossary](../../../docs/glossary.md). For translation or language review, also use the [localization guide](../../../docs/localization.md). Check the English revision, protected literals and language review. Flag outdated pages.
5. Read the result as the intended audience. Check the rendered links, examples and language. From the repository root run `python3 scripts/check-docs.py` and `git diff --check`. Follow the [contribution guide](../../../CONTRIBUTING.md) for delivery checks.

Return the revised text or a review with the location, reader impact, evidence and a focused correction for each finding. Report what you checked and what remains unverified.
