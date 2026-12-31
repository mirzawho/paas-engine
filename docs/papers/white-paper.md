# White Paper — PaaS Engine

## Abstract

PaaS Engine lets a team run an existing container image on Kubernetes. The team describes the workload in an Application. A trusted administrator decides whether that particular Application may run. The Operator turns those two decisions into Kubernetes resources and reports the result.

The [S02 candidate](../guides/en/installation.md) supports one application container, positive replica counts, CPU and memory requests and limits, optional HTTP probes and an internal Service. It supports protected Stop and Start. The [installation run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) exercised the published image and bundle on disposable single-node kind clusters with Kubernetes 1.37.0 on Linux amd64 and arm64. This is an evaluation baseline. The [Yellow Paper](yellow-paper.md) defines the wider Alpha contract.

## The deployment problem

A developer can change a container image in seconds. Finding out whether Kubernetes actually rolled out that image takes longer. The earlier Pods may still be serving traffic while the new ones fail to start. A successful write to the API server tells the developer very little about that outcome.

An administrator faces a different problem. If an administrator has stopped a workload, a routine configuration change should leave it stopped. Putting a start switch in the same manifest as the image would let a configuration writer undo that decision.

## Motivation and objectives

Give the developer a small description of what should run and the administrator a separate way to control execution. Make the outcome visible using the same Kubernetes tools that both already use. A team should be able to trace a failed rollout back to a particular request and recover by correcting it.

## Design principles

- **Use the cluster’s own mechanisms.** Kubernetes stores the desired state, schedules Pods and manages Deployment rollouts. The Operator checks ownership and reconciles the resources it manages.
- **Keep intent durable.** A restart must preserve the latest configuration and the protected decision to run or stop.
- **Report the current target.** An old healthy Pod cannot prove that an update succeeded. A stop request cannot prove that termination finished.
- **Keep authority explicit.** A configuration change cannot start a stopped workload. The Operator never makes commercial decisions.

## System architecture

| Participant | Responsibility |
| --- | --- |
| Trusted platform administrator | Provision a Project namespace, choose policy and grant scoped access. |
| Trusted provisioner | Create the Application and bind an ApplicationControl to its Kubernetes UID. |
| Configuration writer | Change permitted fields such as the image or replica count. |
| Management identity | Request Start or Stop on an authorized control. |
| Operator | Reconcile owned resources and write the Application's observed status. |
| Kubernetes | Store records, enforce access, schedule Pods, manage rollouts and route Service traffic. |

A Project has one namespace and can contain several Applications. The Operator watches provisioned namespaces and never creates, renames or deletes them. Names can repeat across namespaces. Even in the same namespace, a replacement Application gets a different UID and needs its own control.

Core is planned to own Projects, customer authentication, business authorization, namespace provisioning and secret provisioning. Until then, a trusted administrator handles provisioning. The Operator can reconcile stored intent without a live connection to Core. See the [resource ownership matrix](yellow-paper.md#component-and-resource-ownership).

## Kubernetes execution model

In the baseline, a running Application produces a Deployment. Each replica runs one container. Requests reserve capacity for scheduling. Limits constrain consumption. A worker can omit the port. A web application can declare a port and receive a ClusterIP Service for traffic inside the cluster.

Kubernetes uses a rolling update for changes to the Pod template. Scaling alone changes the number of replicas. Optional startup and readiness probes check HTTP paths on the declared port. Without an application readiness probe, a ready Deployment alone cannot establish HTTP health.

The Alpha design also covers replacement updates, private registry references, environment configuration, single-domain Ingress and opt-in application TLS. These features are outside the baseline. Replacement accepts downtime. Neither strategy guarantees uninterrupted service.

## Starting and stopping an Application

An Application describes what to run. An ApplicationControl in the Operator namespace records the authorized intent for that exact UID. A missing or invalid control blocks activation and growth. The Operator leaves existing capacity in place while the administrator checks the last authorized decision.

When an administrator requests Stop, the Operator scales an existing owned Deployment to zero even if the application is unhealthy. It waits for the workload to drain before reporting Stopped. The requested replica count and configuration remain. A required Service keeps its identity. Temporary Pod data can disappear. Kubernetes observations cannot guarantee physical process exit on an unreachable node.

An author can change the image or resources while stopped. On Start, the Operator verifies the latest target at zero before restoring the requested count. Readiness refers to both the current Application generation and the control UID and generation. See the [administration guide](../guides/en/administration.md) for the procedure.

## Security and trust

The baseline assumes trusted project administrators. Selecting an image can let a writer run arbitrary code. Namespace boundaries alone do not isolate hostile tenants. A user with direct control over workloads or cluster administration can bypass the management boundary.

Kubernetes permissions restrict who can write each resource. A validating webhook checks the permitted changes. If it is unavailable, the API server rejects the covered writes. The Operator verifies ownership before acting. The workload has no automatic API token. See the [security model](../../SECURITY.md) for the trust assumptions and reporting route.

## Reliability and operation

The Operator reports the requested version’s progress and failures. It does not change the requested configuration or roll back on the user’s behalf. When a rollout stalls, the previous Pods may still serve. Correct the request and check the new target.

For future configuration support, immutable revisions will keep old and new Pods tied to the settings they expect. The baseline exposes manager health and readiness, conditions and logs. The platform owns collection and storage. Metrics, advanced monitoring and diagnostic bundles are planned. A separate administrator check is needed for a control left behind after deletion. See [baseline coverage](yellow-paper.md#baseline-api-coverage). Ordinary removal must preserve workloads, Applications, controls, shared data and the installation namespace.

## Scope and limitations

The Operator runs existing images. Builder and Registry are future components for image builds and hosting. Core and future commercial services own account and billing decisions. The Operator reports execution observations. It does not calculate prices, process payments or manage balances.

Under the [future billing policy](yellow-paper.md#execution-and-billing-boundary), CPU, RAM and network charges stop after confirmed termination. Retained persistent disk remains chargeable. Shared infrastructure can still cost the provider money. Persistent storage products, backups, autoscaling, customer interfaces and commercial services are outside the Alpha.

The [English guides](../guides/en/README.md) describe what you can try today. The [technical evidence](yellow-paper.md#scope-and-validation-limits) distinguishes API-server experiments from workload tests. Neither establishes production capacity, multi-node compatibility or availability guarantees.
