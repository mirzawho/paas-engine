---
name: technical-writing
description: Design, write, edit, review or translate technical documentation, guides, references, explanations, issues, pull requests and release notes. For the top-level README also use readme-writing.
---

# Design the reader's path

Use the [writing guide](../../../docs/writing-style.md). Scale the work to the change.

1. **Audience.** Identify the reader, prior knowledge, question and desired outcome.
2. **Knowledge.** Trace the relevant concepts, prerequisites and limits to the [contract](../../../docs/papers/yellow-paper.md), decisions and implementation. Distinguish current behavior from plans.
3. **Information architecture.** Choose the page type and canonical topic owner. For a redesign, map audience routes, prerequisites, next steps, references and recovery. Review the blueprint before rewriting.
4. **Page design.** Sketch the reading order. Match headings, lists, examples and visuals to the task. Explain relationships where they first matter.
5. **Writing.** Lead with the goal. Keep essential actions together. Name the actor, context, inputs, safety checks, expected result and recovery. Use the [glossary](../../../docs/glossary.md) and [localization rules](../../../docs/localization.md).
6. **Technical verification.** Check source, schema, examples and actual evidence. Run `python3 scripts/check-docs.py` and `git diff --check` from the root. Follow [Contributing](../../../CONTRIBUTING.md).
7. **Reader review.** Inspect rendered pages in narrow and wide layouts and both themes. Have an independent reader start cold. Record answers, paths, confusion, corrections and unverified details. Label agent simulations.

Return the revised text or a review with locations, reader impact, evidence and focused corrections.
