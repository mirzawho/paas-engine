# paasctl: fresh installation and sequential terminal interface

Run `bash paasctl.sh help`, or `bash paasctl.sh COMMAND --help`, for standalone
help without clients or cluster access. Only the Operator is exposed; Builder
and Core are not available.

```sh
bash paasctl.sh install --plan --version operator-v1.2.3 --output json
bash paasctl.sh update --plan --version=operator-v1.2.4 --output=json
bash paasctl.sh uninstall --plan --output=json
bash paasctl.sh status
```

Version examples above are synthetic plan targets, not published/verified releases.
Execution consumes a published schema-v1 lifecycle package for an explicit
`operator-vMAJOR.MINOR.PATCH` target, with Linux arm64/Kubernetes 1.37. **No
schema-v1 lifecycle package is published yet**: the only public release,
`operator-v0.1.0`, is the historical restricted archive format
(`install.yaml`/`operator-image.tar`/`metadata.txt`) and is not consumable here.
Install and update therefore fail closed with an explicit missing-package result
until a matching package is published; they never invent or advertise a target.
Plans are not proof of package availability, compatibility, an installed upgrade,
or end-to-end readiness. The renderer now delivers the five network flags and
cluster-wide (`--all-namespaces`) scope, so the catalogue/role names are the real
accepted interface, not provisional fixtures. Offline tests do not establish live
runtime/package compatibility, public release/image availability or HTTP/HTTPS
acceptance.

## Fresh-install execution boundary

An explicit supported `install` request (without `--plan`) uses the same parser,
discovery and configuration logic as plans. Automation requires complete inputs
and `--yes`; a human terminal requests confirmation before any mutation.
No real deployment/publication acceptance is implied by this implementation.

Preflight:

- Downloads exactly `install.json`, `metadata.json`, `SHA256SUMS` from fixed
  `https://github.com/mirzawho/paas-engine/releases/download/VERSION/` URLs.
  HTTPS-only redirects, finite curl timeouts, private temporary files and
  documented 8 MiB / 1 MiB / 4 KiB asset limits are enforced.
- Checks exact ordered SHA-256 records, unique-key bounded JSON, exact schema,
  version/source/image consistency, complete fixed catalogue/stages/markers,
  both workloads' five settings and all-namespace scope, CRD-spec fingerprint,
  exact bounded RBAC and bindings, including rejection of aggregation rules.
  Downloaded content is never sourced/evaluated; the verifier is embedded jq.
- Requires Kubernetes 1.37 and Linux arm64 on all eligible nodes. Checks each
  required create/read action and bounded wait access, known identity collisions
  and dedicated namespace state before mutation where possible.
- Uses the fixed public `ghcr.io/mirzawho/paas-engine/operator` repository with an
  immutable digest. Performs an anonymous GHCR Bearer challenge/token exchange;
  Authorization travels only through fixed `curl --config -` stdin after strict
  token validation, never argv/output/receipt. No credential store/imagePullSecret.
  Direct-image manifest/config declarations and layer availability are checked.
  This does **not** cryptographically verify manifest/config/blob bytes or prove
  publisher authenticity; exact public artifact/source verification remains a
  separate publication/live gate. Other repositories/index profiles are refused.

Four actual stages are displayed only on a human terminal: preflight, bootstrap,
runtime and admission. There are no percentages, redraws or invented completions.
The installer creates the dedicated namespace only if absent, always retains it,
and does not relabel/adopt an existing namespace. It persists one
`paas-system/paasctl-installation` ConfigMap `data.state` receipt with installation
ID, operation ID, unique actual bootstrap Job name, five effective settings,
verified target-package checksums/source/digest/CRD fingerprint/catalogue and exact
observed UID/resourceVersion receipts. The operation is persisted before component
creation. Receipt replacements recheck UID/resourceVersion and use optimistic
concurrency; new components use create, never unconstrained apply.

Bootstrap dependencies precede the operation-specific Job. Its identity environment
and generated admission resources are checked; Secret inspection is metadata-only.
Runtime creation waits for CRD Established and current/available Deployment state.
Both workloads receive exactly the five selected settings; HTTP omits conditional
selected-IngressClass access, never Middleware cleanup permissions. The CLI never
modifies Application routing resources or annotations.

