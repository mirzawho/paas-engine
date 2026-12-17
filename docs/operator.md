# Application Operator

This guide describes the implemented Phase 1 Operator, delivered to `main` by [PR #21](https://github.com/mirzawho/paas-engine/pull/21) on 2026-12-16, and the [actual pre-merge CI-package installation and live evaluation](#candidate-premerge-live). The original implementation branch was `codex/phase-1`, initially based on `053cc06137ea68095ac7c8d03e3d040a40166dc032da02e97d74368ac6b10680`. The [numeric decision](#numeric-contract-decision), [delegated design decisions](#phase1-design-decisions) and cleanup/watch finalization are distinct from execution evidence; none retroactively approves earlier work or changes a historical failure. The [delivered-revision record](#current-delivered-revision) records successful exact-main CI, package verification, unchanged-byte installation and fresh core execution on 2026-12-17. [#17](https://github.com/mirzawho/paas-engine/issues/17) tracks version-linked independent verdicts and the latest exact-package installation evidence; the [later independent recheck](#latest-three-sample-evidence) now records all three original sample outcomes passing. Older pre-merge delivery conditions are historical snapshots, not the current merge, installation or sample status; this guide does not declare Phase completion.

The source implements the Application CRD, fail-closed admission, a scoped Manager, Deployment/environment/network reconciliation, latest-Spec Status, and admission bootstrap. All 19 recorded pre-merge stage groups were independently Accepted within their executed software scope. The later exact-main Generator results are distinct fresh execution, with unaffected broader A evidence mapped through actual package equivalence rather than relabeled as new M tests. The independent 2026-12-17 14:17–14:22 UTC recheck Accepted #18 AC-2/AC-3: all three original samples returned HTTP `200` with their own pages, ready backends and latest-Spec readiness. Towaleti's anonymous pull-token access remains limited; its actual running-image evidence is separate. Build, envtest, CI or this bounded sample result alone does not establish whole-Phase delivery.

## Purpose and architecture

The Operator manages already built application images using Go `1.27` and controller-runtime. The API is namespace-scoped `Application` at `paas.mhmirzaei.ir/v1alpha1`, with an independent Status subresource. It does not replace a Builder, Core, Registry, or Ingress Controller.

The required flow is:

```text
Application → pre-storage API validation → accepted Spec → Reconcile
  → dedicated ConfigMap/Secret → Deployment
  → optional Service → optional standard Ingress
  → Status for the latest evaluated Spec
```

Invalid requests are rejected without persisting a new Spec or changing the prior execution. Deployment delegates execution and recovery to Kubernetes. Creating or updating several resources is not an atomic transaction. The Manager executes this flow within the configured namespace scope.

<a id="numeric-contract-decision"></a>

## Numeric contract decision (2026-12-16)

**Authority: explicit owner product decision on 2026-12-16.** This is a new contract, not a codec fix or a retroactive reinterpretation of failed tests.

- **Previous contract:** preserve arbitrary-precision JSON numbers without information loss through the Kubernetes Application API, including nested numbers. The strict regression genuinely failed: eight numeric leaf subtests and twelve exact-number assertion mismatches. That historical result remains a failure.
- **Approved contract:** supply exact values as **JSON strings**. Preserve their decoded string contents through the Application API and environment delivery, both as top-level `env[].value` strings and as strings nested inside supported arrays/objects. Numeric-looking strings remain strings; do not parse, round, trim, or coerce them into numbers.
- Top-level strings become their decoded text. Arrays/objects still become compact JSON semantic strings: nested string contents and JSON kinds are preserved, but escaping, numeric token spelling, object-key order, source/structural JSON whitespace outside decoded string contents, and other lexical formatting are not promised. Embedded, leading and trailing whitespace within decoded string contents remains exact. Exact source JSON bytes are not the contract.
- Ordinary JSON numbers remain accepted with the existing conversion rules and Kubernetes-native number limitations. No new numeric ranges, rejections, or coercions are introduced. Arbitrary-precision JSON-number preservation through Kubernetes is **no longer required or guaranteed**; quoting an exact value is the approved input contract, not an implementation repair.
- **Architecture guardrails:** retain the standard Kubernetes API and existing CRD architecture. No API-server codec fork, custom API server, or custom storage/serialization path is authorized or required for this decision.
- Secret selection, validation, ownership, duplicate precedence, overwrite, rollout and recovery rules are unchanged. Boolean true, numeric one and exact string `"true"` still select Secret; string `"1"` does not. This decision does **not** approve the webhook, `baseEnv`, or installation/configuration choices.

Numeric Secret flags are evaluated after Kubernetes decoding: an original near-one numeric JSON token may normalize to numeric one before the unchanged selector sees it. The decision does not guarantee classification from the original numeric token. Numeric-looking strings such as `"1"`, `"1.0"`, `"1e0"` and near-one text remain strings and select ConfigMap; only exact string `"true"` selects Secret.

Synthetic examples (input JSON → resulting environment text):

| `env[].value` input | Required meaning |
|---|---|
| `"9223372036854775809"` | Exact text `9223372036854775809` |
| `"1.0000000000000000000000000000000001"` | Exact text `1.0000000000000000000000000000000001` |
| `"0001"` or `"1e+30"` | Exact text `0001` or `1e+30`, without numeric reinterpretation |
| `["9223372036854775809",{"n":"1.0000000000000000000000000000000001"}]` | Compact JSON with those exact decoded string contents and string kinds; equivalent escaping/key order is allowed |

The updated contract and regression expectations require independent review and actual current-version checks. No new CI, package, installation or whole-phase success is claimed by this decision. Historical reports below retain their original time/version boundaries; their old numeric failures are not evidence that the new string contract has passed. Webhook/`baseEnv`/configuration decisions and the remaining HTTP/evidence blockers are separate.

<a id="phase1-design-decisions"></a>

## Delegated Phase 1 design decisions (2026-12-16)

**Authority and chronology:** the owner subsequently authorized full Phase 1 delivery and delegated finalization of existing bounded choices, without a new architecture, dependencies, API-server codec fork, custom serving or custom storage. Acting as Generator under that authority, this record finalizes the choices below after inspecting source at `d850836deede5397354bfbd6b37b4a89e04fc66506a05cc2ce73ee197bef7bc2`. It is a new dated decision, **not** recovered historical approval, independent acceptance, or evidence that a check ran. Earlier statements below that approval had not been recovered describe the earlier assessment. The numeric decision alone still does not approve these choices; this separate delegation does.

| Decision | Final bounded choice and rationale | Source / affected issue criteria |
|---|---|---|
| Pre-storage validation | Retain the standard Application CRD plus the existing validating webhook for complete input checks, including presence-sensitive and heterogeneous fields. Reconcile-time validation is not a substitute. Fail closed on Application create/update; do not intercept the Status subresource. | `internal/admission/validation.go`, `internal/bootstrap/bootstrap.go`; #5 AC-1–AC-6; #15 AC-5; #20 AC-5 |
| Base attachment | Retain optional `spec.baseEnv: {kind, name}` for exactly one source in the Application namespace, consumed through `envFrom`. No namespace field, discovery, cross-namespace lookup, source adoption or manually attached template reference. | `api/v1alpha1/application_types.go`, `internal/controller/environment.go`; #5 input validation; #10 AC-1–AC-5; #18 AC-4; #20 AC-5 |
| Configuration / installation | Retain explicit `--namespaces` and `--ingress-class`, the existing validated auxiliary flags, separate bootstrap/runtime ServiceAccounts and staged package installation. Scope cache and runtime Roles to the same configured namespaces. | `internal/operator/config.go`, `cmd/main.go`, `tools/package/render.go`, `config/bootstrap/`, `config/rbac/`; #6 AC-1–AC-5; #15 AC-3–AC-5; #17 AC-1–AC-4 |
| Status | Finalize `status.observedGeneration` and a primary `Ready` condition with condition `observedGeneration`, reason and safe message, through the Status subresource. Keep current-template and controller-UID-chain attribution, independent generation counters and complete Deployment availability with `minReadySeconds: 10`. No stop field, health guarantee, timer or retry counter. | `api/v1alpha1/application_types.go`, `internal/controller/status.go`; #5 AC-6; #13 AC-1–AC-6; #18 AC-5 |
| Admission TLS lifecycle | Retain bootstrap-generated internal PKI and administrator-driven invalid/expired certificate repair described below. Reuse valid material, including near expiry. No proactive renewal, automatic renewal controller, atomic repair or zero-downtime guarantee is introduced. | `internal/bootstrap/bootstrap.go`, `internal/operator/manager.go`, `config/manager/`; #5 validation/installability; #6 bootstrap; #15 AC-5; #17 AC-1–AC-4; #20 AC-3–AC-5 |

Source paths in this table are relative to `modules/operator/`. This is the existing product guide's decision record, not a new process or acceptance framework. Existing behavior appears sufficient for these bounded choices; missing coverage must be tested before deciding whether a runtime correction is necessary. A failing meaningful behavior test precedes any such correction. No behavior/API/schema/dependency change is made by this record.

**Delivery configuration addendum:** the final CI package scope is explicitly `phase1-acceptance,phase1-secondary,operator-example`, with the existing synthetic ingress class `traefik`. These are the same three already-authorized scopes of the retained installation. The one workflow setting change lets the exact CI artifact support the required HTTP fixtures, two managed same-name executions and mandatory complete guide examples in `operator-example`, without a local manifest variant or additional privileges beyond the retained scope. The renderer already supports a list and emits one Role/Binding per normalized target. No new CI input, runtime flag, CRD field or permission kind is needed. All three required sample YAMLs remain unchanged in `phase1-acceptance`. The [f50 candidate evidence](#candidate-premerge-live) now establishes its three-scope PR CI/artifact and actual installation; older one-scope CI is not used as that evidence, and later documentation/main delivery versions still need their applicable checks.

### Explicit reference validation and lifecycle

- Absent or explicit null `baseEnv` means no base. A supplied object requires both nonempty `kind` and `name`; kind is exactly `ConfigMap` or `Secret`, and name is a DNS subdomain. Empty/partial objects, wrong types and unsupported fields are invalid before storage. In particular, **any supplied `namespace` field is rejected**, including one equal to the Application namespace. It must not be ignored or reinterpreted as a local reference. The CRD preserves unknown fields on this reference object so the admission validator can reject them. This strict reference shape does not restrict arbitrary JSON inside `env[].value`.
- Syntactically valid references need not exist at admission time. Existence, read permission and nontermination are reconciliation prerequisites. A missing, denied or terminating source prevents successful preparation and latest-Spec Ready, without updating the prior Deployment template or silently substituting an empty base, another kind, another namespace or a similarly named source. Existing Pods may continue, but their continued availability is not a new successful preparation.
- A source created or restored later can recover the unchanged Spec. Events match exact kind/name and namespace; direct reads obtain data only for the selected reference. Source resourceVersion changes update the execution template and permit a fresh process without an Application Spec change. Metadata-only updates can therefore roll execution too. Environment changes do not alter an already running process in place.
- A valid kind/name change selects the new required source. If it is missing, preparation fails rather than falling back to the old reference. Removing the attachment (absent/null) removes its `envFrom` and managed base-version annotation; the remaining selected values are prepared normally and rolled out. Neither operation changes or deletes the external base or another consumer.
- The base remains unchanged, including data, metadata, immutable setting and OwnerReferences, even when it happens to be Application-owned. Only separate dedicated sources hold effective overlay keys. Existing Secret-group/last-item/winning-overwrite rules remain unchanged: a same-name base key wins for absent/false overwrite; true supplies this Application's selected value through a dedicated key reference. No same-name key means normal selected-input behavior.
- Base consumption requires `get` plus metadata `list/watch` within configured namespaces; it adds no source-mutation permission. Runtime already needs create/patch/delete for its dedicated ConfigMaps/Secrets. Kubernetes RBAC does not distinguish external bases from dedicated objects of the same kind: **source nonmutation is enforced by reconciliation, not a per-base RBAC denial**. Do not claim object-level write isolation or add cross-namespace/cluster-wide access.

### Admission Service, trust and readiness

Bootstrap prepares the managed Secret `paas-system/operator-webhook-tls` and cluster-scoped `operator-validating-webhook`. Its CA is self-signed; a separate serving certificate/key has server-auth usage and both DNS names `operator-webhook.paas-system.svc` and `operator-webhook.paas-system.svc.cluster.local`. Both certificates expire 365 days after generation, with a five-minute NotBefore allowance. Bootstrap verifies the key pair, current trust/validity and Service names before reuse and publishes that CA in `clientConfig.caBundle`. Private keys exist only in the TLS Secret/mount, not source or package files.

The runtime-stage ClusterIP Service `paas-system/operator-webhook` selects the Operator Pods and routes TCP `443` to named port `webhook` (`9443` in the delivered Deployment). The webhook path is `/validate-application`; timeout is ten seconds and `failurePolicy` is `Fail`. Its rules cover namespace-scoped `applications` CREATE/UPDATE across namespaces, not `applications/status`. Admission scope is broader than the Manager's configured reconciliation scope; installation scope is not user/business authorization.

Bootstrap Job `Complete` means namespace/PKI/trust preparation finished, **not** that the Service exists or runtime admission is reachable. The runtime stage creates the Service, CRD, namespace Roles/Bindings and Deployment only after bootstrap. Wait for CRD Established and runtime rollout; then exercise a synthetic valid and invalid admission request through the API server. Missing cert files or an unusable key pair prevent webhook startup. `/healthz` is process liveness; `/readyz` uses controller-runtime's listener StartedChecker, which performs a local TLS dial without CA/hostname verification. It is **not** a certificate-expiry, CA-trust, Service-routing or API-server reachability check. Expired or mismatched-trust material can leave listener readiness green while actual admission fails.

An unavailable endpoint, expired/untrusted certificate, wrong CA bundle or broken Service route must not allow Application create/update through an admission bypass. Reads, Status writes and existing Kubernetes executions are separate; the Operator does not zero replicas or stop an existing execution because admission is unavailable. Namespace/RBAC/PKI failures stop bootstrap or preparation and must be reported as failures, not installation success.

### Bounded manual certificate repair

Automatic/proactive renewal, expiry scheduling and zero-downtime CA rollover are not provided. The administrator must monitor the **public** certificate expiry through an approved, non-disclosing inspection path and plan for maintenance. Rerunning bootstrap while certificates remain valid reuses them; it is **not renewal**, even near expiry. No valid-Secret retirement/invalidation procedure is introduced to force early rotation.

For invalid/expired **managed** material, deliberately recreate only the inspected completed fixed-name bootstrap Job from the matching package using the [identity/UID guard](#existing-package-preflight); bootstrap repairs the pair and CA trust. Verify the Secret/webhook names, namespace where applicable, managed marker and nontermination before maintenance; refuse foreign/replaced resources. Do not delete/adopt a foreign Secret or webhook or call that conflict success. These are administrator maintenance actions requiring separate execution authorization, not commands to run against an inferred target. No Namespace, CRD, Application or Secret removal is part of this repair.

Use the same coordinated image/settings and bootstrap permissions, wait for Job success, then serialize only the verified Operator Deployment down/up using the [single-Manager procedure](#existing-package-preflight): UID/resourceVersion-guard its scale to zero, wait until all old controlled Pod UIDs **and containerd tasks** are gone, then apply the unchanged matching artifact runtime stage to restore one Manager serving the repaired pair. Do not use an overlapping rolling restart. The pinned server watches mounted cert files, but the procedure does not rely solely on projection/reload timing. Wait for runtime rollout/listener readiness and verify actual API-server admission again (valid request accepted, invalid request rejected before storage, Status still independent). Secret repair and webhook CA patch are separate API writes, **not an atomic transaction**. A permission/conflict failure can leave managed partial repairs and temporary trust mismatch; report the error, restore the authorized prerequisite and rerun bootstrap to converge the managed pair/trust, then repeat runtime/admission checks. Do not demand rollback or invent an all-or-nothing guarantee. This bounded maintenance procedure accepts an Application write outage and must not disable `failurePolicy: Fail`. Do not bypass validation, mutate foreign resources or report success based solely on Job Complete or `/readyz`.

The existing bootstrap tests cover valid no-write reuse and malformed/expired managed repair with coordinated trust. They do not by themselves prove the complete Job-replacement/runtime-restart sequence, Service routing, readiness failure cases or exact-package installation. The separate [candidate live record](#candidate-premerge-live) now supplies actual valid reuse, invalid-mounted startup failure, manual repair and serialized adoption evidence; live expired/near-expiry renewal is not claimed. Missing valid base references use the existing safe generic `ReconcileFailed` reason, while read denial uses `PermissionDenied`; no new missing-reference Status reason is introduced.

### Evidence and continuation boundary

The earlier `d850836deede5397354bfbd6b37b4a89e04fc66506a05cc2ce73ee197bef7bc2` PR success remains prior-version evidence. The [later f50 candidate](#candidate-premerge-live) has its own four successful PR checks, exact downloaded artifact, actual installation and bounded live findings. Failed numeric runs and the intervening asset-download HTTP 504 retain their original outcomes. PR #21 subsequently delivered the implementation and guide; its merge does not turn pre-merge results into main-package/install evidence or establish success for a later documentation revision.

The pre-merge candidate nginx check passed through its own route; the original unchanged probes were not rerun within that earlier assessment. The [2026-12-17 M record](#current-delivered-revision) preserves the earlier cathub/towaleti failures; the [later independent recheck](#latest-three-sample-evidence) establishes passing own-page/backend outcomes for all three original samples without changing their criteria. Original fixtures remain intact, with no agent application-image rebuild/import, credential or architecture change. The controlled required-suite negative ran and failed correctly with zero artifacts. The bounded source merge and actual M package/install execution are complete; version-linked independent verdicts and later documentation-version delivery remain separate. Planner owns the remaining checks and authorized delivery decisions; no whole-phase completion follows.

## Source development

All paths below are relative to the product root unless a command explicitly changes directory. The module is [modules/operator/](../modules/operator/).

| Component | Pinned baseline |
|---|---|
| Go language requirement | `1.27.0` |
| controller-runtime | `v0.25.3` |
| Kubernetes API modules | `v0.37.0` |
| controller-gen | `v0.23.0` |
| setup-envtest | `v0.25.3` |
| kustomize | `v5.8.3` |
| Isolated envtest API Server | `1.37.0` |
| Validated image-build tools | Docker CLI `29.9.2`, daemon `27.5.1`, Buildx `v0.39.1` |

The upstream controller-runtime and controller-tools module requirements align with Kubernetes `v0.37.0` and require Go `1.26.0`; the project retains its explicit Go `1.27` requirement. Compatibility with another destination version requires assessment. Envtest patch-version results must not be generalized to an untested k3s server.

The [Makefile](../modules/operator/Makefile) exports `GOTOOLCHAIN=local`, preventing automatic Go toolchain switching. Dependency versions and retrieved checksums are recorded in [go.mod](../modules/operator/go.mod) and [go.sum](../modules/operator/go.sum). Tool binaries and API-server assets remain in ignored `modules/operator/bin/` and are not source deliverables.

The following individual commands have been exercised during local development. Use focused targets as needed; the package target below already runs its required checks:

```sh
cd modules/operator
make tools
make generate manifests
make build test vet
make envtest-smoke
make test-integration
```

`make tools` retrieves the pinned tools; retrieval needs authorization and network access. `make generate manifests` generates DeepCopy, the Application CRD, and marker-derived RBAC. `make build` compiles the Operator and its tools; image/package production is a separate step. `make test` executes unit tests. `make envtest-smoke` starts and stops an isolated API Server and etcd. `make test-integration` supplies pinned envtest assets and runs tests tagged `integration`; reported experimental limitations are not claims of final API acceptance. Both envtest targets stop if asset preparation fails.

To inspect formatting without rewriting files, run from the module:

```sh
gofmt -l api cmd internal tools
```

The live-target research test has an additional `k3s` build tag and explicit target configuration. It is not part of ordinary unit or isolated integration execution. Running it requires separately approved cluster access and mutations; do not enable it against an inferred default context.

## Live acceptance fixtures

The ordinary envtest target runs an isolated API server, not Pods or HTTP. The opt-in live tests use `integration,k3s` tags, an explicit `PHASE1_K3S_CONTEXT`, matching `PHASE1_OPERATOR_IMAGE`, and `PHASE1_RUNTIME_IMAGE`; their target guard restricts this acceptance harness to the evaluated local baseline. This is a test-scope guard, not a claim that other Kubernetes versions are unsupported.

The runtime fixture under `modules/operator/internal/acceptance/testdata/runtime/` is test-only. Its default process returns only a fixed synthetic key allowlist; controlled modes exercise exit and bounded OOM behavior. The evaluated v1/v2 fixture images have the same rootfs and runtime binary (`sha256:32e1e4363bc857960a9af19fd0022ca4fa031fa4a55ce969e1769802c9d3acd1`); v2 uses distinct test metadata identity. The outage-registry fixture adds its own metadata label so a registry-pulled image never shares the preloaded fixture's config ID. This avoids cross-test pull-authorization history without changing kubelet policies or records. See [Kubernetes image credential verification](https://kubernetes.io/docs/concepts/containers/images/#ensure-image-pull-credential-verification).

The registry identity regression is run explicitly because Go's ordinary `./...` traversal excludes `testdata`:

```sh
cd modules/operator
go test ./internal/acceptance/testdata/registry -count=1
```

Live tests clean up only resources newly created by that invocation. Matching pre-existing samples are verified and preserved; newly created samples are also subject to UID-guarded cleanup. Historical reports describe three retained samples submitted before the recorded test runs. Keep raw captures outside source and treat live mutations as a separately authorized operation. No test fixture is included in the Operator image or installation package.

## Application input contract

The following describes the current CRD/webhook implementation, with the [approved exact-string contract](#numeric-contract-decision) and [separately finalized bounded design](#phase1-design-decisions). The experimental research schema in the research record below is separate from the product CRD.

| Field | Required meaning |
|---|---|
| `image` | Required nonempty, non-null string with valid Docker image reference syntax; existence of a registry tag is not checked by input validation. |
| `resources.cpu`, `resources.memory` | Required nonempty, non-null Kubernetes Quantity strings. Numeric floors are CPU `100m` and memory `64Mi`; CPU `0.1` equals `100m`. Requests and limits must equal the corresponding Spec value. These floors are not defaults or guarantees that an image will run. Do not add custom MB/GB units. |
| `port` | Optional integer; if supplied, `1..65535`. No default or inferred image port. |
| `domain` | Absent, null, or empty means no domain. A nonempty hostname must contain no protocol/path and requires a valid port. |
| `env` | Optional ordered list; supplied null is not a list. Duplicate names are permitted. An item without a `value` key is skipped for conversion/name selection; supplied `secret`/`overwrite` fields still require their declared types. A supplied value requires a nonempty name valid both as an environment name and Kubernetes resource key. |
| `env[].value` | Any JSON type. Preserve decoded string contents, including numeric-looking strings and strings nested in arrays/objects. Top-level strings become text; booleans/numbers become text; arrays/objects become compact semantic JSON; explicit null becomes the exact text `null`. Numbers use existing Kubernetes-native precision without an arbitrary-precision guarantee. Missing value and empty string are distinct from null. Lexical JSON formatting is not promised. |
| `env[].secret` | Optional boolean, number, string, or null. Only boolean true, numeric one, and exact string `"true"` select Secret. Other permitted values select ConfigMap; string `"1"` is not numeric one. No default. |
| `env[].overwrite` | Optional boolean, default false. Preserve the winning item's setting. It does not authorize mutation of a shared base. |
| `baseEnv` | Optional; absent/null means none. Otherwise exactly `kind` (`ConfigMap` or `Secret`) and DNS-subdomain `name` are required. Unsupported fields, including any `namespace`, are rejected before storage. Resolve only in the Application namespace; a missing/unreadable/terminating source fails preparation rather than substituting another base. Consume through `envFrom` without changing source data, metadata, immutable setting or ownership. |

Do not add defaults for port, domain, the env list itself, or secret.

For duplicate names, select the Secret group if present, then the last item in the winning group. Convert only that winning value. Each name produces one value and destination. The selection helper and reconciler implement these conversion/selection rules and use dedicated ConfigMap/Secret key references in Pod templates.

`secret: true` does not hide a value stored inside Application. Confidential values must be supplied to Pods through Secret references, never literal Pod-template `env.value`, annotations, Logs, Events, or Status. Examples below contain only synthetic data.

With an attached base containing a same-name key, absent/false overwrite preserves the base value; true prioritizes the selected new value for this Application alone through an explicit dedicated key reference. Base data, metadata, ownership, and other consumers remain unchanged. Without a same-name base key, the selected value uses a dedicated key reference regardless of overwrite. False does not permanently freeze dedicated managed data. Native and isolated Manager checks cover both ConfigMap and Secret bases, reference wiring, transitions and per-Application isolation; historical reports describe corresponding live process checks.

## Complete example inputs

These are complete synthetic inputs. Include `operator-example` in the installation target namespace list before submitting them. The [f50 exact-package guide exercise](#candidate-premerge-live) actually created all four unchanged YAML blocks/five resource documents, observed all four Applications ready, and exercised CRUD/Status and the valid/rejected CPU edits. This is distinct from the earlier non-persisting server dry-run and historical synthetic-matrix reports.

The namespace-bootstrap helper itself is implemented: it creates a missing namespace without an owner, leaves existing namespace data and ownership unchanged, rejects terminating namespaces, preserves API error classification, and rereads after a create race. Nine unit cases and three real-API scenarios on isolated API Server `1.37.0` exercise this subset. The bootstrap executable uses this helper. Those checks do not prove the actual Operator ServiceAccount's access or complete installation.

The required web example is:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-web
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
  domain: app.example.test
```

An independent example without network resources is:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-no-network
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
```

An independent environment example is:

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-env
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  env:
    - name: SKIPPED
    - name: EMPTY
      value: ""
    - name: NULL_VALUE
      value: null
    - name: FLAG
      value: false
    - name: BIG
      value: 9007199254740993
    - name: LIST
      value: [1, 2]
    - name: OBJECT
      value: {mode: fast}
    - name: DUP
      value: fixture-public
      overwrite: true
    - name: DUP
      value: fixture-only
      secret: "true"
      overwrite: false
```

The pure helper's expected selection is:

| Name | Final text | Destination | Winning overwrite |
|---|---|---|---|
| `SKIPPED` | No entry | — | — |
| `EMPTY` | Empty string | ConfigMap | false |
| `NULL_VALUE` | `null` | ConfigMap | false |
| `FLAG` | `false` | ConfigMap | false |
| `BIG` | `9007199254740993` | ConfigMap | false |
| `LIST` | `[1,2]` | ConfigMap | false |
| `OBJECT` | `{"mode":"fast"}` | ConfigMap | false |
| `DUP` | `fixture-only` | Secret | false |

This table describes direct pure-helper input, not an exact-number API oracle or proof that these values reached a running process. Retain the ordinary numeric `BIG` fixture; use the [exact-string examples](#numeric-contract-decision) when precision must survive Kubernetes. No application source, Command, or Entrypoint changes are required to implement the env contract.

## Explicit base environment attachment

This complete synthetic example uses the implemented same-namespace ConfigMap attachment, now finalized by the [separate delegated decision](#phase1-design-decisions). Approval had not been recovered during the earlier assessment; the new decision does not retroactively change that history. Include `operator-example` in the configured installation scope first. This unchanged example was included in the [actual same-package guide execution](#candidate-premerge-live); the separate current two-consumer checks exercised both base kinds and preservation/overwrite lifecycles.

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: shared-example
  namespace: operator-example
data:
  COLOR: blue
  SHARED: unchanged
---
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: example-overwrite
  namespace: operator-example
spec:
  image: nginx:latest
  resources:
    cpu: "100m"
    memory: "128Mi"
  baseEnv:
    kind: ConfigMap
    name: shared-example
  env:
    - name: COLOR
      value: green
      overwrite: true
    - name: SHARED
      value: ignored-by-default
```

The process should receive `COLOR=green` and `SHARED=unchanged`. The ConfigMap remains `COLOR=blue`, and an independent consumer retains blue. A Secret base uses the same attachment object with `kind: Secret`. The Operator neither discovers unrelated sources nor adopts the attached source. A missing required base prevents successful preparation; supplying it later permits reconciliation without a Spec change.

## Operator configuration

| Flag | Meaning |
|---|---|
| `--namespaces` | Required comma-separated DNS namespace names; whitespace is trimmed and duplicates removed. Empty entries are rejected. |
| `--ingress-class` | Required nonempty resource name; identifies the external IngressClass. |
| `--bootstrap-only` | Prepare missing namespaces, internal admission TLS, and the validating webhook; then exit. |
| `--cert-dir` | Admission certificate mount directory; default `/tmp/k8s-webhook-server/serving-certs`. |
| `--webhook-port` | Internal HTTPS listener, default `9443`. |
| `--health-address` | Health listener, default `:8081`; `/healthz` and `/readyz`. |

Runtime uses in-cluster credentials from its own ServiceAccount. It has no implicit kubeconfig/default-context fallback. Admission TLS is internal infrastructure, separate from application HTTPS, which is outside Phase 1. Bootstrap creates a one-year CA/serving pair and reuses valid managed material, including near expiry. Rerunning bootstrap repairs invalid or expired managed material; rerunning while it remains valid does not renew it. The [delegated decision](#phase1-design-decisions) finalizes bounded administrator-driven repair with completed-Job replacement and explicit runtime restart, not proactive/automatic renewal or proof of execution. An unavailable or untrusted admission endpoint fails Application create/update closed; Status remains a separate subresource.

Flag validation runs before in-cluster client setup, including bootstrap mode: reject unknown flags, positional arguments, empty/invalid namespace entries, invalid/blank ingress class, whitespace-only certificate directory, webhook ports outside `1..65535`, and health addresses without a numeric port in `1..65535`. Namespace entries and ingress class are trimmed; namespace duplicates are removed. The certificate path and health host are not discovered or validated as mounted/reachable during parsing. Auxiliary flag changes must be coordinated with certificate mounts, named Service target ports and probes; rendering exposes target namespaces, ingress class and image, not arbitrary port/mount rewrites.

Bootstrap has namespace `get/create`, webhook create and fixed-name get/update/patch, and TLS-Secret create plus fixed-name get/patch in `paas-system`; Kubernetes cannot resource-name-restrict create. Runtime has no bootstrap cluster binding: it reads Applications, Pods and ReplicaSets, writes Status, and manages only its owned dependent fields through namespace Roles. The code's ownership checks remain essential; RBAC is scoped by resource kind/namespace, not Application UID.

## Build and installation

The commands below are the implemented production path. The [f50 PR-CI artifact](#candidate-premerge-live) was downloaded, independently inspected and actually installed without a manifest variant before merge. The [later main M artifact](#current-delivered-revision) was separately downloaded, verified and installed unchanged on 2026-12-17; it is not retained-package reuse or a local rebuild. A separate local source build does not depend on GitHub publication and was not rerun for this prose-only correction. Independent M package/live acceptance, full Phase acceptance and any later documentation revision's applicable delivery checks remain separate.

### Fresh installation path

The staged bootstrap/runtime procedure was exercised with the exact f50 PR-CI package on the existing local k3s target, including guarded completed-Job replacement and serialized Manager replacement. All three namespaces already existed and were preserved; no fresh missing-namespace creation is claimed by that run. The source-build example is a separate acquisition path, not a locally rebuilt substitute for the installed artifact. The historical strict numeric RED remains real under its old contract.

Prebuilt consumers need ready k3s, kubectl, a compatible Linux node architecture, permission to install CRDs/RBAC, and an approved target scope. Go, Git, Docker with Buildx, and the pinned generators are source-build requirements. HTTP also requires an existing Ingress Controller and reachable entrypoint.

**Final delivery uses the exact CI package:** download the coordinated three-file artifact from a successful current-version Operator workflow, verify source metadata, archive/config identifiers, manifest hash and both workload image references, then install those exact `operator-image.tar` and `install.yaml` bytes. The delivered CI scope is `phase1-acceptance,phase1-secondary,operator-example`; it supports the required HTTP fixtures, managed two-namespace isolation and complete guide examples with the **same artifact**. Do not render a local replacement, add a namespace, change image/settings, or substitute the retained older package. The source-build example below already uses the same three-namespace scope; source-build instructions are not a substitute for exact-CI-artifact installation evidence.

For a source build, run from the product root after selecting an image tag and an identifiable source revision. A dirty checkout requires an explicit content-snapshot identifier; a clean checkout may use its commit. Use a unique tag for the evaluated source. The defaults are Linux/arm64, namespace `phase1-acceptance`, and ingress class `traefik`; override them for the destination.

```sh
cd modules/operator
make tools
make vet
make package IMAGE="<OPERATOR_IMAGE>" SOURCE_REVISION="<SOURCE_REVISION>" \
  TARGET_NAMESPACES="phase1-acceptance,phase1-secondary,operator-example" \
  INGRESS_CLASS="<INGRESS_CLASS>" PLATFORM="linux/arm64"
```

Replace bracketed parameters before executing. `make package` validates rendering, runs native/envtest/build checks, builds a multi-stage image, and saves three coordinated files under `modules/operator/bin/package/`: `operator-image.tar`, `install.yaml`, and `metadata.txt`. The metadata records source, exact image ID/reference, platform, builder digest, and tool versions. No registry push or deployment occurs. `make render IMAGE="<OPERATOR_IMAGE>"` renders a standalone `modules/operator/bin/install.yaml`; it does not replace a coordinated package. Never mix that standalone render with an unrelated archive.

The builder is Go `1.27.3` pinned by image digest; the final scratch image contains the trimmed Linux binary and uses UID/GID `65532`. Tool files, source, compiler, kubeconfig, and TLS private keys are excluded from the final image. Historical reports record passing archive inspection and actual nonroot execution, plus independent installed-version review of the matching image and scoped ServiceAccount.

Select the explicitly authorized context and keep it explicit on every command. Arrange the archive on each target node, then use that node's bundled containerd client. On the tested k3s version the `k3s ctr` applet is unavailable; the bundled `ctr` binary works with the explicit socket and Kubernetes namespace:

```sh
sudo ctr --address /run/k3s/containerd/containerd.sock --namespace k8s.io \
  images import operator-image.tar
sudo ctr --address /run/k3s/containerd/containerd.sock --namespace k8s.io \
  images list
```

For containerized nodes, execute these same runtime commands through the approved node-container access mechanism. Verify the exact image reference from `metadata.txt` exists in the node's runtime. A host Docker image is insufficient. The manifest uses `imagePullPolicy: Never` for the locally imported Operator image.

Run the following from the product root. Prepare only a missing system namespace; do not apply a Namespace object over an existing namespace. Namespace read/create failures must stop the procedure.

Before applying to an existing installation, perform the [fixed-name Job and single-Manager preflight](#existing-package-preflight). The commands below assume either an initial install with no prior Manager, or verified completed-Job replacement followed by serialized old-Manager shutdown **after bootstrap completes and before runtime apply**. They are not an instruction to apply over an immutable Job template or to roll a new image alongside an old Manager.

```sh
set -eu
system_namespace="$(kubectl --context "<KUBE_CONTEXT>" get namespace paas-system --ignore-not-found -o name)"
if [ -z "$system_namespace" ]; then
  kubectl --context "<KUBE_CONTEXT>" create namespace paas-system
fi
kubectl --context "<KUBE_CONTEXT>" apply \
  -l paas.mhmirzaei.ir/install-stage=bootstrap \
  -f modules/operator/bin/package/install.yaml
kubectl --context "<KUBE_CONTEXT>" -n paas-system wait --for=condition=Complete \
  job/operator-bootstrap --timeout=180s
# Existing installation: complete the guarded single-Manager shutdown below
# and confirm old controlled Pods AND containerd tasks are gone before continuing.
kubectl --context "<KUBE_CONTEXT>" apply \
  -l paas.mhmirzaei.ir/install-stage=runtime \
  -f modules/operator/bin/package/install.yaml
kubectl --context "<KUBE_CONTEXT>" wait --for=condition=Established \
  crd/applications.paas.mhmirzaei.ir --timeout=120s
kubectl --context "<KUBE_CONTEXT>" -n paas-system rollout status \
  deployment/operator --timeout=180s
kubectl --context "<KUBE_CONTEXT>" -n paas-system get deployment operator \
  -o jsonpath='{.spec.template.spec.serviceAccountName}'
```

The bootstrap Job uses its own ServiceAccount to create missing target namespaces without adopting existing ones, prepare internal TLS in a Secret, and configure fail-closed admission. Only after bootstrap completes should the runtime stage, including the CRD and namespace Roles/RoleBindings, be applied. Wait for the CRD after that apply.  The Operator ServiceAccount is `operator` in `paas-system`; its resource/Status permissions are Roles in the selected namespaces. It has no bootstrap or blanket cluster-admin binding.

This is the staged-install procedure, not an automatic upgrade/pruning mechanism. The fixed-name bootstrap Job template is immutable after creation. Before changing bootstrap image/settings, rerunning preparation for current-package evidence, or repairing invalid/expired managed certificates, use the guarded replacement preflight below; do not delete foreign objects or namespaces to overcome an install conflict. Job recreation alone does not rotate valid certificates. Runtime rollout and actual API-server admission trust must be checked again after certificate repair; expiry can cause an admission outage until repair completes.

<a id="existing-package-preflight"></a>

### Existing-package preflight: completed Job and single Manager

This is the bounded installation procedure, not permission for cluster mutation. Its actual f50-package execution is separately recorded in the [candidate evidence](#candidate-premerge-live). Any future invocation still requires an explicitly authorized target and unchanged coordinated package bytes.

1. Record the exact new artifact identity and the existing approved package/object identities. Inspect only `batch/v1 Job paas-system/operator-bootstrap`, its controlled Pods, namespace/service account identity, container image/pull policy, complete bootstrap arguments, template, install-stage label and nontermination state. Compare these with the approved prior package/provenance record and verify Job→Pod controller UIDs. Names or labels alone are insufficient. An unrecognized/foreign/replaced Job is a conflict, not a deletion candidate.
2. Require that the recognized prior Job is **Complete** with no active execution before replacement. Do not remove a running, failed or terminating Job through this shortcut. If the desired image/settings differ, normal apply cannot replace the immutable template. Even if they match, an old Complete condition does not prove a new bootstrap execution; use the same guarded replacement when current-install evidence needs one.
3. Reread that exact Job and issue a targeted DELETE with Kubernetes `DeleteOptions.preconditions.uid` **and** `resourceVersion` from the verified observation, using foreground propagation. Wait until that Job UID and its owned Pods are absent; if the identity/version changed, stop rather than deleting the replacement. Never use `apply --force`, broad prune/delete, or unguarded name-only deletion. The bootstrap ServiceAccount does not need delete permission; this is the separately authorized installer's action.
4. Apply the **unchanged new artifact's** bootstrap stage and wait for the new Job UID to complete using that artifact's image/settings and designated bootstrap SA. Do not recreate or remove the TLS Secret for an ordinary package upgrade: valid managed material is reused. For separately authorized invalid/expired certificate repair, combine this exact Job guard with the TLS maintenance procedure above and the serialized runtime replacement below.
5. Before changing an existing runtime image or restarting after certificate repair, verify the old `apps/v1 Deployment paas-system/operator` identity, UID, full settings/Spec, image, designated ServiceAccount and controlled ReplicaSet/Pod/containerd-task chain against the approved prior package. The current Manager has **no leader election**, and the Deployment does not enforce non-overlap. With a fresh read, UID/resourceVersion-guard a patch of **only that Operator Deployment's** replicas to zero. Wait until every recorded old controlled Pod UID **and its containerd task** is absent before starting a replacement. A foreign/replaced identity or ambiguous response stops the dependent step; reread actual state rather than blindly retrying. This is installer maintenance, not an Application manual-stop feature or a new runtime strategy/privilege. Existing workload Pods must remain unchanged; Application admission may fail closed during the gap, so issue no positive Application mutations and never bypass the webhook. Initial installation with no old Manager does not need this shutdown.
6. Only after the old Manager's Pods/tasks are gone, apply the **unchanged artifact's runtime stage**, which restores replicas one with the exact candidate image. Retain the verified Deployment UID; wait for CRD Established, observed complete available Operator rollout, the fresh controlled Pod/image/ServiceAccount, listener readiness and actual API-server admission. The same serialized down/up procedure is required after certificate repair; unqualified rolling `rollout restart` is not the maintenance path. No local manifest edit, force apply, strategy change or leader-election feature is introduced.
7. Verify runtime allowed operations in all three configured namespaces and denied access outside them, along with no namespace-create, system-TLS or webhook-mutation privilege. Preserve namespace metadata and foreign resources. The retained installation already has these same three scopes: **no scope reduction or removed-scope grant cleanup is required or claimed**. Ordinary apply does not prune permissions if a different future installation changes scope; that would require its own authorized plan, not broad pruning here. Bootstrap creates no namespace target label and the package emits no Namespace object.

The exact-artifact apply changes the Operator image while retaining the older installation's three-namespace scope; it is not the historical Deployment-only idempotent repeat documented next. The [candidate run](#candidate-premerge-live) records actual guarded Job replacement, old-Pod/task absence, designated-SA access and installation. Do not execute an unsafe apply merely to reproduce an immutable-template error; future evidence must identify the actual package and operation performed.

### Historical retained installation: bounded idempotent repeat

**Historical only: not the current candidate installation procedure.** This is **not** the fresh-install procedure, an upgrade, or permission to execute either one. It preserves the narrower earlier retained-archive operation and its exact old identities below. The newer candidate has different archive/image identities, so this old-manifest guard must not be used for it. If identities/settings differ, stop; do not repair drift, replace images, recreate a Job, or apply the complete manifest to make this historical case pass.

**Read-only eligibility and security prerequisites:**

1. Confirm the explicitly authorized local target/context, namespace and object identities without switching a default context. Match the retained archive, manifest, node image/config, executable, current Operator Deployment and owned Pod/ReplicaSet chain to the retained identities in the evidence section. Host image presence or an unrelated CI archive is insufficient.
2. Verify designated bootstrap Job/owned-Pod/ServiceAccount image and argument correspondence, runtime ServiceAccount, and the relevant allowed/denied permissions. Permission-review requests do not execute a bootstrap install. Impersonated permission queries require their own authorization; never infer that authority from administrator access. Do not read Secret data, credentials, environment values or unrelated process state.
3. Require the Operator's existing Spec/image, one available replica and verified owned Pod before proceeding. Preserve the current namespace, CRD, RBAC, webhook, TLS and bootstrap Job. Use an already available Python 3 interpreter for the standard-library-only guard below; missing tooling is a reason to pause, not install it silently. Keep working captures private and out of source.

**Separately authorized mutations:** the only persisted Kubernetes write in this repeat is the existing `apps/v1 Deployment paas-system/operator`, selected from the exact retained manifest. The separately approved node operation is import of the same retained archive through the bundled containerd command above, followed by node identity verification. Neither operation is authorized by this guide alone. Do not apply all manifest documents, use the bootstrap/runtime label selectors, change scope/class/settings, or infer fresh CRD/RBAC/admission/bootstrap installation from this repeat.

After approval and the read-only checks, replace every placeholder. The guard selects one exact Deployment document, checks server dry-run against the stored complete Spec and UID **before** actual apply, then confirms the same Spec/UID, available replica and Operator Pod UID. Server dry-run is a non-persisting API write request and is part of this authorized mutation phase, not the read-only phase.

```sh
python3 - "<KUBE_CONTEXT>" "<RETAINED_INSTALL_MANIFEST>" \
  "<VERIFIED_OPERATOR_POD>" "<PRIVATE_WORK_DIRECTORY>" <<'PY'
import hashlib, json, pathlib, re, subprocess, sys, tempfile
context, manifest, pod_name, private_dir = sys.argv[1:]
raw = pathlib.Path(manifest).read_bytes()
if hashlib.sha256(raw).hexdigest() != "7b60f934caf5575cc712155f3621754bcaf201412b8f7f9361338a7c7af96417":
    raise SystemExit("Retained manifest identity differs; no apply")
documents = [d for d in re.split(r"(?m)^---\s*$", raw.decode())
             if re.search(r"(?m)^kind: Deployment\s*$", d)]
if (len(documents) != 1 or "\n  name: operator\n" not in documents[0]
        or "\n  namespace: paas-system\n" not in documents[0]
        or not re.search(r"(?m)^apiVersion: apps/v1\s*$", documents[0])):
    raise SystemExit("Deployment allowlist is ambiguous; no apply")
if not pathlib.Path(private_dir).is_dir():
    raise SystemExit("Approved private working directory is unavailable")
def kub(*args):
    result = subprocess.run(["kubectl", "--context", context, *args],
                            capture_output=True, text=True)
    if result.returncode:
        raise SystemExit("Approved request failed; inspect privately, do not retry apply blindly")
    return json.loads(result.stdout)
def controller(obj):
    return next((r for r in obj["metadata"].get("ownerReferences", [])
                 if r.get("controller")), {})
def available(obj):
    return (obj["spec"].get("replicas") == 1
            and obj.get("status", {}).get("availableReplicas") == 1)
before = kub("-n", "paas-system", "get", "deployment", "operator", "-o", "json")
pod = kub("-n", "paas-system", "get", "pod", pod_name, "-o", "json")
owner = controller(pod)
if owner.get("kind") != "ReplicaSet":
    raise SystemExit("Verified Operator Pod ownership differs; no apply")
rs = kub("-n", "paas-system", "get", "replicaset", owner["name"], "-o", "json")
rs_owner = controller(rs)
if (rs["metadata"]["uid"] != owner["uid"] or rs_owner.get("kind") != "Deployment"
        or rs_owner.get("name") != "operator" or rs_owner.get("uid") != before["metadata"]["uid"]
        or before["spec"]["template"]["spec"].get("serviceAccountName") != "operator"
        or pod["spec"].get("serviceAccountName") != "operator" or not available(before)):
    raise SystemExit("Existing identity/availability prerequisite differs; no apply")
with tempfile.TemporaryDirectory(prefix="operator-repeat-", dir=private_dir) as working:
    selected = pathlib.Path(working) / "operator-deployment.yaml"
    selected.write_text(documents[0])
    selected.chmod(0o600)
    planned = kub("apply", "--dry-run=server", "-f", str(selected), "-o", "json")
    expected_identity = ("apps/v1", "Deployment", "paas-system", "operator")
    identity = (planned.get("apiVersion"), planned.get("kind"),
                planned["metadata"].get("namespace"), planned["metadata"].get("name"))
    if (identity != expected_identity or planned["metadata"].get("uid") != before["metadata"]["uid"]
            or planned["spec"] != before["spec"]):
        raise SystemExit("Server dry-run changes identity or Spec; actual apply withheld")
    applied = kub("apply", "-f", str(selected), "-o", "json")
after = kub("-n", "paas-system", "get", "deployment", "operator", "-o", "json")
after_pod = kub("-n", "paas-system", "get", "pod", pod_name, "-o", "json")
if (any(o["spec"] != before["spec"] or o["metadata"]["uid"] != before["metadata"]["uid"]
        for o in (applied, after))
        or after_pod["metadata"]["uid"] != pod["metadata"]["uid"] or not available(after)):
    raise SystemExit("Idempotence/availability changed; stop and report without rollback or broader writes")
print("Deployment-only idempotence verified; no fresh installation claimed")
PY
```

The evaluated helper performed the same document allowlist, dry-run/Spec/UID gate and idempotent apply checks. The guarded example above is an explicit repeat procedure, not a claim that every illustrative command block was separately executed. Retained fixtures, identities and RBAC must remain unchanged; cleanup may remove only newly created task artifacts/resources under their own authorization and UID checks. The complete fresh-install procedure remains a different operation.

For ordinary HTTP use, determine `<HTTP_ENTRYPOINT>` from the installed Ingress Controller. The environment administrator maintains hosts mappings such as `<HTTP_ENTRYPOINT> nginx.local cathub.local towaleti.local`. This procedure does not edit `/etc/hosts`. No application HTTPS, special env, public domain, or URL suffix with internal port is required.

## Usage and Status

After installation and namespace preparation, save the complete `example-web` YAML above unchanged as `<GUIDE_EXAMPLE_WEB_YAML>`. Confirm that `operator-example/example-web` is absent before creating it; an occupied foreign name is a conflict, not permission to adopt, rename or delete it. Use this fresh guide Application for the create/edit/observe exercise, **not** the retained primary nginx acceptance sample. Replace the local-file placeholder before authorized execution:

```sh
kubectl --context "<KUBE_CONTEXT>" create -f "<GUIDE_EXAMPLE_WEB_YAML>"
kubectl --context "<KUBE_CONTEXT>" get -f "<GUIDE_EXAMPLE_WEB_YAML>" -o json
kubectl --context "<KUBE_CONTEXT>" -n operator-example patch application example-web \
  --type=merge -p '{"spec":{"resources":{"cpu":"200m"}}}'
kubectl --context "<KUBE_CONTEXT>" -n operator-example get application example-web \
  -o jsonpath='{.metadata.generation}{"\n"}{.status}{"\n"}'
```

The valid edit must persist CPU `200m`, retain the other valid fields, and roll out equal requests/limits for the latest generation. Invalid creates persist nothing; invalid updates are rejected before persistence and leave the prior valid Spec, generation, and execution unchanged. The [current same-package guide run](#candidate-premerge-live) actually exercised create/get/Status, `100m`→`200m` and rejected `99m` on fresh guide inputs while preserving the original primary sample Specs/UIDs. Older synthetic no-network reports remain separate; no primary-nginx CPU edit is claimed as its HTTP measurement.

After verifying that the UID still belongs to this exercise's freshly created Application, remove only that synthetic guide input:

```sh
kubectl --context "<KUBE_CONTEXT>" delete -f "<GUIDE_EXAMPLE_WEB_YAML>"
```

This is not an Operator, CRD, Namespace or retained-sample removal procedure. The primary nginx/cathub/towaleti Specs and UIDs remain unchanged; their exact sample files and HTTP measurements are separate from this fresh `operator-example` usage exercise.

Status exposes `status.observedGeneration` and a `Ready` condition in `status.conditions`, including its own `observedGeneration`. Ready requires converged required resources, a current owned nonterminating execution Pod, observed Deployment generation, and a complete available latest rollout. Deployment enforces `minReadySeconds: 10`. Application and Deployment generations are independent. An old healthy rollout or stale availability with no current execution is insufficient. Ready does not guarantee application health or HTTP.

Status writes use the subresource only on change. Current reasons are `Ready`, `Progressing`, `OwnershipConflict`, `PermissionDenied`, `ReconcileFailed`, `ImagePullFailed`, `ContainerPreparationFailed`, `CrashLoopBackOff`, `OOMKilled`, and `ProcessExited`. Messages exclude environment values and raw container errors. Failure attribution follows Pod → ReplicaSet → Deployment → Application controller UIDs and the current template, so old execution failures do not diagnose a new one. Native and isolated API checks cover these rules; earlier live checks are historically reported. The distinct current live assessments and their failure-attribution limits are recorded below. HTTP remains an independent observation; the two blocked sample outcomes remain explicit.

## Networking and three acceptance samples

The required network modes are Deployment only without port/domain, Deployment plus Service with port only, and Deployment plus Service and standard Ingress with port and a nonempty domain. The Service uses TCP ClusterIP with matching Service/target ports; Ingress uses `/` and `Prefix`, with `ingressClassName` supplied by `--ingress-class`. Removing networking must retain the Deployment. Only owned network resources may be changed or deleted. The Ingress Controller itself is external to this Operator.

The exact delivered fixtures are:

| File under `modules/operator/config/samples/` | Image | CPU / memory | Internal port | HTTP URL |
|---|---|---|---|---|
| [application-nginx.yaml](../modules/operator/config/samples/application-nginx.yaml) | `nginx:latest` | `100m` / `128Mi` | 80 | `http://nginx.local/` |
| [application-cathub.yaml](../modules/operator/config/samples/application-cathub.yaml) | `ghcr.io/mirzawho/cathub:latest` | `500m` / `512Mi` | 4000 | `http://cathub.local/` |
| [application-towaleti.yaml](../modules/operator/config/samples/application-towaleti.yaml) | `ghcr.io/mirzawho/towaleti:latest` | `500m` / `512Mi` | 9000 | `http://towaleti.local/` |

All three use synthetic namespace `phase1-acceptance`, which must be prepared and included in installation scope before submitting these files. Quantities are fixture values, not API defaults. Ports are internal; do not append `4000` or `9000` to the domain HTTP URLs.

**Historical sample observations, before the later 2026-12-17 recheck:** Historical reports record nginx HTTP as **PASSED** through its own Ingress/Service with latest-Spec Ready. Cathub and towaleti are **BLOCKED**; neither has a running image ID or HTTP/page result. Those reports describe their exact input files as accepted and stored unchanged, with no fixture image/resource values altered. The earlier node/host registry timeouts were followed by successful host registry access. Historical manifest inspection, corroborated by a fresh anonymous probe, identifies cathub latest as Linux/amd64 only (manifest index `sha256:b6caaa3ca2b48cdff908bdfe64416f16096d4bdc89c0390e55584f8532db45de`), whereas the evaluated node is arm64. A fresh anonymous towaleti token request returned HTTP `401`; the earlier GitHub credential's missing package-read scope is a historical report, not freshly rechecked. These are image-platform/access prerequisites, not successful HTTP acceptance. Each must independently return HTTP `200` through its own Ingress → Service → Pod chain. Nginx additionally requires `Welcome to nginx!`; cathub and towaleti require their own application pages without an invented fixed phrase. A redirect, wrong application, default-controller page, timeout, or `200` alone without routing/page evidence is not success. Record actual image IDs/digests, accepted Spec, owner UID chain, Operator revision, latest-Spec readiness, and HTTP results separately for every sample. `latest` is not a version identifier.

For a designated local test origin without a desktop port-80 listener, a temporary forwarding of the **Ingress Controller Service** can preserve the exact domain URL and Host. Identify its namespace, Service and HTTP port through the approved environment; this is not application Pod forwarding. In one terminal:

```sh
kubectl --context "<KUBE_CONTEXT>" -n "<INGRESS_NAMESPACE>" port-forward \
  --address 127.0.0.1 "service/<INGRESS_SERVICE>" "<LOCAL_PORT>:<SERVICE_HTTP_PORT>"
```

In another terminal, with an available unprivileged local port replacing the parameter:

```sh
curl --noproxy '*' --connect-to "nginx.local:80:127.0.0.1:<LOCAL_PORT>" http://nginx.local/
```

Use the corresponding domain for each other sample. Inspect status and page independently from Ready, and stop the forwarding process after the test. Historical local acceptance reports describe use of this path through the real Traefik Service, preserving Ingress → Service → Pod routing.

## Ownership, recovery, and deletion requirements

Reconciliation checks controller-owner API group/kind, name, UID, and matching namespace before changing or deleting managed resources, including create races. Labels or matching names alone never grant ownership.

**Cleanup/watch finalization (2026-12-16):** under the newly delegated ordinary resource-management authority, distinct from the earlier choices in the [dated decision record](#phase1-design-decisions), retain existing controller OwnerReferences and natural Kubernetes garbage collection without a custom finalizer, together with ownership-aware event mapping and controller-runtime rate-limited error retries; this is a new bounded decision, not retroactive approval or current-version live-GC evidence.

The reconciler preserves ownerless, foreign-owned, and old-UID resources. Labels/names alone never grant ownership. A create race requires a reread and ownership recheck. It must preserve allocated fields and unrelated metadata, correct manual changes only to managed fields, and recreate required deleted dependents after fresh ownership checks. Same-named Applications in separate namespaces must remain independent.

The required execution policy is Kubernetes `Always` recovery. Zero/nonzero exits, OOMKilled, image errors, and container preparation failures must not zero replicas or introduce an Operator stop latch, retry counter, or retry ceiling. Removing a temporary cause can permit recovery without changing Spec. Kubernetes backoff is not a guarantee that resource consumption stops.

Application deletion must let garbage collection remove only owned dependents, preserve the namespace and foreign resources, and avoid new execution. Deleting the Operator or CRD is a different operation and is not included here. Native and isolated API tests cover reconciliation and recreation after resource deletion and Manager restart. Historical independent-live-test reports describe zero/nonzero exits, bounded OOM, Kubernetes restart counts, same-Spec base-update and image-availability recovery, Operator restart, per-resource recreation, two-namespace/fresh-UID isolation, and real garbage collection preserving namespaces and foreign fixtures.

## Troubleshooting and limitations

| Observation | Required interpretation and next check |
|---|---|
| API kind unavailable | Verify the explicit context and API version, apply the runtime stage, and wait for the CRD to become Established. |
| Image-pull error | Check image existence, access, architecture, and connectivity within authorized scope. A host image store does not establish node runtime availability. |
| Pending / ContainerCreating | Inspect scheduling, capacity, and preparation; these states alone do not prove permanent failure. |
| CrashLoopBackOff / OOMKilled | Inspect the application's own failure and resource needs. Required Kubernetes retries continue; do not assume an Operator stop action or change fixtures silently to claim success. |
| Ownership conflict | Preserve the conflicting resource and resolve ownership through an authorized action; do not adopt it or choose an alternative name automatically. |
| Insufficient permissions | Verify the actual Operator ServiceAccount and scoped RBAC; administrator success does not prove runtime permissions. |
| Preparation or Status-write failure | Record the failing operation and sanitized error; do not classify missing prerequisites or denied writes as success. |
| HTTP failure despite readiness | Verify the application's page, IngressClass, host mapping, and backend chain independently. Ready is not HTTP health. |

Keep confidential environment values, kubeconfig, private addresses, and raw private logs out of examples and reports. Gather only the necessary authorized evidence and sanitize it without changing the result.

Application probes/volumes, private-image support, application HTTPS, user-configurable replicas, manual stop/restart, retry ceilings, and application health guarantees are outside Phase 1. Internal admission TLS is required by the implemented webhook design. Exact values use the [owner-approved string contract](#numeric-contract-decision), while the separate delegated record finalizes webhook/`baseEnv`/configuration choices without retroactive approval. The implementation and guide were merged in PR #21; exact-main CI/package/install and current-core Generator results are recorded below. Version-linked independent verdicts and latest installation evidence are tracked in #17, and current three-sample acceptance in #18; a later documentation revision still needs its own applicable checks. This guide does not establish Phase 1 completion.

## Current version and execution evidence

<a id="latest-three-sample-evidence"></a>

### Independent original-sample recheck (2026-12-17, 14:17–14:22 UTC)

The [independent #18 acceptance record](https://github.com/mirzawho/paas-engine/issues/18#issuecomment-7809149494) Accepted **AC-2 and AC-3** on source/installed Operator **N** `ed0b8179a49e5ff277c27fd0a9fbc9a3360f468db549317ec085c4668845bcbb`, config `sha256:51ab2349b307e9d1802efe51e48b9356219e4c6580f34649d632f7f71aedd834`. All three unchanged original Applications returned HTTP `200` through their own domain/Ingress→Service→ready current Pod, with their own pages, current controller-UID chains, complete Deployment availability and latest-Spec Ready. Application Specs/generations and original resource/Pod UIDs were preserved; no substitute fixtures, forced pulls or restarts were used.

| Original sample | Actual executed Pod image ID | Independent outcome |
|---|---|---|
| nginx | `docker.io/library/nginx@sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d` | HTTP `200`, own ready backend and `Welcome to nginx!` page |
| cathub | `ghcr.io/mirzawho/cathub@sha256:c76f1a2a75e1f7cea3f9e2a5a77ea3b2b75cb04b82a8b1f7b2041b7d3005ce24` | HTTP `200`, own page/backend; fresh anonymous metadata advertises Linux/amd64 and Linux/arm64 |
| towaleti | `ghcr.io/mirzawho/towaleti@sha256:c532bee1161291696d3853ec12a3b0023f95b47d9d4b6cb1f251cd1a03b8f83a` | HTTP `200`, own localized page/backend; actual running-image config verified as Linux/arm64 |

Towaleti's anonymous pull-token request **still returned HTTP `401`**, so its anonymous registry platform metadata remains unknown. Already-present runtime content for the actual executed image resolved to verified config `sha256:f5e59a547a1dbb8a7ef7e1adfb8f226cc11dc2d686707c83ce271958020ddeea`, Linux/arm64; this does **not** establish public pull access or acquisition/credential provenance. Targeted page inspection confirmed its localized own page without imposing a Latin-name or framework-markup contract; the initial unconfirmed-page probe and inspector assumption remain recorded, not fabricated product RED. Agents made no credential, visibility, image build/publication/import, hosts or architecture change.

These are new dated sample observations, not retrospective passes for the earlier M/A failures. The [current acceptance record in #18](https://github.com/mirzawho/paas-engine/issues/18) and [latest exact-package verification in #17](https://github.com/mirzawho/paas-engine/issues/17) retain version-linked delivery status. This bounded sample acceptance does not waive this later documentation revision's independent review, current-head CI, authorized merge or final-default package/install/core verification; no whole-Phase completion is declared here.

<a id="current-delivered-revision"></a>

### Delivered revision and exact-main execution (2026-12-17)

[PR #21](https://github.com/mirzawho/paas-engine/pull/21) merged normally at `2026-12-16T20:30:19Z`, delivering main revision **M** `0f0445d9ad2070e5292b03661ffb722802a32d6b8f779f696baa4fb421ea4997`. Its tree equals the independently Accepted final PR head `417c66ee10f91cec9cf98a892eede4f4e5f811a5dec56a30e3537bb4972bcbe2`. On 2026-12-17 Generator completed actual M package verification, installation and fresh core execution, releasing the cluster writer at `10:40:19Z`. These dated execution results are Generator evidence, **not an independent M package/live Accepted verdict**; #17 tracks version-linked independent verdicts and the latest exact-package installation evidence. The dated M record is separate from this later prose revision and its future delivery checks.

**Actual CI chronology:** M Operator main-push [attempt 3 / job 154221516449](https://github.com/mirzawho/paas-engine/actions/runs/49897656227/job/154221516449) and dispatch [attempt 3 / job 154221538345](https://github.com/mirzawho/paas-engine/actions/runs/49897997537/job/154221538345) both succeeded. Each recorded **29 suites / 532 leaves / 565 passing records, zero failures/skips**, with the unchanged 25-suite guard, formatting/vet, generation guard, package build/test and upload successful. M's [foundation](https://github.com/mirzawho/paas-engine/actions/runs/49897656217), [research](https://github.com/mirzawho/paas-engine/actions/runs/49897656313) and [env](https://github.com/mirzawho/paas-engine/actions/runs/49897656151) runs also succeeded. Attempts **1 and 2** of both Operator runs remain failed Buildx-setup executions with zero artifacts and skipped downstream checks: both first attempts reported throttling; attempt 2 retained throttling for main and an unauthorized response for dispatch, without an established credential root cause. The attempt-3 reruns had been sent before the prior handoff was recovered, without an established changed registry condition; later success does not erase that process mistake. No second dispatch event or workflow repair was used.

**Exact package:** selected main-push artifact **`17103773176`**, not a dispatch substitution, contained the coordinated three files. Its Linux/arm64 image is `paas-engine/operator:` followed by M's full SHA, with only `/operator` in the root filesystem and configured user `65532:65532`.

| Main-package identity | Exact value |
|---|---|
| Operator archive SHA256 | `260c89771d96d8fee4d24598cb3db47afd8d70312b85755b76340206fd81fe64` |
| Unchanged install manifest SHA256 | `f31d67ddcb1a56f727c5eaa7c28015595eb4c7131842c84cb27e87b5bb264153` |
| Metadata SHA256 | `71bb66be50aaae5ea6fa90f2d0c3616e95de46bdb9d4a70ca968b9c5ece0f1bd` |
| Image config | `sha256:a4e06b81cea10506a7e9bbaba17d0e7af3f83cb0b8a9365cb92b6752b4bd80c8` |
| Packaged executable SHA256 | `8e6433fcd10f6e27f835da7c336cae281638842cdf8c7f3ab67d440d0c15b123` |

Actual **A↔M and B↔M** full-package comparisons found equal ELF bytes, file metadata differing only in build mtime, effective config differing only in the verified OCI revision label, and exactly two manifest-leaf differences: the coordinated Job/Deployment image references. All 16 objects and their full metadata/settings were compared. Archives/configs/layers, build times and history have distinct identities and are **not byte-identical**. This actual mapping plus fresh M core supports reuse of unaffected pre-merge A evidence under the prior independent reuse policy, subject to independent review. A's 19 Accepted stage groups—including broader faults, exhaustive two-consumer/overwrite/isolation and recovery checks—remain historical A executions, not newly executed M tests.

**Actual installation:** the unchanged M archive was imported into the approved local k3s `v1.37.1+k3s1` arm64 runtime and its exact 6-bootstrap/10-runtime stages applied. Verified inactive completed-Job replacement used UID/resourceVersion-guarded foreground deletion. Valid managed TLS/trust was reused. After fresh bootstrap completion, the verified old Manager was guardedly scaled down; both its controlled Pods **and containerd tasks** were absent before runtime apply. All 16 installed objects matched, with one available current M replica under its own SA, actual UID/GID `65532:65532`, and real valid/invalid API admission in all three unchanged configured scopes.

| Fresh M core scope | Actual Generator observation and limit |
|---|---|
| Designated permissions | 32 runtime-SA queries: 24 allow/8 deny; 12 bootstrap-SA allow queries. No permissions changed to make them pass. |
| Complete guide and availability | All 4 unchanged YAML blocks/5 resource documents/4 Applications executed: Create/Get/Status, CPU `100m`→`200m`, rejected `99m` preserving the prior execution, no-network and own-route behavior. Initial/edited Pods had 26/18 observations: first complete current availability at Ready age 10 seconds in each, Application Ready at 16/11 seconds. Current UID/template attribution and continuous readiness without restart were checked, with no premature current Ready. Node timestamps have second precision; no subsecond timing guarantee is claimed. |
| Strings and both base kinds | 80 raw-API/source/current-process checks across generations 1/2 passed. One consumer per ConfigMap/Secret base exercised missing/create/update/reference-removal recovery with six completed process observations; this representative core is not A's exhaustive two-consumer matrix. Synthetic inputs and owned descendants were UID-cleaned through natural GC. |

**Historical M observations, as of 2026-12-17 10:40:19Z:** **Original samples, freshly measured separately:** nginx anonymous arm64 access worked and its own Ingress→Service→ready current Pod returned HTTP `200` with `Welcome to nginx!`. Cathub remained Linux/amd64-only and returned own-route HTTP `503`; towaleti's anonymous token request returned HTTP `401`, its platform remained unknown, and its own route returned HTTP `503`. Neither blocked sample had a ready endpoint or executed image ID. The only approved target is arm64; no compatible alternative was authorized, and no image, credential, visibility or architecture change was made. Original sample identities/Specs/generation and namespace/grant metadata were preserved; temporary forwards and task fixtures were cleaned. **#18 and Phase 1 remain incomplete** until all three unchanged samples satisfy their real HTTP/page/routing criteria.

**Preserved execution incidents:** the first guide timing helper mixed separate API observations and asserted without retaining per-sample timing evidence; a same-observation targeted sampling correction passed, without claiming a proven historical root cause or product RED. The first live shell was terminated by its 120-second timeout (exit `143`) during base checks; continuation reconciled installed identities and journaled fixtures, retained completed stages, and ran only unfinished guide/base/HTTP/finalization with a sufficient timeout, exiting `0`. A supplemental offline archive allowlist initially omitted standard Docker `repositories` metadata (exit `1`); inspection corrected that allowlist without modifying the artifact. No product/test/workflow change or weakened criterion was needed.

Ongoing CI/package, installation and original-sample evidence are tracked in [#16](https://github.com/mirzawho/paas-engine/issues/16), [#17](https://github.com/mirzawho/paas-engine/issues/17) and [#18](https://github.com/mirzawho/paas-engine/issues/18). Generator execution evidence remains distinct from independent verdicts tracked in #17; each later revision still needs its own applicable review and current-version checks. The historical conditions below retain their pre-merge meaning; neither source merge nor scoped Generator success completes Phase 1.

<a id="candidate-premerge-live"></a>

### Exact PR-CI candidate installation and live evidence (2026-12-16)

**Version-bound result:** the sole live Evaluator completed `AUTHORIZED-PREMERGE-LIVE-1` at `2026-12-16T15:32:20Z`–`16:14:19Z`, accepting all **19 recorded stage groups within the executed pre-merge software scope**. These groups include installation, adapter reconciliation and finalization; they are not 19 Go test leaves or whole-issue closure. Full three-original-sample HTTP/Phase acceptance remains **Rejected**. The writer was released at `16:14:19Z`, with TLS/fault restoration and cleanup confirmed. A provider interruption affected the final handoff only; durable results were reconciled without further cluster calls.

| Candidate identity | Exact value |
|---|---|
| Published source head | `f50cf23e891caca7a53120ce7a0e8e44112a57e618a35e457bebb0fce6899c90` |
| Actual tested PR merge / workflow source | `ed0edd412ea589bd87c2a46eac17b27dfafac08bd34a79f0b9c4c8fec72e5142` |
| Accepted head and tested tree | `d4faa94b5ee5ca6edab1062f589fd73cf3310564608298cf446f3f67ef716ec6` |
| Package run / artifact | [49830402406](https://github.com/mirzawho/paas-engine/actions/runs/49830402406) / `17015329521` |
| Operator archive SHA256 | `cf17064153dacf425be70b3700bbdbbeefbc7e26e78590491d8619ddc3ae13b9` |
| Unchanged install manifest SHA256 | `bcce78c20bfbee2e2d1eb3e91c25bd7383240a6b2bd1e62a18f372bff37e5835` |
| Metadata SHA256 | `8de74a9754241648ca70ea3aea76253c54267d6ba1450689a57fad333c94d73f` |
| Installed image config | `sha256:3f400c7ece79353bb025382cf1f91d1a909558d8f4e37d635c32496401b4b850` |
| Packaged executable SHA256 | `8e6433fcd10f6e27f835da7c336cae281638842cdf8c7f3ab67d440d0c15b123` |

The image is `paas-engine/operator:` followed by the full tested merge SHA above. All four checkout logs and package/OCI metadata identify that merge, whose tree equals the accepted source tree. Candidate checks all succeeded on attempt 1: [`validate-and-package` 49830402406](https://github.com/mirzawho/paas-engine/actions/runs/49830402406), [`validate-foundation` 49830402268](https://github.com/mirzawho/paas-engine/actions/runs/49830402268), [`validate-validation-research` 49830402297](https://github.com/mirzawho/paas-engine/actions/runs/49830402297) and [`validate-env` 49830402277](https://github.com/mirzawho/paas-engine/actions/runs/49830402277). Local native checks passed **19 suites/387 leaves/409 records**; local and actual verbose tagged CI passed **29 suites/532 leaves/565 records**, zero behavioral failures/skips. Three no-test-file packages are separate, not skipped tests. Quiet native CI does not expose a leaf count. Guards, registry-fixture regression, formatting/vet/build/module and generation/no-drift checks passed at their recorded snapshots; no Go check was rerun for this later prose-only update.

**Actual installation, not retained-package reuse:** the exact downloaded archive was imported into node containerd and the unchanged 16-object manifest applied in its 6-bootstrap/10-runtime stages on local k3s `v1.37.1+k3s1`, Linux/arm64. The three configured namespaces already existed and were preserved. Fresh completed-Job replacement used recorded intent and UID/resourceVersion foreground deletion; the old Manager's controlled Pods **and tasks** were gone before unchanged runtime-stage apply. A fresh designated-SA bootstrap Job completed, valid managed TLS/trust was reused, and actual API admission plus initial runtime UID/GID `65532:65532` were verified. This is a new installation of the PR-CI artifact over the existing installation, not a new cluster, local re-render, greenfield namespace-creation test or promoted-main installation.

| Executed software scope | Actual evidence and limit |
|---|---|
| Permissions and admission | 32 runtime-SA queries: 24 allow/8 deny, covering all three scopes and Status; 12 bootstrap-SA allow queries. No permissions changed to make queries pass. Valid/invalid admission was exercised in all three namespaces. |
| Complete guide inputs | All **4 unchanged YAML blocks/5 resource documents/4 Applications** executed in `operator-example`; create/get/Status, CPU `100m`→`200m`, rejected `99m`, own-route HTTP and no-network behavior passed. Fresh guide inputs were UID-cleaned; original primary samples were not edited. |
| Strings and ordinary-number control | **80 recorded checks** across raw Create/Get and UID/resourceVersion PUT/Get, with fresh current processes for generations 1 and 2. Top/nested decoded strings, Unicode/quotes/backslashes/newlines, compact JSON, CM/Secret source/process bytes and bounded literal/Status/Event/log exclusion passed. Ordinary numeric `9007199254740993` passed the raw/generated/process path; exact large string `"9223372036854775809"` stayed a string. This is not arbitrary-precision-number support or a recount of the older 188 assertions. |
| Base sources and environment lifecycle | **24 process/source observations**, both base kinds and two consumers per kind: missing/create/update/key addition/removal/delete/recreate events, unchanged-Spec recovery, winning overwrite and dedicated references, A→B→none→A attachment, source preservation between intentional test writes and cross-namespace same-name UID isolation. ConfigMap→Secret→ConfigMap→absent transitions used fresh processes; obsolete owned sources retired naturally. |
| Readiness, ownership and recovery | Recorded continuous readiness-to-availability **10.512 seconds/16 samples**, with `minReadySeconds: 10` and no premature Ready. Healthy old A did not make desired B Ready. Zero/nonzero/OOM execution, positive replicas/Always, preparation/permission recovery, managed-child and RS/Pod recreation, managed-field correction, foreign-resource nonadoption/conflict resolution, natural GC and fresh-UID isolation were exercised. Envtest remains the separate evidence for controlled delayed-old-event cases; no deterministic natural late-event delivery is inferred. |
| Network and original samples | Conditional network transitions, own endpoint/Host chains, invalid domain-without-port rejection and Service allocation/unrelated metadata preservation passed. Fresh candidate nginx returned HTTP `200` with its default page through its own Ingress/Service/current Pod. Cathub's amd64-only/HTTP `503` and towaleti's anonymous-401/HTTP `503` prerequisite outcomes remain unmet; identical unchanged probes were not rerun or relabeled successful. |
| Admission Service fault | A verified unused target port caused valid Create/Update to fail closed, with rejected Create absent and prior Spec/generation/template/Pod preserved. Exact Service UID/Spec restoration recovered actual admission; `failurePolicy: Fail` was never bypassed. |
| Mounted TLS fault and repair | A fresh Operator Pod mounted deliberately malformed public `tls.crt`, exited `1` and remained unavailable; valid Create/Update failed closed with prior workload preserved. The exact sanitized **generic Manager fatal category**, not a fabricated TLS-specific log message, was checked. Fresh bootstrap repaired coordinated pair/CA trust without changing Secret UID; serialized runtime adoption restored real admission/nonroot and same-Spec missing-child recovery. No live expired/near-expiry/proactive/atomic/uninterrupted renewal is claimed. |
| Actual registry-service recovery | Existing loopback fixture returned HTTP `503`; restoring only its service availability to HTTP `200` recovered the same Spec/generation/Application/Deployment/ReplicaSet/Pod UIDs, with a recorded 22.32-second retry-to-ready observation. This is distinct from image-alias availability recovery. The runtime manifest image ID `sha256:7cf1d65b6c78b3fe533d8e284d9f2af776d5da7cb517e937cbfabeff4aed0df2` resolved to existing served config `sha256:49de942fd4b808c8a602635b250027c2cb4d079b046168eb1cc9ea2d71561ca7`; manifest and config are not interchangeable. The layer was already cached: no fresh layer transfer is claimed. |

**Restoration and evidence:** the final exact candidate had one available replica under its own SA, coordinated TLS/CA and actual admission. Original three sample UID/Spec/generation identities, namespace metadata, grants and unrelated resources were preserved. All owned fixtures/new aliases, three temporary Ingress-controller forwards and two registry attempts were cleaned/stopped; a new retained preloaded fixture execution passed after registry cleanup. No private PKI keys were persisted, and no hosts/DNS, architecture, credentials, daemon policy or image build/substitution changed. Completed result SHA256: `acaa486a039486a04245caeebd53345fd777d99bd1a99275d390faef55a0c632`; execution-action SHA256: `9a8ac7dca2452df0fbdcfd9fba70ce82d97059858ed9a362f687fca6e86d3e73`.

Seven failed adapter attempts remain in the execution history, not erased or called product RED. Categories were concatenated multi-document JSON parsing and timestamp reconciliation, PUT versus merge-patch null handling, premature source-event convergence, generic fatal-log/current-container classification and CRI manifest-to-config comparison. The actual successful creates/fault restorations were reconciled by identity; no product/test-source repair or guide command change was justified by these adapter defects. The ordinary int64 control was retained, not removed as an obsolete numeric test.

**Historical remaining delivery conditions (as of pre-merge, 2026-12-16):** the isolated [required-suite negative run 49824528191](https://github.com/mirzawho/paas-engine/actions/runs/49824528191) failed correctly with zero artifacts; [PR #25](https://github.com/mirzawho/paas-engine/pull/25) is CLOSED/UNMERGED and its fixture branch/worktree cleanup is complete. This does not substitute for actual main/dispatch runs. This guide update and the #14 canonical sentence require targeted independent review, a separately authorized commit/publication and successful applicable checks for that later head. Source/test/build evidence remains reusable only through the unchanged-input mapping, not by calling f50 CI success a future-head result. After an eligible authorized bounded Operator merge, main/dispatch and exact promoted-main package/install evidence remain actual delivery obligations tracked in #16/#17/#18. Cathub/towaleti still need their unchanged HTTP/page/routing criteria satisfied; neither this scoped software acceptance nor documentation delivery closes #18 or completes Phase 1.

### Historical evidence retained below

The remaining subsections preserve their original versions, statements of missing approval/evidence and actual outcomes. Their words “current”, “unapproved”, “not installed” or “not run” describe those earlier assessments, **not** the later delegated decisions and f50 exact-package execution above. In particular, the original eight/twelve numeric failures, skipped artifact uploads and HTTP-504 asset-download failure are not repaired or retrospectively passed. Older archive identities and retained-only repeat commands are historical, not instructions to replace the current candidate.

### Continuation based on f63f85a (2026-12-16)

**Contract addendum (2026-12-16):** this subsection records the pre-decision continuation and its real numeric failure. The [later owner decision](#numeric-contract-decision) replaces that numeric requirement with exact strings, not a codec repair. Its updated suite is `TestPreserveExactStringsThroughFinalApplicationAPI`; the workflow retains 25 named required suites. No successful execution of the updated suite or current CI is asserted here.

This continuation is based on `f63f85a561fb9307d4eecd5f9125305aae6090995da9863924f2b48d1d78c8c2` plus three new integration test files, the append-only required-test list extension in [the workflow](../.github/workflows/operator.yml), and this guide's corrections. After publication, the actual head of [PR #21](https://github.com/mirzawho/paas-engine/pull/21) identifies the published continuation revision. Production source, existing tests, and dependencies are unchanged. The earlier stale-CI documentation correction was independently accepted; that does not establish acceptance of this new delta or approval of a numeric-contract change. The successful CI run recorded below covers only the older synthetic PR merge revision, not this continuation.

| New final-API coverage | Observed result and limit |
|---|---|
| [Network lifecycle](../modules/operator/internal/operator/network_lifecycle_integration_test.go) | Four subtests pass through the real isolated API and production TLS admission/reconciliation: allocation/metadata/no-op preservation, accepted/rejected network removals, recreation, and independent absent/null/empty-domain lifecycles. No running Pods, HTTP, GC, or workload timing is established. |
| [Latest-execution Status](../modules/operator/internal/controller/status_api_integration_test.go) | Eight subtests pass using real API-assigned identities, controlled workload Status observations, production reconciliation, and actual Status RBAC denial/restoration. These are simulated observations, not real process execution or proof of the ten-second availability interval. |
| [Strict lossless-number contract](../modules/operator/internal/admission/precision_integration_test.go) | Behavioral RED through the delivered Application CRD and production TLS admission, on both Create/Get and valid Update/Get, including nested array/object values. `9223372036854775809` becomes `9223372036854776000`; `1.0000000000000000000000000000000001` becomes `1`. Numeric `9007199254740993` and the string controls are preserved. |

The final-API diagnostic trace observes exact outbound numeric literals but rounding already present in CREATE/UPDATE admission `request.Object.Raw`, before the production Handler. Direct read-only Etcd gateway reads of only the synthetic Application's exact storage key confirm rounded stored JSON. Raw Get, actual typed-client Get, production env conversion/selection, and generated ConfigMap/Secret values show no additional numeric loss; dedicated Pod-template references and controller ownership were checked, not workload execution. This bounds the first observed change before the Handler, not the exact internal normalization operation or a universal Kubernetes limitation. See the [issue #5 decision brief](https://github.com/mirzawho/paas-engine/issues/5#issuecomment-7767007906).

At that continuation revision, the original lossless-number criterion was unmet. The strict test was retained without weakening, substitution, or skips, and all three new suites were included among the 25 named suites required by the existing generic discovery guard. The full integration gate failed on the precision assertions; consequently the coordinated package gate could not pass without a contract-compliant fix or an independently validated explicit owner contract decision. The owner has now made the decision documented above; current-version validation remains required. No numeric API change, new Operator image/package build, fresh installation, or phase completion is claimed. The live evidence and failed continuation CI below are separate results, not satisfaction of the old numeric criterion.

### Historical independently verified retained-installation evidence (2026-12-16)

The [#2 readiness assessment](https://github.com/mirzawho/paas-engine/issues/2#issuecomment-7767857830) covers prerequisite/environment readiness at `2026-12-16T10:28Z`–`2026-12-16T10:34Z`, not the live execution results below.

The [independent live-evaluation record](https://github.com/mirzawho/paas-engine/issues/18#issuecomment-7769029528) records initial LIVE-EVAL checks at `2026-12-16T10:35:32Z`–`2026-12-16T10:40:03Z` and final follow-up at `2026-12-16T10:59:50Z`–`2026-12-16T11:02:08Z`, tied to source `f5e1fe3454560ede62606fa73a48e1ba237c022c7d46dcfd9d975a43b43ce877`. Its 52 runtime/build-source paths remain unchanged in the integration preparation. This is newly verified execution of the retained installed package, not recovery of the older raw reports or installation of the downloaded CI artifact.

Retained package identity: image config `sha256:b229027b2bcb8a9882c3005e1621f0b8b0188b1ac8bf02c8a71e7151dbc8b231`; executable SHA256 `88d7c5f1dfe1d7092488c50ceffd0ce69577e10da95eb851deedefd0ef56d876`; Operator archive SHA256 `87d6e65952bfb288fc137afd53a9753dbd19428e80e2842d0fa2170becf5fa0a`; manifest SHA256 `7b60f934caf5575cc712155f3621754bcaf201412b8f7f9361338a7c7af96417`. These are the retained local package identities, not the CI archive/manifest identities below. The later follow-up re-imported this same archive; it did not build a new image.

| Initial current independent observation | Result and boundary |
|---|---|
| Exact HTTP samples | Nginx returned HTTP `200` with `Welcome to nginx!` through its own routing chain, image digest `sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d`. Cathub returned HTTP `503` with no matching arm64 image; towaleti returned HTTP `503` with registry HTTP `401`. Original fixtures were preserved; neither blocked sample passed HTTP/page acceptance. |
| Latest readiness | Independently measured `10.258` seconds of continuous readiness and checked Deployment availability/latest-Spec Application Ready. Healthy old A did not make Spec B ready; B stayed unready until a fresh current ownership chain became ready. Ready is not an HTTP-health guarantee. |
| Process recovery | Exit `0`, exit `1`, and OOM/`137` were observed with replicas `1` and Kubernetes `Always` recovery. The sampled Application reason was `Progressing`; specific exit/OOM Application diagnosis reasons are not claimed as directly observed. |
| Preparation failure | A temporary namespace-Role restriction produced actual `CreateContainerConfigError` and Application `PermissionDenied`; restoring permission recovered without changing Spec. |
| Ownership, recreation, and cleanup | Five owned-resource recreation checks, real garbage collection, two-namespace and fresh-UID isolation preserved foreign resources. Three Go suites/two subtests passed in `81.783` seconds, with additional manual scenarios and cleanup of twelve newly created fixtures; retained fixtures were preserved. |

FINAL-LIVE-EVAL independently passed all six targeted follow-up scenarios at `2026-12-16T10:59:50Z`–`2026-12-16T11:02:08Z`, using the same source and unchanged task-only helper SHA256 `ac18b07feedf789837228c569c48944f176171ef7588ad5d65eef42dc08acd4d`. The sanitized six-result record has SHA256 `a9a310de08c498a93311bb22f0337dce09f312cc9df5e42023cd4477e788208b`; it is execution evidence, not a product dependency or an instruction to replay live mutations.

| Final independent follow-up | Result and boundary |
|---|---|
| Designated identities and permissions | Twelve bootstrap permission queries passed after matching the retained Job, its owned Pod, designated ServiceAccount, image and bootstrap arguments. The runtime Operator's 27 checked permission expectations also passed. Permission queries did not read Secret contents or execute a new bootstrap installation; administrator access was not substituted for the designated identities. |
| Non-base environment lifecycle | Explicit `overwrite: false` followed ConfigMap `public-a` → Secret `secret-b` → ConfigMap `public-c` → absent, with Application generations `1`–`4`, fresh processes and current owned key references. The old process and source were observed during `15`, `16`, and `15` samples respectively before natural retirement; no forced source/Pod deletion replaced that check. The independent control's Spec/generation, process, template and owned resource identities stayed unchanged. Synthetic sentinels were absent from checked metadata, Events and bounded logs; this is bounded evidence, not a universal no-disclosure guarantee. |
| Retained archive/import and existing-installation repeat | Actual node import of the same archive exited `0` in `0.31` seconds. Node containerd/config and ELF identity matched the retained package above. Only `apps/v1 Deployment paas-system/operator` from that same retained manifest was applied, after server dry-run returned the identical stored Spec/UID. Actual apply was idempotent: no template/settings change or rollout. No CRD, RBAC, admission configuration or bootstrap Job was installed anew. |
| Basic usage under the installed Operator's own SA | Actual kubectl Application create at CPU `100m`, valid edit to `200m`, latest Ready and kubectl Status inspection passed while the Operator reconciled under its own ServiceAccount. Invalid `99m` was rejected while prior Spec/generation, execution template and Pod UID remained intact. The Application input requests are not claimed to have been issued by the runtime SA itself. |
| Serialized single-Manager restart | The old Manager Pod and its containerd task were both gone before scale-up to one replacement. A fresh owned fixture Service UID converged without an Application Spec/generation, execution-template or workload-Pod change. This was one evaluated serialized restart, not overlapping Managers. |
| Image-availability recovery | The exact new alias became available through a node-verified fixture image; retry recovered in `24.10` seconds with the same Spec/generation and Application/Deployment/ReplicaSet/Pod UIDs, unchanged pull policy, replicas `1`, and `Always`. No Pod deletion, registry-server repair or node-policy change is claimed. |
| Actual Operator nonroot identity | Runtime `ContainerStatus.user.linux` reported initial UID/GID `65532:65532`. This was not merely image/config inspection; no Operator exec or `/proc` fallback was used. |

The six scenarios group archive/import and basic usage together. Final cleanup verified UID-guarded garbage collection of five newly created fixtures. The retained primary three Applications/Deployments/Pods kept their original UIDs, Specs and Application generation `1`; secondary/example fixture scopes were empty. Roles, RoleBindings and ServiceAccount UIDs were unchanged, and the Operator retained its original Spec/image with one available replica. A new Operator Pod UID was expected from the single serialized restart. An earlier helper convergence race exited `1`; it was a harness failure, not product RED, and the corrected full-convergence wait and independent rerun passed. The old-process sample counts are observations, not a required minimum dwell interval; the corrected wait must not declare success before full convergence.

The final assessment technically accepted the behavior for #6, #9 and #14 and the bounded execution for #17. Independent documentation review technically accepted #17 AC-1–AC-5; actual documentation delivery/merge remains pending, and no whole-phase acceptance follows. The current non-base #9 checks do not approve the separate `baseEnv` attachment design. **Decision addendum (2026-12-16):** the [numeric contract decision](#numeric-contract-decision) is now explicitly owner-approved; webhook, `baseEnv` and configuration choices remain separate and unapproved by it. Earlier live evidence does not establish the updated string-contract checks. No fresh complete package gate or fresh CRD/RBAC/admission/bootstrap installation is claimed, and the older raw live reports remain unrecovered.

### Historical target numeric comparison

Independent NUMERIC-TARGET-CONFIRM at `2026-12-16T11:10:38Z`–`2026-12-16T11:10:42Z` exercised the **final Application API** on actual `v1.37.1+k3s1`, not an assumed match to isolated `1.37.0`. Exact outbound JSON bytes were submitted using kubectl `create --raw`/Get and valid `replace --raw`/Get for one fresh Application at generations `1`→`2`. Python integer/Decimal comparisons avoided float conversion.

| Exact numeric input | Actual server write response and subsequent Get, both operations |
|---|---|
| `9007199254740993` | `9007199254740993` |
| `9223372036854775809` | `9223372036854776000` |
| `1.0000000000000000000000000000000001` | `1` |

Nested numeric values showed the same loss; string controls remained exact. The first observed changed boundary in **this live probe** is the raw server write response: it did not instrument admission or storage. The separate isolated `1.37.0` trace above observed loss before the production Handler and rounded Etcd bytes. Neither result proves universal impossibility or itself approves a replacement numeric contract. The live probe preserved the source and retained resource identities/Specs and completed UID-guarded fixture garbage collection. Sanitized result SHA256: `d57abce03e8c6d6510bb61549e70303ceca35d11b313bd721b2d74bdcfe6b6bb`; [current target confirmation](https://github.com/mirzawho/paas-engine/issues/5#issuecomment-7768619153). **Decision addendum (2026-12-16):** the [issue #5 decision brief](https://github.com/mirzawho/paas-engine/issues/5#issuecomment-7767007906) is historical decision input, now resolved for numeric representation by the [owner's string contract and standard-CRD guardrails](#numeric-contract-decision). These probe results remain unchanged; they are not new string-contract acceptance evidence.

### Independent string-contract verification (2026-12-16)

STRING-CONTRACT-LIVE-1 independently accepted the exercised string/selector/process scope at `2026-12-16T12:41:09Z`–`2026-12-16T12:41:34Z` on the selected local `v1.37.1+k3s1` arm64 target. It used the unchanged retained Operator image config `sha256:b229027b2bcb8a9882c3005e1621f0b8b0188b1ac8bf02c8a71e7151dbc8b231` and synthetic runtime fixture config `sha256:e999e9eb233bbac3fa53dedab5dc15271452d4515898dafe423e48bcde50fe4f`, not a new package or installation.

| Exercised scope | Independent observation and boundary |
|---|---|
| One fresh Application, raw Create and valid PUT | Generation `1`→`2`, ten synthetic keys in each execution, and a fresh current owned Pod after Update. Decoded top-level strings and nested semantic string contents reached generated sources and actual process bytes exactly; nested JSON was compact. |
| Exact values and selectors | Large text `9223372036854775809`→`9223372036854775811`, precise decimal text, exponent-like text, trailing zeros, Unicode/quotes/backslash/newline and nested forms passed. Ordinary `3.125`, false and null controls passed. Boolean true, numeric one and exact string `"true"` selected Secret; all seven tested numeric-looking string flags selected ConfigMap. This does not promise classification of an original near-one numeric token before Kubernetes normalization. |
| Evidence and cleanup | All 188 recorded product assertions passed, covering raw types/values, generated data, actual process values/bytes, destinations, literal exclusion and compact JSON. UID-guarded fixture deletion/GC restored the baseline; retained sample and Operator Specs/identities were preserved. |

Sanitized result SHA256: `8a580a4845a30f51740ab2ad980350ad012495f7cb7ee55d5ffb1c380b38d505`. This is current scoped live evidence for the [new string contract](#numeric-contract-decision), not a codec fix, a fresh installation, new CI success, whole-phase/PR acceptance, or approval of webhook, `baseEnv` or configuration choices. The historical numeric failures above remain unchanged.

### Independently delivered prerequisites

The [#2 readiness assessment](https://github.com/mirzawho/paas-engine/issues/2#issuecomment-7767857830), [#3 foundation (PR #23)](https://github.com/mirzawho/paas-engine/pull/23), [#7 pure env helper (PR #22)](https://github.com/mirzawho/paas-engine/pull/22), and [#4 validation research (PR #24)](https://github.com/mirzawho/paas-engine/pull/24) were assessed/delivered independently. Research merged normally into `main` as `17bae58556ca157d7dd269b0a171e8759586b388ac91fb3d86f02bcb719743e3` at `2026-12-16T11:16:11Z`, with three delivery CI checks green and independent final review. Its three suites/51 research subcases passed; observation-oriented research success does not make the strict product numeric regression pass. This full branch normally integrates that delivered main: the research test/schema were already byte-identical, so only its research README/workflow were newly added. All 52 original runtime paths, existing tests/fixtures, strict precision expectations and the 25-suite product guard remain unchanged. These deliveries do not approve material decisions, establish a fresh full package gate or complete Phase 1.

**Decision addendum (2026-12-16):** the unchanged-expectations statement above describes that integration, not the later [owner-authorized string-contract update](#numeric-contract-decision). Issues #4 and #7 remain closed historical deliveries; this decision does not automatically reopen them or retroactively change their evidence. The research suites/schema remain unchanged; the final-API suite and its one required-name entry are updated for the new contract without reducing the 25-suite guard.

### Historical failed continuation CI

[Run 49774565171](https://github.com/mirzawho/paas-engine/actions/runs/49774565171), job `validate-and-package`, **failed** for published head `f5e1fe3454560ede62606fa73a48e1ba237c022c7d46dcfd9d975a43b43ce877`, testing synthetic PR merge `2d6a11a3eb3fa4973ce3576a5bc75c54a1453944ab9e6da1af1c9e0ee2677761`. The compile/test/package step failed on eight strict numeric leaf subtests and twelve exact-number mismatches; coordinated artifact upload was skipped. This is actual continuation CI failure, not an expected pass. The older successful run below is historical and does not cover this head or a later preparation revision. Independent helper/foundation CI success does not establish full Operator or Phase acceptance.

**Decision addendum (2026-12-16):** that run remains failed under its then-required contract. The [new owner decision](#numeric-contract-decision) is not a fix to its codec or result. Current-version independent validation and CI must actually run successfully before any new success claim; none is recorded here.

### Historical package and CI evidence

The installed production-input fingerprint is `4b0fb98bf061236489a41bd6b853900b42167ca4884791b18bab4956b6290492`, tagged `paas-engine/operator:phase1-4b0fb98bf061`. It hashes 53 sorted repository-relative production paths, each followed by NUL, file bytes, and NUL: module files excluding tests, testdata, acceptance harness, and experimental schema, plus the workflow. Documentation and mutable live-test code are outside that build-input identity. This local installation predates the PR; its exact build inputs remain identified by the production fingerprint above. The installation, live results, and API dry-run results below are historical reports; the original independent raw reports have not been recovered. They remain distinct from the current independent live assessments above. The historical 53-input fingerprint is not a newly calculated identity for later documentation/workflow additions; the retained executable identity is unchanged and no fresh installation is claimed.

The historical PR source head for successful GitHub [run 49734990760](https://github.com/mirzawho/paas-engine/actions/runs/49734990760) was `f63f85a561fb9307d4eecd5f9125305aae6090995da9863924f2b48d1d78c8c2`, not a later continuation revision. The run completed successfully (`2026-12-16T06:27:23Z`–`2026-12-16T06:31:30Z`); `validate-and-package` and all its steps succeeded. The run API reports that source head as `head_sha`, but the workflow uses `github.sha` for image, source metadata, and artifact naming: the tested synthetic `refs/pull/21/merge` revision is `2d306ad0daf2d229c450da8863803e222cedf85e636a6d878abc0fdfa8f53c0c`, with base `053cc06137ea68095ac7c8d03e3d040a40166dc032da02e97d74368ac6b10680`. Later revisions require their own applicable CI evidence.

The uploaded CI artifact is `operator-2d306ad0daf2d229c450da8863803e222cedf85e636a6d878abc0fdfa8f53c0c-linux-arm64`. After an initial storage-TLS failure, a bounded retry downloaded it successfully. Read-only inspection found matching source metadata and OCI revision, image reference `paas-engine/operator:2d306ad0daf2d229c450da8863803e222cedf85e636a6d878abc0fdfa8f53c0c`, Linux/arm64, and user `65532:65532`; the final layer contains only `operator`. No image load, execution, or installation was performed.

The CI manifest has 12 resources and one runtime namespace; it matches the current source renderer byte-for-byte using the artifact image, namespace `phase1-acceptance`, and ingress class `traefik`. Both bootstrap Job and runtime Deployment use the exact artifact image with `imagePullPolicy: Never` and their respective `operator-bootstrap`/`operator` ServiceAccounts. The CI and retained local `/operator` binaries both have SHA256 `88d7c5f1dfe1d7092488c50ceffd0ce69577e10da95eb851deedefd0ef56d876`. This establishes the same executable, not identical packages/settings or a new installation.

| Downloaded CI package identity | Observed value |
|---|---|
| Image config | `sha256:dfb8b75650ff5457189f330e84684b7feb06dc52862a8af8ce3de27639072449` |
| Archive SHA256 | `e7ea9a58c7a45c27dbfca0324f9e600580aefb4cd00a2cb4a05c5b74e414e23f` |
| Manifest SHA256 | `5aaec6d114b18703efdaabb257214b0a41174322aa91389e9910694a1249960e` |
| Metadata SHA256 | `bdc21c7f73c43e5b50a26a630e4e84e4a9ff0ba985cbbdd58b673bbd4bde7f2b` |

In the following evidence table, image/archive/manifest identities refer to the earlier installed package, not the downloaded CI artifact:

| Evidence | Observed result |
|---|---|
| `make package` | Compile, native tests, pinned envtest, image build/archive and matching manifest succeeded. Generated files reproduced unchanged. |
| Image config | `sha256:b229027b2bcb8a9882c3005e1621f0b8b0188b1ac8bf02c8a71e7151dbc8b231`; Linux/arm64; UID/GID 65532; source OCI label matches fingerprint. |
| Archive SHA256 | `87d6e65952bfb288fc137afd53a9753dbd19428e80e2842d0fa2170becf5fa0a`; filesystem contains only `/operator`. |
| Manifest SHA256 | `7b60f934caf5575cc712155f3621754bcaf201412b8f7f9361338a7c7af96417`; 16 resources, exact image, separate bootstrap/runtime scope. |
| Actual installation | Local k3s `v1.37.1+k3s1`, Linux/arm64; imported into node containerd `k8s.io`, bootstrap Complete, CRD Established, Operator ready under its own ServiceAccount. |
| Independent permission check | Required namespace resource/Status operations allowed; default-namespace access, system Secrets, namespace creation and webhook mutation denied for runtime SA. |
| Actual basic usage | No-network runtime Application became Ready after Deployment availability; CPU `100m`→`200m` rolled out. CPU `99m` update rejected without changing valid Spec/generation/template. |
| Nginx | Exact fixture stored; latest-Spec Ready; `http://nginx.local/` HTTP 200, 896-byte HTML with `Welcome to nginx!`; own Ingress/Service/current Pod verified. Image digest `sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d`. |
| HTTP test origin | Temporary real Traefik Service forwarding with exact domain URL and Host preserved; no application Pod forwarding or hosts edits. This does not claim an ordinary desktop port-80 listener. |
| Live integration batch | Nginx plus networking transitions and process environment/two-consumer overwrite passed in 70.06 seconds. |
| Failure recovery | Actual exit 0, exit 1 and OOMKilled/137, restart counts, replicas 1/Always; base MODE change recovered without changing Application generation. Only the zero-exit `ProcessExited` Application reason was directly observed; error/OOM sampled reasons were `Progressing`. |
| Partial permission failure | Only secondary-namespace Ingress create temporarily withheld; Ready False/PermissionDenied and prepared resources preserved. Exact original Role restored; same Spec recovered. |
| Unready latest rollout | New valid image tag unavailable while old healthy Pod remained; latest Ready stayed False. Adding the fixture under that local runtime tag recovered the new execution at unchanged Spec/generation. |
| Ownership and GC | Detached Service was left unchanged with OwnershipConflict. Deleting its App collected owned descendants while preserving detached Service, foreign synthetic ConfigMap and namespace. Two-namespace and fresh-UID isolation passed. |
| Operator restart/resource recreation | During a controlled Operator pause an owned Deployment was removed. Original Operator configuration/replicas restored; same App Spec recreated the execution. Independent deletion of owned ConfigMap, Secret, Service and Ingress produced fresh UIDs and convergence. |
| Secret base and env transitions | Actual two-consumer Secret-base isolation, env removal and ConfigMap↔Secret transitions passed through fresh processes. Old owned sources were absent after valid rollout. |
| Domain/image/port changes | Actual hostname change, then nginx image/port 80 change passed HTTP with stable Deployment UID. Independent corrected-case recheck passed in 26.35 seconds with the equivalent isolated v2 fixture; HTTP converged after two requests. HTTP convergence is separate from API Ready. |
| Value disclosure checks | Unique synthetic sentinels absent from actual Status, templates/annotations, relevant Events and bounded current Operator logs. Values intentionally stored in Application Spec were excluded from that check. This is bounded evidence, not a no-disclosure guarantee. |
| Registry service recovery | Isolated node-local registry returned HTTP 503; kubelet pull failed and App stayed non-Ready. Restoring only service availability recovered the same App UID/Spec/generation. Served config `sha256:49de942fd4b808c8a602635b250027c2cb4d079b046168eb1cc9ea2d71561ca7` was absent beforehand; the single layer was already cached, so fresh layer transfer is not claimed. After cleanup a fresh preloaded v2 workload became Ready. Fixture process/files/references were removed; no kubelet policies or records changed. |
| Guide validation | All five YAML resource documents accepted by actual API/admission server dry-run; none persisted. Documented shell blocks parsed with `bash -n`; product links resolved. This does not claim that every illustrative command was independently executed. |
| Actual preparation error | With only ConfigMap-create withheld, deleted source and Pod produced actual `CreateContainerConfigError`; App remained False/PermissionDenied and replicas 1/Always. Exact Role restoration recovered source/process/latest Ready without Spec change. |
| CI | PR `validate-and-package` succeeded in the run above. Workflow and local required-test success/failure paths have separate historical checks. Main/dispatch runs and a controlled remote missing-suite failure were not run. The actual Required Status Checks query reports `main` unprotected; no settings were changed. No approval or merge is claimed. |

No build, local acceptance result, PR CI success, or this guide establishes whole-phase completion. Cathub/towaleti HTTP and the unrun CI paths remain outstanding; downloaded CI package inspection does not replace installation or live acceptance evidence. **Decision addendum (2026-12-16):** the [exact-string/native-number contract](#numeric-contract-decision) now has explicit owner approval; the historical numeric failures above remain failures. Webhook, `baseEnv` and configuration approval are not supplied by that decision. Independent document/disclosure review remains required for this exact guide revision; this correction does not authorize publication or establish whole-phase completion.

## Validation design and research record

**Historical research assessment:** this section preserves the original experimental findings and then-unrecovered approval provenance. Its proposal/unapproved wording is not the current decision state: the separately dated delegated choices and cleanup/watch finalization above are now recorded, and the f50 candidate has its own exact-package/live evidence. The research's failed numeric hypothesis and experimental gaps remain unchanged; neither later decisions nor successful product checks rewrite them.

Experimental Create/Get/Update requests against isolated API Server `1.37.0` exercised native Quantity CEL comparisons, including CPU `100m`/`0.1`, memory `64Mi`, and rejected invalid boundaries. Rejected updates preserved the experimental resource's prior stored Spec and generation. These API-only checks do not prove preservation of a running Application's execution.

The following matrix summarizes the [API experiments](../modules/operator/internal/validationexperiment/api_test.go) and [experimental schema](../modules/operator/config/experimental/application.yaml), not a final CRD. The evidence comprises 48 input cases, an 18-item heterogeneous round trip with a reversed-order update, and three rejected CRD variants. Passing research tests establish that their assertions succeeded; numeric round-trip differences are logged observations that were reviewed separately. Neither result establishes full product validation. **Decision addendum (2026-12-16):** the matrix retains the original investigated contract and failed numeric hypothesis as history. The [owner's new exact-string contract](#numeric-contract-decision) supersedes that number requirement without changing these experiments or their outcomes.

| Rule | Tested inputs | Investigated contract | Observed API Server `1.37.0` | Conclusion / limits |
|---|---|---|---|---|
| Image | `nginx:latest`; missing, null, empty, numeric `42`, and `bad image` | Require a nonempty string with valid Docker image reference syntax. | Valid baseline accepted; missing/null/empty/non-string rejected; `bad image` accepted. | Requiredness/type checks work for these cases; image syntax enforcement is incomplete. Full reference grammar was not exercised. |
| Required Quantities and floors | CPU `100m`, `0.1`, `1e-1`, `100000000n`; memory `64Mi`, `67108864`; CPU `99m`, zero, negative, malformed/empty; memory `63Mi`, zero, negative, `64MB`, empty; missing/null CPU, memory, or resources | Require nonempty, non-null Kubernetes Quantity strings with numeric floors `100m` / `64Mi`. | Equivalent/boundary forms accepted; tested below-floor, zero, negative, malformed, missing, and null forms rejected. | Native Quantity CEL supports the tested numeric comparisons; this is not a custom unit regex or an exhaustive grammar proof. Requests/limits are Controller work, not established here. |
| Optional port | Absent; integers `1`, `65535`, `0`, `-1`, `65536`; fraction `1.5`; string `"80"`; null | Absent is allowed; supplied values must be integers `1..65535`. | Absent and bounds accepted; out-of-range, fraction, and string rejected; null accepted. | Bounds/type cases work, but null input is an enforcement gap. |
| Optional domain | Absent, empty, null; `app.example.test` with port `80` and without port; protocol and path variants | Empty/absent/null disables domain; nonempty hostname requires port and excludes protocol/path. | Disabled forms and hostname with port accepted; hostname without port, protocol, and path rejected. | Tested dependency cases work. The experimental hostname pattern has limited grammar coverage; full hostname rules and length boundaries were not established. |
| Env list and order | Absent list; object instead of list; 18 ordered items with duplicate names, followed by reversed-order valid update | Optional ordered list; preserve duplicates and order. | Absent accepted; non-list rejected; tested length, duplicate order, and reversed update order retained. | List shape/order work for these fixtures. No Controller selection or process delivery is demonstrated. |
| Value presence and JSON | Missing value, null, empty/nonempty strings, false, integers, high-precision decimal, array, object | Missing remains distinct from null and empty; preserve all JSON values without precision loss. | Presence and tested JSON shapes retained; int64-range large integer retained; beyond-int64 integer and high-precision decimal changed as detailed below. | Arbitrary-precision preservation fails for this representation. Passing pure conversion tests cannot repair stored data. |
| Conditional env name | Item without value/name; item with value but no name; name `A=B` with value | Ignore missing-value items; require a nonempty name valid for env and resource keys when value exists. | Missing-value item accepted as intended; missing and invalid names with value also accepted. Proposed CEL access to opaque `value` was rejected at CRD compilation. | This experimental schema lacks conditional-name enforcement; the selected webhook must implement it. Alternate conditional-name schemas were not exhausted, and full name grammar was not validated. |
| Secret kinds | Boolean true/false, numeric `1`/`0`, string `"true"`/`"1"`, null, absent, object, array | Permit only boolean/number/string/null; exact destination selection occurs later. | Tested allowed forms and their presence retained; object/array also accepted. CEL access to opaque `secret` failed; the tested multi-type `anyOf` schema was rejected as nonstructural. | Kind enforcement is incomplete for this schema. API round trips do not prove Secret/ConfigMap selection or creation. |
| Overwrite and optional defaults | Overwrite absent/true, string `"true"`, null; omitted port/domain and secret | Overwrite is boolean default false; no defaults for port, domain, env list, or secret. | Absent overwrite became false; true retained; string rejected; null accepted. No port/domain defaults observed; absent secret remained absent. | Null overwrite is a gap. Absence of an env-list default is supported by schema review, not a separate stored-absence assertion. External-base semantics are not tested here. |
| Invalid Create / Update preservation | Each input rejected by the experimental schema; valid baseline Spec/generation compared after rejected updates | Invalid Create persists nothing; invalid Update preserves prior valid Spec, generation, and execution. | Rejected Create followed by Get returned absent; rejected Update preserved stored Spec and generation. | Demonstrated only for actually rejected inputs. Known accepted-invalid gaps remain; prior execution preservation is unverified without a Controller and workloads. |

The preserved-unknown JSON representation did not preserve all arbitrary-precision numbers. The integer `9007199254740993`, which fits in signed int64, survived the tested round trip; the beyond-int64 integer `9223372036854775809` and the decimal `1.0000000000000000000000000000000001` changed. This is a storage/API representation limitation observed through raw JSON requests, not proof that every number beyond float64's exact-integer range changes. The pure env helper avoids float64 conversion, but cannot restore information already changed by API storage.

A historical report of a bounded raw numeric experiment on the designated k3s API Server `v1.37.1+k3s1` records the same preservation/loss distinction through Create/Get and Update/Get, with generations 1 and 2 respectively. The reported raw requests and response bytes showed:

| Raw input | Raw Get after both operations |
|---|---|
| `9007199254740993` | `9007199254740993` |
| `9223372036854775809` | `9223372036854776000` |
| `1.0000000000000000000000000000000001` | `1` |

That experiment used an isolated research kind, not the final Application API. It does not establish full validation, Controller behavior, or HTTP acceptance on k3s. A successful research test records these limitations; it does not mean the arbitrary-precision contract is satisfied.

CEL rules referring to the opaque polymorphic fields were rejected by the experimental schema. These findings apply to that tested representation and version; they are not proof that every possible schema is impossible.

Before the owner decision, Kubernetes-native JSON number precision was an implementation limitation, not an approved replacement for the original lossless-number criterion; strings did not satisfy that old numeric-input criterion. **Decision addendum (2026-12-16):** exact values now use [JSON strings, including inside arrays/objects](#numeric-contract-decision), with standard Kubernetes/existing CRD architecture and unchanged ordinary-number conversion. The signed-int64 fixture above survives the observed path, but that is not a general arbitrary-precision guarantee. The original numeric hypothesis remains disproved; the pure env helper retains the JSON it receives and cannot reverse API normalization. No lexical JSON formatting guarantee or codec repair is implied.

A Validating Admission Webhook is the implemented pre-storage input-validation method; explicit owner-approval provenance has not been recovered. It requires an admission Service and TLS endpoint with a fail-closed ValidatingWebhookConfiguration. A separate bootstrap Job and ServiceAccount prepare self-signed admission PKI and its trust configuration inside the cluster; private keys and generated credentials must not enter source or the installation package. TLS provisioning, certificate lifecycle, bootstrap permissions, and webhook availability are installation obligations. An unavailable webhook prevents Application admission. Reconcile-time validation does not replace admission rejection. Admission validation and bootstrap are implemented and covered by native and isolated API tests. Historical reports describe exercising actual installation, the Operator ServiceAccount, and API admission TLS, with valid creates and invalid updates passing through the endpoint.

An optional `spec.baseEnv` attaches one same-namespace ConfigMap or Secret by explicit `kind` and `name`; kind is `ConfigMap` or `Secret`, and name must be a DNS subdomain. This is the implemented attachment method; explicit owner-approval provenance has not been recovered. There is no cross-namespace lookup or automatic discovery. The Pod consumes this base through `envFrom`, retaining its source unchanged. Dedicated per-key references supply selected Application values only when the selected item's overwrite is true or the base has no same-name key. Native and isolated Manager tests cover attachment, selection, rollout wiring, base events, base preservation, and both base kinds; historical reports describe corresponding live process tests.

The selected runtime design uses one container named `application`, one normal replica, `Always`, and `minReadySeconds: 10`. Resource names and selectors derive from the Application UID, respect Kubernetes length constraints, and stay stable across valid Spec changes. Service is TCP ClusterIP with the same Service and target port. Standard Ingress uses `/` with `Prefix` and the configured class. Status uses `status.observedGeneration` and a `Ready` entry in `status.conditions`.

The required Manager settings are `--namespaces` with a comma-separated namespace list and `--ingress-class`. Runtime permissions use Roles in each configured namespace. The separate bootstrap Job handles namespace creation, admission TLS material, and webhook configuration; it runs before namespace-scoped runtime Roles are applied. Runtime does not require blanket cluster-admin. Manager, admission, reconciliation, and Status are implemented. Historical reports record passing checks for the earlier coordinated package and actual scoped ServiceAccount execution, separately from the fresh CI artifact checks above.
