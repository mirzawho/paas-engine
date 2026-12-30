# White Paper — PaaS Engine

## Abstract

PaaS Engine defines a small application interface for running existing container images on Kubernetes. An application author describes the workload, its configuration and how it should be reached. An Operator translates that intent into Kubernetes resources and reports whether the requested version is running. Kubernetes remains responsible for executing the workload and storing its state.

This paper describes the intended system. The repository contains baseline API types, generated CRDs, contract examples and API-server experiments. The manager serves admission and reconciles a baseline Deployment for a verified running control. Full lifecycle handling and release packaging are still in development. The [Yellow Paper](yellow-paper.md) distinguishes the accepted design from experimental evidence and its limits.

## The deployment problem

A simple web application can require a Deployment, a Service, an Ingress and several configuration objects. Each resource has a separate lifecycle. A change to one can affect the others long after the original request succeeds.

Consider a new image that expects a different configuration. If the rollout stalls, the previous version may still serve traffic. A replacement Pod for that version must receive the configuration it understands. Updating a shared setting in place can break that relationship. A deployment interface should preserve it and explain which version is healthy.

## Motivation and objectives

Application authors need a short description of what to run. Cluster administrators need control over permissions, exposure and operational policy. Both need a way to inspect the same deployment through ordinary Kubernetes tools.

The product vision is a common Application resource for authorized configuration changes. An author can start with a worker and add a network endpoint when needed. A separate client can observe the outcome without maintaining a second account of the workload.

## Design principles

**Keep the interface small.** Express the choices that distinguish applications. Leave cluster policy with administrators and use Kubernetes primitives for execution.

**Make the desired state durable.** The controller should be able to reconstruct its work after a restart from the Application, the protected control and managed resources.

**Protect working deployments.** Keep the configuration of a running version stable. Treat a failed update as a visible result and allow a corrected request to converge.

**Report what can be observed.** Distinguish a stored request from a completed rollout. State the limits of each readiness signal and of the evidence behind compatibility claims.

## System architecture

| Participant | Responsibility |
| --- | --- |
| Core or trusted platform administrator | Provision one Namespace per Project, manage access and policy, and submit authorized configuration and lifecycle intent. |
| Application author or client | Provide an existing image, resources and configuration. Choose whether the application needs a network endpoint. |
| Kubernetes API server | Store the namespaced Application, its status, protected lifecycle intent and the resources used to run it. |
| Application Operator | Observe changes, reconcile owned resources and report the outcome for the requested version. |
| Authorized management identity | Request Start or Stop for a specific Application instance. |
| Kubernetes workload and network controllers | Run Pods, manage rollouts and direct traffic through configured services and routes. |
| Cluster administrator | Set access policy, supply the routing infrastructure and decide whether to enable certificate management. |

Core owns the Project model and its Namespace lifecycle. A trusted platform administrator fills that role before Core exists. Multiple Applications may share one Project namespace. The Operator observes provisioned namespaces and never creates, renames or deletes them. Applications with the same name in different namespaces run independently. Kubernetes assigns an identity to each instance so that deleting and recreating an Application cannot transfer ownership by name alone.

Core authenticates customers, manages membership and decides who may deploy, resize, start or stop. It coordinates secret provisioning and future commercial policy. Kubernetes enforces the installed policies. The Operator can reconcile already stored intent when Core is offline. See the [resource ownership matrix](yellow-paper.md#component-and-resource-ownership).

## Kubernetes execution model

A Deployment runs replicas of one application container. A worker can run without a Service. Declaring a port adds a Service for cluster traffic. An optional domain requests an Ingress through the cluster's chosen ingress class. HTTP operation requires no certificate manager. TLS requires explicit installation configuration.

Each copy requires separate CPU and memory requests and limits. Inline environment values are ordinary configuration. Credentials come from existing project Secrets. Scaling changes how many copies run. Updating the image or effective configuration changes what those copies run. The default rolling strategy allows versions to overlap to preserve serving capacity where possible. The replacement strategy stops the old version first during an upgrade and accepts downtime. Neither strategy guarantees uninterrupted service.

The Operator compares the requested state with current resources whenever relevant inputs change. Kubernetes handles scheduling, Pod replacement and rollout progress. The Operator reports the result through the Application so clients can see whether the requested version has converged.

## Starting and stopping an Application

Application authors describe what should run and how much capacity it needs. Authorized administrators decide when it should run. Keeping these decisions separate lets authors update a stopped application without undoing an administrative stop. A trusted provisioner creates the Application, then binds explicit intent to its UID in a protected ApplicationControl. Missing control prevents activation or growth. The Operator asks Kubernetes to terminate the Pods, retains the configuration and observes the drain. Starting uses the latest settings. A stopped workload can still have a Service, a route and stored credentials. Temporary Pod data may disappear.

The Operator is the execution layer. A future commercial service could request the same authorized stop when credit runs out. The Operator reports observed state and resource allocations. It has no role in pricing, credit decisions or payments. Under the future customer policy, ongoing CPU, RAM and network charges end after completed stopping. Charges for retained persistent disk continue. Provider infrastructure may still cost money. The [technical contract](yellow-paper.md#execution-and-billing-boundary) explains the distinction.

## Security and trust

The trust model assumes trusted namespace administrators. The administrative boundary requires restricted configuration writers and separate Kubernetes permissions for lifecycle control. Users with direct workload or cluster administration rights can bypass that boundary. Permission to create an Application can allow a user to run code and consume Secrets in that namespace. The design makes no hostile-tenant isolation guarantee.

The Operator needs narrowly scoped permissions and must check ownership before modifying resources. The workload interface excludes arbitrary privileged and host access. Workloads receive no automatic Kubernetes API token. Diagnostic output should explain failures without exposing configuration or credentials.

## Reliability and operation

The design uses immutable configuration revisions to keep old and new workloads consistent during a rollout. A healthy earlier version cannot establish readiness for a failed update. When a dependency is missing or a resource belongs to another owner, the Operator should identify the problem and preserve what it cannot safely change.

The Operator reports health, redacted logs, Events and bounded metrics. Platform infrastructure collects and stores them. Monitoring integrations are optional. Routine removal of the Operator must preserve applications, lifecycle controls, workloads, shared data and the installation namespace. Destructive cleanup requires a separate explicit action.

## Scope and limitations

The intended Alpha covers running existing images on trusted, administratively managed clusters. Production support depends on measured evidence for the specific deployment environment. Image building, registry hosting, billing, a user interface, persistent volumes and backups, autoscaling, multiple domains, tenant networking and automatic rollback are outside this design. It requires no separate deployment API, database or message broker. The Operator owns no customer accounts, wallets, commercial authorization, pricing, payments or financial records.

The experiments exercise storage and admission on a disposable API server. They establish no production availability, throughput or rollout guarantees. See the [English guide](../guides/en/README.md) for current availability and the [Yellow Paper](yellow-paper.md) for precise behavior and technical evidence.
