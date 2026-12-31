# PaaS Engine

Run an existing container image on Kubernetes with a short Application manifest. The Operator manages the rollout and reports whether the requested version is ready. Administrators can stop and start the workload separately.

[![Product validation](https://github.com/mirzawho/paas-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/mirzawho/paas-engine/actions/workflows/ci.yml) [![Apache License 2.0](https://img.shields.io/github/license/mirzawho/paas-engine)](LICENSE)

**S02 candidate · Evaluation only**

[Install the Operator](docs/guides/en/installation.md) · [Deploy your first application](docs/guides/en/quickstart.md) · [Troubleshooting](docs/guides/en/troubleshooting.md) · [Documentation](docs/README.md) · [Architecture](docs/papers/white-paper.md) · [Contributing](CONTRIBUTING.md)

## Try it on a disposable cluster

A trusted administrator can [prepare a disposable cluster](docs/guides/en/installation.md#prepare-the-cluster), download and verify the evaluation installer and choose admission trust. Use the guide to check permissions and live admission before provisioning an Application.

The [native evaluation](https://github.com/mirzawho/paas-engine/actions/runs/53036582265) used single-node kind clusters running Kubernetes 1.37.0 on Linux amd64 and arm64. This is a fixed candidate for trusted administrators. The production release is planned separately.

## What an Application looks like

This [minimal example](modules/operator/config/samples/application_minimal.yaml) requests one nginx replica in an existing Project namespace. It omits the port, so the Operator creates no Service.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: project-demo
spec:
  image: nginx
  resources:
    requests:
      cpu: "100m"
      memory: "64Mi"
    limits:
      cpu: "250m"
      memory: "128Mi"
```

A trusted provisioner creates the Application and a separate **ApplicationControl** bound to the Application’s Kubernetes UID. The Operator starts the workload only when the control requests `running`. To see nginx respond, follow the [quickstart](docs/guides/en/quickstart.md). Its two-replica sample adds port 80 and checks HTTP through the internal Service.

## How it works

- **Configure.** Choose an image, CPU and memory requests and limits, and a positive replica count. Add a port for an internal ClusterIP Service and optional HTTP startup and readiness probes. [Supported fields](docs/guides/en/application.md)
- **Run.** The Operator keeps the Deployment in sync with the authorized request. Kubernetes schedules Pods and handles rolling updates. The Operator reports readiness for the current Application and control revisions. [Troubleshooting](docs/guides/en/troubleshooting.md)
- **Stop and start.** An authorized Stop drains the workload and preserves the requested count. Editing the manifest while stopped cannot start it. Start uses the latest settings. [Administration](docs/guides/en/administration.md)

## Beyond the baseline

The [Alpha specification](docs/papers/yellow-paper.md) includes planned environment configuration, registry credentials, selectable deployment strategies, Ingress and optional application HTTPS. Core, Builder and Registry are planned for project management, image builds and hosting.

[Contribute](CONTRIBUTING.md) · [Security and reporting](SECURITY.md) · [Apache License 2.0](LICENSE)
