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
tutorial, and the complete field reference. The standard source-generated
package explicitly selects `--all-namespaces`: Applications in existing and
future namespaces need no Operator allowlist, namespace label, registration, or
bootstrap rerun. Users still need Kubernetes permissions to create namespaces,
manage Applications, and use environment sources. Cluster-wide Operator access
is broader than restricted scope and is not a tenant-isolation guarantee;
generated resources and `baseEnv` references remain namespace-local.

Installation requires a matching manifest, Operator image archive, metadata,
and checksums, plus administrator-approved cluster access. Generate a new matching
source package as described in the guide, selecting its image, source revision,
node platform, and IngressClass explicitly. Import the Operator image into every
eligible node's runtime; applying a manifest alone is not enough. The Operator
does not create or adopt user namespaces automatically. Existing-installation
upgrades/migrations are out of scope: stop rather than applying over an existing
install. Explicit restricted `--namespaces` compatibility does not silently widen
scope; missing or conflicting scope is invalid.

The pinned public `operator-v0.1.0` assets on the
[Releases page](https://github.com/mirzawho/paas-engine/releases) are a
**historical restricted-release alternative**, not the cluster-wide source
package. Historical validation does not establish issue #34 acceptance; no
issue #34 live-cluster or current CI success is claimed here.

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
