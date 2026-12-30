# PaaS Engine documentation

## User guides

- [English](guides/en/README.md) explains what is available and how to read a sample Application.

English is the canonical source. For contributing or translating a guide, see the [writing standard](writing-style.md), [localization guide](localization.md) and [glossary](glossary.md).

## Administration

- [Baseline installation](guides/en/installation.md) covers the candidate bundle and protected admission.
- [Provisioning, Stop and Start](guides/en/administration.md) describes the authorized Kubernetes procedure for the baseline.

## Technical papers

- [White Paper](papers/white-paper.md) explains the deployment problem, product goals, architecture and trust model.
- [Yellow Paper](papers/yellow-paper.md) is the canonical technical specification. It separates accepted requirements from implementation proposals and measured behavior.

### Technical appendices

- [Dependencies and verification](papers/appendices/dependencies.md) lists pinned tools, test platforms, checksums and reproducible commands.
- [Operator candidates](papers/appendices/releases.md) describes image identity, registry verification and recovery.
- [ADR 0001 — Application contract](papers/appendices/adr/0001-application-contract.md) explains the API choices and alternatives.
- [ADR 0002 — Configuration revisions](papers/appendices/adr/0002-configuration-revisions.md) explains why the design uses immutable snapshots.
- [ADR 0003 — Schema and admission](papers/appendices/adr/0003-schema-and-admission.md) records the disposable API-server experiment and its limits.

The Operator is under development. See [Contributing](../CONTRIBUTING.md) to run the repository checks.
