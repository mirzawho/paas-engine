# Localizing the root README and user guides

English is the canonical source. Translate the [root README](../README.md) or practical pages from [the English guide](guides/en/README.md) through an ordinary pull request. Keep the technical papers, API contract and engineering records in English. A community translation should help a reader do the same task safely in their language.

## Add a language edition

1. Choose a [BCP 47 language tag](https://www.w3.org/International/articles/language-tags/). Use a lowercase language code such as `fa` for Persian. Add a region or script only when the content needs it, as in `pt-BR` or `zh-Hant`. Reuse the existing directory for that language.
2. For the root README, use `README.<BCP-47-tag>.md` beside `README.md`, for example `README.fa.md`. For guides, mirror the English page path under `docs/guides/<tag>/`. For example, translate `docs/guides/en/installation.md` to `docs/guides/fa/installation.md`. Begin with a useful page. Create an index only when it helps readers navigate actual translations.
3. Near the title, link the English page and record the full Git commit whose text you translated. Use the exact source revision, even when the translation is published later. Keep this note visible in the target language.
4. For guides, link the reviewed edition from the [documentation index](README.md). For the root README, keep the same language links near the top of every edition. List only existing, reviewed files. Use each language's own name and link back to English from every translation. Point directly to English for an untranslated destination and label the language. Check section links against the destination's actual headings.

For example, a Persian installation page could carry this source note. In that page, link the source label to `../en/installation.md`. Replace the example revision with the commit you actually reviewed.

> منبع انگلیسی · `docs/guides/en/installation.md` · `038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9`

## Translate the meaning

Use natural phrasing and the [glossary](glossary.md). Preserve the actor, order, consequences, units, defaults, warnings and limits of each claim. Keep a request distinct from its completion. For example, a successful Stop request does not establish that every Pod has terminated.

Leave literal API identifiers, Kubernetes kinds, groups, versions, field paths, enum values, code, commands, flags, file paths, resource names, image references and digests unchanged. Translate the explanation around them. If a term is missing, use the English term with a short explanation and propose an equivalent in the pull request. Mark it as proposed until reviewed.

Keep Markdown headings, lists, tables, fences and link targets usable. Preserve the distinction between prerequisites, next steps, optional references and recovery links. Translate diagram labels, captions and text alternatives together. Keep identifiers unchanged and check direction, contrast and readability in the rendered edition. For Persian and other right-to-left languages, use natural right-to-left prose. Put commands and manifests in separate left-to-right code blocks. Keep inline identifiers in backticks. Avoid invisible direction controls in code or copied commands. Check punctuation, numbers, links, table order and copy/paste in the rendered page. Use [direction markup](https://www.w3.org/International/questions/qa-html-dir) only where the renderer supports it.

## Review and maintain

Ask a fluent speaker to review meaning and idiom. Have a technically competent reviewer compare each step, example and expected result with the English revision and actual implementation. One person can cover both responsibilities. Include the source commit, language review, technical checks and any untested examples in the pull request. Run `python3 scripts/check-docs.py` and `git diff --check` from the repository root. Follow the [contribution guide](../CONTRIBUTING.md) for full validation.

When an English page changes, check its translations. In a full checkout, compare the recorded source with the current page. You can update one language at a time. For the installation guide example above, run the following from the repository root. For a root edition, use its recorded commit and `README.md` as the path.

```sh
git diff 038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9 HEAD -- docs/guides/en/installation.md
```

If the source changed, mark the affected edition as outdated until the changes are reviewed. Use a localized notice such as “This translation predates the latest English instructions.” Add a visible note near the title and direct readers to the current English instructions. Do the same if the source revision cannot be verified. For an unsafe procedure, direct readers to the corrected source before any commands. Update the translation and source revision together after review, then remove the notice.
