# Pre-storage validation experiments

**Research only; not the final Application CRD or an installation guide.** This report addresses [issue #4](https://github.com/mirzawho/paas-engine/issues/4). The experimental schema deliberately accepts some contract-invalid inputs. Never apply it to a product or existing cluster. The tests create isolated API servers/Etcd; they do not execute Pods, a controller, an admission webhook, or application HTTP. This README does not replace the root `docs/operator.md` product guide.

**Owner decision addendum (2026-12-16):** the [current numeric contract](../../../../docs/operator.md#numeric-contract-decision) requires JSON strings for exact values, including nested string contents, using the standard Kubernetes/existing CRD architecture. Ordinary JSON numbers remain accepted with unchanged conversion and native limitations; no arbitrary-precision number guarantee or lexical JSON formatting guarantee is made. This supersedes the old numeric requirement, not its failed evidence. The three research suites, 48 input cases, 18 ordered values and three schema variants are unchanged. Webhook, `baseEnv` and configuration approval remain separate; no new CI or phase success is claimed.

**Later delegated design addendum (2026-12-16):** the owner subsequently delegated finalization of the existing bounded Phase 1 choices. The [product guide's dated decision record](../../../../docs/operator.md#phase1-design-decisions) finalizes the implemented validating webhook, internal PKI/manual maintenance, explicit same-namespace `baseEnv` kind/name, flags/bootstrap-runtime separation and Status shape. This is new authority, not recovered historical approval or a conclusion proved by the research suites. Earlier proposal/unapproved statements below retain their historical scope and are superseded only for those choices. The experimental schema/test files and all failed numeric hypotheses remain unchanged; no new execution, API acceptance, installation or whole-phase success follows.

## Evidence, source, and version boundary

- [Raw API experiments](../../internal/validationexperiment/api_test.go): copied unchanged from `f63f85a561fb9307d4eecd5f9125305aae6090995da9863924f2b48d1d78c8c2`; SHA256 `7911ed094d63db51c3855b30e85c726b8ef6ce46cd6b1ff0b5d8557a7e3599d7`.
- [Experimental schema](application.yaml): same source revision; SHA256 `ced6a99af90e77cfe07cc14792ddba00992871e91e7030a42e115a1aab4e2202`.
- Fresh local verification on 2026-12-16, 10:35:45–10:36:13 UTC, ran all three unchanged suites uncached against Kubernetes API Server `v1.37.0`: three suites/51 subcases passed, zero skips, exit 0, with no reported isolated-server shutdown errors. This reproduced seven accepted-invalid input gaps, the two numeric losses on both Create/Get and Update/Get, and all three rejected schema variants. [Earlier independent research acceptance](https://github.com/mirzawho/paas-engine/issues/4#issuecomment-7765333019) verified the prior experiments as feasibility evidence; it did not approve a webhook or waive numeric precision. The fresh results below are Generator self-checks, not independent acceptance of this delivery candidate.
- The separately verified destination was k3s `v1.37.1+k3s1`: the same Kubernetes minor, **not** the same patch/distribution/runtime. A historical bounded numeric probe on that server reported the three scalar numeric outcomes below through Create/Get and Update/Get. It did not exercise the complete rule matrix or the final Application API. Its independent original raw report has not been recovered. This is not current live execution evidence or proof of all-rule compatibility.
- Fixed research baseline: project Go `1.27.0` language requirement, Go toolchain `1.27.3`, Kubernetes client/API modules `v0.37.0`, controller-runtime/envtest and setup-envtest `v0.25.3`, and `sigs.k8s.io/yaml v1.6.0`. The runnable module, pinned tools, dependencies, and asset preparation are the separate issue #3 foundation prerequisite, not new tools delivered by this report.
- Original local checks used accepted foundation commit `aa4dd05dbf0c667727452b7aff1a22f989ded1c763f3c59d84056a141ec106be` (tree `12dad6e0448a602deb26501943c870bb910e278e6278d4cce4fed2b9ea33b225`), Go `1.27.3` on Darwin/arm64, existing tools via `LOCALBIN`, and existing API 1.37.0 assets via `KUBEBUILDER_ASSETS`. `GOTOOLCHAIN=local GOPROXY=off USE_EXISTING_CLUSTER=false` was explicit. `make LOCALBIN="<PREPARED_TOOL_DIRECTORY>" tools build test vet`, integration-tagged research vet, formatting, syntax checks, exact-suite discovery, and the empty-listing negative control passed without installing tools. Normal-main integration is recorded below; publication still requires independent review of the resulting version, and later delivery requires successful remote research CI. No remote research CI success is claimed here.
- Normal merge `3f37ab4231563e5cfaac7e23b2ec54665e98c5597da085c5e59fcd69c442b5fa` integrated the delivered foundation on `main` at `5689d20c913074c3b6453cf4b1b3c662b02d1bfcb8ca9759aca1d1bf0f99bc71` into the independently accepted local research commit `907b7946cda8f122596ec1e2ac1db6f1ce3f6ef4211d0785033e0b0ab510c38d`. All four research files were byte-identical immediately after integration. The only inherited content change from the original foundation was two `github.com/prometheus/procfs v0.21.1` checksum records in `go.sum`; no source or version changes were introduced.
- Affected checks were rerun on 2026-12-16, 10:57:45–10:58:26 UTC, offline with read-only module mode: module verification, native build/tests/vet, integration vet, formatting, positive/empty-negative suite discovery, and syntax/link checks passed. CGO-disabled Linux amd64/arm64 builds and research-test cross-compilation passed; those binaries were not executed on Linux. The uncached Darwin isolated-API run completed at 10:58:13 UTC with three suites/51 subcases, zero skips, and the same seven accepted-invalid gaps, numeric losses on both operations, and three rejected schema variants. This is new Generator revalidation, not independent acceptance of the integrated candidate or a new live-target result.

## What the three suites measure

| Exact suite | Method and evidence boundary |
|---|---|
| `TestQuantityValidationBeforeStorage` | 48 named synthetic input cases against the experimental CRD. Accepted cases require HTTP 201. Rejected cases require Create HTTP 422 followed by Get HTTP 404, then invalid Update HTTP 422 and a fresh Get retaining the valid baseline's raw Spec and generation. Known accepted-invalid cases are explicitly labeled gaps. |
| `TestRoundTripHeterogeneousEnvironmentValues` | An 18-item raw JSON list through Create/Get, then a valid raw Update/Get with reversed order and generation 2. Checks name/order, list length, `value`/`secret` presence, and selected defaults; reports changed numeric bytes as limitations rather than asserting those bytes are lossless. |
| `TestEvaluateCELAccessToPolymorphicFields` | Attempts three CRD variants: CEL conditional value/name access, CEL mixed Secret-kind access, and mixed-type `anyOf`. Rejection is an observed limitation of the tested representation. An unexpectedly admitted variant fails the experiment rather than being silently treated as sufficient. |

Passing these observation-oriented research suites means their experimental assertions succeeded. It does **not** mean every original input rule is enforced or numbers are lossless. Rejected-update checks establish API Spec/generation retention only; there is no previous running execution in envtest to establish execution preservation.

## Input-rule matrix: expected contract versus observed API 1.37.0

The case identifiers below account for all 48 cases in the first suite. “Reject” means reject before storage under the original contract; “gap” means the experimental API accepted a contract-invalid input. The alternative column is a proposal, not an approved product method.

| Rule and named cases / supplied inputs | Original expected result | Observed result on 1.37.0, reproduced in the fresh run above | Structural Schema / CEL assessment and proposed follow-up |
|---|---|---|---|
| Quantity controls: `quantity-boundaries` (`100m`, `64Mi`); `cpu-decimal-equivalent` (`0.1`); `cpu-exponent` (`1e-1`); `cpu-nano-unit` (`100000000n`); `memory-decimal-bytes` (`67108864`) | Accept equivalent/boundary Quantity strings | All five accepted | Tested native `isQuantity(self)` plus `quantity(self).compareTo(quantity(...))` supports numerical floors, not a restricted unit regex. This is not an exhaustive Quantity grammar proof. CPU/memory requests equal limits is controller behavior, not established here. |
| CPU rejection: `cpu-below` (`99m`), `cpu-zero`, `cpu-negative` (`-100m`), `cpu-malformed` (`not-a-quantity`), `cpu-empty`, `cpu-null`, `cpu-missing` | Reject all seven | All rejected; rejected creates absent and invalid updates retained valid Spec/generation | Required/type/minimum-length schema plus native Quantity CEL supports these tested cases. No custom MB/GB units or defaults were introduced. |
| Memory rejection: `memory-below` (`63Mi`), `memory-zero`, `memory-negative` (`-64Mi`), `memory-malformed-unit` (`64MB`), `memory-empty`, `memory-null`, `memory-missing` | Reject all seven | All rejected with the same absence/update-retention checks | Same tested sufficiency and grammar limits as CPU; `64MB` is not a newly supported custom unit. |
| Resources object: `resources-null`, `resources-missing` | Reject both | Both rejected with absence/update-retention checks | Required resources and required CPU/memory work for these inputs. Missing and null do not create resource defaults. |
| Image requiredness/type: `image-null`, `image-missing`, `image-empty`, `image-wrong-type` (`42`); valid `nginx:latest` control | Reject invalid forms; accept valid image syntax | Four invalid forms rejected; valid baseline accepted | String/required/minLength schema works for these cases. This does not validate complete Docker reference grammar. |
| Image grammar: `image-syntax-gap` (`bad image`) | Reject invalid reference syntax; do not query tag existence | Accepted: **gap** | Full grammar is not enforced by this schema. Propose a separately approved pre-storage syntax validator using an appropriate parser; registry availability is outside this rule. Exhaustive image grammar alternatives were not tested. |
| Port boundaries: `port-minimum` (`1`), `port-maximum` (`65535`); baseline omits port | Accept bounds and absence | Accepted; the heterogeneous Get also observed no port default | Integer bounds work for supplied typed values. No port is inferred from an image. |
| Port rejection: `port-zero`, `port-negative`, `port-too-high` (`65536`), `port-fractional` (`1.5`), `port-string` (`"80"`) | Reject all five | All rejected with absence/update-retention checks | Structural type/bounds suffice for these tested cases. |
| Explicit null port: `port-null-gap` | Reject a supplied non-integer null | Accepted: **gap** | Acceptance alone does not prove null was stored. The optional non-nullable schema may prune null before validation; this case does not independently Get/assert the stored key. A solution must distinguish supplied null from absence before that distinction is lost. |
| Disabled domain: `domain-empty`, `domain-null`; absent in baseline | Accept no-domain forms | Accepted | Nullable domain and optionality cover tested disabled forms. These accepted-only cases do not separately assert the exact stored domain representation. |
| Domain with port: `domain-with-port` (`app.example.test`, `80`) | Accept a hostname with valid port | Accepted | Tested pattern plus CEL dependency supports this case. Hostname length and full hostname grammar were not exhausted. |
| Domain rejection: `domain-without-port`; `domain-protocol` (`http://app.example.test`); `domain-path` (`app.example.test/path`) | Reject all three | All rejected with absence/update-retention checks | Tested pattern excludes these protocol/path forms; CEL requires port for a nonempty domain. No claim that this limited pattern proves full hostname validation. |
| Missing value: `env-missing-value` (`[{"secret":true}]`) | Accept; ignore an item without a `value` key for conversion/name selection | Accepted | API acceptance is compatible with the missing-value rule, but this suite does not run conversion/selection. Supplied Secret/overwrite types still require independent enforcement. |
| Conditional name: `env-name-missing-gap` (value, no name), `env-name-invalid-gap` (`A=B` with value) | Reject both; require a nonempty name valid as both env name and resource key | Both accepted: **gaps** | The tested opaque-value CEL variant cannot compile. Propose an approved pre-storage validator for the conditional joint name rule. Other schema encodings and complete name grammar were not exhausted. |
| Env list type: `env-not-list` (`{}`); absent in baseline | Reject an object, allow absent ordered list | Object rejected; absent list accepted | Array shape works for the tested object case. Explicit null list and broader malformed-list shapes were not independently exercised here. |
| Overwrite type: `overwrite-nonboolean` (`"true"`) | Reject a string | Rejected with absence/update-retention checks | Boolean schema suffices for this supplied string case. |
| Null overwrite: `overwrite-null-gap` | Reject supplied null; default false only for absence | Accepted: **gap** | Non-nullable/defaulted boolean may prune/default supplied null. The accepted-only probe does not independently assert its stored value; do not call this proof that null survived. Presence-sensitive rejection needs a verified pre-storage design. |
| Mixed Secret-kind rejection: `secret-object-gap` (`{}`), `secret-array-gap` (`[]`) | Reject objects/arrays; only boolean, number, string, or null are allowed | Both accepted: **gaps** | Preserved unknown data does not enforce the mixed-type restriction. Tested CEL access and the tested structural `anyOf` alternative were rejected as described below. Propose an approved validation method, not removal of allowed input kinds. |

The schema does not define defaults for port, domain, env list, or Secret. Port/domain absence was checked on the heterogeneous Get; absent Secret fields were checked per item. Absence of an env-list default is schema-review evidence, not a separate stored-absence assertion.

### Heterogeneous round trip: all 18 ordered entries

| Entries / supplied representation | Expected preservation | Observed Create/Get and Update/Get, reproduced in the fresh run; limits |
|---|---|---|
| `MISSING` without `value`; `NULL` with `null`; `EMPTY` with `""` | Three distinct presence/value states | Presence distinctions retained after both operations. An explicit null `value` is protected by the experimental nullable preserved-unknown field. |
| `STRING="text"` and `BOOL=false` | Same JSON string/boolean | Tested values retained. These API observations do not demonstrate conversion to process text. |
| `BIG=9007199254740993` | Same integer | Retained exactly on this path; it fits signed int64 despite exceeding float64's exact consecutive-integer range. |
| `BEYOND_INT64=9223372036854775809`; `DECIMAL=1.0000000000000000000000000000000001` | Original mathematical values without loss | Changed to `9223372036854776000` and `1`. The lossless hypothesis failed; research tests log these differences and do not waive the original criterion. |
| `ARRAY=[9007199254740993,null,""]`; `OBJECT={"n":9007199254740993}` | Same nested shape, values, and presence | Tested nested values retained. This research fixture does not test beyond-int64/high-precision numbers inside these two containers; do not generalize their preservation to arbitrary nested numbers. |
| Four ordered `DUP` items: values `1`, `2`, `3`, `4` with Secret `true`, `1`, `"true"`, `null`, respectively | Preserve duplicates, order, JSON kinds, and field presence | All retained; reversed-list Update retained the reversed ordering. No winner selection or Secret/ConfigMap creation is demonstrated. |
| `FALSE` value `5`, Secret `false`; `ZERO` value `6`, Secret `0`; `STRING_ONE` value `7`, Secret `"1"` | Preserve distinct Secret representations | Retained; numeric one versus string `"1"` distinction is preserved. Exact Secret classification is a separate pure-helper contract, not an API routing result here. |
| `OVERWRITE` value `8`, overwrite `true`; other entries omit overwrite | Preserve true; absent overwrite defaults false | True/default-false checked after Create/Get. Update checks list order and `value`/`secret` presence/bytes, not a separate overwrite-default assertion. |

The valid reversed-order Update reuses the actual Get resourceVersion, changes CPU to equivalent `0.1`, and advances generation to 2. Raw values use `json.RawMessage`; JSON compaction compares representations without client-side float64 conversion. This does not recover digits already changed by the API.

### Rejected schema variants

1. `conditional-value-name`: CEL attempting `has(self.value)` and a conditional name constraint on preserved-unknown data was rejected with undefined-field/undeclared-reference diagnostics.
2. `secret-kind`: CEL attempting type checks on the opaque mixed-type Secret field was rejected for unavailable field/reference access.
3. `secret-multiple-types-structural-schema`: the tested boolean/number/string `anyOf` under that representation was rejected as a structural-schema limitation.

These are findings about these specific representations on API 1.37.0, not proof that every Structural Schema/CEL encoding is impossible. Admission validation cannot be replaced with a reconcile-time check: an invalid accepted Spec has already crossed the requested pre-storage boundary.

## Numeric finding: historical failure and subsequent owner decision

| Scalar input | Isolated API 1.37.0 Get, reproduced in the fresh run | Historically reported k3s v1.37.1+k3s1 Get, after Create and valid Update |
|---|---|---|
| `9007199254740993` | `9007199254740993` | `9007199254740993` |
| `9223372036854775809` | `9223372036854776000` | `9223372036854776000` |
| `1.0000000000000000000000000000000001` | `1` | `1` |

The historical k3s probe used an isolated research kind, not the experimental or final Application API. It corroborates this narrow numeric observation at the destination version; it does not extend the full 48-case matrix to that server.

Separately, the historical strict final-Application regression in [PR #21 CI](https://github.com/mirzawho/paas-engine/actions/runs/49774565171) had **eight failing numeric leaf subtests and 12 exact-number assertion mismatches**, across Create/Get and Update/Get including nested values. Those failures were not fixed, excluded, or converted into expected passes by the research delivery. The ordinary research tests report failed hypotheses; they were not replacements for that strict regression. The later owner-authorized contract change does not alter that run's result.

That separate diagnostic observed exact outbound numeric JSON but changed numbers already in validating-admission `request.Object.Raw` **before the production Handler**. A direct exact-key Etcd gateway read confirmed the rounded stored JSON; typed Get, conversion/selection, and ConfigMap/Secret copies introduced no additional observed numeric change. Thus a proposed validating webhook at that observed boundary cannot recover digits it never receives. This is a measured boundary in a specific path/version, not a universal impossibility claim or a newly proven fix.

Before the decision, same-wire architecture alternatives were unresolved research questions: an earlier raw-body-aware server/decoder extension, a different storage/serialization path, or a compatible API-serving architecture had not been implemented or proven. Quoting numbers would have changed the old contract, not repaired it. **Owner decision (2026-12-16):** use [exact JSON strings](../../../../docs/operator.md#numeric-contract-decision), preserving decoded contents at top level and inside arrays/objects. Retain the standard Kubernetes/existing CRD architecture; do not pursue an API-server codec fork, custom API server or custom storage path for this requirement. Numeric-looking strings are not reinterpreted; arrays/objects retain compact semantic JSON conversion rather than source-byte formatting. The old eight-subtest/twelve-mismatch failure remains real, not a codec fix or a newly passing run.

## Proposed enforcement and owner decisions

Retain the demonstrated Structural Schema/native Quantity CEL checks where sufficient. For complete image syntax, conditional name rules, mixed Secret kinds, and presence-sensitive cases, a Validating Admission Webhook is a **proposal for unsupported validation**, subject to proving that it receives the distinctions it must validate. Explicit owner approval has not been recovered; code existing elsewhere is not approval.

Such a choice adds an admission endpoint/Service, a validating configuration, internal TLS certificates and CA trust, scoped bootstrap permissions, secure key storage, certificate lifecycle/rotation work, and availability obligations. `failurePolicy: Fail` prevents admission when the endpoint is unavailable or untrusted; it also makes that outage an Application write outage. Reconcile-only validation is not an alternative to rejecting invalid input before storage. This report does not add a webhook, TLS/bootstrap resources, or cluster installation steps.

The [2026-12-16 owner decision](../../../../docs/operator.md#numeric-contract-decision) settles numeric representation; a same-wire arbitrary-precision-number solution is no longer required. It authorizes contract/test/docs changes, not new validation architecture. Webhook approval and other material decisions remain outstanding independently of numeric representation. Historically, the unmet lossless-number criterion blocked dependent issue #5 finalization while issue #4's failed-hypothesis report was independently deliverable after issue #3. Issue #4 remains a closed historical delivery; neither the new decision nor research success establishes final CRD acceptance, current CI success or whole-phase completion.

## Reproduction scope

Use only the issue #3 foundation's pinned tools/dependencies and isolated envtest assets. From `modules/operator/`, with `KUBEBUILDER_ASSETS` already pointing to prepared API 1.37.0 assets:

```sh
set -euo pipefail
export GOTOOLCHAIN=local GOPROXY=off USE_EXISTING_CLUSTER=false
: "${KUBEBUILDER_ASSETS:?prepare the pinned isolated envtest assets first}"
test -x "$KUBEBUILDER_ASSETS/kube-apiserver"
test -x "$KUBEBUILDER_ASSETS/etcd"
test -z "$(gofmt -l internal/validationexperiment)"
go vet -tags=integration ./internal/validationexperiment
listing="$(go test -tags=integration -list '^Test' ./internal/validationexperiment)"
for suite in \
  TestQuantityValidationBeforeStorage \
  TestRoundTripHeterogeneousEnvironmentValues \
  TestEvaluateCELAccessToPolymorphicFields
do
  grep -Fxq "$suite" <<< "$listing"
done
test "$(grep -Ec '^Test[^[:space:]]+$' <<< "$listing")" -eq 3
go test -tags=integration -count=1 -v ./internal/validationexperiment
```

The exact-name discovery guard must succeed before execution: an empty package/filter is not successful research validation. Missing assets or an unexpectedly accepted rejected-schema variant must fail, not skip. `USE_EXISTING_CLUSTER=false` prevents use of a kubeconfig-selected existing cluster. No `k3s` tag is supplied.

For the proposed focused delivery, copy only the ordinary integration experiment and schema unchanged, plus this report and a dedicated research CI workflow. Do not include `target_test.go`, final API/controller/install files, or a replacement installation guide. A later candidate must identify its actual foundation base, reviewed file hashes, current CI run, and independent candidate review; none is fabricated by these reproduction instructions.
