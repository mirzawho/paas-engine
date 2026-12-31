# Yellow Paper — Application Operator technical specification

This paper defines the intended behavior of the Application Operator. The [White Paper](white-paper.md) explains its purpose. The [English guide](../guides/en/README.md) introduces the interface.

| Decision state | Meaning |
| --- | --- |
| Accepted or required | A product constraint. An implementation must satisfy it. |
| Proposed or pending | A candidate rule, default or mechanism awaiting a decision. Examples that use it do not settle the choice. |
| Experimental | A result observed for specific inputs on the disposable Kubernetes 1.37.0 API server. |
| Implemented | The repository contains baseline Go types, generated CRDs, admission and a manager that reconciles a single Deployment under verified running intent and a ClusterIP Service when a port is configured. Its baseline Ready condition is correlated with the Application generation and control UID/generation and requires current Deployment rollout and baseline Service evidence. The manager supports positive scaling, protected stop, verified Kubernetes drain and guarded restart. The [S02 candidate](../guides/en/installation.md) has a tested evaluation installer with explicit admission trust. Production validation remains outstanding. |

**Reading this specification.** Start with [baseline coverage](#baseline-api-coverage) for what the current candidate accepts. The [decision register](#decision-register) and [field table](#field-table-and-decision-state) cover the full Alpha. The [validation limits](#scope-and-validation-limits) separate experiments from live workload evidence. A requirement in this paper does not enable a field in the baseline.

The API describes a single application container using an existing image. Kubernetes stores configuration and protected lifecycle intent separately. The Operator manages the resources needed to realize it. The public interface excludes raw Deployment, Service, Ingress, image pull secret, probe and rollout objects.

## Component and resource ownership

Core owns the Project model. Each Project has exactly one Kubernetes Namespace, which can contain multiple Applications. Before Core exists a trusted platform administrator provisions the Namespace and its policy. Core later owns provisioning, customer authentication, membership, business authorization and the decision to deploy, resize, start or stop. It coordinates secret provisioning and writes authorized configuration and protected intent through Kubernetes.

The Operator observes Applications across existing and future provisioned namespaces, including `paas-engine-system`, with one shared all-namespace Application watch. It never creates, renames or deletes project namespaces. It validates the execution contract, reconciles authorized resources and reports observations. Kubernetes persists the inputs, so reconciliation continues without a live Core connection. Kubernetes and installed infrastructure controllers enforce policy and execute the resulting resources.

| Resource | Create and modify | Reconcile, failure and removal |
| --- | --- | --- |
| Project Namespace | Platform administrator now, Core later. | Kubernetes manages namespace lifecycle. A missing namespace blocks provisioning. Project deletion is a separate destructive operation. |
| Application | Trusted provisioner creates or deletes. Authorized configuration writers update permitted fields. The Operator writes status. | The Operator observes the current UID and generation. Invalid updates leave the stored spec intact. Deletion triggers owned cleanup. |
| ApplicationControl | A trusted provisioner creates it for the Application UID. Authorized management changes intent. | Operator watches it and cleans up proven orphans. Missing or invalid control blocks activation and growth. |
| Deployment, ReplicaSets and Pods | Operator manages the Deployment. Kubernetes controllers create and manage descendants. | Kubernetes schedules, rolls out and terminates Pods. The Operator observes failures and repairs owned drift. Application deletion initiates owner-based cleanup. |
| Service and Ingress | Operator manages the required objects. | Kubernetes and the selected ingress controller handle endpoints and traffic. Retain required routes on stop. Remove owned resources when disabled or deleted. |
| Shared ConfigMaps and Secrets | Project administrators or the platform provision and rotate them. | Operator reads only authorized references. Missing inputs block preparation. Shared sources survive Application deletion. |
| Configuration snapshots | Operator creates and verifies immutable owned objects. | Retain referenced history. Missing or inconsistent data blocks activation. Collect only proven unused revisions or clean up with the owner. |
| Registry credentials | Platform provisions and rotates the referenced Secret. | Kubelet uses the reference for pulls. Report missing credentials and pull failures. Never modify or delete the source. |
| Certificates and issued TLS Secrets | Operator manages the optional Certificate. cert-manager issues and renews the Secret. | Report issuance failure. Deletion removes the owned Certificate and retains the issued Secret pending explicit cleanup. |
| ResourceQuota, LimitRange, Pod Security and NetworkPolicy | Platform chooses and maintains project policy. | Kubernetes admission, scheduling and the network implementation enforce applicable policy. Report denials. Operator never relaxes or deletes policy. |
| Observability | Operator exposes operational signals. Platform configures readers, collection, storage and retention. | Collection failure must not stop reconciliation. Collection and stored history are managed independently of Applications. |
| Billing records | Future commercial systems own pricing, accounting and financial records. | The Operator reports execution only. Financial failures cannot rewrite Kubernetes intent. Records have a separate retention policy. |

The Operator owns no accounts, organizations, commercial Projects, subscriptions, wallets, balances, invoices, payments or credit decisions. It does not build images, host registries, expose customer APIs, dashboards or MCP services, or require a database, broker or financial ledger.

## Decision register

| Status | Decision and practical consequence |
| --- | --- |
| Approved | Core owns Projects, one Namespace per Project, authorization and commercial policy. The Operator reconciles Kubernetes intent independently. |
| Approved | One container, positive replicas, protected Start/Stop, native rollout strategies and explicit pull policy. A stopped workload stays stopped across manifest edits. |
| Approved | Independent requests and limits. Optional HTTP startup and readiness paths require a port. No automatic liveness probe. |
| Approved | Ordinary inline JSON, ordered duplicates, external Secrets and winner-only overwrite. No inline secret field. Preserve old revisions and selected source sensitivity. |
| Approved | Trusted explicit provisioning and a UID-bound control. No automatic creation on missing intent. This requires two writes and explicit recovery. |
| Approved | All four resource quantities required. Keep previous floors on requests, use no defaults and validate parsed quantities. Small workloads below the floors are excluded. |
| Approved | Preserve immutable split snapshots and a cap of 20. Require current source resolution and enforce the key and UTF-8 rules. Test retention and recovery under pressure. |
| Approved | Use structural schema, CEL and strict fail-closed admission, restricted writers and trusted project administrators. Require protected installation and upgrade ordering. |
| Approved | Keep the current probe timing and separate availability interval. Use generation-bound conditions and a control UID/generation pair. Verify failure and recovery observations. |
| Approved | Validate registry and routing syntax before storage. Resolve live dependencies and conflicts during reconciliation. Keep TLS opt-in, redirects off and issued Secrets under explicit cleanup. |
| Deferred | Revisit overwrite simplification only with a migration policy. Core, commercial services, builds, registry hosting, autoscaling and persistent storage products are outside this Alpha. |

## Terminology and resource identity

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: project-demo
```

`metadata.name` and `metadata.namespace` are Kubernetes identity. The Operator observes Applications in existing and future provisioned project namespaces. It does not manage Namespace lifecycle. Same-name Applications in different namespaces are independent. The group, version, kind, namespaced scope, and one-container limit are required.

| Term | Meaning |
| --- | --- |
| Application instance | The object with a particular Kubernetes UID. Recreating the same namespace/name creates a different instance. |
| Desired generation | The generation of the stored Application spec. A Deployment has its own independent generation. |
| Resource version | The API server concurrency token for an object. Use it to detect conflicting writes, never as a rollout counter. |
| Effective environment | The selected text and sensitivity of each key after resolving ordered sources and inline entries. |
| Configuration revision | An immutable snapshot of that environment with an opaque identity. It can be shared by multiple rollouts of the same Application. |
| Target rollout | The Deployment transition to the desired Pod template, including its configuration references. A change to a shared source can change this target without changing the Application generation. |

## Baseline API coverage

The [generated CRDs](../../modules/operator/config/crd/bases/paas.mhmirzaei.ir_applications.yaml) and [control schema](../../modules/operator/config/crd/bases/paas.mhmirzaei.ir_applicationcontrols.yaml) define the current namespaced API. The [minimal example](../../modules/operator/config/samples/application_minimal.yaml) uses only image and resources. The baseline also represents optional replicas, port and HTTP probes, the Application status subresource and the control binding and intent. The baseline runs one container with a fixed rolling strategy. A port adds an internal ClusterIP Service. The protected lifecycle supports scaling, Stop and Start. Deleting an Application triggers Kubernetes garbage collection of same-namespace dependents. A cross-namespace ApplicationControl can remain. The baseline provides an orphan-cleanup helper but does not run it automatically. See the [retained control check](../guides/en/quickstart.md#check-for-a-retained-control) for the disposable exercise. The [cleanup task](https://github.com/mirzawho/paas-engine/issues/54) tracks the remaining work. See the [supported fields](../guides/en/application.md) for runnable examples.

The field table below specifies the complete intended interface. The baseline does not accept `domain`, `registrySecret`, `strategy`, `envFrom` or `env`. Add future fields with their behavior.

The baseline preserves unknown input and explicit null ports and replica counts for raw admission checks. The structural schema alone cannot reject these inputs. Use only a protected installation with strict admission and manager wiring. The [integration test](../../modules/operator/tests/integration/application_api_test.go) uses a disposable API server and a test-only admission boundary. It checks status, independent generations, binding immutability and selected authorization denials. It does not install production enforcement or execute workloads.

## Field table and decision state

The field rules and defaults are accepted. The status column identifies the scope of experimental evidence. Admission errors must identify the field and a bounded reason without echoing environment values, Secret data, credentials, or the whole object. Invalid updates must be rejected before persistence and leave the prior valid object and generation unchanged.

| Field | Type and default | Contract rule | Status |
| --- | --- | --- |
| `spec.image` | Required string | Nonempty, syntactically valid image reference. Admission does not contact a registry. A syntactically valid but unavailable image is an execution failure. Use a pinned digest when reproducible bytes are required. | Required behavior. The experiment tested image parsing. |
| `spec.resources.requests.cpu` | Quantity string | CPU reserved for scheduling per replica. | Required, at least `100m`. |
| `spec.resources.requests.memory` | Quantity string | Memory reserved for scheduling per replica. | Required, at least `64Mi`. |
| `spec.resources.limits.cpu` | Quantity string | CPU limit at least the request. | Required. |
| `spec.resources.limits.memory` | Quantity string | Memory limit at least the request. | Required. |
| `spec.replicas` | Optional integer; default `1` | Requested running count. Positive `int32`, minimum `1`. Reject zero, invalid types, fractions, negatives and overflow. No autoscaling. | Accepted |
| `spec.port` | Optional integer | Range 1 through 65535. Explicit `null` is invalid. Absence means no Service and no Ingress; it is not network isolation. | Accepted |
| `spec.domain` | Optional string; absent, `null`, or empty disables routing | A nonempty domain requires `port` and identifies one host. Route `/` with `Prefix`; ingress class comes from installation configuration. No multi-domain or user path field. Validate host syntax before storage and check for collisions during reconciliation. | Accepted |
| `spec.registrySecret` | Optional Secret name | Same-namespace `kubernetes.io/dockerconfigjson` Secret reference; raw `imagePullSecrets` are not exposed. Validate the name before storage. Check existence and type during reconciliation. | Accepted |
| `spec.strategy` | Optional enum; default `rolling` | `rolling` maps to `RollingUpdate` and `replace` maps to `Recreate`. | Accepted |
| `spec.probe.startup.path` | Optional absolute HTTP path | Uses `spec.port`. Reject a probe when `port` is absent. | Accepted |
| `spec.probe.readiness.path` | Optional absolute HTTP path | Uses `spec.port`. Reject a probe when `port` is absent. | Accepted |
| `spec.envFrom` | Ordered list; optional | Supported shared-source input. Each item has exactly one `configMapRef.name` or `secretRef.name`, in the same namespace. Referenced sources and effective keys are required; an existing empty source is valid. No `optional`, prefix, or key-selection field. Read ConfigMap `Data`, never `BinaryData`. | Accepted. Only reference persistence and shape were tested. |
| `spec.env` | Ordered list; optional | Preserve absent/null/empty, exact JSON numbers, arrays/objects, duplicate order and winner-only overwrite. Inline values are ordinary configuration as specified below. | Required semantics. See the [API-server results](appendices/adr/0003-schema-and-admission.md). |

## Compatibility and migration

The contract replaces the earlier flat `resources.cpu` and `resources.memory` fields. Reject the old shape and mixed shapes. For equivalent capacity, explicitly put each former quantity in both maps. To resize independently, choose each request and limit deliberately. Never silently copy values or introduce defaults.

Reject any `spec.env[].secret` field, including null, false and every earlier spelling or type. Never prune it and persist the value as ordinary configuration. Before migration, identify sensitive entries without printing their contents. Move them through an authorized secure process into existing project Secrets, remove the inline entries and reference the Secrets with `envFrom.secretRef`. Check collisions and the winning `overwrite` flag before applying. Review existing access and rotate exposed credentials through the platform's secret process. Do not include old values in diagnostics, migration logs or examples.

Reject public lifecycle fields and aliases. A trusted provisioner must establish intent independently of the manifest. Existing instances require an explicit decision before activation. These are changes to a design and experimental schema. There is no published version to upgrade.

## Input validation and admission

Reject malformed input before storage. Validate the declared fields, their types and bounds, then check relationships between fields. Reject unsupported fields and requests for unavailable capabilities rather than pruning or accepting them silently. An omission and an explicit JSON null may have different meanings. Validate the request before applying defaults.

For example, a nonempty domain requires a port. A malformed image reference fails validation even if the registry is reachable. A syntactically valid reference that cannot be pulled fails during execution. Admission must leave a previously valid spec and generation intact on rejection. Admission validates syntax before storage and reconciliation checks live registry Secret availability, type and host collisions. A missing dependency must not block stopping.

The [schema and admission experiment](appendices/adr/0003-schema-and-admission.md) used structural OpenAPI rules, CEL for cross-field constraints and a temporary validating webhook for opaque values and strict decoding. The API server must preserve inputs that the validator needs to inspect. The experimental handler cannot recover a pruned field. Require structural OpenAPI, CEL and strict fail-closed validating admission for preserved input, unknown fields, authorization and semantic checks. This requires serving trust, admission endpoint readiness before registration, renewal, upgrade availability and safe removal. The baseline handler validates raw input and restricts writes. Actual installation and authorization depend on the manager, RBAC and protected registration.

### Baseline admission installation

The [admission handler](../../modules/operator/internal/webhook/application.go) checks the authenticated groups `paas-engine:provisioners` for creation, `paas-engine:configuration-writers` for Application updates and `paas-engine:management` for control intent updates. Grant only the corresponding operations through RBAC. Restrict management to authorized control names. Application deletion and status writes are separate RBAC operations. A control must bind a live Application UID at the canonical name. Admission rejects metadata edits on updates. Neither group membership nor a label alone grants access.

Install the [webhook Service](../../modules/operator/config/webhook/service.yaml) with the matching manager selector. Supply the serving pair as `tls.crt` and `tls.key` and public trust as `ca.crt` from protected storage. The certificate must identify `paas-engine-webhook.paas-engine-system.svc` and chain to the installation's trusted CA. The [server and registration](../../modules/operator/internal/webhook/certificates.go) validate the serving identity and construct the fail-closed registration with the public CA bundle. Verify that the serving endpoint is ready before registering. Wait for manager readiness after registration. Controller-runtime watches the serving pair for renewal. The endpoint readiness check reloads public trust and verifies the certificate actually served. For CA rotation, maintain overlapping trust during the transition and verify the replacement before removing old trust.

The [admission test](../../modules/operator/tests/integration/application_admission_test.go) uses the real handler with disposable TLS and role-specific credentials on the API server. It substitutes a loopback endpoint for Service routing. It verifies denied writes, preserved state, rotation with overlapping trust and failure when admission is unavailable. It does not demonstrate a deployed manager, production policy or workloads.

## Application lifecycle

The Application describes configuration. An authorized management request controls execution. The Operator must support Start and Stop in the first installable bundle. Reapplying a manifest, editing its image, resources or replica count, changing a shared source or restarting the Operator cannot authorize a start. Reject lifecycle fields, including `spec.state`, `spec.enabled`, `spec.paused`, `spec.suspend`, `spec.suspended`, `spec.running` and `spec.stopped`, before persistence. Labels, annotations and status never select an operational state.

The management operations `StartApplication(ctx, identity)` and `StopApplication(ctx, identity)` take the Application namespace, name and Kubernetes UID. Verify authorization and identity, persist the requested intent and enqueue reconciliation through the control watch. Return the committed control revision. A successful write acknowledges the request. Completion requires separate workload observations. Repeating the same intent is a no-op. A newer committed request supersedes older work. Recheck both objects before mutating and after each write. There is no cross-object atomicity. A write already in flight can race a newer request. Reconcile promptly and never certify stale evidence. Future Core, REST and MCP callers must use the same authorized semantics. These are management-side operations. The Operator consumes the resulting control through its watch. No separate management service is required.

### Durable control

Use one namespaced `ApplicationControl` in `paas-engine-system` per Application instance. The API version is `paas.mhmirzaei.ir/v1alpha1` with plural `applicationcontrols`. The control is internal to the installation. Its only spec fields are an immutable `applicationRef` containing namespace, name and UID, and a required `intent` of `running` or `stopped`. No default applies to a missing intent. No command history, commercial data or credentials belong here.

Hash the exact UTF-8 Application UID with SHA-256. Encode the full digest in lowercase hexadecimal. For digest `d`, use the DNS subdomain name `app-<first 32 characters of d>.<last 32 characters of d>`. Verify the full reference on every read and write. A collision, duplicate, malformed record or mismatched UID blocks activation. Only a record at the canonical name in the installation namespace is eligible. Reject noncanonical records at admission. Never adopt a record by name alone. Do not set a cross-namespace owner reference.

Watch controls only in the installation namespace. Map events to the referenced Application and verify the live UID. Reconcile from authoritative reads after cache misses, conflicts, restarts or failover. Handle control deletion events and resync existing Applications. Startup must wait for the required watches and authorization checks. Keep ordinary workload and Secret reads within the Application namespace.

### Registration, loss and cleanup

**Explicit provisioning.** A trusted platform administrator, later Core, creates the Application, reads its assigned UID and creates the matching control with explicit initial intent. The usual initial choice is `running`. A provisioner can choose `stopped` before any workload exists. Verify the live Application and control after each write. Use create-only operations. On a lost response, inspect existing objects and compare identities and intent. Never overwrite an existing decision or retry an uncertain create as an unconditional update.

This removes the need for a one-use enrollment marker and claim protocol. The Operator never initializes intent. Missing control always has the same safe meaning, including during first provisioning. Only a trusted provisioner can distinguish an interrupted enrollment from control loss using independent evidence. Recovery requires verified prior intent or a fresh authorized decision. Never infer running from absence, age, status or a workload.

| Situation | Required behavior under the control model |
| --- | --- |
| Application exists first | Wait for a valid bound control. Report the missing input. Create no workload. |
| Control arrives first or outlives the Application | Never create an Application from control data. Confirm absence or a different UID with an authoritative read. Treat the record as an orphan and clean it up safely. A later instance needs a fresh binding. |
| Initial running or stopped intent | Prepare the current target only for running. Initially stopped creates no Deployment, ReplicaSet or Pod. Reconcile required networking independently. |
| Missing, deleted, unreadable, malformed or wrong-UID control | Withhold activation, growth, template changes and current success. Preserve existing running capacity and keep zero at zero. Report uncertainty. Kubernetes can continue an existing rollout or replace Pods. A failed read is never proof of absence. |
| Same-name recreation | Require a fresh Application UID and a new control. Never adopt old resources or reuse old status. |
| Start during an applied stop | Wait for full drain, prepare and verify the current target at zero, then restore the latest positive count. |
| Stop during rollout or pending start | Supersede stale work. Drain every owned revision without waiting on dependencies. Recheck intent before and after mutations. |
| Configuration edits while stopped | Retain the requested settings. Do not start Pods or activate new snapshots. Resolve the latest inputs on authorized start. |
| Restart during any transition | Reread both objects, workload descendants and protected configuration. Resume only verified work. Equivalent commands and reconciles are no-ops. |
| Deletion or interrupted cleanup | Block new work on a deleting Application. Let Kubernetes collect same-namespace dependents. Recheck control identity and retry orphan cleanup after authoritative absence or UID replacement. |
| Uninstall or purge | Preserve controls and workloads on ordinary removal. Explicit purge requires separate authorization, exact identities and verified cleanup. |

The control watch and periodic orphan check cover missed deletion events. Limit the check to the installation namespace and use bounded live reads of referenced Applications. Delete only canonical records with proven orphaned bindings, using the control UID and resource version as preconditions. Quarantine ambiguous records. No cross-namespace owner reference or registration finalizer is needed. A future cleanup finalizer needs a specific responsibility, restart-safe completion evidence and a removal condition.

### Lifecycle authorization

Kubernetes RBAC must separate the provisioner, configuration writer, management identity and Operator. The provisioner alone creates and deletes Applications and creates controls. Ordinary writers may read and update permitted Application configuration. Deny them create, delete, status writes, control access, protected metadata changes, direct workload mutations, privilege escalation and access to Operator credentials. Restrict create and delete even when names are reused. An administrative stop cannot be protected against unrestricted namespace or cluster administrators.

Grant management `get` and `patch` on authorized control names in `paas-engine-system`. Admission must restrict those patches to intent and keep bindings immutable. RBAC alone cannot constrain a patch to a field or restrict top-level creation by name. Give the Operator only necessary reads and watches, Application status writes, owned workload operations and UID-safe control cleanup. It does not create controls, write intent or change Application configuration. Enforce the writer boundary through both permissions and admission. See the [administrative procedure](../guides/en/administration.md) and [decision record](appendices/adr/0001-application-contract.md#lifecycle-control).

### Stopping and termination evidence

1. After committing stopped intent, read the current control revision, Application UID and generation. Verify ownership before modifying the Deployment. Reject foreign objects and report conflicts. Process deletion separately.
2. Before resolving workload inputs, set only the existing owned Deployment's replica count to zero. Preserve the template, selector, UID and configuration references. Let Kubernetes scale down every active ReplicaSet, including both sides of an interrupted rollout. Allow graceful termination. Never delete Pods directly. If stopped before initial workload creation, create no Deployment, ReplicaSet or Pod. Reconcile required networking independently.
3. Observe the actual drain. Require the current zero-count Deployment generation to be observed, zero desired and observed replicas on every owned ReplicaSet, and no remaining owned Pods, including terminating Pods. Check the ownership chain and investigate missing parents or orphaned descendants. For an initially stopped Application, verify absence of the workload. A missing object or filtered cache miss alone cannot prove termination.
4. Recheck the current control, Application and workload before reporting `Stopped`. Pending termination, missing evidence or conflicting identities keep the stop unconfirmed. Reconcile an external scale-up back to zero and invalidate the stopped observation while capacity exists. Repeated stops at zero must not restart Pods or rewrite the template.

Stopping requires no registry access, successful pull, health check, shared ConfigMap or Secret, new snapshot or certificate issuance. Report independent resource errors separately. While stopped, the Operator must never request positive replicas or activate a new workload template. An external writer or an in-flight Kubernetes action can temporarily create Pods before reconciliation converges. Observe and correct that drift. Restrict write access to managed resources.

Kubernetes observations establish the state visible to the control plane. A disconnected node, a forced deletion or a lost ownership chain can leave a process running after its Pod disappears. With known uncertainty, report an unconfirmed stop and the reason until reliable evidence resolves it. Never infer physical process exit from object disappearance alone. Even a confirmed Kubernetes stop is not a fencing guarantee.

### Resources retained while stopped

| Resource | Required behavior |
| --- | --- |
| Application | Keep the same instance and the latest valid spec. |
| Deployment and ReplicaSets | Retain an existing Deployment at zero and respect the normal history policy. Keep references needed by retained ReplicaSets. |
| Pods and compute | Terminate gracefully. CPU and memory requests remain allocated during termination until Kubernetes releases them. No application Pods should remain after drain. |
| Service and Ingress | Retain resources required by the current routing configuration. Preserve existing Service allocations where possible. After endpoint propagation there are no ready application backends. |
| Configuration | Protect referenced snapshots and pending intent under the safe retention rules. Preserve shared ConfigMaps and Secrets untouched. |
| TLS | Retain configured certificates and protect issued Secrets under the applicable TLS policy. Issuance must not block stopping. |
| Storage | Future persistent storage must survive stopping. Persistent volume management is outside this phase. Container filesystems and temporary Pod storage may be lost. |

Stopping does not delete the Application, uninstall the Operator, purge data, revoke credentials or isolate the network. Explicit routing changes still follow the normal ownership and cleanup rules.

### Starting and recovery

While stopped, validate and store changes to image, CPU, memory, replicas, probes and inline configuration. Watch relevant shared sources without activating a new template or allocating a new snapshot. Retain the last Deployment template and its protected references. Resolve the latest inputs on start.

1. After committing running intent, read the latest valid spec. If a stop has been applied, wait for the full drain even when a start arrives during termination. A superseded stop that never reached the workload need not interrupt it. If there is no prior workload, verify absence and use ordinary initial creation after successful preparation.
2. Resolve current dependencies, image policy and effective configuration. Check ownership and verify any pending snapshot against the latest inputs. Never activate stale or incomplete data. If a required input is unavailable, keep the drained workload at zero and report the obstacle.
3. For an existing zero-count Deployment, apply the current strategy and verified template **at zero**. Wait for Kubernetes to observe that generation and identify the owned target ReplicaSet matching the template at zero. Confirm every old ReplicaSet remains at zero and no owned Pods remain. This prevents proportional scaling from reviving an obsolete revision.
4. Recheck the control UID, revision and intent, Application UID and generation, effective inputs and target. If anything changed, reassess before scaling. Update only the count to the latest requested value using optimistic concurrency. On conflict, reread and retry. Observe convergence before reporting readiness.

A registry outage may first appear when a Pod attempts a pull. Report the actual failure and allow Kubernetes to retry. Do not rewrite the spec, roll back or automatically stop. A restored dependency or corrected spec must allow convergence.

After restart, reconstruct progress from the control, Application, owned resources and verified configuration intent. A zero-count Deployment with a running request must pass the same drain and preparation checks. Repeated starts on a converged workload are no-ops. A newer stop supersedes pending start work. A newer start must honor any drain already applied. Recheck before each mutation and before publishing status. Kubernetes has no transaction across the Application and Deployment. Reconcile races promptly and never certify a superseded target.

## Execution and billing boundary

The Operator executes the protected intent and reports workload observations. A future Core or billing component may request Stop through the authorized management interface when credit runs out. The execution path is independent of the commercial reason. The Operator does not manage wallets, balances, pricing, payments, subscriptions, credit decisions, billing calculations or financial transactions.

While running, resource charges follow the PaaS billing policy. A stop request alone does not establish completion. Once stopping completes, the future customer policy is as follows.

| Resource | Customer charge after completed stop |
| --- | --- |
| CPU, RAM and network | No ongoing charge |
| Retained persistent disk | Charge continues |

Retained routes and shared infrastructure can still incur provider costs and network activity. Disk charges concern retained persistent storage. Future billing determines accounting boundaries, usage, charges and financial records. An observed transition is an input to that system, never an authoritative financial transaction or ledger. No billing service, database, broker or commercial API is part of the Operator.

## Replicas and scaling

The optional `spec.replicas` is a JSON integer in the signed 32-bit range 1 through 2,147,483,647. Omission selects one replica. Reject zero, explicit `null`, strings such as `"3"`, booleans, fractional values, negatives and overflow before storage. Rejection preserves the stored spec and generation. The upper bound is independent of cluster capacity.

The [admission experiment](appendices/adr/0003-schema-and-admission.md#admission) rejected zero. [ADR 0001](appendices/adr/0001-application-contract.md#replicas-and-suspension) records the rationale for positive replicas and the rejected zero-as-suspension alternative. The first installable Operator requires [protected Stop and Start](#application-lifecycle).

While running, set only the desired Deployment replica count when scaling alone. Keep the Pod template, selector, Service and configuration references stable. No new rollout or configuration revision is needed. Kubernetes adds Pods on scale-up and selects excess Pods for termination on scale-down. During an active rolling update, Kubernetes can distribute a scaling change across active ReplicaSets. Reevaluate readiness against the new count and target template. Never scale to zero as a response to failure. Autoscaling is outside scope.

### Resource requirements

Requests and limits are independent Kubernetes quantities per application container and per replica. Parse strings using `resource.ParseQuantity` and compare with `Quantity.Cmp` for each resource. Require request ≤ limit. Equality is valid. Reject malformed or nonpositive quantities and inverted pairs before persistence. Do not compare strings or use floating-point arithmetic. Equivalent values such as `0.1` and `100m` must not trigger a rollout.

Require both maps and all four strings. Reject missing or null values and apply no implicit defaults. Keep the former `100m` CPU and `64Mi` memory floors on requests only as a conservative starting reservation. Limits need no separate floors. This keeps the old minimum scheduled capacity and avoids relying on cluster defaults. It also excludes smaller workloads. Revisit the floors with workload evidence. Validate Kubernetes container precision and bounds against the supported server before claiming compatibility.

Kubernetes quantity suffixes distinguish decimal and binary units: `512M` is 512,000,000 bytes, while `512Mi` is 536,870,912 bytes; `512MB` is invalid. These are per-container amounts, not a total quota. At the request floors, 100 replicas (or 100 one-replica applications) require at least 10 CPU and 6.25 GiB of requested memory, before Kubernetes overhead and rollout surge. These minima are not recommended capacity or an SLA; size clusters for actual workloads, other services and failure and rollout headroom. A valid request may still be denied by namespace policy or remain unschedulable, without changing the requested amount.

For the full example, each replica requests 250m CPU and 128Mi memory and has limits of 500m and 256Mi. These totals exclude cluster overhead and other workloads.

| Replicas | CPU requests | Memory requests | CPU limits | Memory limits |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 250m | 128Mi | 500m | 256Mi |
| 3 | 750m | 384Mi | 1500m | 768Mi |
| 4 | 1000m | 512Mi | 2000m | 1024Mi |
| 5 | 1250m | 640Mi | 2500m | 1280Mi |

The scheduler uses requests. Limits constrain execution. CPU can be throttled and memory pressure can cause termination. Actual consumption varies. With only the illustrated container and no other Pod-level settings, the example has Burstable QoS. Guaranteed QoS requires the Kubernetes criteria for the whole Pod, including matching CPU and memory requests and limits for every container. No billing basis follows from these settings.

A rolling update at three replicas can need one additional Pod. Its requests must fit on a suitable node. Aggregate free capacity across nodes is insufficient if no node can fit the Pod. If placement fails, report the constraint and preserve the requested count and resources. With three available old Pods and zero planned unavailability, the controller cannot deliberately remove one to make room. Four active Pods plus a terminating Pod can temporarily account for the five-replica row. `maxSurge` is not a hard resource ceiling. For different templates, sum each Pod's own requests and limits separately.

## Deployment and rollout

Both accepted strategies use one owned Deployment for a running workload. Kubernetes manages ReplicaSets, scheduling and Pod replacement. The Operator reconciles the desired template and reports the observed result. The public API exposes only `rolling` and `replace`. Omission selects `rolling`.

### Probe and rollout defaults

The optional HTTP paths and required port are accepted. A configured startup probe delays readiness checks until startup succeeds. Repeated startup failure can restart the container. Readiness failure prevents serving readiness without itself causing a restart. Without a readiness probe, Pod readiness cannot establish HTTP health.

Both probes use a 2-second timeout and a 5-second period. Startup failure threshold is 60. Readiness failure threshold is 3 and success threshold is 1. `minReadySeconds` is 10. The accepted public shape contains only simple startup/readiness HTTP paths; users cannot pass a Kubernetes `Probe`, port override, command, headers, or a liveness field. Do not add an automatic liveness probe. A worker without `port` remains valid but cannot request these HTTP probes.

For example, `probe: {startup: {path: /}, readiness: {path: /}}` checks the existing `spec.port` using HTTP. Each path is optional; omitting or removing it leaves that probe unset. Startup has success threshold 1 and both probes have zero initial delay. Without a readiness check, Kubernetes container readiness does not assert that an HTTP request succeeded.

Both strategies use the accepted settings `progressDeadlineSeconds: 600` and `revisionHistoryLimit: 3` on the Deployment and `terminationGracePeriodSeconds: 30` on its Pod template. A new Pod must remain ready for the configured stability interval before it counts as available. Without an application readiness probe, Pod readiness cannot establish HTTP health. A progress deadline measures lack of progress, not the total duration of every rollout. Kubernetes reports `ProgressDeadlineExceeded` and continues reconciling. The Operator reports the stalled target without reverting it.

The controller uses container and named port `app`. The container port number is `spec.port`; the Service port name and number are `app` and `spec.port`; `targetPort` is the string name `app`; an Ingress backend selects the Service port by name. This permits old and new Pods to use different numeric ports during a rollout. Changing `spec.port` does not reconfigure the image. The named port does not guarantee atomic migration of the Service port.

### Rollout triggers

For a running Application, Kubernetes starts a new Deployment rollout when `.spec.template` changes. Compare the effective desired template with the owned template before writing. Preserve the Deployment UID, selector, Service allocations and unrelated metadata. Never put the Application generation or a reconcile timestamp in the Pod template.

| Change | Effect while running |
| --- | --- |
| Initial creation | Create the Deployment and let Kubernetes start the requested count. There is no previous revision to protect. |
| Image reference, per-container resources, named port, probes or configuration references change | Update the Pod template and observe a rollout. A shared source change can do this without changing the Application generation. |
| Only the count changes | Scale the existing Deployment. Do not create a new template revision. |
| Only the strategy changes | Update the strategy on the same Deployment. This alone does not trigger a new rollout. The selected strategy governs subsequent template changes and can affect a rollout already in progress. |
| Only routing changes | Reconcile the affected networking resources. A domain change alone does not require new Pods. |
| Reapply equivalent inputs | Preserve the existing template and snapshot. Equivalent resource quantities and unchanged effective values must not produce a new rollout. |
| Registry bytes change under the same tag | No Application change, new Deployment revision or automatic Pod restart. |

### Rolling updates

Map `rolling` to Kubernetes `RollingUpdate` with Operator-controlled `maxSurge: 1` and `maxUnavailable: 0`. These accepted settings are internal defaults. They aim to maintain the desired available count during a planned update when the starting workload is healthy.

For three healthy replicas, Kubernetes can start a fourth Pod with the new image, resources or snapshot. When it becomes available, the controller can reduce the old ReplicaSet and continue until the new template supplies all three replicas. The old and new versions may run together. Use this strategy for applications that tolerate overlap and have sufficient capacity.

If the first new Pod cannot pull its image, cannot be scheduled or fails readiness, healthy old Pods can continue serving. If the rollout advanced before failing, some old Pods may already have been removed. The Operator must preserve the configuration of retained revisions and must not deliberately remove healthy old capacity to force progress. A failing node, lost readiness, an incompatible application change or insufficient capacity can still interrupt service. Neither the strategy nor the replica count guarantees uninterrupted traffic.

### Replacement updates

Map `replace` to Kubernetes `Recreate` and omit the `rollingUpdate` subobject. Patch the existing Deployment. On a template update, Kubernetes terminates old Pods and waits for their removal before creating Pods for the new revision. For a serving application, expect downtime while the old Pods stop and the replacements start and become ready.

If the replacement image fails after termination, the old workload may be gone. Report the failed target and loss of available capacity. Keep the desired spec and protect retained configuration history. A corrected spec or restored dependency can allow recovery. The Operator must not recreate the old workload automatically.

Replacement suits applications that cannot tolerate mixed versions during an upgrade and can tolerate interruption. It does not enforce mutual exclusion or exactly-once work. For example, a ReplicaSet can replace a manually deleted Pod while its predecessor is still terminating. Applications that need exclusive execution must enforce it independently.

### Image pull policy

Derive the policy from the parsed image reference whenever building the desired Pod template. Set the Kubernetes container field explicitly. Kubernetes defaults it at object creation and does not recompute it on later image changes. The Application API exposes no `imagePullPolicy` field.

| Image reference | Example | Accepted policy |
| --- | --- | --- |
| No tag or digest | `nginx` | `Always` |
| Explicit `latest` without digest | `nginx:latest` | `Always` |
| Other explicit tag without digest | `nginx:stable` | `IfNotPresent` |
| Digest, with or without a tag | `nginx@sha256:…` or `nginx:latest@sha256:…` | `IfNotPresent` |

Digest examples abbreviate the digest for readability. Check for a digest first. A digest takes precedence over any tag, including `latest`, for image identity and policy. A digest pins the referenced content, which can be a multi-platform image index. A version tag can be reassigned.

`Always` asks the container runtime to resolve the image on each container launch. Cached layers can still be reused. `IfNotPresent` can use a locally cached image. With mutable tags, different Pods can therefore run different bytes. Neither policy watches the registry. Publishing new bytes under the same tag does not restart a running Pod or trigger a rollout.

Verify a rollout using the actual target Pods, their readiness and the image IDs reported by the runtime. Record the observed image ID or digest in workload tests, including the platform when an index is used. A tag alone cannot prove identical bytes. The disposable API-server experiment did not pull images or run workloads.

The Kubernetes behavior described here follows the upstream references for [Deployments](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/), [manual scaling](https://kubernetes.io/docs/tasks/run-application/scale-deployment/), [resource requests](https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/) and [images](https://kubernetes.io/docs/concepts/containers/images/).

## Environment values and precedence

Each `env` entry has a required string `name`, an optional JSON `value` and an optional boolean `overwrite`. Preserve order and field presence. In particular, a map keyed by name would lose duplicates.

The accepted contract preserves raw JSON meaning until the final container environment string is produced. It must not pass a JSON number through `float64`. The [API-server experiment](appendices/adr/0003-schema-and-admission.md) covers persistence, pruning and admission limits.

| Input | Required result |
| --- | --- |
| `value` omitted | Ignore the item; it does not erase an earlier value. |
| `value: null` | String `null`. |
| `value: ""` | Empty string. |
| String | Preserve the text, without adding JSON quotes. |
| Boolean | Lowercase `true` or `false`. |
| Number | Exact numeric text without a floating-point conversion. |
| `value: 9007199254740993` | Exact decimal text `9007199254740993`. |
| Array or object | Stable valid JSON text. Preserve accepted JSON meaning and escape control characters in serialized structured values. |
| `overwrite` omitted | `false`. |
| `overwrite` boolean | Use that boolean. |
| `overwrite` non-boolean | Reject before persistence. |

Inline values are ordinary configuration. The Operator represents them through ConfigMaps. Sensitive inputs must use existing same-namespace Secrets via `envFrom.secretRef`. Reject the removed classifier on presence, even on an entry without a value. A nested JSON key inside `value` remains data.

The accepted inline ordering and overwrite rules combine with the shared-source policy as follows:

1. Process `envFrom` entries in list order. Within each source, enumerate valid keys. The last source providing a key wins and retains the sensitivity of its source.
2. For each inline name, the last entry with a present `value` wins. A missing value cannot erase an earlier winner. Resolve duplicates before applying overwrite.
3. Use only the winning inline candidate's `overwrite` flag. If no shared baseline exists, apply the inline value. If a baseline exists, a winner with `overwrite: false` leaves the shared value and source class in place; `overwrite: true` replaces it. An earlier duplicate's flag has no effect. If an ordinary override replaces a shared Secret, only the new ordinary value reaches the ConfigMap. Never copy the superseded Secret value.
4. Never modify a shared ConfigMap or Secret. Never copy a selected Secret value into a ConfigMap. Preserve source sensitivity in the immutable application snapshot and Pod references.

`overwrite` only decides whether the winning inline value can replace a shared baseline. It does not block a subsequent update of the Application's own setting. A missing required source prevents resolution. An existing empty source contributes no keys. Shared inputs remain external and read-only.

Direct final text must be valid UTF-8 without NUL. Accept valid final Unicode text, including literal U+FFFD. Report the wire normalization limitation. Require a pre-decoding gateway only if strict rejection of malformed transport bytes becomes a separate requirement. Structured JSON may contain control characters when their serialized text safely escapes them. A key must satisfy both the environment-name and ConfigMap-key rules. The experiment covers the relaxed Kubernetes environment-name rule and ConfigMap keys. Reject invalid effective keys; never skip them silently. The [tested cases](appendices/adr/0003-schema-and-admission.md#admission) include leading digits and the 253-byte limit.

For example, if an ordered Secret source provides `PASSWORD=synthetic-shared-secret` and the inline ordinary candidate is `PASSWORD=fallback` with `overwrite: false`, the effective value remains the shared Secret, keeps Secret sensitivity, and does not modify the source. If a ConfigMap source and a later Secret source both provide `MODE`, the later Secret wins and remains Secret-classified. The [precedence fixture](../../modules/operator/tests/testdata/contracts/environment-precedence.json) records these cases, ordered duplicates and a case where an earlier duplicate's `overwrite: true` must not override the final winner's `false`.

## Configuration revisions

An effective snapshot includes the winning inline and shared values. Ordinary values go to immutable ConfigMaps; sensitive values go to immutable Secrets. The snapshot objects belong to the Application UID and carry the revision identity. Never derive revision identifiers, object names, labels or annotations from Secret contents or their checksums. The Application status records only an opaque pending intent at `status.pendingConfigurationRevision`, written through the single status writer. Do not put secret values, hashes of Secret values, or derived checksums in Application status, metadata, logs, metrics, or events.

### Snapshot lifecycle

1. Resolve the effective environment. Compare each key, its value and sensitivity with retained valid snapshots using bounded in-memory reads. Reuse an exact match. Otherwise, check capacity and allocate a new opaque identity.
2. Persist the pending identity before activation using only the Application status subresource. Do not patch the Application spec or metadata to coordinate a rollout. Create or verify the immutable objects under that identity. Check ownership and contents before use. Do not activate a partial snapshot.
3. Point the Deployment template at the verified snapshot. Each ReplicaSet retains those references, so a replacement Pod sees the same configuration as its predecessors. A change to a shared source triggers resolution again while running. While stopped, defer activation until starting with current inputs.
4. Clear the pending intent through the same status writer after the target template is coherent and the rollout succeeds. After a restart, read the intent and owned objects again. Resume only work that can be verified. Never overwrite an existing revision with different contents.

### Retention and recovery

Before allocation, collect only revisions proven unreferenced by the Deployment template, retained owned ReplicaSets (including those scaled to zero), live Pods and pending intent. Preserve a revision whenever ownership or references are uncertain. Repeated failures can retain more ReplicaSets than the Deployment history setting suggests.

The default cap is 20 retained configuration revisions per Application, controlled by the Operator. Safe garbage collection happens before allocation. If every retained revision is in use, the controller reports `RevisionLimitExceeded`, preserves the current workload and history, and defers the desired snapshot. This bounds configuration revisions, not all ReplicaSets, and is not an end-user quota. Respect Kubernetes object-size limits; report `ConfigurationTooLarge` rather than truncate values or invent a smaller business limit.

If an old snapshot was deleted externally, reconstruct it only when its original data can be proven; otherwise report `SnapshotMissing` and do not write current data under the old identity. For cap-full recovery, an administrator may temporarily raise `--max-config-revisions` within the measured storage budget, finish a valid rollout, verify safe garbage collection, and restore the cap. The controller never raises it automatically and never deletes referenced history to make room.

Concrete cap case: if 20 retained revisions are all still referenced or otherwise required for safe recovery when configuration changes, keep the 20 snapshots and current workload, set the desired revision pending, and report `RevisionLimitExceeded`. Do not delete the live snapshot or claim the requested change is active.

## Routing, TLS, and trust

The accepted routing shape is one optional domain, disabled by absence/null/empty, requiring `port`, and producing one host with path `/` and `Prefix`. The ingress class is installation configuration. HTTP-only startup without cert-manager is also an accepted requirement.

Accepted security constraints: workloads must disable automatic ServiceAccount token mounting, and the public API exposes no arbitrary privileged or host access. This excludes host networking, host paths, privileged mode, arbitrary security context, and other powerful Kubernetes fields. Namespace administrators are trusted. A restricted configuration author must have narrower rights than a namespace administrator. Selecting an image and same-namespace Secret data can expose credentials, so namespace equality is not authorization and this alpha makes no hostile-tenant isolation claim.

The baseline workload uses the namespace's default ServiceAccount with automatic token mounting disabled. The Operator fixes the single container to `privileged: false`, `allowPrivilegeEscalation: false` and `seccompProfile: RuntimeDefault`; it adds no host namespaces, host ports or volumes. It does not impose non-root, a read-only root filesystem or a blanket capability drop on application images. Root entrypoints, runtime-default capabilities and writable image filesystems remain possible, subject to the cluster's own admission policy. This workload profile is separate from the non-root Operator manager profile and never overrides namespace policy. Actual nginx compatibility and admitted Pod behavior require the disposable-cluster tests; a passing builder or API test does not establish them.

Only trusted provisioners with namespace-scoped Application create permission may create Applications, and only administrator-authorized configuration writers may change them. The baseline writer Role grants namespace-scoped get and patch, without the update verb. The admission UPDATE operation also covers Kubernetes PATCH requests. Admission additionally requires the corresponding provisioner or configuration-writer identity group; RBAC and fail-closed admission must both be installed and protected. Writing an image selects code to execute. Future Secret consumption can disclose namespace data to that code, so these grants belong only to identities trusted with the affected project resources. Before registry credentials, shared-source resolution or domains ship, their implementations must enforce the same authorization policy for registry, shared Secret and domain access and add corresponding authorization tests. Those features and checks are not present in the baseline.

Domains are allocated by an administrator; there is no DNS ownership service. Detect a conflicting host, including one in an unmanaged Ingress, and leave the foreign object untouched. HTTP routing is independent of TLS.

TLS requires an explicit installation setting and a configured ClusterIssuer. For a routed Application with TLS enabled, the Operator manages a Certificate and references the issued Secret from the Ingress. It does not automatically enable HTTPS or silently fall back. Redirects are off. On Application deletion, remove the owned Certificate and Ingress and retain the issued TLS Secret by default; cleanup of that Secret is an explicit safe operation. Deleting a Certificate is not evidence that cert-manager deleted its issued Secret.

## Reconciliation and resource ownership

A watch event requests a fresh evaluation of a namespace/name. It is not proof of the current state. Reevaluate on changes to the Application, its owned resources and relevant dependencies. Keep application data reads within the Application namespace. Use the dedicated installation namespace only for the protected control and installation resources. A filtered cache miss cannot establish that a name is free. Use an authoritative read when necessary, and avoid caching unrelated Secret payloads.

The shared child helper uses `app-<prefix>-<digest>-<role>`: validate the Application name as a DNS subdomain, replace dots with hyphens, take the first 20 characters and trim edge hyphens for the prefix; the digest is the first 16 lowercase hexadecimal characters of SHA-256 over the complete original name. The role is a DNS label of at most 20 characters. The resulting label is at most 62 characters. Names depend only on the Application name and role, never its spec or generation. A collision cannot be bypassed by choosing another name. Revision resources must reserve any additional suffix space separately. Selectors use `paas.mhmirzaei.ir/application-uid` and `app.kubernetes.io/managed-by=paas-engine-operator`; neither mutable image, environment nor generation enters a selector. The container and named port use `app`.

A same-namespace child is owned only when its controller reference has the Application group, kind, name and current UID. Labels do not establish ownership. A create collision is reread and verified. Updates recompute explicitly managed fields from a live read and use an optimistic resourceVersion patch; preserve unrelated metadata and API-allocated Service fields. Deletion verifies ownership and uses the observed child UID and resourceVersion as preconditions, protecting against both replacement and an ownership change. A conflict or missing object prompts a fresh reconciliation, never adoption or a stale retry. The shared helper returns a bounded ownership conflict containing only kind, namespace, name and a fixed reason.

Protected controls are separate: they have no cross-namespace owner reference. A canonical control binds the exact Application namespace, name and UID and uses `ControlName` of that UID. Orphan cleanup requires an authoritative Application read showing absence or a different UID, and a canonical, unambiguous control. Delete with both the observed control UID and resourceVersion; on a failed precondition reread before retrying. The cleanup helper is available, but the manager has not yet wired its control watch or periodic orphan scan to deletion.

Before writing a same-name object, verify its controller owner against the Application namespace, UID, name, kind and API group. Labels alone confer no authority. Never adopt an unowned, foreign or old-UID object. Use optimistic concurrency for updates. After `AlreadyExists` or a conflict, reread and repeat the ownership check. Use UID preconditions for deletion. Preserve Service allocations, unrelated metadata and fields owned by other actors.

The following ordering expresses the intended reconciliation behavior.

```text
read current Application and relevant resources
if absent: verify orphaned controls and let Kubernetes collect dependents
else if deleting: block activation and follow ownership-based cleanup
else if control is missing or uncertain: block activation and report uncertainty
else if control intent is stopped:
    verify ownership and enforce zero before resolving workload inputs
    reconcile retained routing independently and observe termination
    publish the current stop evidence and resource conditions
else if an existing Deployment is at zero:
    verify drain and prepare the current target at zero before scaling up
    observe convergence and publish the current result
else:
    resolve dependencies and calculate the desired resources
    if blocked: report the current failure and preserve protected resources
    else:
        verify ownership and prepare the configuration revision
        apply only necessary changes to owned fields
        observe the target rollout and required dependencies
        publish the result for the current Application generation
```

Recheck the instance, control revision and target before publishing success. If the input changed during processing, evaluate the new state. Repeating reconciliation with unchanged inputs and equivalent resources must cause no new rollout, redundant write or condition timestamp change. Independent API writes may succeed partially. A later pass must verify what exists and converge without assuming a transaction across resources.

Prefer Kubernetes garbage collection for owned resources. Add a finalizer only for a documented need beyond normal ownership. Removing a port or domain removes the corresponding owned networking resources. Shared inputs and foreign resources remain untouched.

## Status, ownership, and failure behavior

Generation-correct readiness, UID-safe ownership, protecting healthy previous capacity where the strategy allows it, and no automatic rollback are required. The lifecycle observations and their revision binding are required. Exact diagnostic reason names remain proposals. No failed target may be certified by an old healthy revision. Preserve prior configuration while it is needed by existing or replacement Pods. A new generation or a change to effective inputs requires a new assessment. Withhold running readiness while the target is incomplete or a required certificate is pending.

The status includes `observedGeneration` and conditions. Application and Deployment generations are independent. Compare the observed Deployment generation with its current generation, verify the desired template and owned resources, and evaluate current counters. A shared input can change the target without changing the Application generation. A Deployment `Progressing=True` condition alone is insufficient because it can persist after availability drops.

For a running control intent with desired count `N`, report `Ready=True` only when all of the following hold.

- The Application UID and generation and the control UID and generation still match the assessment. Required owned resources and the current desired template, including the selected configuration, are coherent.
- The Deployment controller has observed the current Deployment generation. Its non-terminating total, updated, ready and available replica counts each equal `N`. No old or surplus active replicas remain in the rollout. Availability includes the stability interval.
- The target belongs to the current ownership chain. A delayed event or an old ReplicaSet cannot establish success. Required routing and certificate operations have converged when applicable.

Readiness does not certify external DNS, uninterrupted traffic or identical image bytes behind a mutable tag. Preserve condition transition timestamps on a semantic no-op.

### Observed lifecycle and conditions

The four observed states are required. Use the following condition mapping within the generation-aware status model. Derive the state from current observations and the control intent. No separate phase field is needed.

| Observation | Evidence | Readiness |
| --- | --- | --- |
| `Starting` | Running requested, initial creation or restart awaiting the current target. Include blocked preparation, pull failures and partial convergence. | False until current readiness evidence passes. |
| `Running` | Current workload has converged. During an update, report Running with a separate rollout condition if an established workload remains active. Distinguish progress from degradation. | True only for the current converged target. A degraded rollout is unready. |
| `Stopping` | Stop requested, drain pending, drift detected or termination unconfirmed. | False. Report uncertainty or failure separately from an ordinary drain. |
| `Stopped` | Stop requested and verified termination evidence holds for the current instance. | False by intent. No application failure is implied. |

The `status.observedControl` contains only `uid` and `generation` from the control metadata. Record the pair actually assessed alongside the Application's `observedGeneration` and conditions. A control spec change increments its generation without changing the Application generation. Recreating a control changes its UID even if the generation repeats. Treat resource versions as opaque write preconditions. Never compare generations across objects.

Require matching Application UID and generation, control UID and generation, current intent, owned workload and target evidence before accepting completion. Recheck both objects before publishing. If control is missing or uncertain, clear the current correlation, report the obstacle and withhold success. Consumers must compare observations with the current control. A stale status write cannot certify a newer command.

Use a dedicated `Stopped` condition for verified termination under a stopped intent. Set it false for a running intent or an observed active workload and unknown for insufficient evidence. During a start, distinguish a still-drained workload from an authorized stop. Keep readiness and bounded failure reasons separate so a missing source or pending certificate cannot mask completed termination. Status is read-only evidence for authors and never a command channel.

Use the condition's `lastTransitionTime` for the observed change into or out of a verified stop. Preserve it across repeated reconciles and edits that leave the condition unchanged. Recheck evidence and advance the observed configuration or control revision even when the transition time stays unchanged. Correlate observations with the Application UID and generation and, where present, the Deployment UID, observed generation and target revision. Keep configuration identities opaque. The timestamp records observation, not exact process exit. A current condition is not a history of all transitions.

### Failure and recovery scenarios

Retry transient errors with bounded backoff and limit API pressure. The following table describes intended runtime outcomes. Reason names are proposed. Use current observations from the owned Deployment, ReplicaSets and Pods. Report bounded, redacted messages. Never rewrite the user's spec, change the requested replica count to recover, automatically roll back or permanently stop processing a failed generation.

| Scenario | Expected outcome |
| --- | --- |
| Initial image cannot be pulled | Report the target as unready with the observed pull failure, such as `ErrImagePull` or `ImagePullBackOff`. There is no previous capacity. Kubernetes retries with backoff. Reconcile again when access or the requested image changes. |
| Broken image or failed readiness during a rolling update | Report the new target as unready. Preserve remaining healthy capacity where possible and protect the configuration of retained ReplicaSets. A partially advanced rollout may have fewer old Pods than it started with. |
| Replacement image fails | Report the unavailable target and any loss of service. Old Pods may already have terminated. A later successful pull or corrected spec can restore capacity. |
| Surge Pod cannot be scheduled | Report pending placement and a safe reason such as insufficient CPU or memory. Preserve the requested count and resources. If progress stalls, report `ProgressDeadlineExceeded` when observed. A pending Pod alone does not establish permanent failure. |
| Stop with failed rollout or missing inputs | Drain the owned workload before resolving dependencies. Report stopping until verified. Retain the requested count and protected resources. |
| Start during drain or with a missing dependency | Wait for termination and a verified target. Report the obstacle. Do not scale stale replicas or change the request. |
| User increases replicas while running | Scale the same Deployment. Withhold readiness until the additional target replicas are available. No replacement of healthy Pods is required solely for the count change. |
| User decreases replicas while running | Let Kubernetes select excess Pods for termination. Reevaluate the new count without manually deleting Pods or rewriting the template. |
| Same effective configuration submitted again | Reuse the valid matching snapshot. Avoid redundant writes, rollouts and condition transitions. |
| Registry tag changes without an Application update | Do not start a rollout. A later container launch follows the selected pull policy and may use different bytes. |
| Operator restarts during rollout | Read the current control, Application, owned Deployment, active ReplicaSets, Pods and snapshot intent from Kubernetes. Recompute the target and status. Continue only necessary work. Do not restart healthy Pods or assume the previous result is current. |
| Invalid request or unresolved dependency | Reject malformed input before persistence. For a valid request with a missing dependency or incomplete snapshot, report the obstacle and leave protected resources intact. Resume when the dependency is restored. |

The following proposed reason names distinguish request rejection from runtime observations.

| Stable reason | Use |
| --- | --- |
| `InvalidImage`, `InvalidResourceQuantity`, `ResourceBelowMinimum`, `RequestExceedsLimit`, `InvalidReplicas`, `InvalidPort`, `DomainRequiresPort`, `InvalidDomain`, `ProbeRequiresPort`, `InvalidProbePath`, `InvalidEnvName`, `InvalidEnvValue`, `InvalidEnvFrom`, `InvalidOverwrite`, `InvalidRegistrySecret` | Field-specific request rejection. Do not echo user values or Secret contents. |
| `ControlUnavailable` | Missing, invalid or unreadable control. Preserve capacity and withhold activation or growth. |
| `ContainerCrash`, `ProbeFailed` | Report a current crash or probe failure without exposing application output. |
| `ReferenceNotFound` | A required same-namespace shared source or registry Secret is unavailable after admission. Include only safe source identity and field. |
| `ImagePullBackOff`, `ErrImagePull` | A target container is waiting for an image. Report a safe observation without registry credentials or raw provider errors. |
| `Unschedulable` | A target Pod cannot be placed. Report the observed constraint without claiming permanent failure. |
| `ProgressDeadlineExceeded` | The Deployment reported stalled progress. Preserve remaining healthy resources and required configuration. Continue observing recovery. |
| `RevisionLimitExceeded` | Every retained snapshot is in use; defer new allocation without deleting live history. |
| `ConfigurationTooLarge` | A Kubernetes object-size limit prevents a safe snapshot; do not truncate. |
| `SnapshotMissing` | The original historical snapshot cannot be proven or reconstructed. |
| `ForeignResource` | A same-name resource has no matching controller owner; do not adopt or modify it. |
| `DomainConflict` | Another Ingress already claims the host; do not modify that object. |
| `WaitingForCertificate` | Optional TLS is enabled and a current-generation certificate is not yet issued. |

Conditions must include the Application generation that produced the result and a concise, redacted message. They must not contain environment values, Secret data, raw CR contents, or credentials.

## Security and operational invariants

- Run the Operator as a non-root identity with narrow filesystem access, capabilities and RBAC. Grant only the required verbs and resources. Runtime ownership checks remain necessary even with RBAC.
- Disable automatic ServiceAccount token mounting in workloads. Exclude privileged and host access from the public API. Restrict references to the Application namespace. The administrator trust model must account for the ability to run code and read Secret data.
- Keep environment values, Secret contents, credentials, sensitive annotations and complete objects out of diagnostics. Use bounded reasons and safe correlation fields in structured logs. Deduplicate and rate-limit events. Read-only diagnostic bundles use an explicit field allowlist and exclude application logs and last-applied annotations by default.
- Expose metrics only with authenticated HTTPS access and a reader policy. Use a bounded set of labels. Exclude application names, UIDs, domains, image references, generations and error text. Disable profiling endpoints by default. Monitoring is optional.
- Ordinary uninstall preserves CRDs, Applications, protected controls, workloads, shared data and the installation namespace. Preserve admission protection across removal and reinstall. Purge requires a separate explicit action.

## Operational scope and installation

The intended Alpha targets trusted, administratively managed clusters with one Namespace per Project. It supports existing images, one container, private registry references, positive scaling, protected Start and Stop, rolling and replacement updates, separate requests and limits, ordinary configuration and external Secrets. Workers can omit a port. A Service and single-domain Ingress are optional. TLS requires explicit installation configuration. The Operator must support ownership checks, bounded retries, interruption recovery and current-target readiness. Only tested distributions, versions, architectures, installation modes and measured limits may be advertised.

**Trust profile.** Use trusted project administrators and restricted configuration writers. A writer who can select an image and mount a Secret can expose project data. Do not rely on hiding Secret reads from a writer who can run arbitrary code with that Secret. Treat that ability as privileged. Limit references to authorized project inputs through platform authorization and admission. Restrict direct configuration writes to trusted project identities. Keep privileged credentials outside project namespaces and require platform controls for access, quotas, Pod Security and network isolation. Namespace separation alone is insufficient. Verify the cluster's RBAC, admission, network enforcement, ingress class and optional certificate dependencies. This design offers no hostile-tenant isolation guarantee.

**Operational signals.** Provide separate Operator liveness and readiness endpoints for process health and required dependencies. Application probes assess the workload. Publish structured redacted logs, generation-aware conditions, bounded deduplicated Events, and basic reconciliation count, errors, duration and work-queue metrics. Use finite labels, excluding names, UIDs, images, domains, generations, raw errors and values. The platform may collect container logs and scrape authenticated HTTPS metrics with an authorized reader. Collection and storage belong to platform infrastructure. Keep the minimal installation independent of collectors, dashboards and advanced alerts. Preserve the planned optional integrations and the read-only, allowlisted diagnostic bundle.

Diagnose scheduling, image pulls, crashes, probe failures, missing dependencies, ownership conflicts and stalled rollouts using current conditions and safe workload observations. Report bounded reason codes and retry transient failures with backoff. Do not include environment values, credentials, raw provider errors, full objects or application logs in the bundle.

**Evaluation installation.** The [evaluation installer decision](appendices/adr/0004-evaluation-installer.md) covers the fixed candidate and its admission trust. The [installation guide](../guides/en/installation.md) describes the available procedure.

**Release path.** The planned release installer selects an explicit GitHub Release version, fetches its published manifests and digest-pinned image references, and verifies integrity and provenance before applying. Check required tools, target context, permissions and prerequisites. Repeat installation of the same version must converge without unnecessary replacement. Use an explicit verified upgrade for version changes. No local Operator build is required. The fixed evaluation installer is available separately. The version-selectable release installer and final release are planned.

**Enforcement ordering.** Install CRDs, narrowly scoped permissions and admission dependencies first. Establish trusted serving certificates and a ready admission endpoint before registering fail-closed checks. Enable provisioning and workload reconciliation only after verifying protections. Keep admission available through upgrades. On a failure, suspend writes and restore the protected path before resuming. Never work around an outage with a fail-open policy.

Ordinary uninstall preserves the CRDs, Applications, controls, workloads, shared data and installation namespace. Quiesce writers and revoke configuration and management writes before removing admission. Confirm enforcement is no longer needed for active writers, unregister webhook bindings before removing their backend, and verify removal. If writers cannot be isolated, retain working admission or defer removal. An absent enforcement mechanism cannot provide equivalent protection. Reinstall and verify safeguards before restoring access. Explicit purge is separate and must verify identity and retention rules.

Core, billing, builds, registry hosting, autoscaling, persistent volume products and backups are outside this Alpha. No production capacity, recovery guarantee or supported distribution is established by the current experiments.

## Examples

**Alpha illustration.** The baseline rejects the registry, strategy, routing and environment fields shown here. For a runnable example, use the [nginx quickstart](../guides/en/quickstart.md).

This full example illustrates the target contract. The image and paths are illustrative. No image availability, endpoint behavior or deployment is claimed. The provisioner supplies the Project namespace, authorized references and separate control.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: backend
  namespace: project-demo
spec:
  image: ghcr.io/example/backend:1.0.0
  registrySecret: registry-credentials
  replicas: 3
  strategy: rolling
  resources:
    requests:
      cpu: "250m"
      memory: "128Mi"
    limits:
      cpu: "500m"
      memory: "256Mi"
  port: 3000
  domain: api.example.test
  probe:
    startup:
      path: /health/startup
    readiness:
      path: /health/ready
  envFrom:
    - configMapRef:
        name: shared-settings
    - secretRef:
        name: database-credentials
  env:
    - name: NODE_ENV
      value: production
    - name: LOG_LEVEL
      value: info
    - name: DEBUG
      value: false
```

The minimal worker omits routing and HTTP probes. With running intent and no replica count, it requests one copy.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: worker
  namespace: project-demo
spec:
  image: ghcr.io/example/worker:1.0.0
  resources:
    requests:
      cpu: "100m"
      memory: "64Mi"
    limits:
      cpu: "250m"
      memory: "128Mi"
```

The [English guide](../guides/en/README.md#how-many-copies-would-run) shows a three-replica configuration and how to scale it to four.

The [no-port fixture](../../modules/operator/tests/testdata/contracts/worker.yaml) uses a pinned image digest and omits HTTP probes. It illustrates the worker manifest shape using nginx as a schema example. The [precedence examples](../../modules/operator/tests/testdata/contracts/environment-precedence.json) include expected results for synthetic inputs.

## Scope and validation limits

**Disposable workload evidence.** The [protected main run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) used bundle revision `038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9` and the [published image](https://github.com/mirzawho/paas-engine/actions/runs/52782599394) from `b389d3d5203b94748758db5dfb1c67d8f9bdf37736c26a63886a2ef631ee86f6`. The pinned OCI index was `sha256:0be5cb0baf0d26daa2e8721d0ea7c58d1328ffb66c31a40c44aaee425a7f0774`. Each single-node kind cluster ran Kubernetes 1.37.0 on Linux amd64 or arm64. The tests covered the installed admission and roles, repeat installation, current readiness, internal HTTP, scaling, protected drain, restart and resumption. They establish neither multi-node nor production compatibility.

**API-server experiments and remaining validation.** The [dependency appendix](appendices/dependencies.md) distinguishes Kubernetes client modules v0.37.4 from the tested 1.37.0 API server. Kubernetes 1.37.4 remains untested. The disposable server has no kubelet or controller manager. It cannot establish workload execution, garbage collection, network traffic, certificate issuance or production availability.

| Question | Evidence and remaining validation |
| --- | --- |
| Which JSON values survived API-server storage? | On Kubernetes 1.37.0, ordinary JSON requests preserved omitted values, explicit null, empty strings, booleans, nested arrays and objects, ordered duplicates, and the integer `9007199254740993`. Arbitrary-precision decimals, other encodings and typed controller decoding remain unverified. |
| Which environment values and ConfigMap keys passed validation? | The test webhook rejected direct NUL and invalid keys. Escaped controls inside structured JSON survived storage. Kubernetes normalized malformed UTF-8 to U+FFFD before admission. The handler cannot distinguish replacement from literal U+FFFD. Strict raw-byte rejection requires a boundary before Kubernetes decoding. See the [tested key cases](appendices/adr/0003-schema-and-admission.md#admission). |
| Which mechanism rejects unknown or otherwise invalid opaque fields before storage? | The experiment used a structural schema, CEL and a temporary validating webhook. Production deployment requires TLS, bootstrap and availability checks. |
| How are registry Secret existence/type and domain collisions surfaced? | Verify that admission rejects malformed fields and reconciliation reports missing or wrong-type Secrets and host conflicts without modifying foreign objects. |
| Does the accepted image pull policy work on creation and update? | Verify the template policy and actual image IDs on a real cluster for each reference form. |
| Do scaling and rollout behavior match the accepted contract? | Exercise scaling, surge constraints, readiness, interrupted rollouts and replacement in a disposable cluster. Verify stable identity, protected configuration, failure reporting and recovery after restart. |
| Does the installation honor the redirect and issued-Secret policies? | Validate routing and certificate cleanup behavior in a disposable cluster. |

### Required lifecycle validation

Use these scenarios to verify the baseline and repeat them as the remaining Alpha features become available. Use ordinary API-server create and update requests to verify positive integer bounds, omission, explicit null and rejection of lifecycle fields without changing the prior generation. Test immutable control identity, intent validation, conditional patches, admission protection and RBAC with distinct credentials and authorization enabled. Verify trusted create and denial of unauthorized replacement. Check denied writes to the control, status, protected metadata and managed Deployments. Test authorized writes and stale preconditions. A default privileged envtest client cannot prove these boundaries. The experiment checks rejection of selected lifecycle fields. It cannot prove Pod behavior.

Use a disposable cluster with a real controller, scheduler and kubelets. Record the Operator image, Kubernetes version, Application and control UIDs and generations, Deployment UID and observed generation, ReplicaSet and Pod identities, requests and conditions. Use bounded waits and redacted diagnostics. Exercise the baseline on the first installable bundle. Repeat it with the complete configuration and networking features on the release candidate and verify the published release.

| Scenario | Required observations |
| --- | --- |
| Register and start | Explicit running intent starts one replica when replicas are omitted. A positive count converges. An authorized stop before workload creation prevents startup. Watch for transient Pods across restart. |
| Stop a healthy or unhealthy workload | Keep the spec and Service identity. Observe termination, zero owned ReplicaSet counts, no owned Pods and released CPU and memory requests in scheduler accounting. Check the stopped transition and absence of ready application endpoints after propagation. |
| Stop during a failed or interrupted rollout | Drain all revisions despite failed pulls, readiness or missing shared sources. Protect referenced snapshots. Start during drain and verify that no obsolete revision scales up. |
| Edit while stopped | Reapply the manifest and change image, CPU, memory, replicas, inline and shared inputs. Attempt user-controlled metadata overrides. Confirm no new Pods or snapshot activation. Restart the Operator and repeat the stop. Externally scale the Deployment and verify correction. |
| Start and recover | Verify the latest requested count, actual image IDs, resources and effective configuration on every new Pod. Test unavailable dependencies, failed pulls, recovery, repeated requests, superseded generations and restarts during both transitions. Verify stable identities and no spec rewrite. |
| Authorization and durable control | Use the native management procedure. Verify no patch follows a failed, empty, ambiguous or mismatched Application read. Deny an ordinary author a control patch, Application replacement, status write and direct scale operation. Restart or fail over the controller. Remove a control in an isolated fault test and verify no automatic start or scale-up. Preserve existing running capacity. |
| Identity and supersession | Delete and recreate an Application with the same name. An old UID or orphan cannot govern its replacement. Interrupt provisioning between the Application and control writes. Verify that recovery cannot silently start. Interrupt cleanup and check UID-safe orphan handling. Race lifecycle requests and configuration updates. Verify stale control evidence cannot certify a newer command even with an unchanged Application generation. |
| Uncertain termination | Exercise node loss and forced deletion in an isolated fault test. Verify honest uncertainty reporting and no claim of physical fencing. Check condition timestamps, generation correlation and absence of secret material. |

Verify that the Operator contains no pricing, credit, payment or accounting logic. Record actual authorization and workload evidence separately.

## Requirement to validation map

| Requirement | Evidence needed |
| --- | --- |
| Shape, quantities, field removal and JSON preservation | Run `make check`. Compare fixtures with the generated schema. Use ordinary API requests and verify rejected updates preserve the prior generation. |
| Configuration precedence and sensitivity | Check the synthetic precedence cases. Future pure normalization tests and workload tests must prove selected values, immutable references and no leak on failed rollout. |
| Authorization and lifecycle | Exercise distinct identities, actual admission and RBAC, missing control, stale requests, replacement UIDs and administrator commands. Run the lifecycle matrix on a disposable workload cluster. |
| Execution and networking | Verify real image IDs, per-replica quantities, scheduling, startup and readiness behavior, rolling and replacement updates, Service identity, traffic and optional TLS. |
| Operations and release | Verify redacted signals and bounded labels, failed dependency recovery, repeat installation, upgrade and removal using the actual release artifacts. Demonstrate the first bundle and final release independently. |
| Production envelope | Publish only measured capacity, fault and soak results and verified distribution and architecture combinations. Synthetic and API-only evidence cannot establish them. |

## Module layout and verification

The only Go module is `modules/operator`. The API tests live in `tests/integration` and `tests/testdata/contracts`. The baseline API, admission and protected workload lifecycle are implemented. The installation and workload checks live in `tests/e2e`. The tree includes planned `internal/env` and `internal/observability` packages and future work within existing packages. Create directories only when they have real responsibilities.

```text
modules/operator/
  api/v1alpha1/          Application, control and status types, scheme and generated copies
  cmd/manager/           process startup, manager wiring and health endpoints
  internal/config/       installation settings and validation
  internal/validation/   strict API checks and quantity comparison
  internal/webhook/      admission handlers
  internal/controller/   watches, reconciliation, ownership, builders, revisions and status
  internal/env/          deterministic normalization and source precedence
  internal/observability/ redacted projections, Events and bounded metrics
  config/                generated CRDs, RBAC, manager manifests and samples
  tests/integration/     disposable API-server experiments and integration tests
  tests/testdata/contracts/ synthetic inputs and expected results
  tests/e2e/             real workload and installation tests
```

### Baseline Operator permission matrix

This matrix describes the baseline permissions. The installed roles are exercised in disposable clusters. The matrix alone does not establish workload execution. `role.yaml` is generated from controller markers with `make manifests`; namespaced rules are generated from markers in the RBAC package. Bind the cluster role only to the Operator ServiceAccount, and bind the namespaced role only in `paas-engine-system`.

| Scope | API group and resource | Verbs | Purpose |
| --- | --- | --- | --- |
| Cluster | paas.mhmirzaei.ir applications | get, list, watch | Observe Applications in existing and new namespaces. |
| Cluster | paas.mhmirzaei.ir applications/status | get, patch, update | Report status without modifying spec. |
| Cluster | apps deployments | get, list, watch, create, patch, update, delete | Observe and manage verified owned Deployments. |
| Cluster | core services | get, list, watch, create, patch, update, delete | Observe and manage verified owned Services. |
| Cluster | apps replicasets | get, list, watch | Observe workload descendants. |
| Cluster | core pods | get, list, watch | Observe workload descendants. |
| Cluster | admissionregistration.k8s.io validatingwebhookconfigurations, name `paas-engine-webhook` | get | Verify the fail-closed registration. |
| System namespace | paas.mhmirzaei.ir applicationcontrols | get, list, watch, delete | Observe controls and delete verified orphans only. |
| System namespace | coordination.k8s.io leases | get, create, update | Leader election. |

Owner references use `blockOwnerDeletion: false`; they do not require Application finalizer permission or a custom finalizer. The API fixture must verify owner-reference admission under the Operator identity. RBAC cannot limit workload or control deletes to owned objects: authoritative UID and ownership checks are mandatory. The Operator has no Application spec write, Namespace, Secret, node, persistent volume, RBAC or impersonation permission. Future shared source, registry credential, domain, certificate or monitoring capabilities must explicitly revise the matrix, bundle and positive and negative authorization tests in the same change.

Only trusted provisioners may create Applications, and configuration, management and Operator credentials remain separate. Creating an Application can launch code; image selection and future same-namespace Secret or shared-source references can expose project data. Same-namespace checks and runtime ownership checks do not authorize an end user or provide hostile-tenant isolation. Future features must enforce or clearly limit the reviewed administrator policy.

The shared Application and Deployment watches require cluster-wide list/watch access; protected ApplicationControl reads and watches are limited to the installation namespace. The trusted-administrator profile still applies. Because Applications may reside in `paas-engine-system`, deleting that namespace can delete user workloads; ordinary uninstall must preserve it.

The manager starts the trusted admission endpoint before requiring the installed validating registration. Manager readiness requires the Application, Deployment, Service and system-namespace control watches and synchronized caches, trusted serving TLS and the matching fail-closed registration. Its current controller reconciles a Deployment for verified running intent and publishes a Ready condition only for the current Application generation and control UID/generation after owned Deployment rollout and baseline Service evidence converge. A configured readiness probe affects Pod readiness; without one, Ready does not prove HTTP application health. A non-running or missing control withholds Ready. A verified stop scales an existing owned Deployment to zero without preparing a new template. The controller reports Stopped only after observing zero replicas and no owned Pods. On Start it verifies the current template and matching ReplicaSet at zero before restoring the positive count. The manager source manifest uses an unconfigured image placeholder. The reviewed bundle pins the published image by digest. Disposable cluster tests cover this bundle, the baseline workload and installed roles. Production permissions and deployment remain unverified. See the [admission installation notes](../../modules/operator/config/webhook/README.md).

Use the pinned [toolchain and libraries](appendices/dependencies.md). Use controller-runtime manager, clients, watches and reconciliation, Kubernetes API types and quantity helpers, and the existing logging and metrics facilities. Keep unit tests beside deterministic logic. Use live reads for decisions that cannot rely on cached observations. Do not introduce a plugin framework or Core packages.

## Technical appendices

- [ADR 0001 — Application contract and operating profile](appendices/adr/0001-application-contract.md)
- [ADR 0002 — Immutable effective configuration revisions](appendices/adr/0002-configuration-revisions.md)
- [ADR 0003 — Application schema and admission](appendices/adr/0003-schema-and-admission.md)
- [Pinned dependencies and reproducible verification](appendices/dependencies.md)
- [Operator candidate images](appendices/releases.md)

The [White Paper](white-paper.md) explains the product's motivation and high-level design. These appendices preserve design rationale and experimental evidence. The S02 candidate supports protected Stop and Start. Automatic orphan cleanup remains future work. Complete Alpha and production validation remain outstanding.
