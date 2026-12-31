# Writing for PaaS Engine readers

A Kubernetes developer opening PaaS Engine for the first time should be able to choose a guide, complete a task and recognize the result. Start with the reader's goal and the knowledge you can reasonably assume. A developer may know what a Deployment does and still need an explanation of why an Application needs a separate control.

## Choose the page that answers the reader's question

| Reader's question | Form | Example |
| --- | --- | --- |
| What is this product and who needs it? | Overview | Explain the problem, current capability and first useful route. |
| What does a control do? | Concept | Show how the Application and its control determine what the Operator runs. |
| How can I learn this safely? | Tutorial | Walk through a disposable nginx deployment. Start with known inputs and show the result of each step. |
| How do I do this now? | How-to guide | Show an authorized administrator how to stop one Application and verify the drain. |
| Which values are valid? | Reference | Link to the [field table](papers/yellow-paper.md#field-table-and-decision-state) for types, defaults and constraints. |
| Why does this work this way? | Explanation | Use the [White Paper](papers/white-paper.md) to explain the separation of configuration and lifecycle control. |
| What was actually tested? | Maintainer evidence | Record the exact candidate, environment, commands, limitations and outcomes in the technical appendices. |

Choose the main purpose before drafting. Link to related material when a second question arises. Use the existing [documentation index](README.md) and English guides. Keep normative requirements in the [Yellow Paper](papers/yellow-paper.md), design rationale in the decision records and experimental evidence in the technical appendices.

## Map the knowledge and the routes

For a small edit, check who uses the page, where they arrive and what they do next. For a new section or redesign, sketch the structure before drafting.

1. **Map the concepts.** Start with what the reader knows. For example, a Kubernetes user knows a Deployment. Introduce an Application and its protected control before explaining how the Operator reconciles a Deployment. Identify which concepts depend on others and which features are still planned.
2. **Assign a home to each topic.** Inventory existing pages and inbound anchors. For each page record the audience, question, type, prerequisites, outcome and next step. Pick one authoritative explanation. Keep, move or merge existing material and repair links to moved sections.
3. **Trace different routes.** A first-time visitor may need an overview. An experienced administrator can go straight to installation. A developer who already has a verified installation can begin the tutorial. A directory tree cannot show these choices.
4. **Label the links.** Sketch each connection as *source → relationship → destination*. Distinguish a prerequisite from a next step, related explanation, reference or recovery path. Check that required steps form a complete route without loops.

For example, a reader deploying an application needs a verified installation. Understanding the architectural rationale can wait.

| From | Relationship | Destination |
| --- | --- | --- |
| First deployment | Required first | [Verify admission](guides/en/installation.md#verify-access) |
| First deployment | Next step | [Choose capacity](guides/en/application.md#choose-the-running-capacity) |
| First deployment | Related explanation | [Why control is separate](papers/white-paper.md#starting-and-stopping-an-application) |
| First deployment | Reference | [Supported fields](papers/yellow-paper.md#baseline-api-coverage) |
| First deployment | Recovery | [Diagnose a failed rollout](guides/en/troubleshooting.md#find-the-symptom) |

Review the map and rendered prototypes before a broad rewrite. Record the revision, unresolved questions and corrections. Follow the project's delivery rules for authority and stage acceptance.

## Design the page before writing

Open with the outcome and the mental model the reader needs. Keep critical availability, authorization and safety conditions beside the actions they constrain. Link advanced mechanics, rare cases and detailed evidence from the relevant step. Reserve implementation history and CI records for maintainers.

- Use one descriptive H1, H2s for the main questions or tasks and H3s for their parts. Leave space between short sections. Use **bold** for a key decision or action and *italics* sparingly for a term or distinction.
- Use bullets for parallel choices, numbered steps for dependent actions and narrow tables for comparisons. Label code fences with the language. Show expected output separately. Reserve GitHub alerts for important context or a concrete danger.
- Put a visual next to the explanation when it makes a relationship easier to follow. Use a component diagram for responsibilities, a flowchart for decisions, a sequence diagram for ordered interaction or a state diagram for lifecycle. A short explanation may be enough.

Prefer GitHub-compatible Mermaid or a small repository-owned SVG or PNG with maintainable source. Label actors, arrows and states. Distinguish current behavior from plans and explain important omissions. Provide a caption or text equivalent and useful image alt text. Check reading order, contrast and legibility at narrow and wide widths in both themes. Never rely on color alone or invent measurements.

## Give readers a path through the task

1. **State the outcome and scope.** Say who can do the task, what they will have at the end and which version or environment the instructions cover.
2. **Put prerequisites before commands.** Name the working directory, Kubernetes context, namespace, identity and permissions that matter. Explain each variable and placeholder before use. Give readers a way to check the target before a write.
3. **Show the steps in order.** Keep the essential sequence on one page. Link a genuine prerequisite once and keep optional exercises separate. Reuse a single authoritative script or sample and test the documented route. Use a working example and say why a consequential step matters. Keep safety checks, identity tests and failure handling with the action they protect. Separate commands from sample output.
4. **Show what success looks like.** A successful request may only acknowledge a change. For Stop, direct readers to the [current control and conditions](guides/en/administration.md#verify-the-result) and the [termination evidence](papers/yellow-paper.md#stopping-and-termination-evidence).
5. **Help readers recover.** Pair an observable symptom with a safe check and the next action. For example, if the control is missing, verify the Application's identity and follow the [recovery policy](papers/yellow-paper.md#registration-loss-and-cleanup) before requesting a start.

Use headings that describe a task or answer a question. Explain unfamiliar terms where they first matter. Write directly to the reader and name the actor when permissions differ. Prefer “The provisioner creates the control” to “Control creation must be performed.” Use short paragraphs, familiar words and the [glossary](glossary.md). Define an unfamiliar abbreviation on first use.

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

**Before** — an earlier version of [Install in order](guides/en/installation.md#install-in-order).

> The manager must serve HTTPS before registration, and its readiness requires the matching fail-closed registration.

**After** — the same step for an administrator installing the baseline on an authorized disposable cluster.

An Application describes what to run. Its separate ApplicationControl records whether an authorized administrator wants that instance running or stopped. Before Kubernetes stores a new or updated object of either kind, the API server asks the Operator's admission webhook to check the request.

The API server uses the public certificate authority (CA) bundle to verify the webhook's identity. Once registered, the webhook must respond for Kubernetes to accept a matching request.

Withhold permission to create or update Applications and controls until the checks pass. Set `ADMISSION_DIR` to the protected directory prepared by the administrator. Keep the serving key private and obtain the signed certificate and public CA bundle from the trusted issuer. It contains the serving certificate and chain in `tls.crt`, its private key in `tls.key` and the public CA certificates in `ca.crt`. Keep the key out of the bundle and logs.

In the installation shell, check the certificate chain and the Service name with OpenSSL.

```bash
dns=paas-engine-webhook.paas-engine-system.svc
openssl verify -CAfile "$ADMISSION_DIR/ca.crt" -untrusted "$ADMISSION_DIR/tls.crt" \
  -verify_hostname "$dns" "$ADMISSION_DIR/tls.crt"
```

Look for `OK`. If verification fails, check the issuer, chain and Service name before continuing. This checks the files.

As the trusted cluster administrator, follow the [installation sequence](guides/en/installation.md#install-in-order) using the verified cluster context in `INSTALL_CONTEXT`. Verify the bundle, apply the resources, supply the serving Secret and check the live HTTPS endpoint. Once it responds, create the `ValidatingWebhookConfiguration` in that cluster from the verified policy. Include the public CA bundle in `clientConfig.caBundle` and keep `failurePolicy: Fail`. Then wait for manager readiness.

Verify admission and role-based access control before enabling writers. [Grant each role only its operations](papers/yellow-paper.md#baseline-admission-installation). Provisioners create Applications in the Project namespace and controls in `paas-engine-system`. Configuration writers can patch the Application configuration. Only authorized managers can patch intent on their named controls.

**Editorial review.** The reader needs to know when to register the webhook. The revised step explains the trust relationship and distinguishes a local file check from a live request. The [registration code](../modules/operator/internal/webhook/certificates.go) confirms the Service, matching operations and failure policy. The [manager readiness check](../modules/operator/internal/manager/manager.go) requires the matching policy. Waiting for readiness before registration would stall installation. The example keeps the key private and distinguishes configuration access from control access. This historical example explains the order of operations. The [evaluation installer](guides/en/installation.md) now automates these steps. Use that guide for the supported procedure.

## Final read

Separate the technical check from the reader review. Before delivery, give an independent reader the rendered public entry page and the intended audience’s starting knowledge. Withhold the implementation report and expected answers.

Ask the reader to find the product's purpose, current capabilities and first action. Have them trace prerequisites, complete the tutorial in the authorized environment where applicable, recognize success and find recovery and the next task. Ask what they think a diagram means before explaining it.

Record each question, answer, section and route. Note misleading impressions, undefined terms, repeated jumps, missing prerequisites, unclear visuals and any blocked action. Fix actionable problems and repeat affected checks. A useful result is an accurate answer and a safe route the reader can follow. Counts and scores cannot establish comprehension.

Label an agent cold-read as a simulation. Record human feedback only when someone actually participated. Report untested commands, missing evidence and rendering limits. For translations, use the [localization guide](localization.md).

These practices draw on the [Google developer documentation style guide](https://developers.google.com/style) and [Diátaxis](https://diataxis.fr/).
