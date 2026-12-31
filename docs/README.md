# PaaS Engine documentation

Run an existing image on Kubernetes. The Operator manages the rollout and reports readiness. An Application describes the workload. A separate ApplicationControl lets an authorized management identity stop it without losing its configuration.

> [!IMPORTANT]
> Use a disposable cluster with trusted administrators. The evaluation requires protected admission and separate permissions for configuration and lifecycle changes.

<a name="user-guides"></a>

## Learn

[How the Operator works](papers/white-paper.md) explains why an Application needs a control and how Kubernetes runs the workload. [Follow the learning path](guides/en/README.md) if you’re new to the project.

## Get started

1. **Administrator** · [Install the Operator](guides/en/installation.md) on a disposable cluster. Verify access before enabling Project writers.
2. **Developer and provisioner** · [Deploy your first application](guides/en/quickstart.md). Check readiness and get a response through the internal Service.

## Use the Operator

[Configure an Application](guides/en/application.md) to run a worker or a web service. Choose a replica count, CPU and memory, and optional HTTP probes.

<a name="administration"></a>

## Operate a workload

- **Trusted provisioner** · [Create an Application and bind its control](guides/en/administration.md#provision-a-new-instance).
- **Authorized management identity** · [Stop and verify drain](guides/en/administration.md#stop-and-verify-drain) or [start with the latest settings](guides/en/administration.md#start-with-the-latest-settings). [Recover a missing control](guides/en/administration.md#recover-a-missing-or-stale-control) with a trusted provisioner.
- **Troubleshooting** · [Diagnose a failed rollout](guides/en/troubleshooting.md) or [investigate a missing response](guides/en/troubleshooting.md#a-ready-workload-has-no-http-response).
- [Check for a retained control](guides/en/quickstart.md#check-for-a-retained-control) after deleting an Application. Ask an administrator to review any orphan.

<a name="technical-papers"></a>

## Reference

[Supported fields](papers/yellow-paper.md#baseline-api-coverage) · [Alpha contract](papers/yellow-paper.md) · [Validation limits](papers/yellow-paper.md#scope-and-validation-limits)

[Security model](../SECURITY.md) · [Report a vulnerability privately](../.github/SECURITY.md)

### Technical appendices

- [Tools and test environments](papers/appendices/dependencies.md)
- [Image and installation evidence](papers/appendices/releases.md)
- [Application design](papers/appendices/adr/0001-application-contract.md)
- [Configuration revisions](papers/appendices/adr/0002-configuration-revisions.md)
- [Schema and admission experiments](papers/appendices/adr/0003-schema-and-admission.md)
- [Evaluation installer and admission trust](papers/appendices/adr/0004-evaluation-installer.md)

<a name="contributing"></a>

## Contribute

[Make a change](../CONTRIBUTING.md) · [Engineering workflow](engineering.md) · [Translate a guide](localization.md)

For documentation, use the [writing guide](writing-style.md), [glossary](glossary.md) and [reader map](reader-map.md).
