# White Paper — PaaS Engine

[Documentation home](../README.md) · [English guides](../guides/en/README.md)

## Abstract

PaaS Engine Operator is an open-source Kubernetes controller for running existing container images. A user describes the workload in one namespaced Application. Kubernetes stores the request and the Operator reports what happens.

The [accepted S02 correction](yellow-paper.md#baseline-api-coverage) uses ordinary Kubernetes access and native scaling. The replacement evaluation candidate is pending. The [earlier evaluation](appendices/releases.md#fixed-evaluation-snapshot) required a separate control and custom writer groups.

## The deployment problem

A developer can change a container image in seconds. Finding out whether Kubernetes actually rolled out that image takes longer. The earlier Pods may still be serving traffic while the new ones fail to start. A successful write to the API server tells the developer very little about that outcome.

## Motivation and objectives

Give developers one manifest for the image, resources and replica count. Let administrators use Kubernetes permissions to decide who can change it. Make progress and failure visible through the same tools that submitted the request.

## Design principles

- **Use the cluster’s own mechanisms.** Kubernetes stores the desired state, schedules Pods and manages Deployment rollouts. The Operator checks ownership and reconciles the resources it manages.
- **Keep intent durable.** After a restart, read the current Application and its owned resources from Kubernetes.
- **Report the current target.** An old healthy Pod cannot prove that an update succeeded. A stop request cannot prove that termination finished.
- **Keep authority explicit.** A writer who can update the Application can change the count. A narrower grant can allow scaling alone.

## System architecture

A trusted administrator prepares a namespace and grants access. Several Applications can share it. The Operator watches existing and new namespaces and leaves their lifecycle to the cluster administrator. Names can repeat across namespaces.

The API server authenticates the caller, checks Kubernetes permissions and sends covered writes to a validating webhook. The Operator compares the stored Application with its owned resources. This repeated process is **reconciliation**. Kubernetes rolls out Pods and routes internal traffic. The Operator reports observed replicas and conditions on the Application.

The Operator works independently of Core, Builder and Registry. A platform can use Core to manage Projects and submit authorized requests through Kubernetes. See the [resource ownership matrix](yellow-paper.md#component-and-resource-ownership).

## Kubernetes execution model

In the S02 design, an Application with a positive count produces a Deployment. Each replica runs one container. Requests reserve capacity for scheduling. Limits constrain consumption. A worker can omit the port. A web application can declare a port and receive a ClusterIP Service for traffic inside the cluster. The Service provides no public route or network isolation guarantee.

Kubernetes uses a rolling update for changes to the Pod template. Scaling alone changes the number of replicas. Optional startup and readiness probes check HTTP paths on the declared port. Without an application readiness probe, a ready Deployment alone cannot establish HTTP health.

The Alpha design also covers replacement updates, private registry references, environment configuration, single-domain Ingress and opt-in application TLS. These features are outside the baseline. Replacement accepts downtime. Neither strategy guarantees uninterrupted service.

## Starting and stopping an Application

The [one-manifest example](yellow-paper.md#examples) shows how to apply, inspect, scale and delete an Application. Omitting replicas on creation requests one copy. Scaling to zero requests a stop, even during an unhealthy rollout. A positive count requests execution. Each start specifies its count.

The Operator keeps the existing Deployment and required Service. It scales the Deployment to zero, checks all owned ReplicaSets and waits for every owned Pod, including terminating Pods, to disappear. Only then can it report Stopped for the current generation. An Application created at zero starts no Pods. Temporary Pod data can disappear. Kubernetes observations cannot guarantee physical process exit on an unreachable node.

An author can change the image or resources while keeping replicas at zero. After an applied stop, even if a start arrives during drain, the Operator verifies the latest template at zero before scaling up. Applying a manifest with positive replicas can resume execution. Check the [apply and scale rules](yellow-paper.md#replicas-and-scaling) before reusing a saved file.

## Security and trust

The design assumes trusted namespace administrators. Choosing an image lets a writer run code. Namespace boundaries alone do not isolate hostile tenants. Restrict direct access to managed workloads and grant only the Kubernetes operations each identity needs.

The webhook checks technical constraints and the API server rejects covered writes if it cannot reach the webhook. The Operator checks controller ownership and the Application UID before acting. Workloads have automatic API token mounting disabled. See the [security model](../../SECURITY.md) for trust assumptions and the reporting route.

## Reliability and operation

The Operator reports the requested version’s progress and failures. It does not change the requested configuration or roll back on the user’s behalf. When a rollout stalls, the previous Pods may still serve. Correct the request and check the new target.

Future immutable configuration revisions will keep old and new Pods tied to the settings they expect. The baseline covers manager health and readiness, conditions and logs. The platform owns collection and storage. Metrics, advanced monitoring and diagnostic bundles are planned. Ordinary removal must preserve workloads, Applications, shared data and the installation namespace.

## Scope and limitations

Business systems decide which customer requests can reach their API or Kubernetes. They own customer authorization, subscriptions, wallets, billing and commercial scheduling. The Operator reports execution observations. Core can coordinate technical requests without becoming a runtime dependency.

Persistent storage products, backups, autoscaling, customer interfaces and commercial services are outside the Alpha.

The [historical installation run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) exercised the earlier image and bundle on disposable single-node kind clusters with Kubernetes 1.37.0 on Linux amd64 and arm64. The [validation matrix](yellow-paper.md#required-lifecycle-validation) specifies the evidence still needed for the corrected lifecycle. Production capacity, multi-node compatibility and availability guarantees require separate evidence.
