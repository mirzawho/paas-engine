# Operator development dependencies

The [schema experiment](adr/0003-schema-and-admission.md) uses a disposable API server and etcd. The native image workflow exercises workloads in disposable Kubernetes clusters. The historical [S02 bundle run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) tested installation and protected lifecycle operations with the published candidate. See the [validation limits](../yellow-paper.md#scope-and-validation-limits) for the tested environments.

## Toolchain

| Component | Version | Purpose |
| --- | --- | --- |
| Go | 1.27.5 | Compile and test the module |
| Kubernetes API, apimachinery, client-go and apiextensions-apiserver | v0.37.4 | Client types, quantities, discovery and custom resources |
| controller-runtime | v0.25.3 | Manager, client, admission and envtest |
| cert-manager | v1.22.0 | Certificate API types only |
| distribution/reference | v0.6.0 | Image reference parsing |
| controller-gen | v0.23.0 | Generate the experimental CRD and deep copies |
| setup-envtest | v0.25.3 | Fetch and verify the test binaries |
| Kustomize | v5.8.3 | Verify the manifest tool version |

The Kubernetes modules, controller-runtime, controller-gen and setup-envtest require Go 1.26.0. Kustomize requires Go 1.27.0, cert-manager requires Go 1.27.4 and distribution/reference requires Go 1.20.

The [module](../../../modules/operator/go.mod) and [checksums](../../../modules/operator/go.sum) pin the test graph. The selected Kubernetes modules in the v0.37 family resolve to v0.37.4. The separately versioned network proxy client and utility libraries have their own versions. The [Makefile](../../../modules/operator/Makefile) pins tool commands separately from the module graph.

The HTTP baseline needs no cert-manager or monitoring API access. Later certificate or monitoring integrations must add only their reviewed permissions and corresponding authorization tests; merely including a library does not grant API access.

The test server uses Kubernetes **1.37.0**. The [pinned release index](https://raw.githubusercontent.com/kubernetes-sigs/controller-tools/9fc0e5d79909a49a48698ca4fd58cc144afb195b/envtest-releases.yaml) provides that version for Darwin arm64 and Linux amd64. It has no 1.37.4 archive. Client module versions do not establish server compatibility. The local run used Darwin arm64, kube-apiserver v1.37.0 and etcd 3.7.0. No distribution or 1.37.4 compatibility claim follows from this test.

## Optional developer tools

The [Operator Makefile](../../../modules/operator/Makefile) is the version inventory. From the root, use `make -s -C modules/operator dev-versions` to see the pinned Go packages, Python distribution and kind node image. Run `make -C modules/operator dev-tools` to install or reuse the six Go binaries in .tools/bin. These tools are separate from the module dependencies and the required checks. Keep Go checksum verification enabled.

Use [setup-tooling](../../../.agents/skills/setup-tooling/SKILL.md) for installation and native client registration. The [Gopls launcher](../../../scripts/gopls-mcp.py) starts the official stdio server inside modules/operator. Run from the root. Keep project-specific MCP settings local. The [testing skill](../../../.agents/skills/testing/SKILL.md) describes disposable workload tests.

For [Graphify](https://github.com/Graphify-Labs/graphify), reuse a matching isolated [graphifyy distribution](https://pypi.org/project/graphifyy/). If missing, run `uv tool install "$(make -s -C modules/operator dev-versions | grep '^graphifyy==')"` or install the exact distribution in a separate virtual environment. Do not enable automatic extraction, hooks or additional MCP servers. Review the [local-only procedure](../../../.agents/skills/go-development/SKILL.md#local-code-map) before use.

| Tool | Upstream documentation | Purpose |
| --- | --- | --- |
| Gopls | [MCP](https://go.dev/gopls/features/mcp) | Package APIs, symbols and diagnostics |
| Staticcheck | [Installation](https://staticcheck.dev/docs/getting-started/) | Focused source analysis alongside go vet |
| govulncheck | [Source scans](https://go.dev/doc/tutorial/govulncheck) | Reachability analysis against the Go vulnerability database |
| kind | [Quick start](https://kind.sigs.k8s.io/docs/user/quick-start/) | Disposable workloads, separate from envtest |
| gotestsum | [CLI](https://github.com/gotestyourself/gotestsum) | Concise test output |
| Delve | [Debugger](https://github.com/go-delve/delve/tree/master/Documentation) | Local stack and variable inspection |

The kind image targets the same Kubernetes server version as the API experiment. A pin is not workload compatibility evidence. Inspect the actual runtime, verify the node and record its version before running workload tests. Never use a default cluster context.

## Verification

Run the following commands from `modules/operator` in a Git checkout. Go verifies the module checksums and the pinned helper verifies downloaded archives against the index. The test target sets `KUBEBUILDER_ASSETS` for the process and refuses to use an existing cluster.

```sh
export GOTOOLCHAIN=go1.27.5
go mod tidy -diff
go list -m all
go mod verify
make tools
go test -c -o /dev/null ./tests/integration
make generate
make generate
git diff --exit-code -- tests/integration/v1alpha1
make test-integration
```

For the full local and CI checks run `make check` at the repository root. See [Contributing](../../../CONTRIBUTING.md) for documentation prerequisites. Run `make -C modules/operator check` to run the Go checks alone.

### Disposable Deployment fixture

The [native image workflow](../../../.github/workflows/operator-image.yml) runs the [manager fixture](../../../modules/operator/tests/image/manager.sh) on a fresh runner. It renders the ten installation objects twice and checks the single Application CRD, RBAC, manager and admission policy. It uses the tested image in a disposable kind cluster with TLS, fail-closed admission and short-lived identities. The [historical bundle workflow](../../../.github/workflows/operator-bundle.yml) uses the entire [#156 checkout](https://github.com/mirzawho/paas-engine/commit/fd7dec268e902acdd861181d9a8c82012acbe05f2d328bf6cba147fafdcdbe28) for the earlier two-CRD candidate and its tests. From modules/operator the native fixture runs the following command.

```sh
TEST_CONTEXT="kind-$cluster" TEST_DISPOSABLE=true OPERATOR_IMAGE="$IMAGE" \
  PAAS_RBAC_E2E_CONTEXT="kind-$cluster" make test-e2e
```

The fixture also supplies the isolated kubeconfig, the system namespace UID in `PAAS_RBAC_FIXTURE_UID`, the native CI run and attempt identifiers, and the loaded image name in `IMAGE`. The test verifies the cluster endpoint, CA, namespace identity and installed image. It rejects a missing fixture or a mismatched context before writing. Use the complete disposable workflow. The command alone does not provision a cluster or authorize a current context.

## Integrity and updates

The pinned index lists these SHA-512 digests for the 1.37.0 archives.

- Darwin arm64 `fb38cfacdd71b5e97a4d4cceac861af5f55069cf783f0e49cf181bfc32eb3e557c2091a534dc5d38f1b92c5ba142bc1979f215a5385b3630ea6a661be6fa161b`
- Linux amd64 `1d1c453633b72c161a5d5a886cde7ac850be1a2ac796a9e1d4ffacacc64868295bdd2d57aa66cd0c158f5ce510f5dfe3fbc61ac21bd3dcfb875bd70658aa663a`

The versioned tools resolved through Go with the following module sums.

- `sigs.k8s.io/controller-tools@v0.23.0` `h1:GFmPTaHSyje/kZv/4XOdR1v3rWz0/OJixwpPnGyV4Sw=`
- `sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.25.3` `h1:6SzrgDmf8YueQ3IbX2cNQsg2Jkmy8FzP9dwWYYE7Vb8=`
- `sigs.k8s.io/kustomize/kustomize/v5@v5.8.3` `h1:SJXKgCEb4Ru+8PrhwQ+ORAASc2rPWBneHjh4fKTXPWY=`

When upgrading, check upstream release tags and required Go versions. Resolve the module graph with `go mod tidy` and inspect the selected Kubernetes minor versions. Verify the tool sums with `go mod download -json module@version`. Update the pinned asset index, archive version and expected server identity together when changing test targets. Regenerate and review the schema, repeat the verification commands and record actual results. Test real clusters separately for runtime behavior.

## Lifecycle control references

The revised lifecycle uses Kubernetes [native scale](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#scale-subresource), [custom resource generation](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#status-subresource), [RBAC resource names](https://kubernetes.io/docs/reference/access-authn-authz/rbac/#referring-to-resources), [conditional API updates](https://kubernetes.io/docs/reference/using-api/api-concepts/#updates-to-existing-resources), [owner scope](https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/) and [finalizers](https://kubernetes.io/docs/concepts/overview/working-with-objects/finalizers/). The [lifecycle validation matrix](../yellow-paper.md#required-lifecycle-validation) requires separate tests for actual access, admission, recovery and workload convergence.

### Isolated control probe

This historical probe covered the superseded two-object workflow.

An earlier disposable Kubernetes 1.37.0 API server probe with RBAC enabled, a synthetic control schema and separate client identities exercised the conditional JSON Patch operation. A configuration writer could not patch the control, Application status or Deployment. A management role scoped to one resource name could patch intent and could not read another record or delete the control. The schema rejected a changed binding and an invalid intent. The stop and start patches changed generation from 1 to 2 to 3. Replaying a stale patch failed.

The management role could also patch metadata. This demonstrates why admission must enforce the field boundary. A follow-up used the revised Application schema and synthetic control to exercise the two create commands, UID binding and named conditional patches with explicit contexts. It used a projected sample without strategy or registry credentials. This checks API calls only. It did not install production policies or prove trusted provisioning, controller reconciliation, observed status or workload termination. The revised API requires fresh tests with ordinary Kubernetes identities and the installed admission path.

## Platform semantics and compatibility

Use the Kubernetes references for [Operator patterns](https://kubernetes.io/docs/concepts/extend-kubernetes/operator/), [requests and limits](https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/), [QoS](https://kubernetes.io/docs/concepts/workloads/pods/pod-qos/), [probes](https://kubernetes.io/docs/concepts/workloads/pods/probes/), [Deployment behavior](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/), [multi-tenancy](https://kubernetes.io/docs/concepts/security/multi-tenancy/) and [admission](https://kubernetes.io/docs/reference/access-authn-authz/extensible-admission-controllers/). Verify the selected server and installation settings before claiming support.

The pinned APIs include [quantity comparison](https://pkg.go.dev/k8s.io/apimachinery@v0.37.4/pkg/api/resource), [manager](https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.3/pkg/manager), [client](https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.3/pkg/client) and [envtest](https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.3/pkg/envtest). A cached read can lag a write. Use authoritative reads for ownership, absence and lifecycle decisions. The disposable API server is not a workload cluster.
