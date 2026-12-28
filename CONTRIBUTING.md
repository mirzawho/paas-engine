# Contributing

Use English for code, comments, documentation, tests, issues and pull requests. Check the [architecture](docs/architecture.md) and [Application API](docs/specifications/application-api.md) before changing the contract. Discuss compatibility or security changes in a product issue.

## Local checks

Use Git, Make, Go 1.27 and Python 3 with PyYAML 6.0.3. From the repository root run

```sh
make help
make check
git diff --check
```

The [pull request workflow](.github/workflows/ci.yml) runs the [same checks](#validation-example) against the proposed commit and checks whitespace against the merge base. The job checks local Markdown links, parses synthetic fixtures and reads the Go module metadata. When new Go packages or generated output are added, include the corresponding tests and generation checks in the same change.

The module path should be `github.com/mirzawho/paas-engine/modules/operator`. Parsing the fixtures checks syntax only. The invalid examples are intentionally well-formed documents. There are no Go packages or API-server tests yet.

## Changes

Work on a topic branch and open a focused pull request. Include behavior tests for code changes. Keep examples, generated files and documentation consistent with the code. Explain new dependencies and changes to public behavior. List the tested commit, commands, results and any gaps. Request independent review of the current revision and rerun affected checks after edits.

Use synthetic data and disposable test environments. Keep credentials, kubeconfigs, private configuration and application data out of commits, logs and reports. Report suspected security vulnerabilities privately to the maintainers.
