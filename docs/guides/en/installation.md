# Install the Operator baseline

Use this guide to install the **S02 candidate** on a fresh, disposable Kubernetes cluster. You’ll finish with a ready Operator and proof that the API server accepts an authorized Application and rejects an unauthorized one.

The [installation run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) tested single-node kind clusters running Kubernetes 1.37.0 on Linux amd64 and arm64. This is a manual installation for evaluation. The convenience installer and final release are future work.

[Prepare the cluster](#prepare-the-cluster) · [Get the bundle](#get-the-bundle) · [Install](#install-in-order) · [Verify access](#verify-access) · [Recover](#recover-safely)

## Prepare the cluster

Use a trusted cluster administrator account. Keep Project writers disabled until all checks pass. The bundle installs two custom resource definitions (CRDs), a manager and its permissions. Without the admission webhook, the CRDs alone cannot enforce the writing rules.

- Use Bash, kubectl, jq, OpenSSL with `verify -verify_hostname`, curl and standard shell utilities. Keep loopback port 19443 free.
- Allow the nodes to pull the pinned image from GHCR. The API server needs a route to the admission Service on port 443, which forwards to the manager on 9443. Allow the manager to reach the API server. No local build, cert-manager or monitoring CRDs are needed.
- Allow the administrator to create and update the bundle resources, manage the serving Secret and webhook registration, read Pods and EndpointSlices, and forward a Pod port. Arrange separate test identities for provisioning and configuration. Use a trusted administrator with impersonation permission for the ServiceAccount checks.
- Use a clean target or the same installation with the same trust. Check existing cluster-scoped objects and `paas-engine-system` against the bundle. Stop on any foreign resource or uncertain ownership.

Set `INSTALL_CONTEXT` to the approved disposable context in your protected kubeconfig. Run the following in your Bash session. Compare the endpoint, cluster CA and identity with your trusted inventory. Check the server version and node readiness. Stop if anything differs.

```sh
export INSTALL_CONTEXT=your-disposable-context
kubectl --context "$INSTALL_CONTEXT" config view --minify -o jsonpath='{.clusters[0].cluster.server}{"\n"}'
kubectl --context "$INSTALL_CONTEXT" config view --minify --flatten --raw \
  -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' |
  openssl base64 -d -A | openssl x509 -noout -fingerprint -sha256
kubectl --context "$INSTALL_CONTEXT" auth whoami
kubectl --context "$INSTALL_CONTEXT" version
kubectl --context "$INSTALL_CONTEXT" get nodes
```

The fingerprint command selects only the public CA from the kubeconfig. For a CA bundle, compare the full set of trusted certificates with your inventory. Never paste a raw kubeconfig, tokens or keys into a report.

### Why the webhook needs a certificate

Before storing an Application or ApplicationControl create or update, Kubernetes asks the webhook to check the request. The API server uses TLS to verify that it reached the intended webhook. This connection protects admission. It has no effect on application HTTPS.

As administrator, generate and protect the serving private key under your site’s key policy. Send a certificate signing request to your trusted issuer, keeping the key private. The issuer supplies the signed certificate and public CA bundle. Store all three files in a protected directory outside the bundle and set `ADMISSION_DIR` to its absolute path.

| File | Purpose |
| --- | --- |
| `tls.crt` | Serving certificate for `paas-engine-webhook.paas-engine-system.svc`, including required intermediates. |
| `tls.key` | Matching private key. Keep it out of source control, logs and the bundle. |
| `ca.crt` | Public trust bundle for the serving certificate. The API server receives this bundle in the webhook registration. |

The installation step below puts the files in a protected Secret for the manager. Keep the issuing CA’s private key separate.

## Get the bundle

Sign in to GitHub with repository read access. Download [artifact 18259119679](https://github.com/mirzawho/paas-engine/actions/runs/52799095340/artifacts/18259119679) from run **52799095340**, attempt 1. It contains one file, `install.yaml`, from revision `038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9`.

The [image metadata](https://github.com/mirzawho/paas-engine/actions/runs/52782599394/artifacts/18255334127) identifies the `dev` build from `b389d3d5203b94748758db5dfb1c67d8f9bdf37736c26a63886a2ef631ee86f6`.

Both the bundle and the image metadata are retained for 30 days. GitHub lists January 29, 2027 as the expiry date for both. If the bundle is unavailable, stop and request a reviewed copy. Do not substitute a file from a branch.

The image reference below pins the multi-platform index. The checksum covers the extracted file, not the ZIP archive.

From the directory containing the extracted file, set these values. Replace the certificate directory with your own. Compare the printed SHA-256 with `INSTALL_SHA256` before proceeding.

```sh
export INSTALL_FILE="$PWD/install.yaml"
export INSTALL_SHA256=b70f13c64574e3bc521439e534bce4abe84016878459fcf45938012a5553d667
export INSTALL_IMAGE=ghcr.io/mirzawho/paas-engine-operator@sha256:0be5cb0baf0d26daa2e8721d0ea7c58d1328ffb66c31a40c44aaee425a7f0774
export ADMISSION_DIR=/path/to/private/admission
openssl dgst -sha256 -r "$INSTALL_FILE"
```

## Install in order

Copy the entire Bash block below to a local file named `install-baseline.bash`. Run `bash install-baseline.bash` in the session with the five exported values. Stop on any error and keep writers disabled.

1. Check the checksum, image, certificate and permissions. Create the namespace first so the API server can dry-run namespaced resources.
2. Apply the bundle and supply the serving Secret. The registration is still inactive data in a ConfigMap.
3. Check the running manager and its Service endpoint. The Service publishes not-ready addresses during bootstrap. The local port-forward checks serving TLS, not admission from the API server.
4. Register the webhook with the public CA and `failurePolicy: Fail`. Only now wait for readiness. Waiting earlier would deadlock because readiness requires the live registration.

```bash
set -euo pipefail
: "${INSTALL_CONTEXT:?}" "${INSTALL_FILE:?}" "${INSTALL_SHA256:?}" "${INSTALL_IMAGE:?}" "${ADMISSION_DIR:?}"
ns=paas-engine-system
manager=paas-engine-operator
dns=paas-engine-webhook.$ns.svc
k() { kubectl --context "$INSTALL_CONTEXT" -n "$ns" "$@"; }
apply() { k apply --server-side --field-manager=paas-engine-install "$@"; }
test "$(openssl dgst -sha256 -r "$INSTALL_FILE" | cut -d' ' -f1)" = "$INSTALL_SHA256"
[[ $INSTALL_IMAGE =~ ^ghcr.io/mirzawho/paas-engine-operator@sha256:[0-9a-f]{64}$ ]]
openssl verify -CAfile "$ADMISSION_DIR/ca.crt" -untrusted "$ADMISSION_DIR/tls.crt" \
  -verify_hostname "$dns" "$ADMISSION_DIR/tls.crt"
test "$(openssl x509 -in "$ADMISSION_DIR/tls.crt" -pubkey -noout)" = \
  "$(openssl pkey -in "$ADMISSION_DIR/tls.key" -pubout)"
test "$(k auth can-i create validatingwebhookconfigurations.admissionregistration.k8s.io)" = yes
test "$(k auth can-i create pods --subresource=portforward)" = yes
documents=$(k create --dry-run=client -f "$INSTALL_FILE" -o json | jq -s '
  [.[] | if .kind == "List" then .items[] else . end]')
jq -e --arg image "$INSTALL_IMAGE" '
  length == 11 and ([.[] | select(.kind=="Deployment") |
    .spec.template.spec.containers[0].image] == [$image]) and
  all(.[]; .kind != "Secret" and .kind != "ValidatingWebhookConfiguration")
' <<<"$documents" >/dev/null
jq -ce '.[] | select(.kind=="Namespace" and .metadata.name=="paas-engine-system")' \
  <<<"$documents" | apply -f -
apply --dry-run=server -f "$INSTALL_FILE"
apply -f "$INSTALL_FILE"
k wait --for=condition=Established --timeout=90s \
  crd/applications.paas.mhmirzaei.ir crd/applicationcontrols.paas.mhmirzaei.ir
ca=$(openssl base64 -A -in "$ADMISSION_DIR/ca.crt")
secret=paas-engine-webhook-tls
if [[ -z $(k get secret "$secret" --ignore-not-found -o name) ]]; then
  k create secret generic "$secret" --from-file="tls.crt=$ADMISSION_DIR/tls.crt" \
    --from-file="tls.key=$ADMISSION_DIR/tls.key" --from-file="ca.crt=$ADMISSION_DIR/ca.crt"
fi
test "$(k get secret "$secret" -o 'jsonpath={.data.ca\.crt}')" = "$ca"
selector=app.kubernetes.io/name=$manager
for attempt in {1..60}; do
  pod=$(k get pods -l "$selector" -o json | jq -r '
    [.items[] | select(.metadata.deletionTimestamp==null)] |
    if length==1 then .[0].metadata.name else "" end')
  if [[ -n $pod ]]; then break; fi
  sleep 1
done
test -n "$pod"
k wait --for=jsonpath='{.status.phase}'=Running "pod/$pod" --timeout=120s
uid=$(k get "pod/$pod" -o jsonpath='{.metadata.uid}')
for attempt in {1..30}; do
  if k get endpointslices -l kubernetes.io/service-name=paas-engine-webhook -o json |
    jq -e --arg uid "$uid" 'any(.items[].endpoints[]; .targetRef.uid==$uid and .conditions.ready==true)' >/dev/null; then
    break
  fi
  sleep 1
done
k get endpointslices -l kubernetes.io/service-name=paas-engine-webhook -o json |
  jq -e --arg uid "$uid" 'any(.items[].endpoints[]; .targetRef.uid==$uid and .conditions.ready==true)' >/dev/null
kubectl --context "$INSTALL_CONTEXT" -n "$ns" port-forward --address 127.0.0.1 "pod/$pod" 19443:9443 >/dev/null &
forward=$!
trap 'kill "$forward" 2>/dev/null || true' EXIT
curl -sS --retry 20 --retry-connrefused --retry-delay 1 --max-time 4 \
  --cacert "$ADMISSION_DIR/ca.crt" --noproxy '*' --resolve "$dns:19443:127.0.0.1" \
  "https://$dns:19443/validate" -o /dev/null
kill "$forward"
trap - EXIT
registration=$(jq -ce --arg ca "$ca" '
  .[] | select(.kind=="ConfigMap" and .metadata.name=="paas-engine-admission") |
  .data["registration.json"] | fromjson |
  select(.kind=="ValidatingWebhookConfiguration" and .metadata.name=="paas-engine-webhook"
    and (.webhooks|length)==1 and .webhooks[0].failurePolicy=="Fail") |
  .webhooks[0].clientConfig.caBundle=$ca' <<<"$documents")
resource=validatingwebhookconfiguration/paas-engine-webhook
if [[ -z $(k get "$resource" --ignore-not-found -o name) ]]; then
  printf '%s\n' "$registration" | k create --dry-run=server -f -
  printf '%s\n' "$registration" | k create -f -
fi
k get "$resource" -o json | jq -e --argjson policy "$registration" '
  [.webhooks[] | del(.matchPolicy, .objectSelector, .namespaceSelector)] == $policy.webhooks and
  all(.webhooks[]; (.matchPolicy=="Equivalent" or .matchPolicy=="Exact") and
    (.objectSelector // {})=={} and (.namespaceSelector // {})=={})
' >/dev/null
k rollout status "deployment/$manager" --timeout=120s
k get "pod/$pod" -o json | jq -e --arg image "$INSTALL_IMAGE" '
  .spec.serviceAccountName=="paas-engine-operator" and .spec.containers[0].image==$image and
  .status.containerStatuses[0].ready==true and (.status.containerStatuses[0].imageID|length)>0'
```

## Verify access

The script ends with a ready manager Pod, the pinned image, a nonempty runtime image ID and the `paas-engine-operator` ServiceAccount. A successful TLS handshake alone cannot prove that Kubernetes can reach the webhook or that authorization works.

**Check permissions.** Have the administrator prepare an empty, authorized test Project namespace named `project-demo`. Use the administrator context to check the installed identity. The first two answers must be `yes`, the last two `no`. A denied permission returns a nonzero exit code. Distinguish a real `no` from a failed impersonation request. Compare the full [cluster role](../../../modules/operator/config/rbac/role.yaml) and [system role](../../../modules/operator/config/rbac/system/role.yaml) with their live bindings.

```sh
sa=system:serviceaccount:paas-engine-system:paas-engine-operator
kubectl --context "$INSTALL_CONTEXT" auth can-i --as="$sa" create deployments.apps -n project-demo
kubectl --context "$INSTALL_CONTEXT" auth can-i --as="$sa" get applicationcontrols.paas.mhmirzaei.ir -n paas-engine-system
kubectl --context "$INSTALL_CONTEXT" auth can-i --as="$sa" patch applicationcontrols.paas.mhmirzaei.ir -n paas-engine-system
kubectl --context "$INSTALL_CONTEXT" auth can-i --as="$sa" get secrets -n paas-engine-system
```

**Check admission.** Confirm both contexts point to the same verified cluster. The administrator must have create permission but lack the `paas-engine:provisioners` group. Set `PROVISION_CONTEXT` to a different trusted identity with that group and permission to create Applications there. Use the [minimal sample](../../../modules/operator/config/samples/application_minimal.yaml) from the reviewed repository checkout.

From the repository root, run these commands separately. The first must fail with `writer role required`. The second must report a server dry-run creation. A generic RBAC denial, connection error or unexpected success fails the check. Neither request should persist an Application.

```sh
kubectl --context "$INSTALL_CONTEXT" -n project-demo create --dry-run=server -f modules/operator/config/samples/application_minimal.yaml
kubectl --context "$PROVISION_CONTEXT" -n project-demo create --dry-run=server -f modules/operator/config/samples/application_minimal.yaml
```

Check the manager logs for authorization errors. Keep writers disabled until the checks pass and access is scoped to the intended identities. Next, follow [administrative provisioning](administration.md) to create an Application and bind explicit intent to its UID. For a web workload, verify current readiness and an HTTP response through the internal Service.

## Repeat the installation

Use the same verified bundle, context and certificates. Before and after running `bash install-baseline.bash` again, compare the 11 object UIDs, manager generation, Pod UID and restart count. The Secret and webhook must also retain their identities. A repeat should not trigger a rollout. Recheck readiness and admission.

```sh
kubectl --context "$INSTALL_CONTEXT" get -f "$INSTALL_FILE" -o custom-columns=KIND:.kind,NAME:.metadata.name,UID:.metadata.uid
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get deployment paas-engine-operator -o custom-columns=GENERATION:.metadata.generation
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get pods -l app.kubernetes.io/name=paas-engine-operator -o custom-columns=UID:.metadata.uid,RESTARTS:.status.containerStatuses[0].restartCount
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get secret paas-engine-webhook-tls -o jsonpath='{.metadata.uid}{"\n"}'
kubectl --context "$INSTALL_CONTEXT" get validatingwebhookconfiguration paas-engine-webhook -o jsonpath='{.metadata.uid}{"\n"}'
```

## Recover safely

| Symptom | What to check before retrying |
| --- | --- |
| Missing tool, forbidden operation or unknown context | Check the tool versions, cluster identity and exact permission. Ask the administrator to correct the scoped grant. |
| Checksum or image mismatch | Check the run, artifact and extracted file. Obtain a verified copy. Never change the expected digest to match a download. |
| Certificate or hostname failure | Check expiry, DNS identity, chain, key pair and trusted CA. Use the [rotation procedure](../../../modules/operator/config/webhook/README.md) for an existing installation. |
| Pod pending or image pull failure | Check Pod events, node capacity, architecture and registry access. Confirm the Secret exists without dumping its contents. |
| TLS works locally but admission times out | Check the Service endpoints, API server route, CA bundle and registration. Restore the trusted serving path with fail-closed enforcement intact. |
| Manager stays unready | Check the registration first, then cache synchronization, certificate validity and manager logs. A running Pod alone is insufficient. |

Inspect only the affected resources. Redact diagnostics before sharing them.

```sh
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get pods,endpointslices
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system get events --sort-by=.lastTimestamp
kubectl --context "$INSTALL_CONTEXT" -n paas-engine-system logs deployment/paas-engine-operator --tail=40
```

Never switch to fail-open. **Never run `kubectl delete -f install.yaml` to uninstall.** It would remove shared CRDs and the namespace. Quiesce and revoke writers, preserve the namespace and data, and unregister admission before removing the backend. Follow the [removal policy](../../papers/yellow-paper.md#operational-scope-and-installation).

## Local extensions

Use a verified copy of `install.yaml` or local Kustomize sources. Do not fetch mutable overlays from a branch. Future changes must update the same bundle and its tests. Ingress class, optional application TLS and issuer settings need their own validation, watches and permissions. Multiple managers require verified leader election and high availability. These options are outside the baseline.

## Manager security

The manager runs as UID and GID 65532 with a read-only root filesystem, no privilege escalation, no added capabilities and the runtime default seccomp profile. Its only configured file path is the admission certificate directory. The serving Secret and projected ServiceAccount credentials mount read-only. The manager needs its own API token. Workload token policy is separate. Protect the Secret and keep credentials out of support artifacts.

Restrict access to health and readiness on Pod port 8081 and to admission on port 9443. The manifest alone does not isolate the network. Metrics, profiling and a diagnostic listener are unavailable in this baseline. Future metrics require authenticated HTTPS and an authorized reader.

The manager requests 100m CPU and 128 MiB memory, with limits of 500m and 256 MiB. These starting values are independent of Application resources. Use load-test evidence before revising them. They do not guarantee capacity or availability. The 40-second grace period exceeds the default 30-second shutdown timeout. A stalled shutdown fails after that timeout plus one second. Normal shutdown allows up to half a second for the final log.

The disposable fixture checks missing certificate startup failure and read-only mounts. It correlates active Application and control watch IDs with completion after manager shutdown and checks the clean shutdown log. Only the fixture needs administrative access to API server audit metadata. It discards its temporary files. The manager needs neither audit nor metrics access.