Admission checks inspect the expected fail-closed webhook rules, review versions,
service/path/port/trust profile and unrestricted selectors/match conditions, then
issue an actual server-side dry-run Application CREATE. The probe is not persisted.
Its CPU and memory values meet the admission minimums (`100m` and `64Mi`). The offline
`TestAdmissionProbeMatchesRealValidator` test checks the CLI's actual request against
the real Operator validator so validation-contract changes cannot silently invalidate it.
Only successful readiness/admission permits recording `installedVersion`.
Admission failure retains completed runtime changes and reports the failed stage
and recovery guidance; no automatic destructive rollback or blind rerun occurs.
Kubernetes authorization and later API races can still fail after preflight.

Legacy/provisional records are supported **only for read-only discovery**. Fresh
execution refuses existing partial/unattributed/legacy objects and unrecorded
retained identities. One exception is deliberate: a CRD preserved by a previous
default uninstall is reused only when it is engine-owned and semantically identical
to the package, and it is recorded for the new run; this is what lets reinstall
resume managing preserved Applications. UID receipts are not adoption rights. A
partial schema-v1 receipt created by an interrupted install can be resumed only for
the exact recorded target and package bytes; unrecorded or foreign objects are
refused, never adopted. An interrupted update or uninstall is not resumed
automatically; recover it by an explicit uninstall followed by reinstall.

## Update execution

`update` requires a schema-v1 installed receipt and an explicit newer target, or
the same version for a configuration-only change. Before the first mutation it
downloads and verifies the target package, requires the package to declare the
installed version as its predecessor (or be the same version), requires the live
Application CRD UID and normalized specification to match the target package,
revalidates every retained component UID/marker and the live Deployment
image/configuration against the receipt, and checks the target image's anonymous
availability. Drift is refused with exit 4 rather than reset or repaired.

Execution persists a new operation and unique bootstrap Job identity, stops the
current Deployment with its exact UID/resourceVersion, waits for the old owned
Pods to disappear, creates the new Job, waits for Complete, replaces the runtime
Deployment with the new image and settings, waits for current availability, and
performs the same fail-closed server-side admission probe. Only then is
`installedVersion` advanced in one preconditioned receipt replacement. The old
completed Job and any obsolete HTTPS-only IngressClass access are deleted only
after successful admission. Unspecified settings and Applications/workloads/
shared sources are preserved; downgrades and unknown predecessors are refused.

## Uninstall and explicit Application removal

Default uninstall removes the receipt-recorded Operator components plus any
unrecorded admission webhook/Secret that is engine-owned by this exact installation,
or a legacy engine-owned object without the installation-id marker.
It deletes recorded bootstrap Jobs first to stop bootstrap before admission objects
are removed, then removes the obsolete ValidatingWebhookConfiguration (so it cannot
block Application requests by pointing at a removed Service) and the admission
Secret, then runtime Deployment/Service/RBAC, the remaining bootstrap RBAC and
ServiceAccount, and finally the installation receipt. Recorded deletions check the
recorded UID against the live object and use its current resourceVersion with
foreground propagation; a foreign replacement is refused. Unrecorded admission
cleanup uses the live UID after checking engine ownership and installation id.
Job deletion is foreground but the CLI does not separately wait for the Job's Pods,
so a still-running bootstrap Pod is not absolutely excluded from recreating an
admission object after cleanup; the ordering only reduces that window. The CRD,
Applications, application workloads, user namespaces and shared sources are always
preserved. Reinstall starts from an absent receipt and can manage the preserved
Applications again.

Explicit Application removal requires **both** `--remove-applications` and repeated
exact `--application NAMESPACE/NAME` selections, enumerates the exact targets, and
deletes only those live Applications with UID/resourceVersion preconditions.
Unselected Applications, unrelated resources, shared sources and namespaces survive.

## Inputs and automation

