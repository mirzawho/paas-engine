# Offline lifecycle package adapter

`build` reads canonical, already-rendered HTTPS YAML on stdin and emits exactly
`install.json`, `metadata.json` and `SHA256SUMS` in a **new** output directory.
`verify` checks those assets against independently supplied expected identity.
Run standalone `help` or `--help` for the explicit required flags.

Limits apply to both byte APIs and CLI input: canonical YAML and `install.json`
are at most **8 MiB each**, `metadata.json` **1 MiB**, and `SHA256SUMS` **4 KiB**.
Empty inputs/assets are rejected. JSON keys must be unique; unknown metadata
schema/catalogue fields are rejected. Existing `jq` is required for the sorted,
compact Application CRD `.spec` SHA-256 convention, including its final newline.
The adapter never installs prerequisites or contacts a cluster, registry or
network service. Successful build/verify produce no stdout or stderr.

The schema-v1 catalogue and exact bounded RBAC profile are **provisional synthetic
assumptions**, not accepted-source integration. In particular, the runtime
`ClusterRole/operator`, `ClusterRoleBinding/operator` and `--all-namespaces` flag
must be reconciled against accepted #34 sources before final integration.
The selected-class pair is `operator-ingress-class`, runtime-stage, granting only
`get` on the one configured IngressClass to `paas-system/operator`. The exact
Middleware cleanup permissions are unconditional. No routing objects or external
Traefik CRDs are synthesized.

The canonical package is always the HTTPS permission superset. Effective HTTP
materialization, removal of the selected-class pair, and persisted configuration
are downstream executor responsibilities, not transformations in this adapter.
Only documented List/item/pod-template lifecycle markers, three bootstrap identity
environment variables, and workload `IfNotPresent` policies are added. The
`INSTALLATION_ID` sentinel is allowed only at fixed installation-label paths and
the Job's `PAAS_INSTALLATION_ID` environment binding; no global substitution or
template evaluation occurs. Other canonical fields and item ordering are retained.

Publication writes and syncs a private same-parent staging directory, exclusively
reserves the previously absent output with `mkdir`, then renames the complete
stage over **that owned empty reservation**. A concurrent ordinary builder cannot
overwrite another output. Readers may briefly observe the empty reservation, but
never a partially populated package. Use a parent directory not concurrently
writable by untrusted actors; this is not a hostile-filesystem race guarantee or
a crash-durable transaction. Cleanup recursively removes only the owned stage.
Verification rejects symbolic-link package directories and symbolic-link,
nonregular, extra, missing, empty or oversized assets.

Checksums establish offline consistency, not publisher authenticity. These
fixtures/checks do not establish final rendered inventory, bootstrap identity
propagation, registry manifest/config/blob/platform/source availability, or a
successful installation/update/uninstall.
