# Contributing

Start with a task you can reproduce. For example, try a guide on a disposable cluster and note the first step where the result differs from the instructions. For an Operator change, find the behavior in the accepted contract and its tests before editing.

Use English for code, comments, tests, issues, pull requests and canonical documentation. We welcome reviewed translations of the root README and user guides. For a suspected vulnerability, follow the [private reporting instructions](.github/SECURITY.md) before sharing any details.

- **Developers** can start with the Operator in `modules/operator`. The API types are in `api/v1alpha1`, and the reconciliation code is in `internal/controller`. Use the [baseline coverage](docs/papers/yellow-paper.md#baseline-api-coverage) to check which fields are available. Read the [White Paper](docs/papers/white-paper.md) and [Yellow Paper](docs/papers/yellow-paper.md) before changing the contract. Discuss compatibility or security changes in a product issue. Keep the specification in the Yellow Paper and put supporting rationale and evidence in its appendices.
- **Documentation contributors** can start with the [English guides](docs/guides/en/README.md). Check the actual sample or command before describing its result. Follow the [writing standard](docs/writing-style.md) and [glossary](docs/glossary.md). Show readers how to recognize success and recover from a failure.
- **Translators** can mirror an English guide in `docs/guides/<language>/`. Follow the [localization guide](docs/localization.md), record the English source revision and include language and technical review in the pull request.

When creating, editing, reviewing or translating the root README or a language edition, follow [readme-writing](.agents/skills/readme-writing/SKILL.md) and the [localization rules](docs/localization.md). The same guidance applies to human and agent-assisted contributions.

For agent-assisted work, follow the [portable engineering workflow](docs/engineering.md).

## Local checks

Use a Git checkout, Make, Go 1.27.5 and Python 3 with PyYAML 6.0.3. The first run downloads pinned tools and disposable Kubernetes binaries. Start with the documentation checker for a prose change. Run the full checks before submitting a pull request. These commands run from the repository root.

```sh
make help
python3 scripts/check-docs.py
make check
git diff --check
```

The [pull request workflow](.github/workflows/ci.yml) runs the same checks against the proposed commit and checks whitespace against the merge base. The checks cover Markdown links, fixture syntax, module integrity, Go vet, generated files and the disposable API-server experiments. The API server can exercise admission but cannot run Pods. Workload tests use a separate disposable cluster. The [dependency guide](docs/papers/appendices/dependencies.md) explains how to rerun individual checks.

The invalid examples are intentionally well-formed documents. The schema under `modules/operator/tests/integration` exists only for tests. Do not install it in a cluster.

## Issues

Use the [issue chooser](https://github.com/mirzawho/paas-engine/issues/new/choose) for public reports. Choose **Bug report** for a failure, **Feature request** for a new capability, **Enhancement** for an existing feature, **Documentation** for a page or example, **Performance** for a measured regression, or **Technical task** for bounded engineering work. Use a blank issue for other public questions.

Follow the [security policy](.github/SECURITY.md) for a suspected vulnerability. Keep details private.

## Pull requests

GitHub fills the default [pull request template](.github/pull_request_template.md) from the default branch. To select a specific template, append `?template=documentation.md` to the pull request creation URL, or use `&template=documentation.md` if the URL already has a query. Replace the filename with the appropriate template.

- [Feature](.github/PULL_REQUEST_TEMPLATE/feature.md) for new behavior.
- [Bugfix](.github/PULL_REQUEST_TEMPLATE/bugfix.md) for a reproducible defect.
- [Refactor](.github/PULL_REQUEST_TEMPLATE/refactor.md) for an internal change that preserves behavior.
- [Documentation](.github/PULL_REQUEST_TEMPLATE/documentation.md) for guides, papers and examples.
- [Performance](.github/PULL_REQUEST_TEMPLATE/performance.md) for measured improvements.
- [Maintenance](.github/PULL_REQUEST_TEMPLATE/maintenance.md) for tooling, dependencies and repository upkeep.

With GitHub CLI, use `gh pr create --template documentation.md` and complete the resulting body. For a prepared description, use `gh pr create --body-file path/to/description.md`.

Work on a topic branch and open a focused pull request. Include behavior tests for code changes. Keep examples, generated files and documentation consistent with the code. Explain new dependencies and changes to public behavior. List the tested commit, commands, results and any gaps. Request independent review of the current revision and rerun affected checks after edits.

Use synthetic data and disposable test environments. Keep credentials, kubeconfigs, private configuration and application data out of commits, logs and reports.
