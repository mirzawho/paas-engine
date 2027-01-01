# ADR 0004 — Installing the evaluation candidate

**Decision for #131.** The owner authorized an evaluation-only installer, immutable public distribution and two explicit admission trust modes. Independent security review precedes implementation. The [installation contract](../../yellow-paper.md#operational-scope-and-installation) and [admission rules](../../yellow-paper.md#baseline-admission-installation) still apply. The only human acceptance gate for this work is [checkpoint #3](https://github.com/mirzawho/paas-engine/issues/3).

The S02 correction retains the target, trust, bootstrap and recovery safeguards below. The [historical installer](../releases.md#fixed-evaluation-snapshot) used two CRDs and an 11-object bundle. The replacement requires a fresh dedicated disposable cluster, one Application CRD with status and scale, and ordinary Kubernetes access. Its artifact identities and verification are pending.

## One candidate, two trust modes

The syntax below lists the arguments for one invocation. Choose exactly one trust mode.

```text
bash install.sh
  --context NAME
  --cluster-uid UID
  --confirm-disposable
  --record PATH
  (--dev-local-ca |
   --admission-dir PATH)
  [--dry-run]
  [--timeout SECONDS]
bash install.sh --help
```

- **Target.** Explicitly select a context and the expected `kube-system` namespace UID from trusted inventory. Match the endpoint, cluster CA and authenticated administrator to that inventory. The administrator must have exclusive control of this installation. Quiesce ordinary writers and revoke their access before bootstrap, through verification. Before registration, verify that the API server can reach the webhook Service network and port under the cluster’s routing and policy. Stop if this prerequisite cannot be established. Confirm these conditions with `--confirm-disposable` even in automation. The flag records responsibility. It cannot prove isolation.
- **Host.** Require Bash 5+, kubectl 1.37, jq 1.6+, OpenSSL 3 with hostname verification, curl 8 and standard utilities. Target the tested single-node kind Kubernetes 1.37.0 environment on Linux amd64 and arm64. Verify the server version, Ready node and architecture. The installer cannot infer a distribution from version alone. Other hosts and clusters require separate qualification.
- **Execution.** Reject missing, repeated, conflicting or unknown options. Use 180 seconds by default for each bounded wait, with a range of 10–600 seconds. Bound network calls and retries. Print the context, candidate, trust mode, phase and safe next check. Exit 2 for usage, 1 for failure and 0 for help, a completed read-only plan or successful bootstrap. Distinguish the plan and bootstrap explicitly. No installer result grants writer access.
- **Dry run.** Check inputs, downloads, target, readable inventory, permissions and supplied trust. Make no persistent writes, apply, patch, delete or resource creation requests. Read-only authorization reviews are allowed. Report deferred checks including admission, serving, image pull and readiness. Never change current-context.

Use one private snapshot of the selected, flattened kubeconfig. Require HTTPS, an explicit cluster CA and static client certificate or token credentials. Reject insecure verification, proxies in kubeconfig, dynamic or ambiguous credentials and impersonation. Pass the snapshot and context to every cluster call, including port-forward. Recheck the selected context, endpoint, CA, administrator identity and cluster UID before mutations. Stop on change or uncertainty. This prevents accidental redirection, not malicious administrators or concurrent replacement between requests.

## Distribution and verification

The [historical snapshot](../releases.md#fixed-evaluation-snapshot) published by #132 includes `scripts/candidates/s02/install.yaml` and its provenance. The original bundle SHA-256 is `b70f13c64574e3bc521439e534bce4abe84016878459fcf45938012a5553d667`. The [image run](https://github.com/mirzawho/paas-engine/actions/runs/52782599394) and [bundle run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) document separate checks.

1. Publish through the protected repository at a full commit ID. A GitHub Release would introduce another publication path before the release workflow is ready. New bytes need a new reviewed identity. Preserve the previous snapshot.
2. Follow the pinning procedure from #133 for the replacement. Fetch complete files over verified HTTPS without credentials, redirects or mutable refs. Reject errors, unexpected status, partial bytes, hash mismatches and invalid metadata before any write. Compare source, build, image index, platform identities, exact inventory, bindings and the fail-closed policy template with the trusted record. The template is data in a ConfigMap until the installer registers it. Never evaluate downloaded data as shell.
3. Record the separate immutable script URL and independently reviewed SHA-256 after delivery as in #135. Download to a private file, compare with the trusted value and only then run Bash. A checksum fetched from the same untrusted location cannot authenticate the script. Avoid streaming a download into a shell.

## Admission trust

The API server uses the public CA to authenticate the webhook for `paas-engine-webhook.paas-engine-system.svc`. This is separate from application HTTPS and cluster CA management.

- **Evaluation.** On a fresh target only, `--dev-local-ca` creates a dedicated RSA 3072 CA valid for 30 days and a distinct RSA 3072 serving pair valid for 14 days. Use SHA-256 signatures, random serials, CA constraints with path length zero and certificate signing usage. The leaf has CA false, digital signature and key encipherment, server authentication and the exact DNS SAN. Discard the CA key after signing. No automatic renewal.
- **Administrator.** `--admission-dir` accepts a protected directory containing the required inputs `ca.crt`, `tls.crt` and `tls.key`. Use a directly issued server certificate and one trusted CA. Reject symlinks, unsafe permissions, malformed or ambiguous material and unsupported chains. Never access an issuer key.
- **Both modes.** Verify the chain, CA constraints, server purpose, SAN, start time, at least 24 hours of remaining validity for both certificates and the matching private key. Use a private temporary directory with umask 077. Keep keys, raw kubeconfig, Secret data and traces out of logs, arguments and artifacts. Clean up only the invocation's private files and port-forward on exit or caught signals. An uncatchable interruption can leave private files for the administrator to inspect.
- **Reuse.** Create the protected `paas-engine-webhook-tls` Secret with only the three required values. Only an authorized administrator can manage trust. The installer never updates the Secret. Require `--record PATH` in a private administrator directory. On fresh bootstrap the path must be absent. After successful verification write a new, non-secret record atomically without overwriting an existing file. Include cluster UID, candidate hash, trust mode, CA and leaf SHA-256 fingerprints, and all verified bundle object UIDs plus the Secret and webhook UIDs. Keep it outside the cluster. Before reuse, require the original record and match every field against live observations. Reject missing, malformed, replaced or conflicting records. Reject foreign, expired, changed or uncertain trust. In supplied mode require the same files. In evaluation mode never regenerate on a repeat. The Operator gains no Secret API privileges. Keep the record under administrator control. In-cluster annotations alone cannot authenticate the original installation.

## Bootstrap and recovery

1. Check administrator permissions for inventory, creation, endpoint inspection, port-forward and verification. Check the names, ownership and absence of conflicting cluster-scoped and namespaced objects. Inspect other role bindings and effective grants for the Operator ServiceAccount, including its namespace, global ServiceAccount and authenticated groups. Reject unexpected privileges, including access to Secrets. Reject partial, deleting or unrecognized installations. Refuse the legacy ApplicationControl CRD, old registration and incompatible records. A matching name is insufficient.
2. Before any fresh installation, check for the Application CRD. If present, inventory Applications across all namespaces. Refuse a fresh installation when the CRD or any Application exists, even if the ApplicationControl CRD is absent. Stop on uncertain inventory. Leave all objects intact for administrator review without migration, deletion or adoption. On a clean target create the Namespace, Application CRD, scoped RBAC and prerequisites. Wait for the CRD to be established. Create the Secret and start the manager using the pinned image. Use create-only operations and verify the resulting objects. Stop on a race or uncertain result. Never adopt or force changes onto existing objects. Verify the complete inventory on a repeat, including binding subjects, RBAC rules, Pod template, registration scope and Secret. Allow only known server defaults and controller metadata.
3. Check the intended manager Pod, Service and EndpointSlice. Verify the serving chain, DNS identity and actual leaf over a loopback-only forward. Confirm the administrator has verified the API-server-to-Service route before registering. A port-forward exercises a different path. The Service publishes not-ready addresses for bootstrap. Do not wait for full manager readiness yet.
4. Create the validating configuration from the reviewed policy and public CA. Check the live rules, service, path, CA and `failurePolicy: Fail` without bypass selectors. Now wait for rollout and manager readiness. Match the ServiceAccount, image and actual platform identity.
5. **Bootstrap complete, access verification pending.** A local handshake cannot prove API-server admission. Before enabling writers, a trusted administrator must verify scoped permissions and real allow/deny admission with separate authorized identities. Test the actual ServiceAccount with its groups and compare grants to the [permission matrix](../../yellow-paper.md#baseline-operator-permission-matrix). Exercise authorized Application and scale requests, invalid inputs, scoped RBAC denials and webhook failure using the [lifecycle matrix](../../yellow-paper.md#required-lifecycle-validation). Never grant roles in the installer.
6. On an identical repeat with a compatible record, revalidate the full inventory, trust, registration and manager without writes. Preserve existing Applications, running or stopped workloads, UIDs, generation, manager Pod and restart count. Recheck admission. On interruption, stop, keep writers isolated and inspect actual identities. Repeat only a proven complete installation. A partial installation requires administrator recovery or a fresh disposable target. Never automatically delete, deregister, rotate or retry an uncertain write. Keep working protection in place. For expired evaluation trust, preserve the original resources and use a newly authorized disposable target. The original issuer key is gone. For supplied trust only, an administrator can use the separate [overlapping trust procedure](../../../../modules/operator/config/webhook/README.md).

## Evidence required before acceptance

The earlier requirements below document the scope of #132–#136. The [replacement evaluation](https://github.com/mirzawho/paas-engine/issues/160) requires fresh evidence for the revised contract. Repeat the distribution, preflight, trust, native installation and recovery checks with the new artifacts. Verify one-manifest apply, scale, drain, restart and deletion using ordinary Kubernetes access. Test bounded registry timeouts and confirm that a partial installation cannot report successful bootstrap.

| Check | Expected observation |
| --- | --- |
| #132 distribution | Two renders and anonymous downloads match the reviewed bytes. Platform descriptors match the public image. |
| #133 and #134 preflight | Wrong context, drift, denied permissions, extra ServiceAccount bindings, bad inputs, corrupt downloads and invalid trust fail before mutation. Dry run preserves the original context and issues no writes. |
| #133 and #134 native installation | Both trust modes on fresh supported kind clusters. Check certificate identity, live policy, actual image ID, readiness and real admission. Use a distinct issuer and leaf with more than 24 hours remaining in the supplied fixture. Repeat preserves all identities. |
| #134 recovery | Inject conflicts, missing records, same-name replacements, interrupted execution, timeouts and trust errors. Verify bounded failure, private cleanup and no adoption, replacement or weakened protection. |
| #135 and #136 reader path | Execute the verified public download and tutorial with distinct identities. Observe HTTP, current readiness, scaling, rejected updates, recovery, protected drain and Start, deletion and retained-control handling. |

This evaluation excludes production deployment, automatic rotation, upgrades, uninstall and release publication. [#69](https://github.com/mirzawho/paas-engine/issues/69) owns the later version-selectable release installer.
