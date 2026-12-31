# Reader paths and page ownership

Use this map when changing the evaluation guides. The [writing guide](writing-style.md) explains how to test a route. The [Yellow Paper](papers/yellow-paper.md) owns technical requirements. This map assigns each explanation a home.

## Start with the reader

| Reader and starting knowledge | First question and route | What they can do next |
| --- | --- | --- |
| Visitor familiar with containers | [Product overview](../README.md) → [concepts](papers/white-paper.md) | Decide whether the evaluation fits, then choose a guide. |
| Developer who knows manifests | [English guides](guides/en/README.md) → [first application](guides/en/quickstart.md) | Confirm an internal response, then [change capacity](guides/en/application.md#choose-the-running-capacity). |
| Cluster administrator familiar with RBAC and TLS | [Installation](guides/en/installation.md) → [access checks](guides/en/installation.md#verify-access) | Release scoped access after verified admission. |
| Provisioner or manager with a verified installation | [Administration](guides/en/administration.md) → [verify the result](guides/en/administration.md#verify-the-result) | Confirm the exact instance, current status and drain or resumption. |
| Operator diagnosing a symptom | [Troubleshooting](guides/en/troubleshooting.md) → [current request](guides/en/troubleshooting.md#check-the-current-request) | Locate the failing layer, correct it with the right identity and recheck. |
| Contributor who knows Git | [Contributing](../CONTRIBUTING.md) → [local checks](../CONTRIBUTING.md#local-checks) | Verify a change. Consult the contract or evidence as needed. |

Experienced readers can go straight to their task. The learning order is **product → capability → concept → task → example**. For instance, PaaS Engine manages a rollout. A port gives the workload an internal Service. The tutorial checks a response through that Service using nginx as one example.

## What depends on what

Read each arrow as a named relationship. The current evaluation uses the Operator, Kubernetes and trusted administrators. The platform vision also includes planned Core, Builder and Registry.

- **Project → contains** Applications in one provisioned Namespace. Today the administrator provisions it. Core is planned to own Projects, authorization and provisioning.
- **Application → describes** one existing image, capacity and optional port and probes. **ApplicationControl → controls** whether the exact instance identified by namespace, name and UID may run. A trusted provisioner binds the two. Only authorized management can change intent.
- **Writes → depend on** Kubernetes RBAC and fail-closed admission. The API server checks the serving certificate against the registered CA before calling the webhook. This trust is for admission.
- **Operator → reconciles** the two API records into an owned Deployment and, for a port, an internal Service. Kubernetes rolls out ReplicaSets and Pods and routes to ready endpoints. The Operator observes convergence and reports status against both independent revisions.
- **Stop → requests** zero effective replicas. Observed drain precedes Stopped. **Start → depends on** completed drain and the latest verified target at zero after an applied stop. Missing control blocks activation and growth. Neither status nor a Service proves physical isolation.
- **Accepted beyond the evaluation** · The wider Alpha contract covers shared configuration, public routes and opt-in application TLS. **Planned platform services** · Core, builds, registry hosting and commercial policy are future work. The [baseline coverage](papers/yellow-paper.md#baseline-api-coverage) distinguishes the supported fields from the wider design.

## Routes and visuals

**Recommended path** · Overview → Learn → Get started → Use → Operate. Reference and contribution routes are direct. Use a short return link to the guide index, a labeled prerequisite before the first action, recovery at the point of failure and one useful next step at the end.

| Page and owner | Reading order and visual | Required → outcome | Optional or recovery |
| --- | --- | --- | --- |
| Root README · discovery | Purpose, evaluation limits, routes, capabilities, two-input diagram, getting started, roadmap, contribution | Container basics → choose a route | White Paper |
| Documentation home · all audiences | Learn, Get started, Use, Operate, Reference, Contribute | A question → find its canonical answer | English learning path |
| English index · learners | Role choices and a learning flow from installation through operation | A goal → pick the first task | Direct task links |
| White Paper · concepts | Project, two records, API, Operator, Kubernetes, status, trust and limitations. Show the responsibility boundary, reconciliation feedback and Stop/Start transitions. | Kubernetes basics → explain who can run what | Yellow Paper |
| Installation · administrators | Trust sequence, installer order, verification, repeat and recovery | Disposable cluster, verified identity and permissions, writers withheld → verified candidate and scoped access | Failure recovery and admission reference |
| Quickstart · developers with provisioner | Define, provision, inspect current status, request HTTP, clean up. Numbered steps with separate results. | Verified installation, namespace, client and distinct identities → response and safe cleanup | Configuration, management and troubleshooting |
| Application · configuration writers | Worker and web examples, capacity, probes, status and supported fields | Existing namespace and authorized configuration → valid manifest | Tutorial and field table |
| Administration · provisioner and manager | Binding, conditional commands, observed drain, restart, recovery and retained control | Scoped access and verified identity → confirmed operation | Lifecycle contract and troubleshooting |
| Troubleshooting · operators | Decision flow from rejected write through intent, readiness and connectivity to recovery | Trusted record and read access → identify the failure and repeat the check | Installation recovery, status and HTTP checks |
| Yellow Paper · implementers | Ownership, decisions, API, lifecycle, operations, examples and validation | Concepts → precise contract | ADRs and appendices |

Keep the tutorial on one page. Its current route jumps into administration for creation, identity and readiness, then back to HTTP. Include the essential actions inline. Keep conditional management in its own guide. Share tested commands where practical and exercise the published steps in the existing native fixture.

## Migration and maintenance

Keep the existing paths. Rework the root, both indexes and White Paper. Move the index's scaling explanation to the Application guide. Keep a short link at the old anchor for readers arriving from the Yellow Paper. Merge repeated setup into the tutorial and retain advanced operations in administration. Keep the specification, history and evidence separate. The [admission reference](../modules/operator/config/webhook/README.md) owns manager wiring, while installation owns the user procedure.

- **#140** owns the two indexes, concepts and reference orientation. **#141** owns application, quickstart, administration and troubleshooting. **#135** owns installer instructions once the executable is verified. **#142** integrates the root and final routes. Each change keeps existing destinations working until the replacement exists.
- **#131–#134** own design, distribution, installer and tests. The convenience installer is planned until verified. **#136** owns evaluation evidence. Keep evidence and version details in references.
- Prefer a small diagram with a text equivalent at the point of explanation. Use a flow for a decision, a sequence for trust and a state transition for lifecycle. Keep labels legible on a phone and in both themes. Check headings, code overflow, contrast, link targets, keyboard navigation and text alternatives. Use alerts only for a consequential choice.
- For each edit compare inbound anchors, update links in the same change and exercise the route from the real entry point. Check changed procedures against their actual fixture. Record simulated reader findings separately from human feedback and runtime evidence.

### Reference routes

All of these pages stay in place. The [blueprint issue](https://github.com/mirzawho/paas-engine/issues/139) links the starting heading inventory and reference routes. Read the rows as reference pages with existing tables or text unless marked as a guide or decision. The named starting point is the reader's prerequisite. The result names the topic the page owns.

| Reader and page | Starting point → answer | Next or optional |
| --- | --- | --- |
| Contributor · [contribution guide](../CONTRIBUTING.md) | Git basics → run checks, find an issue and submit a pull request | Engineering workflow |
| Administrator · [security](../SECURITY.md) | Trust boundary → decide who may run code | Admission reference |
| Maintainer · [admission](../modules/operator/config/webhook/README.md) | Manager configuration → understand serving and registration | Installation recovery |
| Implementer · [application decision](papers/appendices/adr/0001-application-contract.md) | Field table → understand lifecycle and resource choices | Configuration decision |
| Implementer · [configuration decision](papers/appendices/adr/0002-configuration-revisions.md) | Environment contract → understand planned snapshots and retention | Compatibility |
| API reviewer · [schema decision](papers/appendices/adr/0003-schema-and-admission.md) | Admission model → distinguish experiment from enforcement | Input validation |
| Developer · [dependencies](papers/appendices/dependencies.md) | Local checks → identify pinned versions and verification commands | Engineering workflow |
| Maintainer · [candidate evidence](papers/appendices/releases.md) | Build identity → verify the source and recover interrupted publication | Bundle evidence |
| Contributor · [engineering](engineering.md) | Contribution process → use role and delivery checks | Repository instructions |
| Agent · [instructions](../AGENTS.md) and [Claude adapter](../CLAUDE.md) | Authorized issue → find the right skill and checks | Engineering workflow |
| Editor · [writing](writing-style.md) | Reader goal → select a form and test the route | Glossary |
| Translator · [localization](localization.md) | English source revision → preserve meaning, links and access rules | Glossary and review |
| Reader or editor · [glossary](glossary.md) | Unfamiliar term → choose consistent wording | Concepts or translation |

### Section and anchor changes

**Default** · Keep every other section on its current page and fragment. This includes all contract, reference, evidence and contributor headings. Rework prose and add diagrams in place. For the following exceptions, paths are relative to the repository root. Retain a short link under the old heading when a fragment moves. Update all in-tree links to the destination in the same change.

| Source | Action and destination | Incoming links |
| --- | --- | --- |
| README.md#try-it-on-a-disposable-cluster | Rework as README.md#get-started, with setup in docs/guides/en/installation.md | Retain old trial link |
| README.md#what-an-application-looks-like | Move examples to docs/guides/en/application.md#start-with-a-worker | Leave link to examples |
| README.md#beyond-the-baseline | Merge into README.md#roadmap | Keep route to roadmap |
| docs/README.md#user-guides | Split into #learn, #get-started and #use-the-operator on the same page | Link to the three routes |
| docs/README.md#administration | Split into #get-started and #operate-a-workload | Link to install and manage |
| docs/README.md#technical-papers | Merge into #reference, keep #technical-appendices | Link to reference |
| docs/guides/en/README.md#how-many-copies-would-run | Move example to docs/guides/en/application.md#choose-the-running-capacity | Keep bridge for Yellow Paper |
| docs/guides/en/quickstart.md#run-nginx-on-a-disposable-cluster | Use #deploy-your-first-application as title | Retain sample route at old heading if needed |
| docs/guides/en/administration.md#provision-a-new-instance | Inline tutorial steps at docs/guides/en/quickstart.md#provision-the-sample | Keep original procedure and anchor |
| docs/guides/en/administration.md#identify-an-existing-instance and #verify-the-result | Inline basic checks at docs/guides/en/quickstart.md#check-current-readiness | Keep administration anchors for troubleshooting and writing examples |
| docs/guides/en/installation.md#get-the-bundle | Merge download and verification into the same section for the installer | Keep old fragment and local links |
| docs/guides/en/installation.md#install-in-order | Rework in place for the executable | Keep writing-example links |

Keep #prepare-the-cluster, #verify-access and #recover-safely in installation. Keep #check-the-http-response, #try-a-change and #check-for-a-retained-control in quickstart. Keep #find-the-symptom in troubleshooting and #submit-a-conditional-request in administration. Preserve links from the contract, index and guides to those sections. The White Paper keeps all anchors with a new architecture visual at #system-architecture and lifecycle transitions at #starting-and-stopping-an-application.
