# Install the Operator for evaluation

[Guide index](README.md) · [Documentation home](../../README.md)

Use a **trusted administrator** account on a dedicated disposable cluster. You’ll install the Operator, verify protected admission and check access before letting anyone deploy an Application.

[Prepare](#prepare-the-cluster) · [Download](#get-the-bundle) · [Install](#install-in-order) · [Verify access](#verify-access) · [Repeat](#repeat-the-installation) · [Recover](#recover-safely)

Use the [pinned installer source](https://raw.githubusercontent.com/mirzawho/paas-engine/c0771e9dceb370fd9ab86d411f93c2f76a259a89c2d5b98646b780dadb128ec3/scripts/install.sh) with an explicit context, independently verified cluster UID and one trust mode. The [candidate record](../../papers/appendices/releases.md#fixed-evaluation-snapshot) identifies the bundle and image. There’s no need to clone the repository, build the Operator, log in to GitHub or install cert-manager.

## Prepare the cluster

Use a fresh single-node kind cluster running Kubernetes 1.37.0 on Linux amd64 or arm64. Use Bash 5, kubectl 1.37, jq 1.6+, OpenSSL 3, curl 8 and standard shell tools. Copy complete commands. Long lines scroll horizontally.

1. **Prepare access.** Use static client certificate or token credentials in a protected kubeconfig with a trusted HTTPS endpoint and an explicit CA. Keep the original current context.
2. **Isolate writers.** Revoke ordinary access and coordinate exclusive administration through verification. The administrator needs read and create permissions for the bundle, Secret and registration, watch and inspection access, port-forwarding and permission to impersonate the Operator and its groups.
3. **Check connectivity.** Nodes need public GHCR access. Confirm independently that the API server can reach the webhook Service on port 443, which forwards to the manager on 9443. The manager must reach the API server. Stop if you cannot establish this route.
4. **Plan access checks.** Arrange separate provisioner, configuration writer and management test identities for `project-demo`. See [role requirements](administration.md#before-you-begin). The administrator needs Application create access without the provisioner group to test denial. Grant scoped test access only after registration.
5. **Identify the cluster.** In a dedicated Bash session, set `INSTALL_CONTEXT` to the approved context and `CLUSTER_UID` to the expected `kube-system` namespace UID from trusted inventory. Do not derive the expected UID from the target you’re about to check. Compare the endpoint, CA fingerprint, administrator identity and namespace UID below with that inventory.

```sh
kubectl --context "$INSTALL_CONTEXT" config view --minify \
  -o jsonpath='{.clusters[0].cluster.server}{"\n"}'
kubectl --context "$INSTALL_CONTEXT" config view --minify --raw --flatten \
  -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' |
  openssl base64 -A -d | openssl dgst -sha256
kubectl --context "$INSTALL_CONTEXT" auth whoami
kubectl --context "$INSTALL_CONTEXT" get namespace kube-system \
  -o jsonpath='{.metadata.uid}{"\n"}'
kubectl --context "$INSTALL_CONTEXT" version
kubectl --context "$INSTALL_CONTEXT" get nodes
```

Compare the SHA-256 of the entire decoded CA bundle with the approved bytes. A fingerprint of just the first certificate is insufficient. For a fresh kind cluster, use the independently saved creation record, including its endpoint, CA and namespace UID. Confirm the API server can reach the Service network under the cluster’s routing and policy. A successful port-forward alone cannot prove that route. Keep raw kubeconfigs and credentials private.

Expect one Ready Linux node and the specified Kubernetes version. Stop on any mismatch. Set `INSTALL_RECORD` to a new absolute file path in an administrator-owned directory with mode `0700` outside the cluster. Keep this record for repeats.

### Why the webhook needs a certificate

![The API server checks permissions and authenticates the admission webhook before accepting a write](../../diagrams/admission-trust.svg)

The API server asks the Operator’s admission webhook to check Application and ApplicationControl creates and updates, including patches. Kubernetes permissions separately restrict deletion and status writes. The API server uses the registered public CA to verify that the webhook serves the expected certificate. A rejected request or unavailable webhook blocks covered writes. This trust protects the admission connection. It is separate from application HTTPS.

## Get the bundle

[Prepare the target](#prepare-the-cluster) first. Download the executable and a small admission test manifest in a fresh private directory. **Verify the expected hashes independently** against your trusted copy of the [reviewed candidate record](../../papers/appendices/releases.md#fixed-evaluation-snapshot). The download alone cannot establish its own authenticity.

Keep the same Bash session. Stop on any unexpected result.

```sh
set -euo pipefail
umask 077
work=$(mktemp -d "${TMPDIR:-/tmp}/paas-install.XXXXXXXX")
cd "$work"
installer=$PWD/install.sh
source_id=c0771e9dceb370fd9ab86d411f93c2f76a259a89c2d5b98646b780dadb128ec3
url="https://raw.githubusercontent.com/mirzawho/paas-engine/$source_id"
fetch() {
  local status
  status=$(curl -q --proto '=https' --fail --silent --show-error \
    --max-time 60 --max-filesize 1048576 --output "$2" \
    --write-out '%{http_code}' "$url/$1")
  test "$status" = 200
  test "$(openssl dgst -sha256 -r "$2" | cut -d' ' -f1)" = "$3"
}
fetch scripts/install.sh "$installer" \
  d55e6c196591207a0440ad6ec122bac38d04d91e01845f835251b448a021f2ef
fetch modules/operator/config/samples/application_minimal.yaml application.yaml \
  8db49accfeb4028e01b840ad14306c9aada8c353d030754a7df0583b0816fb19
echo 'Installer and sample verified'
```

Expect `Installer and sample verified`. The script fetches the fixed bundle and its provenance over HTTPS and checks both SHA-256 values before any cluster mutation. The [reviewed snapshot](../../papers/appendices/releases.md#fixed-evaluation-snapshot) is independent of expiring CI artifacts.

## Install in order

**Choose one trust mode.** The dry run checks the inputs, target, permissions, inventory and supplied certificates. It makes no resource writes. Actual serving, image pull, readiness and admission checks come later.

### Generate evaluation trust

On a fresh disposable cluster, explicitly choose `--dev-local-ca`. This creates a dedicated CA valid for 30 days and a serving certificate valid for 14 days. The installer discards the issuer key after signing. It cannot renew the certificate.

```sh
args=(--context "$INSTALL_CONTEXT" --confirm-disposable
      --record "$INSTALL_RECORD" --cluster-uid "$CLUSTER_UID" --dev-local-ca)
bash "$installer" "${args[@]}" --dry-run
```

### Use administrator-supplied trust

For an existing trusted issuer, set `ADMISSION_DIR` to an absolute, private directory. Use one PEM per file. Put the public CA (`CA:TRUE`) in `ca.crt`, its directly issued server certificate (`CA:FALSE`) in `tls.crt` and the matching unencrypted private key in `tls.key`. Keep the issuer key elsewhere. Use mode `0700` on the directory and `0600` on the regular files. Avoid symlinks.

The issuing CA must allow certificate signing. The leaf must support server authentication and have the exact DNS name `paas-engine-webhook.paas-engine-system.svc` as its sole subject alternative name. Both certificates need more than 24 hours of validity remaining.

```sh
args=(--context "$INSTALL_CONTEXT" --confirm-disposable
      --record "$INSTALL_RECORD" --cluster-uid "$CLUSTER_UID" --admission-dir "$ADMISSION_DIR")
bash "$installer" "${args[@]}" --dry-run
```

### Run the verified installer

Look for `Read-only plan` and the expected context, cluster identity, image and trust mode. The `--confirm-disposable` flag confirms that you verified isolation and the API-server route. The script cannot establish those facts for you.

With the same arguments and writers isolated, run the installer without `--dry-run`.

```sh
bash "$installer" "${args[@]}"
```

![The installer checks the target, creates prerequisites, checks serving, registers admission and waits for readiness. The administrator then verifies access.](../../diagrams/installation-order.svg)

1. The installer creates the namespace, two custom resource definitions (CRDs), scoped permissions and the Service. It stores the serving pair in a protected Secret and starts the manager.
2. A local port-forward checks the serving certificate and endpoint. The API server uses a different route. The manager needs a matching registration before it can report ready.
3. The installer registers the webhook with `failurePolicy: Fail`, waits for rollout and checks the actual image. It stores object identities and trust fingerprints in the private record.
4. **Verify access** before enabling writers. A ready manager alone cannot establish that the API server enforces the policy.

Expect `Manager ready` and `Bootstrap complete (fresh). Access verification pending.` The default wait is 180 seconds. Use `--timeout` with 10–600 seconds to adjust bounded waits. `bash "$installer" --help` shows the interface. Exit 2 indicates invalid usage. Exit 1 means stop and [investigate](#recover-safely). Exit 0 means the selected operation succeeded, including a read-only plan if requested.

## Verify access

**Check the manager.** Compare the account, image, runtime digest and webhook against the [candidate identity](../../papers/appendices/releases.md#identity-and-evidence) and the [admission policy](../../papers/yellow-paper.md#baseline-admission-installation).

```sh
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system \
  rollout status deployment/paas-engine-operator --timeout=180s
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get pods \
  -l app.kubernetes.io/name=paas-engine-operator -o json |
  jq -e '.items | select(length==1) | .[0] |
    select(.status.containerStatuses[0].ready and .metadata.deletionTimestamp==null) |
    {account:.spec.serviceAccountName,image:.spec.containers[0].image,
     runtime:.status.containerStatuses[0].imageID}'
kubectl --context "$INSTALL_CONTEXT" get validatingwebhookconfiguration \
  paas-engine-webhook -o json |
  jq -e '.webhooks | select(length==1) | .[0] |
    select(.failurePolicy=="Fail") | {failurePolicy,service:.clientConfig.service}'
```

Expect `paas-engine-operator`, the pinned image, a matching index, platform or configuration digest and a fail-closed registration for `paas-engine-webhook` in `paas-engine-system`. Check the live rules, CA and Service path against the reviewed policy. The installer verifies the registration against the pinned template and serving CA. To inspect the rules and check the entire registered CA against the administrator's record, run the following read-only checks.

```sh
registration=$(kubectl --context "$INSTALL_CONTEXT" get \
  validatingwebhookconfiguration paas-engine-webhook -o json)
jq -e '.webhooks[0] | {rules,failurePolicy,service:.clientConfig.service}' \
  <<<"$registration"
ca=$(jq -er '.webhooks[0].clientConfig.caBundle' <<<"$registration" |
  openssl base64 -A -d | openssl dgst -sha256 -r | cut -d' ' -f1)
test "$ca" = "$(jq -er .caSHA256 "$INSTALL_RECORD")"
```

Expect the reviewed create and update rules for Applications and controls, path `/validate`, port 443 and the matching CA hash. Stop on a different policy or trust fingerprint.

**Check permissions.** As administrator, prepare an empty Project namespace under the approved project policies. For a fresh evaluation, use `project-demo`. On repeat, isolate a separate empty test namespace and preserve existing workloads. Use a fresh private directory and the verified download step again. Set `APP_NAMESPACE` to the authorized test namespace. If it differs from `project-demo`, change only the namespace in that private `application.yaml`. Use that same file and value for all dry runs, provisioning and cleanup. Never replace an existing Application. Compare the live bindings with the [cluster role](../../../modules/operator/config/rbac/role.yaml) and [system role](../../../modules/operator/config/rbac/system/role.yaml). Use the actual ServiceAccount groups. The checks expect two grants and two denials. A real denial returns a nonzero exit status.

```sh
sa=system:serviceaccount:paas-engine-system:paas-engine-operator
operator() {
  kubectl --context "$INSTALL_CONTEXT" auth can-i --as="$sa" \
    --as-group=system:serviceaccounts \
    --as-group=system:serviceaccounts:paas-engine-system \
    --as-group=system:authenticated "$@"
}
operator create deployments.apps -n "$APP_NAMESPACE"
operator get applicationcontrols.paas.mhmirzaei.ir -n paas-engine-system
denied() {
  local answer
  if answer=$(operator "$@"); then return 1; fi
  test "$answer" = no
  echo no
}
denied patch applicationcontrols.paas.mhmirzaei.ir -n paas-engine-system
denied get secrets -n paas-engine-system
```

Expect `yes`, `yes`, `no`, `no`. The Operator can create Deployments and read controls. It cannot change control intent or read Secrets. An impersonation error is inconclusive.

**Check live admission.** Use two independently verified contexts on the same cluster. The administrator needs permission to create Applications but must lack the `paas-engine:provisioners` group. Set `PROVISION_CONTEXT` to a separate provisioner with that group and a scoped create grant. Use the downloaded sample. The first request must be denied by admission. The second must pass.

```sh
if kubectl --context "$INSTALL_CONTEXT" -n "$APP_NAMESPACE" \
  create --dry-run=server -f application.yaml 2>denied.log; then
  exit 1
fi
grep -F 'writer role required' denied.log
kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" \
  create --dry-run=server -f application.yaml
```

Look for `writer role required` followed by a server dry-run creation. Neither should store an Application. A plain RBAC denial or connection error cannot demonstrate webhook enforcement.

Keep ordinary writers isolated. Use separate trusted test identities on a disposable instance. Check these operations against the [admission rules](../../papers/yellow-paper.md#baseline-admission-installation).

- **Provisioner** · Create the Application and bind its UID to a control. Reject a control with the wrong binding.
- **Configuration writer** · Change a permitted field. Deny creation, deletion and changes to control intent.
- **Manager** · Patch only the named control's intent. Reject a changed binding or a stale request.

Use [provisioning](administration.md#provision-a-new-instance) in the same private directory with the verified test `APP_NAMESPACE`, `APP_NAME=web` and approved `INITIAL_INTENT=stopped`. The provisioning block sets `app` and records `APP_UID`. Set `MANAGE_CONTEXT` to the verified management identity. Grant it get and patch only on the returned control name. Set `OBSERVE_CONTEXT` to the verified configuration writer with get and patch access. Use `result=$bound` and [verify the initial stop](administration.md#verify-the-result).

With the same instance stopped, change its requested capacity to two. The [initial stop check](administration.md#verify-the-result) defines `current`, `confirmed` and `request` in the same shell. Wait for the Operator to observe the new generation before testing rejection. Otherwise the status update can change the resource version during the test. Expect a replica validation error. Compare the UID, generation and configuration with the original read.

```sh
before=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get "$app" "$APP_NAME" -o json)
patch=$(jq -ce --arg uid "$APP_UID" '
  select(.metadata.uid==$uid and .metadata.deletionTimestamp==null) |
  [{op:"test",path:"/metadata/uid",value:$uid},
   {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
   {op:"add",path:"/spec/replicas",value:2}]' <<<"$before")
kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  patch "$app" "$APP_NAME" --type=json --patch "$patch"
for attempt in {1..60}; do
  status=$(current)
  if jq -e '.generation==2 and .replicas==2' <<<"$status" >/dev/null &&
    confirmed "$request" <<<"$status"; then break; fi
  sleep 5
done
jq -e '.generation==2 and .replicas==2' <<<"$status" >/dev/null
confirmed "$request" <<<"$status"
before=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get "$app" "$APP_NAME" -o json)
patch=$(jq -ce --arg uid "$APP_UID" '
  select(.metadata.uid==$uid and .spec.replicas==2) |
  [{op:"test",path:"/metadata/uid",value:$uid},
   {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
   {op:"replace",path:"/spec/replicas",value:0}]' <<<"$before")
if kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  patch "$app" "$APP_NAME" --type=json --patch "$patch" --dry-run=server \
  2>rejected.log; then exit 1; fi
grep -F 'replicas' rejected.log
kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get "$app" "$APP_NAME" -o json |
  jq -e --argjson before "$before" '
    .metadata.uid==$before.metadata.uid and
    .metadata.generation==$before.metadata.generation and .spec==$before.spec'
```

A conflict or permission denial cannot establish replica validation. [Verify the current stop](administration.md#verify-the-result) again. With authorized management, check [identity](administration.md#identify-an-existing-instance), then [submit a conditional request](administration.md#submit-a-conditional-request) with `intent=running`. [Verify the result](administration.md#verify-the-result). An equivalent request skips the patch. For a stale-request check, resubmit the original guarded patch as a server dry run after the new revision. The resource version test must fail. Use `kubectl auth can-i` with the verified configuration writer context and the correct namespaces to check patch access to the named control and delete access to the Application. Expect `no` for both. For a wrong binding, a provisioner can try a server dry-run create using a fresh, unused control name that deliberately mismatches the Application UID. Expect `invalid protected control binding` if the name no longer matches the UID. A transport error or unrelated denial leaves that check incomplete.

Set `DIAG_CONTEXT` to the authorized diagnostic reader with workload and Service access. [Delete the test instance](administration.md#delete-safely) and verify dependent cleanup. Then check for a [retained control](quickstart.md#check-for-a-retained-control) and use guarded administrator cleanup if needed. Revoke temporary grants before enabling verified scoped access.

For the [first deployment](quickstart.md#prepare-your-cluster-and-roles), the administrator prepares an empty Project namespace and a trusted client Pod with curl and network access. Give the diagnostic identity the verified client name and grant exec access only to that Pod. Use curl for the check. The grant also permits other commands in that client, so use a trusted identity. Include event and EndpointSlice reads for diagnosis. Then [deploy your first application](quickstart.md) with a trusted provisioner.

## Repeat the installation

Repeat only a proven complete installation. Keep writers isolated and use the same verified context, trust mode and original record. For supplied trust, use the same files. Record the manager identity before and after.

```sh
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system \
  get deployment paas-engine-operator \
  -o custom-columns=UID:.metadata.uid,GENERATION:.metadata.generation
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get pods \
  -l app.kubernetes.io/name=paas-engine-operator \
  -o 'custom-columns=UID:.metadata.uid,RESTARTS:.status.containerStatuses[0].restartCount'
```

Run `bash "$installer" "${args[@]}"` again. Expect `Bootstrap complete (repeat)`. The installer verifies all 11 bundle objects, the Secret and webhook, including the original UIDs and trust fingerprints. The manager generation, Pod UID and restart count should remain unchanged. Check any existing workload and [verify access again](#verify-access).

## Recover safely

> [!WARNING]
> On failure, keep writers isolated. Preserve working admission and inspect the target and actual inventory before attempting recovery. Never force an apply, replace trust or retry an uncertain write.

- **Wrong target or missing permission** · Recheck the trusted inventory and the exact grant. Stop on any foreign object or unverifiable identity.
- **Failed download or digest** · Verify the pinned source and expected hashes. Never change a trusted value to match a download.
- **Trust mismatch or expiry** · Check issuer, chain, DNS name, validity and key pairing. For expired evaluation trust, use a new authorized disposable target. For supplied trust, see [administrator-managed rotation](../../../modules/operator/config/webhook/README.md). The installer never rotates trust.
- **Pending Pod or unready manager** · Check scheduling, registry access, registration and cache synchronization. Inspect the relevant Pod events and redacted manager logs.
- **Local TLS succeeds but admission fails** · Check the API server route, Service endpoints, registration and CA. Restore the trusted serving path with fail-closed enforcement intact.
- **Interrupted or partial setup** · Verify what exists. A missing record cannot authorize adoption. A partial installation requires administrator recovery or a fresh authorized disposable target.

**Never use `kubectl delete -f install.yaml` to uninstall.** It would remove shared CRDs and the namespace. Follow the [removal policy](../../papers/yellow-paper.md#operational-scope-and-installation) to isolate writers and unregister admission before removing the backend.

## Local extensions

For maintainers, use the verified `install.yaml` or reviewed local Kustomize inputs. Avoid mutable branch overlays. Future routing, application HTTPS, issuer settings, monitoring and multiple managers need separate validation, watches and permissions. The evaluation covers a single manager and internal Services.

## Manager security

The manager uses a dedicated ServiceAccount, a read-only root filesystem, UID and GID 65532, no privilege escalation and the runtime default seccomp profile. Protect the serving Secret and projected credentials. Restrict access to `/healthz` and `/readyz` on Pod port 8081 and to admission on 9443. These endpoints serve the Operator.

See the [technical installation rules](../../papers/appendices/adr/0004-evaluation-installer.md) for trust and recovery details. The [release installer](https://github.com/mirzawho/paas-engine/issues/69) is future work.
