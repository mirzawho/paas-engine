# Install the Operator baseline

Use a fresh disposable Kubernetes 1.37.0 cluster with a trusted administrator and a working API server route to the admission Service. The baseline uses one manager in `paas-engine-system`, two namespaced CRDs and a single protected admission endpoint. It needs no certificate controller, monitoring CRDs or local Operator build. The candidate runs in the tested Linux environments. Keep Project writers disabled until the checks below pass.

**Installation only. Never run `kubectl delete -f install.yaml` to uninstall.** That would remove shared CRDs and the namespace. Quiesce and revoke writers, preserve the namespace and data, and unregister admission before removing the serving backend. See the [removal policy](../../papers/yellow-paper.md#operational-scope-and-installation).

## Verify the inputs

Obtain the single `install.yaml` from the reviewed CI artifact and compare its SHA256 with the verified run. Set `INSTALL_FILE`, `INSTALL_SHA256`, `INSTALL_CONTEXT` and `INSTALL_IMAGE` to the verified file, hexadecimal checksum, explicitly authorized context and full image reference. Use Bash, kubectl, jq, openssl and curl. Review the cluster endpoint, CA, administrator identity and any existing objects first. Use a clean target or the same installation with the same trust. Stop if resources belong to another installation.

Set `ADMISSION_DIR` to a protected directory containing `tls.crt`, `tls.key` and `ca.crt` from the administrator's trusted issuer. The serving certificate must cover `paas-engine-webhook.paas-engine-system.svc` and include the necessary intermediate certificates. The directory stays outside the bundle. Keep the key and kubeconfig private. Use a locally available port 19443 on loopback.

## Install in order

Run this block as a single Bash script. It first establishes the namespace so namespaced server dry-runs can succeed. The manifest includes the admission policy as inactive data. Only the verified local template and the installation's public CA are used to register the webhook. The Service publishes not-ready addresses during bootstrap. The manager must serve HTTPS before registration, and its readiness requires the matching fail-closed registration.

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

Check the actual installed ServiceAccount's allowed and denied operations. Before enabling ordinary writers, use a test Project namespace and the minimal example. A request using an administrator without the provisioner group must fail with `writer role required`. A separately authorized provisioner's server-side dry-run must succeed. Verify the manager logs for authorization failures. On any failure, keep writers disabled and restore the trusted serving path before proceeding.

Use the [administrative procedure](administration.md) to create the Application and the UID-bound control with separate identities. Confirm current-generation readiness and an actual HTTP response for the internal Service. Repeating the installation with identical inputs must retain resource identities and the manager Pod. Keep the existing Secret and registration. For certificate rotation follow the [admission procedure](../../../modules/operator/config/webhook/README.md).

## Local extensions

Use a verified local copy of `install.yaml` or the repository's local Kustomize sources. Later features must update this same bundle and its tests. Ingress class and optional TLS enablement and issuer settings require their corresponding validation, watches and permissions. Changes to manager replicas require verified leader election and HA behavior. These options are outside the current baseline. Do not fetch mutable overlays from a branch.

## Manager security

The manager runs as UID and GID
65532, with a read-only root filesystem, no privilege escalation or added
capabilities, and the runtime default seccomp profile. It uses no writable
runtime directory. The only configured file path is the admission certificate
directory. The manager reads the CA and serving files there. It exposes no
writable path setting. The disposable fixture checks a missing certificate
directory fails at startup and verifies the installed Pod has no writable
mounts. Its admission certificate Secret and the projected
ServiceAccount credentials are mounted read-only. The manager needs its own
ServiceAccount token for Kubernetes API access; workload token policy is
separate. Protect the admission Secret and do not copy credentials into logs or
support artifacts.

The manager serves health and readiness on Pod port 8081, and admission TLS on
port 9443 via the webhook ClusterIP Service. Restrict network access to these
internal endpoints using the cluster's network controls; the manifest does not
itself provide network isolation. Metrics and profiling listeners are disabled
in the baseline. Future metrics must use authenticated HTTPS and an authorized
reader. There is no supported diagnostic listener in this baseline.

The initial manager requests are 100m CPU and 128 MiB memory, with limits of
500m CPU and 256 MiB memory. The termination grace period is 40 seconds, above
the default 30-second manager shutdown timeout. If shutdown stalls, the
manager exits with a failure after the configured timeout plus one second.
It allows at most half a second for a final log after normal shutdown. These are conservative starting
values, not capacity or availability guarantees; revise them using load-test
evidence. The values are independent of workload resource quantities.

The disposable cluster records only watch audit metadata for the Operator
ServiceAccount. It verifies active Application and control requests immediately
before scaling the manager to zero. The same request IDs must complete after
shutdown, and the manager must emit its clean shutdown record. This uses
administrative access to the disposable API server log. The manager does not
require audit or metrics access. The fixture discards its temporary files.
