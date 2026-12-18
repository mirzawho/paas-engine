# PaaS Engine

PaaS Engine's implemented Phase 1 component is an **Application Operator** for
Kubernetes. Describe an existing container image in an `Application` YAML file;
the Operator maintains its Deployment, environment configuration, and optional
Service and HTTP Ingress, and reports rollout status.

The API is `paas.mhmirzaei.ir/v1alpha1`. It runs prebuilt images: source builds,
a Builder/Core/Registry platform, application HTTPS, and autoscaling are not
implemented by this Operator. Phase 1 implementation is not a claim that the
whole platform or every delivery requirement is complete.

## Getting started

Read the [Operator user guide](docs/operator.md) for prerequisites, the nginx
tutorial, and the complete field reference. Check the
[Releases page](https://github.com/mirzawho/paas-engine/releases) for available
versioned packages.

Installation requires a matching manifest, Operator image archive, metadata,
and checksums, plus administrator-approved cluster access. The current package
targets Linux/ARM64 nodes and requires importing the Operator image into each
eligible node's runtime; applying a manifest alone is not enough. The guide still
marks its installation procedure as a draft. A published package alone does not
establish a verified fresh-install walkthrough or compatibility with your cluster.

HTTP access additionally needs an independently installed Ingress Controller and
hostname routing. The Operator's `Ready` condition reports the current rollout,
not external HTTP reachability or application health.

## Development and contributions

- [Operator module](modules/operator/) — source and module-specific documentation.
- [Application samples](modules/operator/config/samples/) — existing-image examples.
- [Contributing](CONTRIBUTING.md) — development setup, checks, bug reports,
  feature proposals, and pull requests.

## License

PaaS Engine is licensed under the [Apache License, Version 2.0](LICENSE)
(`Apache-2.0`).