Options accept `--name=value` or `--name value`. Output defaults to `human`;
`--output json` emits a single object without progress, logo or ANSI bytes.
`--no-color` is accepted; output is currently always plain. Redirected execution
never prompts or decorates. Missing choices produce bounded exit 2 and a `missing` array.
Syntactically valid incomplete plans still discover the pinned context, actual
state, known configuration and class choices. They accumulate unresolved version
and class inputs without guessing either; syntax errors still precede clients.
`--yes` is execution confirmation only: it never selects a version or ambiguous
IngressClass. Read-only `--plan` needs no confirmation. `--timeout` is a positive
integer, default 120 seconds per Kubernetes API request.

Install/update require `--version operator-vMAJOR.MINOR.PATCH`. One IngressClass
is auto-selected; multiple classes require `--ingress-class NAME`, even if one
has a default annotation. The actual `spec.controller` establishes identity,
not the class name. No classes, Forbidden access and invalid/unreachable contexts
are distinct discovery failures. Status and uninstall do not require classes.
The current context is resolved automatically and pinned on all subsequent
Kubernetes operations. Neither user nor global kubeconfig is modified.

Install defaults to `--network-mode http`. HTTPS settings:

| Option | Default |
| --- | --- |
| `--traefik-http-entrypoint` | `web` |
| `--traefik-https-entrypoint` | `websecure` |
| `--traefik-certificate-resolver` | `letsencrypt` |

Each identifier is 1..63 ASCII characters matching
`^[A-Za-z0-9][A-Za-z0-9_-]*$`; HTTP and HTTPS entrypoints must differ.
HTTP accepts exact defaults even when explicitly supplied, but rejects nondefault
HTTPS settings. `--network-mode traefik-https` requires a Traefik controller and an
established, served `traefik.io/v1alpha1` Middleware API. Resolver names are only
selections: this CLI does not verify Traefik resolver configuration, certificates,
TLS, public port reachability, runtime integration, or routing. No obsolete
`--network` alias, shared-hostname, or public-port option is supported.
Updates preserve unspecified discovered settings. Install never becomes update.

Uninstall preserves Applications, workloads, shared sources, the CRD and namespaces
by default. Destructive plans require **both** `--remove-applications` and repeated
exact `--application NAMESPACE/NAME` selections. A plan records selections but does
not authorize deletion or assert that target ownership/UIDs were verified. Actual
execution verifies each selected Application UID/resourceVersion before deletion.
Generic labels are not adoption or deletion authority.
Namespaces must be DNS1123 labels of at most 63 characters; Application names
must be DNS1123 subdomains of at most 253 characters, without empty or
hyphen-invalid segments. Kubernetes does not impose a 63-character limit on each
Application-name component. Help forms reject unsupported trailing arguments.

## Human terminal flow

Only human output with both stdin and stdout attached to a terminal shows the
static logo once, first. JSON and redirected output never contain it or questions.
`--plan` never prompts, even on a terminal. No fullscreen framework, redraw,
cursor controls, spinner, runtime font engine or color dependency is used.

For terminal execution requests, unresolved questions are asked one at a time:

1. An ordinary explicit target version, with no invented default.
2. A numbered choice if several IngressClasses exist; no implicit default.
3. For a fresh install without an explicit mode, numbered HTTP (1, Enter default)
   or Traefik HTTPS (2). HTTPS asks unresolved HTTP entrypoint, HTTPS entrypoint
   and resolver separately, showing their documented defaults.
4. A final context/configuration/intended-change summary followed by ordinary
   yes/no confirmation, default **NO**.

Invalid input repeats only its own question. Update inherits discovered settings
and asks only for an unresolved target version and confirmation. Default uninstall
preserves Applications/CRD/namespaces and asks no unrelated configuration question.
Complete inputs plus `--yes` skip all questions, even on a terminal; `--yes` never
resolves an ambiguous class or chooses a missing version. Declining returns 0 with
truthful cancellation/no changes. EOF at a question returns 2 without mutations.
Confirmed supported fresh installs run the four actual stages above; update,
uninstall and explicit Application removal use the same shared operation
functions and stage reporting. Human and automation use the same operation
functions. Declining confirmation performs no cluster mutation and no download.

