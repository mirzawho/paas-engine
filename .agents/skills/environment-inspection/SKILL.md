---
name: environment-inspection
description: Inspect activity-specific prerequisites, tools, targets, and authorization before starting work or after an effective environment change.
---

# Environment inspection

## Purpose and triggers

Establish where the activity will run, what is available, and what remains unknown. Inspection is not permission to install tools or repair every environment difference.

Use this skill at session start before the first task-related action; before accessing another cluster or server, running tests, or deploying; and after an effective change of tools, versions, access, or target. Reuse still-valid findings rather than repeating the entire inspection. Transfer findings through the [handoff protocol](../../protocols/handoff.md); the recipient checks their applicability to its environment and next activity.

## Inspection

1. **Activity and authority.** Distinguish documentation work from authorized product execution. Identify permitted files, operations, and destinations. Tool availability does not grant permission to use it.
2. **Actual command environment.** Establish the working directory, operating system, shell, and architecture. Confirm the product repository root; do not assume the host operating system matches that of the k3s nodes.
3. **Required tools only.** Check availability, effective versions, and compatibility for this activity. The Go target is `1.27`; report absence or incompatibility rather than changing it. Version inspection must not download a toolchain or install packages. For Go, use `GOTOOLCHAIN=local` to prevent automatic toolchain switching/downloads where applicable. An unrelated tool/version difference is not automatically a blocker.
4. **Kubernetes, only when relevant and authorized.** Phase-one acceptance uses an explicitly approved local k3s test target. Obtain its operational configuration through the authorized environment channel. Inspect the confirmed context, namespace, version, node architectures, and access scope. Never infer the target from the default context. Pass the approved context explicitly to commands; do not change global kubeconfig settings. Remote-server testing is outside this local acceptance scope and requires separate authorization.
5. **Test/install prerequisites.** Where needed, inspect the active Ingress Controller, IngressClass, local HTTP entrypoint, image availability, and how the Operator image becomes accessible to the cluster. Current acceptance uses standard Ingress, not Gateway API. Certificates, HTTPS, and a resolver are not prerequisites for this HTTP test. A server-side configuration is not evidence about the local target.
6. **Sample contract.** Inspect each sample independently using the approved values below. No special environment variables or TLS configuration are required. Hostname mapping in `/etc/hosts` is maintained manually by the authorized environment owner; agents must not modify it. A real public domain is unnecessary.

| Application | Image | Container port | Local HTTP address | `domain` value |
|---|---|---|---|---|
| nginx | `nginx:latest` | `80` | `http://nginx.local` | `nginx.local` |
| cathub | `ghcr.io/mirzawho/cathub:latest` | `4000` | `http://cathub.local` | `cathub.local` |
| towaleti | `ghcr.io/mirzawho/towaleti:latest` | `9000` | `http://towaleti.local` | `towaleti.local` |

Each image has a separate Application in `config/samples/`. The `domain` field is a hostname, not a full URL. Port `4000`, not `400`, is the contract for this cathub image; it is not a general assumption about Angular applications.

For acceptance, request `/` through each application's Ingress and Service and expect HTTP `200`. Check the default nginx page and `Welcome to nginx!`; for cathub and towaleti inspect the application's own page and record the result without inventing fixed text or new business-feature tests. Verify resource wiring and Deployment readiness: resources merely existing, a Running Pod, or an isolated `200` is insufficient. Record actual evidence for all three samples, including a separate towaleti result. Connectivity failure calls for reporting the actual environment problem, not reopening the settled response contract. Configuration approval is not evidence that the test has passed.

Apply the [agent security policy](../../policies/agent-security.md). Read only necessary information: presence/absence of configuration and a non-sensitive target identifier are sufficient. Do not dump environment variables, kubeconfig, or Secrets. Even read-only server/cluster inspection requires an approved destination and authority; do not collect additional confidential data for inspection.

## Problems and questions

- Diagnose using existing information and authorized read-only inspection first.
- Before an action dependent on uncertainty affecting correctness, security, destination, or task contract, ask the owner: what was expected, what was observed, the impact, and the decision or authority needed.
- Pause that dependent action until clarified; independent authorized work may continue. Only the [task-execution protocol](../../protocols/task-execution.md) governs transition to `blocked`.
- Without separate authorization, do not install tools, create clusters, change versions, publish images, or change system, DNS, Ingress Controller, or certificate configuration.
- After clarification or repair, repeat only affected checks before resuming authorized work.
- Consult the task's authoritative product contract and existing decisions before asking contractual questions. Record new answers in the existing decision/task record so settled requirements are not guessed again.

## Output

Add a short note to the existing task record or [handoff](../../templates/handoff.md):

- Intended activity, inspection time, and non-sensitive environment identifier.
- Checks performed and actual results, including checks not performed.
- Effective tools/versions, target, and authorization boundaries.
- Problem, question, owner's answer if received, and next action.
- Whether this activity is authorized and feasible, or which prerequisite remains outstanding.

The note grants no additional authority, proves no product test success, and does not complete the task. Preserve valid inspection context according to [execution-loop and context](../../protocols/execution-loop-and-context.md); an initial phase inspection does not remove the need for later activity-specific inspection.
