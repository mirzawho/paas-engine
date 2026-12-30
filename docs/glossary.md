# PaaS Engine glossary

Use the English terms below in canonical documentation. Capitalize named components and Kubernetes kinds. Use lowercase for ordinary concepts. An Application is a specific API object. An application in ordinary prose can mean the software it runs.

**Translation rule.** Translate explanatory prose where the table permits it. Preserve every literal identifier exactly, including capitalization. This applies to API kinds, groups, versions, field names, values, commands, flags, paths, resource names, code and image references. For example, keep `kind: Application`, `paas.mhmirzaei.ir/v1alpha1` and `spec.replicas` unchanged. The last column shows protected examples. A dash means the term itself has no dedicated API spelling.

| English term | Meaning and recommended use | Translate in prose? | Keep literal |
| --- | --- | --- | --- |
| PaaS Engine | The project for running existing container images on Kubernetes. Use the full product name. | No | PaaS Engine |
| Application | A namespaced resource describing a workload's configuration. Use the capitalized name for the object. | Explain locally, retain the name | `Application` |
| ApplicationControl | The protected record that binds running or stopped intent to one Application by its Kubernetes unique identifier (UID). Call it the control after introducing it. | Explain locally, retain the name | `ApplicationControl`, `spec.intent` |
| Operator | The Kubernetes component that reconciles authorized intent and reports the result. Use Operator for this component. | Explain locally, retain the name | `paas-engine-operator` |
| Core | The planned platform component responsible for Projects, provisioning and business authorization. Identify it as planned. | Explain locally, retain the name | Core |
| Project | A platform grouping with one Kubernetes namespace. A Project can contain several Applications. | Yes | — |
| Namespace | A Kubernetes scope for names and access. Use namespace for the concept and Namespace for the kind. | Yes | `Namespace`, `metadata.namespace` |
| Deployment | The Kubernetes controller resource that manages the workload's ReplicaSets and rollout. | Yes | `Deployment` |
| Pod | The Kubernetes unit that runs the application container. Use Pod when referring to the actual object. | Yes | `Pod` |
| Container | The running instance of an image inside a Pod. Use container for the process environment. | Yes | `containers` |
| Replica | One copy of the workload. Distinguish requested running capacity from the actual Pod count. | Yes | `spec.replicas` |
| Workload | The resources that run the application. Name the Deployment or Pods when the distinction matters. | Yes | — |
| Reconciliation | The Operator checks actual resources against authorized intent and corrects differences. Explain it as a repeated process. | Yes | — |
| Rollout | The transition to a new Pod template. Use scaling for a count change alone. | Yes | — |
| Readiness | Evidence that the current target is available. Specify whether you mean a Pod, the manager or the Application. | Yes | `Ready`, `readinessProbe` |
| Admission | Checks on a Kubernetes request before storage. Name the validating webhook when explaining its role. | Yes | `ValidatingWebhookConfiguration` |
| ConfigMap | A Kubernetes object for ordinary configuration. Identify the supported version before describing references from an Application. | Yes | `ConfigMap` |
| Secret | A Kubernetes object for sensitive values such as admission serving credentials. Describe its purpose without exposing data. | Yes | `Secret` |
| Service | A stable Kubernetes network endpoint. The baseline provides an internal Service for a declared port. | Yes | `Service`, `ClusterIP` |
| Resource requests | Per-container CPU and memory used for scheduling. Explain the amount per replica. | Yes | `resources.requests` |
| Resource limits | Per-container CPU and memory bounds. Distinguish the configured limits from observed use. | Yes | `resources.limits` |

See the [Yellow Paper](papers/yellow-paper.md#terminology-and-resource-identity) for precise definitions and the [current baseline](papers/yellow-paper.md#baseline-api-coverage) for available fields.

## Persian equivalents

These examples are **proposals for review**, with no approved Persian vocabulary implied. Retain the English literal in technical examples.

| English | Persian prose | Status |
| --- | --- | --- |
| Workload | بار کاری | Proposed |
| Replica | نسخهٔ همسان | Proposed |
| Resource requests | درخواست‌های منابع | Proposed |
| Resource limits | محدودیت‌های منابع | Proposed |

Propose a change through a pull request with a sentence showing the intended meaning. A fluent speaker and a technical reviewer should check it in context. Mark an equivalent as reviewed only after that review and link the reviewing pull request. Use the [localization guide](localization.md) for new editions.