The stacked 77-column by 15-row PaaS / Engine logo is a static rendering of the
BlurVision ASCII font, authored by Aiden Neuding. Despite its name, it uses UTF-8
shade/block characters; dimensions assume one cell per character and can differ
with ambiguous-width terminal settings. Source is
[`patorjk/figlet.js` at `07aa5933dfdbdd662de4e419320b9dd74233e73d`](https://github.com/patorjk/figlet.js/blob/07aa5933dfdbdd662de4e419320b9dd74233e73d/fonts/BlurVision%20ASCII.flf).
Font SHA-256: `8fb892feff7e9015da7faff92b3b1f699242eac47aeea04852c07467eb02068e`.
The script embeds attribution and the full upstream MIT notice:
Copyright (C) 2014-present Patrick Gillespie and other contributors.
No separate font restriction was found in the reviewed pinned font header,
README, license and complete repository file tree; this is not an independent
audit of upstream authorship rights. The complete font is not shipped.

## Output contract

Every JSON result contains:

- `schemaVersion`: `1`; `command`; `mode`: `plan`, `execute` or `status`.
- `status`: `success`, `incomplete` or `error`; `context` (empty before discovery).
- `data`: installation state (`absent`, `installed`, `partial`, `conflict`),
  discovered version, target version, configuration, class choices and readiness.
- `missing`, `changes`, `completedStages`: arrays; `failedStage`, `message`: strings.

Read-only results never claim completed mutation stages. Execution `changes`
contains actual observed creates/replacements, not merely intended operations;
preflight refusals have empty changes/completions. Status reads actual
Deployment image/version metadata and observed generation/replica readiness.
An already-terminating Deployment is non-ready even when replica counts look healthy.
Readiness concerns the Operator Deployment only, not webhook health, every
installed component or application routing. Absence does not invent a version
and succeeds without ingress prerequisites. Partial and conflicting installations
are not treated as healthy or supported updates.

Installation discovery reads a schema-v1 `data.state` installation receipt or the
older provisional read-only fixture record, and `paas-system/operator` Deployment,
plus package-stage remnants in
that namespace. Bounded named GETs additionally inspect `ClusterRole/operator-bootstrap`,
`ClusterRoleBinding/operator-bootstrap` and
`ValidatingWebhookConfiguration/operator-validating-webhook`. Known remnants or
unattributed/foreign collisions produce partial/conflict rather than complete
absence; Forbidden access is a discovery failure. Retained CRD/namespace alone
and unrelated cluster resources are not treated as remnants.
Receipt/configuration/Deployment consistency and observed identity checks support
status; discovery alone does not authorize adoption or any mutation. Resume, update
and removal each perform their own receipt, ownership and UID/resourceVersion checks.
Unknown and contradictory metadata are conflicts. Discovery reads only admission Secret metadata
(never Secret data) and never emits raw kubeconfig/client errors. Only known configuration fields are included.

| Exit | Meaning |
| --- | --- |
| 0 | Successful plan/status/help, lifecycle execution, exact no-change, or truthful human cancellation |
| 2 | Invalid usage or missing choices |
| 3 | Missing prerequisite or discovery failure |
| 4 | Ownership/conflict/unsupported migration |
| 5 | Operation unavailable, partial state or readiness failure |
| 130 | Interrupted |

Help and usage errors require no external clients. Cluster discovery requires only
`kubectl` and `jq`; plans/status do not preflight unused download/hash clients.
Fresh execution additionally needs curl, an existing SHA-256 utility (`sha256sum`
or `shasum`), OpenSSL for identity entropy, and ordinary shell utilities
(`mktemp`, `cat`, `wc`, `cmp`, `rm`, `rmdir`). No runtime Go/Python/FIGlet/Node helper
or tool installer is used.
Synthetic fake-client tests prove attempted-command boundaries; PTY tests prove
the sequential interface. Committed tests in `modules/operator/tools/paasctl` and
`modules/operator/tools/lifecyclepackage` cover parsing, discovery, the human PTY,
package verification, fresh-install execution, and uninstall/explicit-removal
execution against recording fake clients. Supported update execution was exercised
during development by an external, uncommitted overlay (20 cases); that overlay is
not part of this branch and is not reproducible from it, so the committed tests do
**not** establish update execution. No committed test establishes live cluster,
public artifact/authenticity, or TLS/resolver/routing behavior.
