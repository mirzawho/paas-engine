---
name: readme-writing
description: Create, edit, review or translate the repository's top-level README.md and its language editions only.
---

# Write for a first visit

Use [technical-writing](../technical-writing/SKILL.md), the [writing guide](../../../docs/writing-style.md) and [glossary](../../../docs/glossary.md). Verify claims against the current implementation, delivery evidence and installation guide.

- Open with the project name, what readers can do today and the candidate's status. Put installation or quickstart and documentation links within easy reach. Keep procedures in guides.
- Highlight implemented capabilities. Explain how the Operator runs workloads on Kubernetes. Identify Core, Builder, Registry and the installer as future work.
- Map the guides and technical papers. Link contribution instructions and the license.
- Borrow navigation ideas from [oh-my-cpa](https://github.com/WizisCool/oh-my-cpa/blob/main/README.md) without copying its layout or branding. Prefer short sections in GitHub-flavored Markdown. A small centered header is optional. Use badges sparingly and verify their CI, license or release destinations. Omit unsupported claims, metrics, demos and screenshots.
- Keep English `README.md` canonical. Follow [localization](../../../docs/localization.md) for reviewed `README.<BCP-47-tag>.md` editions. Put language names in their own language near the top. Link only existing reviewed editions, including English, consistently across files. Check source commits and flag stale translations.
- Check links, alt text and GitHub rendering at mobile width in light and dark themes. Report broken paths, misleading claims and unchecked details.
