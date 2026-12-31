# PaaS Engine documentation

The S02 candidate runs existing images on Kubernetes in a trusted, disposable environment. Start with the [English guides](guides/en/README.md) or choose a task below.

## User guides

- [Run nginx](guides/en/quickstart.md) on an installed Operator. Check the current rollout and get an HTTP response through the internal Service.
- [Configure an Application](guides/en/application.md) with the supported image, resource, replica, port and probe fields.
- [Troubleshoot a workload](guides/en/troubleshooting.md) by checking the current request, conditions and Pod events.

## Administration

- [Install the candidate](guides/en/installation.md) using the reviewed bundle, administrator-supplied certificates and protected admission.
- [Provision, stop and start an Application](guides/en/administration.md) with separate authorized identities. Verify the binding, drain and resumption.
- [Check a retained control](guides/en/quickstart.md#check-for-a-retained-control) after deleting the tutorial Application. Automatic orphan cleanup is still planned.
- [Review the security model](../SECURITY.md) and [report a suspected vulnerability privately](../.github/SECURITY.md).

## Technical papers

- [White Paper](papers/white-paper.md) explains why configuration and lifecycle control are separate and how the Operator works with Kubernetes.
- [Yellow Paper](papers/yellow-paper.md) defines the Alpha contract. Start with [baseline coverage](papers/yellow-paper.md#baseline-api-coverage) for available fields and [validation limits](papers/yellow-paper.md#scope-and-validation-limits) for the evidence.

### Technical appendices

- [Dependencies and verification](papers/appendices/dependencies.md) lists pinned tools, test platforms, checksums and commands.
- [Operator candidates](papers/appendices/releases.md) explains how to verify image identity and recover an interrupted publication.
- [ADR 0001 — Application contract](papers/appendices/adr/0001-application-contract.md) records the API choices and alternatives.
- [ADR 0002 — Configuration revisions](papers/appendices/adr/0002-configuration-revisions.md) explains the planned immutable snapshots.
- [ADR 0003 — Schema and admission](papers/appendices/adr/0003-schema-and-admission.md) records the original API-server experiment and its limits.

## Contributing

Follow [Contributing](../CONTRIBUTING.md) to run local checks and submit a change. For agent-assisted work, see the [engineering workflow](engineering.md).

English is canonical. Use the [writing guide](writing-style.md) and [glossary](glossary.md) when editing. The [localization guide](localization.md) covers reviewed translations of the root README and user guides.
