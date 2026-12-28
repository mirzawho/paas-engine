# Contributing

Use English for code, comments, documentation, tests, issues and pull requests. Read the [White Paper](docs/papers/white-paper.md) and [Yellow Paper](docs/papers/yellow-paper.md) before changing the contract. Keep practical documentation under `docs/guides/<language>/`. Maintain one technical specification in the Yellow Paper and put rationale and evidence in its appendices. Discuss compatibility or security changes in a product issue.

## Local checks

Use a Git checkout, Make, Go 1.27.5 and Python 3 with PyYAML 6.0.3. The first run downloads pinned tools and disposable Kubernetes binaries. From the repository root run

```sh
make help
make check
git diff --check
```

The [pull request workflow](.github/workflows/ci.yml) runs the same checks against the proposed commit and checks whitespace against the merge base. The checks cover Markdown links, fixture syntax, module integrity, Go vet, generated files and the disposable API-server experiments. The [dependency guide](docs/papers/appendices/dependencies.md) explains how to rerun individual checks.

The invalid examples are intentionally well-formed documents. The schema under `modules/operator/tests/integration` exists only for tests. Do not install it in a cluster.

## Changes

Work on a topic branch and open a focused pull request. Include behavior tests for code changes. Keep examples, generated files and documentation consistent with the code. Explain new dependencies and changes to public behavior. List the tested commit, commands, results and any gaps. Request independent review of the current revision and rerun affected checks after edits.

Use synthetic data and disposable test environments. Keep credentials, kubeconfigs, private configuration and application data out of commits, logs and reports. Report suspected security vulnerabilities privately to the maintainers.
