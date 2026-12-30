#!/usr/bin/env bash
# Run only on a fresh native CI runner. This fixture uses temporary RBAC identities.
set -euo pipefail
umask 077
dir=$(mktemp -d)
cluster="image-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}"
ns=paas-engine-system
manager=paas-engine-operator
export KUBECONFIG="$dir/config"
k() { kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n "$ns" "$@"; }
cleanup() {
  kind delete cluster --name "$cluster" --kubeconfig "$KUBECONFIG"
  rm -rf -- "$dir"
}
test -z "$(kind get clusters)"
trap cleanup EXIT
kind create cluster --name "$cluster" --image "$NODE_IMAGE" --kubeconfig "$KUBECONFIG" --wait 120s
test "$(kubectl --kubeconfig "$KUBECONFIG" config current-context)" = "kind-$cluster"
k wait --for=condition=Ready node --all --timeout=90s
k get nodes -o json | jq -e --arg arch "$ARCH" 'all(.items[]; .status.nodeInfo.architecture == $arch and .status.nodeInfo.kubeletVersion == "v1.37.0")'
kind load docker-image "$IMAGE" --name "$cluster"
k create namespace "$ns"
export PAAS_RBAC_FIXTURE_UID=$(k get namespace "$ns" -o jsonpath='{.metadata.uid}')
test -n "$PAAS_RBAC_FIXTURE_UID"
k create -k config/crd
# The API server counts all clients, including Kubernetes controllers.
# Compare the two resource gauges around the manager's lifetime.
active_watches() {
  k get --raw /metrics | awk '
    /^apiserver_longrunning_requests[{]/ && /group="paas[.]mhmirzaei[.]ir"/ && /verb="WATCH"/ {
      if ($0 ~ /resource="applications"/) apps += $NF
      if ($0 ~ /resource="applicationcontrols"/) controls += $NF
    }
    END { print apps+0, controls+0 }'
}
baseline=$(active_watches)
echo "Watch baseline before manager startup: $baseline"
k create -f config/rbac/service_account.yaml
k create -f config/rbac/role.yaml -f config/rbac/system/role.yaml -f config/rbac/role_binding.yaml
dns="paas-engine-webhook.$ns.svc"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=$dns" -addext "subjectAltName=DNS:$dns" \
  -keyout "$dir/tls.key" -out "$dir/tls.crt" 2>"$dir/openssl.log"
k create secret generic paas-engine-webhook-tls --from-file="$dir/tls.crt" --from-file="$dir/tls.key" --from-file="ca.crt=$dir/tls.crt"
k create -f config/webhook/service.yaml
k kustomize config/manager | k create --validate=false --dry-run=client -f - -o json | jq --arg image "$IMAGE" '
  .spec.template.spec.containers[0] |= (.image = $image | .imagePullPolicy = "Never")' | k create -f -
# Wait for the Deployment to create a Pod before selecting it.
for attempt in {1..30}; do
  pod=$(k get pod -l app.kubernetes.io/name="$manager" -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)
  if [[ -n "$pod" ]]; then break; fi
  sleep 1
done
test -n "$pod"
k wait --for=jsonpath='{.status.phase}'=Running pod -l app.kubernetes.io/name="$manager" --timeout=90s
k port-forward pod/"$pod" 19443:9443 >"$dir/forward.log" 2>&1 &
forward=$!
curl --silent --show-error --retry 20 --retry-connrefused --retry-delay 1 --max-time 4 --cacert "$dir/tls.crt" --noproxy '*' \
  --resolve "$dns:19443:127.0.0.1" "https://$dns:19443/validate" -o /dev/null
kill "$forward"
go run ./tests/image "$dir/tls.crt" | k create -f -
k rollout status deployment/"$manager" --timeout=120s
k logs "$pod" | jq -Rse --arg sha "$GIT_COMMIT" --arg arch "$ARCH" --arg date "$BUILD_DATE" \
  'split("\n") | map(fromjson? | select(type == "object")) | any(.[]; .msg == "starting manager" and .build.gitCommit == $sha and .build.arch == $arch and .build.buildDate == $date and .build.version == "dev")'
k create namespace project-demo
if kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo create --dry-run=server -f config/samples/application_minimal.yaml 2>"$dir/denial"; then
  echo 'Expected admission to reject a user without the provisioner role' >&2
  exit 1
fi
grep -q 'writer role required' "$dir/denial"
# Scope the provisioner to test objects. Admission still checks its group.
kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo create role admission-provisioner --verb=create,get,delete --resource=applications.paas.mhmirzaei.ir
kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo create rolebinding admission-provisioner --role=admission-provisioner --group=paas-engine:provisioners
k create role admission-provisioner --verb=create,get --resource=applicationcontrols.paas.mhmirzaei.ir
k create rolebinding admission-provisioner --role=admission-provisioner --group=paas-engine:provisioners
kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo create role admission-writer --verb=get,patch --resource=applications.paas.mhmirzaei.ir
kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo create rolebinding admission-writer --role=admission-writer --group=paas-engine:configuration-writers
# Only this freshly created cluster issues short-lived, group-bound test identities.
# Kubernetes ServiceAccount tokens cannot carry the custom admission groups.
for actor in provisioners configuration-writers management; do
  request="fixture-$actor"
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$request/O=paas-engine:$actor" \
    -keyout "$dir/$actor.key" -out "$dir/$actor.csr" 2>"$dir/openssl.log"
  jq -n --arg name "$request" --arg request "$(base64 -w0 "$dir/$actor.csr")" '
    {apiVersion:"certificates.k8s.io/v1",kind:"CertificateSigningRequest",metadata:{name:$name},
     spec:{request:$request,signerName:"kubernetes.io/kube-apiserver-client",expirationSeconds:600,usages:["client auth"]}}' | k create -f -
  k certificate approve "$request"
  k wait --for=jsonpath='{.status.certificate}' csr/"$request" --timeout=45s
  k get csr "$request" -o jsonpath='{.status.certificate}' | base64 -d > "$dir/$actor.crt"
done
PAAS_RBAC_E2E_CONTEXT="kind-$cluster" go test -v -tags=e2e ./tests/e2e -run 'TestOperatorRBACPositive|TestOperatorRBACNegative|TestOwnerReferenceAuthorization|TestOperatorSecurityContext|TestOperatorReadOnlyFilesystem|TestOperatorDebugExposure' -count=1 -timeout=15m
k delete validatingwebhookconfiguration paas-engine-webhook
k logs -f "$pod" >"$dir/manager.log" &
logs=$!
before=$(active_watches)
read -r apps controls <<<"$before"
read -r initial_apps initial_controls <<<"$baseline"
test "$apps" -gt "$initial_apps"
test "$controls" -gt "$initial_controls"
echo "Active watches before termination: applications=$apps applicationcontrols=$controls"
k scale deployment/"$manager" --replicas=0
k wait --for=delete pod/"$pod" --timeout=60s
wait "$logs"
grep -q 'manager stopped after cancellation' "$dir/manager.log"
for attempt in {1..20}; do
  remaining=$(active_watches)
  read -r remaining_apps remaining_controls <<<"$remaining"
  if [[ "$remaining_apps" -lt "$apps" && "$remaining_controls" -lt "$controls" ]]; then break; fi
  sleep 1
done
echo "Active watches after termination: applications=$remaining_apps applicationcontrols=$remaining_controls"
test "$remaining_apps" -lt "$apps"
test "$remaining_controls" -lt "$controls"
echo 'Manager stopped cleanly and API watches closed'
