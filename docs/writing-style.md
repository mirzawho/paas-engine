# Writing for PaaS Engine readers

A Kubernetes developer opening PaaS Engine for the first time should be able to choose a guide, complete a task and recognize the result. Start with the reader's goal and the knowledge you can reasonably assume. A developer may know what a Deployment does and still need an explanation of why an Application needs a separate control.

## Choose the page that answers the reader's question

| Reader's question | Form | Example |
| --- | --- | --- |
| How can I learn this safely? | Tutorial | Walk through a disposable nginx deployment. Start with known inputs and show the result of each step. |
| How do I do this now? | How-to guide | Show an authorized administrator how to stop one Application and verify the drain. |
| Which values are valid? | Reference | Link to the [field table](papers/yellow-paper.md#field-table-and-decision-state) for types, defaults and constraints. |
| Why does this work this way? | Explanation | Use the [White Paper](papers/white-paper.md) to explain the separation of configuration and lifecycle control. |

Choose the main purpose before drafting. Link to related material when a second question arises. Use the existing [documentation index](README.md) and English guides. Keep normative requirements in the [Yellow Paper](papers/yellow-paper.md), design rationale in the decision records and experimental evidence in the technical appendices.

## Give readers a path through the task

1. **State the outcome and scope.** Say who can do the task, what they will have at the end and which version or environment the instructions cover.
2. **Put prerequisites before commands.** Name the working directory, Kubernetes context, namespace, identity and permissions that matter. Explain each variable and placeholder before use. Give readers a way to check the target before a write.
3. **Show the steps in order.** Use a working example and say why a consequential step matters. Keep safety checks, identity tests and failure handling with the action they protect. Separate commands from sample output.
4. **Show what success looks like.** A successful request may only acknowledge a change. For Stop, direct readers to the [current control and conditions](guides/en/administration.md#verify-the-result) and the [termination evidence](papers/yellow-paper.md#stopping-and-termination-evidence).
5. **Help readers recover.** Pair an observable symptom with a safe check and the next action. For example, if the control is missing, verify the Application's identity and follow the [recovery policy](papers/yellow-paper.md#registration-loss-and-cleanup) before requesting a start.

Use headings that describe a task or answer a question. Explain unfamiliar terms where they first matter. Write directly to the reader and name the actor when permissions differ. Prefer “The provisioner creates the control” to “Control creation must be performed.” Use short paragraphs, familiar words and the [glossary](glossary.md). Define an unfamiliar abbreviation on first use.

Use numbered steps for sequences and tables for comparisons. Keep tables narrow enough to scan. Give links descriptive names and meaningful images useful alternative text. Keep essential instructions in text. Cut filler, repeated summaries, marketing claims and warnings that give the reader no action. Judge clarity by whether someone can follow the instructions.

## Check the claim before publishing

| Evidence | What to say |
| --- | --- |
| Implemented and verified | Name the version, environment and observed result. For example, the candidate installation passed on single-node kind clusters running Kubernetes 1.37.0 on Linux amd64 and arm64. [See the installation run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340). |
| Accepted design | Describe the required behavior and identify anything still awaiting implementation. Check the current schema before showing a field as usable. |
| Experiment | State what the experiment measured and its limits. An API-server test can establish admission behavior. Pod scheduling needs workload evidence. |
| Planned capability | Label it as planned. Link to its design when useful and omit installation commands for unavailable features. |
| Unverified behavior | Say which check is missing. Label an illustration or unexecuted example explicitly. |

Check current source, generated schemas, examples and results for the revision you describe. Compare them with the accepted contract. Resolve discrepancies before publishing a claim. Verify commands, flags, paths, image references and artifact locations. Preserve security conditions and limitations. A successful test in one environment does not establish general compatibility.

For a README, lead with the product's purpose, current availability and a useful next link. For a contribution guide, show the first change a contributor can make and how to check it. Describe the observed problem and expected outcome in an issue. Explain the change, impact and actual validation in a pull request. In release notes, state what changed for users, compatibility implications and any action they need to take. Use code comments to explain a constraint or reason. Preserve the required structure of specifications and machine-readable files.

## Example from the installation guide

**Before** — an excerpt from [Install in order](guides/en/installation.md#install-in-order).

> The manager must serve HTTPS before registration, and its readiness requires the matching fail-closed registration.

**After** — the same step for an administrator installing the baseline on an authorized disposable cluster.

An Application describes what to run. Its separate ApplicationControl records whether an authorized administrator wants that instance running or stopped. Before Kubernetes stores a new or updated object of either kind, the API server asks the Operator's admission webhook to check the request.

The API server uses the public certificate authority (CA) bundle to verify the webhook's identity. Once registered, the webhook must respond for Kubernetes to accept a matching request.

Withhold permission to create or update Applications and controls until the checks pass. Set `ADMISSION_DIR` to the protected directory supplied by your trusted issuer. It contains the serving certificate and chain in `tls.crt`, its private key in `tls.key` and the public CA certificates in `ca.crt`. Keep the key out of the bundle and logs.

In the installation shell, check the certificate chain and the Service name with OpenSSL.

```bash
dns=paas-engine-webhook.paas-engine-system.svc
openssl verify -CAfile "$ADMISSION_DIR/ca.crt" -untrusted "$ADMISSION_DIR/tls.crt" \
  -verify_hostname "$dns" "$ADMISSION_DIR/tls.crt"
```

Look for `OK`. If verification fails, check the issuer, chain and Service name before continuing. This checks the files.

As the trusted cluster administrator, follow the [installation sequence](guides/en/installation.md#install-in-order) using the verified cluster context in `INSTALL_CONTEXT`. Verify the bundle, apply the resources, supply the serving Secret and check the live HTTPS endpoint. Once it responds, create the `ValidatingWebhookConfiguration` in that cluster from the verified policy. Include the public CA bundle in `clientConfig.caBundle` and keep `failurePolicy: Fail`. Then wait for manager readiness.

Verify admission and role-based access control before enabling writers. [Grant each role only its operations](papers/yellow-paper.md#baseline-admission-installation). Provisioners create Applications in the Project namespace and controls in `paas-engine-system`. Configuration writers can patch the Application configuration. Only authorized managers can patch intent on their named controls.

**Editorial review.** The reader needs to know when to register the webhook. The revised step explains the trust relationship and distinguishes a local file check from a live request. The [registration code](../modules/operator/internal/webhook/certificates.go) confirms the Service, matching operations and failure policy. The [manager readiness check](../modules/operator/internal/manager/manager.go) requires the matching policy. Waiting for readiness before registration would stall installation. The example keeps the key private and distinguishes configuration access from control access. It illustrates one step of the candidate procedure. The [planned installer](papers/yellow-paper.md#operational-scope-and-installation) is separate.

## Final read

Follow the page as a new reader. Check that the first action is clear, each command has its inputs, the result is observable and failure advice is safe. Check links, headings and examples in rendered Markdown. For translations, use the [localization guide](localization.md).

These practices draw on the [Google developer documentation style guide](https://developers.google.com/style) and [Diátaxis](https://diataxis.fr/).
