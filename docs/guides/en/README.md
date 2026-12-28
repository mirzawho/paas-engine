# PaaS Engine user guide

## What is PaaS Engine?

PaaS Engine aims to simplify running a containerized application on Kubernetes. Instead of managing several Kubernetes resources yourself, you describe your application using a small Application manifest.

## Getting started

**Not yet available for installation.** PaaS Engine is currently under development. There is no installable Operator, published image or supported release. Do not apply the experimental CRD or test manifests to a production cluster.

The following example illustrates the intended experience. It is not an installation or deployment command.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
spec:
  image: nginx:stable
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
```

The intended workflow is to install the Operator on a supported Kubernetes cluster, choose an existing container image, describe the application's resources and optional port, and submit the manifest. The Operator will manage the required resources and report whether the application is ready.

Installation, configuration, upgrades and troubleshooting instructions will be published here as the corresponding capabilities become available. There are no supported installation steps to follow today.

## Where to go next

- [Documentation index](../../README.md)
- [White Paper](../../papers/white-paper.md), for a product and architecture overview.
- [Contributing](../../../CONTRIBUTING.md), if you want to run the current source validation checks.
