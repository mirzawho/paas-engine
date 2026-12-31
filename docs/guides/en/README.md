# PaaS Engine guides

[Documentation home](../../README.md)

Bring an existing container image. For this evaluation, work with a trusted administrator on a disposable Kubernetes cluster. The Operator manages the rollout and reports whether the requested version is ready.

## Your first deployment

![From two records to a verified installation, then a first deployment and everyday operation](../../diagrams/learning-path.svg)

1. **Learn** [how the Operator works](../../papers/white-paper.md). A trusted provisioner creates the Application and binds an ApplicationControl to it. The Application describes the workload. The control records permission to run.
2. **Prepare** with your cluster administrator. [Install the Operator](installation.md) and verify admission and permissions before enabling writers.
3. **Deploy** [your first application](quickstart.md) with a trusted provisioner. Follow the workload to readiness and test its internal Service.
4. **Use and operate** the workload. Pick your next task below.

## Already set up?

- **Developer** · [Configure the workload](application.md). Choose a worker or an internal web application and set its resources.
- **Authorized management identity** · [Check the instance before Start or Stop](administration.md#identify-an-existing-instance). Verify both identities before the conditional request.
- **Troubleshooter** · [Find the failure](troubleshooting.md). Start with the latest request and check what Kubernetes observed.

## How many copies would run?

See [running capacity](application.md#choose-the-running-capacity) for replicas and resource reservations. Try the [scaling exercise](quickstart.md#try-a-change) after the first deployment.
