# PaaS Engine

**Run an existing container image on Kubernetes and see when your latest change is ready.**

PaaS Engine is a Kubernetes Operator for developers and platform teams. Developers describe a workload in one short manifest. A separate control lets an administrator stop it. Updating the image while it’s stopped leaves it stopped.

**Evaluation only** · Use a disposable cluster with a trusted administrator.

[Documentation](docs/README.md) · [Learn the concepts](docs/papers/white-paper.md) · [Architecture](docs/papers/white-paper.md#system-architecture) · [Contribute](CONTRIBUTING.md)

**Administrator** · [Getting started](#get-started)

**Developer** · [Deploy your first application](docs/guides/en/quickstart.md)

[![Product validation](https://github.com/mirzawho/paas-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/mirzawho/paas-engine/actions/workflows/ci.yml) [![Apache License 2.0](https://img.shields.io/github/license/mirzawho/paas-engine)](LICENSE)

## What you can do today

- **Run a worker or an internal web application.** Set a port for an internal Service.
- **Choose capacity.** Set a positive replica count and CPU and memory requests and limits per replica.
- **Check a rollout.** Add optional HTTP startup and readiness probes. See whether the latest request is ready even when an older version still serves traffic.
- **Stop and start safely.** An authorized manager can stop a workload and check that its Pods have terminated. Start restores the requested capacity with the latest settings.

## How it works

A trusted provisioner creates two Kubernetes records. The **Application** describes what to run. The **ApplicationControl** records whether this instance may run. It points to the Application by namespace, name and Kubernetes UID.

![The Application and its control reach the Operator through the Kubernetes API. The Operator reconciles the Deployment and optional Service, observes the rollout and reports status.](docs/diagrams/reconciliation.svg)

The **Operator** checks both records and keeps the Deployment and optional Service in sync. Kubernetes schedules the Pods and routes traffic. The Operator reports readiness for the current configuration and control. A manifest alone cannot start a workload.

<a name="try-it-on-a-disposable-cluster"></a>

## Get started

1. **Administrator** · [Install the Operator](docs/guides/en/installation.md) on a disposable cluster. Choose admission trust and verify access before enabling writers.
2. **Developer and provisioner** · [Deploy your first application](docs/guides/en/quickstart.md). The tutorial uses nginx as a sample image. Run two replicas and request the welcome page through the internal Service.

<a name="what-an-application-looks-like"></a>

## Documentation

- [Configure an Application](docs/guides/en/application.md) · Choose an image, resources, probes and capacity. See the [minimal example](docs/guides/en/application.md#start-with-a-worker).
- [Manage Start and Stop](docs/guides/en/administration.md) · Verify the instance, request a change and confirm the result.
- [Troubleshoot a workload](docs/guides/en/troubleshooting.md) · Trace a rejected write, a stalled rollout or a missing response.
- [Technical reference](docs/README.md#reference) · Find the API contract, security model and [candidate evidence](docs/papers/appendices/releases.md).

<a name="beyond-the-baseline"></a>

## Roadmap

The Operator is available for evaluation. **Core** for project management, **Builder** for image builds and **Registry** for hosting images are planned. The [Alpha specification](docs/papers/yellow-paper.md) also covers future environment configuration, public routes and application HTTPS.

## Contribute

[Contribution guide](CONTRIBUTING.md) · [Report a security issue](.github/SECURITY.md) · [Apache License 2.0](LICENSE)
