#!/usr/bin/env bash
# Run only on a fresh native CI runner. This fixture uses temporary RBAC identities.
set -euo pipefail
umask 077
source tests/image/preflight.sh
if [[ -n ${INSTALL_FILE:-} || -n ${INSTALL_SHA256:-} ]]; then
  verify_bundle
else
  test "${GIT_COMMIT:?}" = "$(git rev-parse HEAD)"
fi
security_suite='TestOperatorRBACPositive|TestOperatorRBACNegative|TestOwnerReferenceAuthorization|TestOperatorSecurityContext|TestOperatorReadOnlyFilesystem|TestOperatorDebugExposure'
bundle_suite='TestBundleInstall|TestNewNamespace|TestUnsupportedFieldRejected|TestBundleOwnership'
verify_tests "$security_suite"
if [[ -n ${INSTALL_FILE:-} ]]; then
  verify_tests "$bundle_suite"
elif [[ $IMAGE == ghcr.io/mirzawho/paas-engine-operator@sha256:* ]]; then
  verify_tests TestApplicationStopStart
fi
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
# Record only watch lifecycle metadata for the manager identity. Neither
# request bodies nor credentials are needed to correlate active requests.
cat >"$dir/audit.yaml" <<'EOF'
apiVersion: audit.k8s.io/v1
kind: Policy
omitStages: ["RequestReceived"]
rules:
  - level: Metadata
    users: ["system:serviceaccount:paas-engine-system:paas-engine-operator"]
    verbs: ["watch"]
    resources:
      - group: paas.mhmirzaei.ir
        resources: ["applications", "applicationcontrols"]
  - level: None
EOF
cat >"$dir/kind.yaml" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    extraMounts:
      - hostPath: $dir/audit.yaml
        containerPath: /etc/kubernetes/manager-audit.yaml
        readOnly: true
kubeadmConfigPatchesJSON6902:
  - group: kubeadm.k8s.io
    version: v1beta4
    kind: ClusterConfiguration
    patch: |
      - op: add
        path: /apiServer/extraArgs/-
        value: {name: audit-policy-file, value: /etc/kubernetes/manager-audit.yaml}
      - op: add
        path: /apiServer/extraArgs/-
        value: {name: audit-log-path, value: "-"}
      - op: add
        path: /apiServer/extraVolumes
        value:
          - name: manager-audit
            hostPath: /etc/kubernetes/manager-audit.yaml
            mountPath: /etc/kubernetes/manager-audit.yaml
            readOnly: true
            pathType: File
EOF
kind create cluster --config "$dir/kind.yaml" --name "$cluster" --image "$NODE_IMAGE" --kubeconfig "$KUBECONFIG" --wait 120s
test "$(kubectl --kubeconfig "$KUBECONFIG" config current-context)" = "kind-$cluster"
k wait --for=condition=Ready node --all --timeout=90s
k get nodes -o json | jq -e --arg arch "$ARCH" 'all(.items[]; .status.nodeInfo.architecture == $arch and .status.nodeInfo.kubeletVersion == "v1.37.0")'
if [[ $IMAGE != ghcr.io/mirzawho/paas-engine-operator@sha256:* ]]; then
  kind load docker-image "$IMAGE" --name "$cluster"
fi
# Only the disposable cluster receives this pinned nginx test image.
# Its two listeners exercise a real named-port rollout without app commands.
docker build --tag paas-engine/nginx-fixture:ports - <<'DOCKERFILE'
FROM nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652
RUN printf '%s\n' 'server { listen 8080; location / { return 200 "old-port"; } }' 'server { listen 9090; location / { return 200 "new-port"; } }' > /etc/nginx/conf.d/default.conf
DOCKERFILE
kind load docker-image paas-engine/nginx-fixture:ports --name "$cluster"
# Leave an observable graceful termination window for a Start during drain.
docker build --tag paas-engine/drain-fixture:v1 - <<'DOCKERFILE'
FROM nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652
STOPSIGNAL SIGTERM
ENTRYPOINT ["/bin/sh", "-ec", "nginx -g 'daemon off;' & server=$!; trap 'trap - TERM QUIT; sleep 8; kill -QUIT $server; wait $server; printf %s graceful-nginx-exit > /dev/termination-log; exit 0' TERM QUIT; wait $server"]
DOCKERFILE
kind load docker-image paas-engine/drain-fixture:v1 --name "$cluster"
docker build -t paas-engine/probe-fixture:v1 tests/e2e/probe-fixture
kind load docker-image paas-engine/probe-fixture:v1 --name "$cluster"
dns="paas-engine-webhook.$ns.svc"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=$dns" -addext "subjectAltName=DNS:$dns" \
  -keyout "$dir/tls.key" -out "$dir/tls.crt" 2>"$dir/openssl.log"
if [[ -n ${INSTALL_FILE:-} ]]; then
  k get crd -o json | jq -e 'all(.items[]; .spec.group != "cert-manager.io" and .spec.group != "monitoring.coreos.com")'
  echo 'No optional certificate or monitoring CRDs present'
  # Exercise the public download in an empty directory. Compare both files
  # with the reviewed checkout before invoking the standalone executable.
  bundle_module=$PWD
  export TMPDIR="$dir"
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
  cmp "$installer" "$bundle_module/../../scripts/install.sh"
  cmp application.yaml "$bundle_module/config/samples/application_minimal.yaml"
  admission_sample=$PWD/application.yaml
  cd "$bundle_module"
  # Keep the installer in the private download directory, outside the checkout.
  # Compare the selected endpoint, CA, administrator and UID with kind's own
  # config for this job's disposable cluster before using the selected context.
  smoke_install() (
    cd "$work"
    local target=$1 trust=$2 record=$dir/$1-record
    local config=$KUBECONFIG context=kind-$1
    local -a client=(kubectl --kubeconfig "$config" --context "$context")
    local -a args
    local uid file
    test "$("${client[@]}" config current-context)" = "$context"
    kind get kubeconfig --name "$target" >"$dir/expected-config"
    for file in "$config" "$dir/expected-config"; do
      kubectl --kubeconfig "$file" --context "$context" config view --raw --minify --flatten -o json |
        jq -ce '.clusters[0].cluster | select(."insecure-skip-tls-verify"!=true and .["certificate-authority-data"]!=null)' >"$file.endpoint"
    done
    cmp "$config.endpoint" "$dir/expected-config.endpoint"
    for file in "$dir/expected-config" "$config"; do
      kubectl --kubeconfig "$file" --context "$context" auth whoami -o json |
        jq -ceS '.status.userInfo | select(.username and .username!="system:anonymous")' >"$file.identity"
    done
    cmp "$dir/expected-config.identity" "$config.identity"
    uid=$(kubectl --kubeconfig "$dir/expected-config" --context "$context" \
      get namespace kube-system -o jsonpath='{.metadata.uid}')
    test -n "$uid"
    test "$("${client[@]}" get namespace kube-system -o jsonpath='{.metadata.uid}')" = "$uid"
    echo "Installer $trust: verified endpoint, CA, administrator and cluster UID outside the checkout"
    local INSTALL_CONTEXT=$context CLUSTER_UID=$uid INSTALL_RECORD=$record ADMISSION_DIR=$dir/trust
    local APP_NAMESPACE=project-demo
    if [[ $trust == supplied ]]; then
      args=(--context "$INSTALL_CONTEXT" --confirm-disposable
            --record "$INSTALL_RECORD" --cluster-uid "$CLUSTER_UID" --admission-dir "$ADMISSION_DIR")
    else
      args=(--context "$INSTALL_CONTEXT" --confirm-disposable
            --record "$INSTALL_RECORD" --cluster-uid "$CLUSTER_UID" --dev-local-ca)
    fi
    cp "$config" "$dir/unmodified"
    if bash "$installer" --context "missing-$target" --cluster-uid "$uid" --confirm-disposable \
      --record "$record" --dev-local-ca >"$dir/error" 2>&1; then exit 1; fi
    grep -q 'Keep writers isolated' "$dir/error"
    if bash "$installer" --context "$context" --cluster-uid 00000000-0000-0000-0000-000000000000 \
      --confirm-disposable --record "$record" --dev-local-ca >"$dir/error" 2>&1; then exit 1; fi
    grep -q 'Unexpected kube-system UID' "$dir/error"
    bash "$installer" "${args[@]}" --dry-run
    cmp "$config" "$dir/unmodified"
    test ! -e "$record"
    test -z "$("${client[@]}" get namespace "$ns" --ignore-not-found -o name)"
    bash "$installer" "${args[@]}"
    cp "$record" "$dir/first-record"
    # Confirm live manager readiness, image identity and registration.
    (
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
      registration=$(kubectl --context "$INSTALL_CONTEXT" get \
        validatingwebhookconfiguration paas-engine-webhook -o json)
      jq -e '.webhooks[0] | {rules,failurePolicy,service:.clientConfig.service}' \
        <<<"$registration"
      ca=$(jq -er '.webhooks[0].clientConfig.caBundle' <<<"$registration" |
        openssl base64 -A -d | openssl dgst -sha256 -r | cut -d' ' -f1)
      test "$ca" = "$(jq -er .caSHA256 "$INSTALL_RECORD")"
    ) >"$dir/status"
    grep -q 'paas-engine-operator' "$dir/status"
    grep -q 'paas-engine-webhook' "$dir/status"
    echo "Installer $trust: manager and registration checks passed"
    snapshot() {
      "${client[@]}" -n "$ns" get deployment "$manager" -o jsonpath='{.metadata.uid} {.metadata.generation}'
      "${client[@]}" -n "$ns" get pod -l app.kubernetes.io/name="$manager" -o json |
        jq -ce '.items | select(length==1) | .[0] | [.metadata.uid,.status.containerStatuses[0].restartCount]'
      "${client[@]}" -n "$ns" get secret paas-engine-webhook-tls -o json |
        jq -cS '[.metadata.uid,.data]' | sha256sum
      "${client[@]}" get validatingwebhookconfiguration paas-engine-webhook -o json |
        jq -ce '[.metadata.uid,.webhooks[0].failurePolicy] | select(.[1]=="Fail")'
    }
    snapshot >"$dir/before"
    bash "$installer" "${args[@]}"
    snapshot >"$dir/after"
    cmp "$dir/before" "$dir/after"
    cmp "$record" "$dir/first-record"
    jq -e '(.objects|length)==13 and (.caSHA256|length)==64 and (.leafSHA256|length)==64' "$record" >/dev/null
    printf 'Installer %s: verified same 11 objects, Secret, registration, trust, manager and Pod on repeat\n' "$trust"
    # Repeating without the original record must never adopt live objects.
    args[4]=$dir/absent-record
    if bash "$installer" "${args[@]}" >"$dir/error" 2>&1; then exit 1; fi
    # A fresh attempt sees the existing bindings before the namespace check.
    grep -q 'Unexpected role binding for the Operator or its groups' "$dir/error"
    test ! -e "$dir/absent-record"
    # A replaced identity must not permit adoption or a write.
    jq '.objects[0].uid="foreign"' "$record" >"$dir/mismatch"
    args[4]=$dir/mismatch
    if bash "$installer" "${args[@]}" >"$dir/error" 2>&1; then exit 1; fi
    grep -q "Installation identities, trust or resources changed" "$dir/error"
    jq '.leafSHA256=("0"*64)' "$record" >"$dir/mismatch"
    if bash "$installer" "${args[@]}" >"$dir/error" 2>&1; then exit 1; fi
    grep -q 'Installation identities, trust or resources changed' "$dir/error"
    if [[ $trust == supplied ]]; then
      args[4]=$record
      mkdir "$dir/other-trust"
      cp "$dir/trust/"* "$dir/other-trust/"
      cp "$dir/tls.crt" "$dir/other-trust/tls.crt"
      args[8]=$dir/other-trust
      if bash "$installer" "${args[@]}" >"$dir/error" 2>&1; then exit 1; fi
      grep -q 'Supplied trust differs: tls.crt' "$dir/error"
    fi
    cmp "$config" "$dir/unmodified"
    cmp "$record" "$dir/first-record"
    snapshot >"$dir/rejected"
    cmp "$dir/before" "$dir/rejected"
    echo 'Mismatched installation record rejected with identities intact'
    echo "Installer $trust: wrong UID, missing record and trust drift rejected without replacement"
    "${client[@]}" create namespace "$APP_NAMESPACE"
    # Exercise the actual admission route, independently of the local TLS check.
    local -a operator=(--as="system:serviceaccount:$ns:$manager" --as-group=system:serviceaccounts
      --as-group="system:serviceaccounts:$ns" --as-group=system:authenticated)
    "${client[@]}" -n "$ns" auth can-i get applicationcontrols.paas.mhmirzaei.ir "${operator[@]}" --quiet
    test "$("${client[@]}" -n "$ns" auth can-i get secrets "${operator[@]}" || true)" = no
    if "${client[@]}" -n project-demo create --dry-run=server -f "$admission_sample" 2>"$dir/denied"; then
      exit 1
    fi
    grep -q 'writer role required' "$dir/denied"
    (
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
    ) >"$dir/access"
    printf 'yes\nyes\nno\nno\n' | cmp - "$dir/access"
    echo "Installer $trust: verified admission denial and scoped Operator authorization"
  )

  # The supplied-certificate mode gets its own fresh, isolated cluster.
  mkdir "$dir/trust"
  openssl req -new -x509 -newkey rsa:3072 -nodes -days 7 -subj '/CN=Fixture admission CA' \
    -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign' \
    -keyout "$dir/issuer.key" -out "$dir/trust/ca.crt" 2>"$dir/openssl.log"
  openssl req -new -newkey rsa:3072 -nodes -subj "/CN=$dns" -keyout "$dir/trust/tls.key" \
    -out "$dir/request" 2>"$dir/openssl.log"
  printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature,keyEncipherment' \
    'extendedKeyUsage=serverAuth' "subjectAltName=DNS:$dns" >"$dir/extensions"
  openssl x509 -req -in "$dir/request" -CA "$dir/trust/ca.crt" -CAkey "$dir/issuer.key" \
    -set_serial 123 -days 5 -sha256 -extfile "$dir/extensions" -out "$dir/trust/tls.crt"
  rm -f "$dir/issuer.key"
  (
    export KUBECONFIG="$dir/supplied-config"
    supplied_cluster=$cluster-supplied
    test -z "$(kind get clusters | grep -Fx "$supplied_cluster" || true)"
    trap 'kind delete cluster --name "$supplied_cluster" --kubeconfig "$KUBECONFIG"' EXIT
    kind create cluster --name "$supplied_cluster" --image "$NODE_IMAGE" --kubeconfig "$KUBECONFIG" --wait 120s
    smoke_install "$supplied_cluster" supplied
  )
  smoke_install "$cluster" evaluation
  k get secret paas-engine-webhook-tls -o 'jsonpath={.data.ca\.crt}' | base64 -d >"$dir/ca.crt"
  export PAAS_RBAC_FIXTURE_UID=$(k get namespace "$ns" -o jsonpath='{.metadata.uid}')
  test -n "$PAAS_RBAC_FIXTURE_UID"
  go run ./tests/image "$dir/ca.crt" | jq -S '.webhooks' > "$dir/expected"
  k get validatingwebhookconfiguration paas-engine-webhook -o json |
    jq -S '[.webhooks[] | del(.matchPolicy, .objectSelector, .namespaceSelector)]' > "$dir/actual"
  cmp "$dir/expected" "$dir/actual"
  echo 'Installed bundle and live registration match the manager policy'
else
  k create namespace "$ns"
  export PAAS_RBAC_FIXTURE_UID=$(k get namespace "$ns" -o jsonpath='{.metadata.uid}')
  test -n "$PAAS_RBAC_FIXTURE_UID"
  k create -k config/crd
  k create -k config/rbac
  k create secret generic paas-engine-webhook-tls --from-file="$dir/tls.crt" --from-file="$dir/tls.key" --from-file="ca.crt=$dir/tls.crt"
  k create -f config/webhook/service.yaml
  k create --validate=false --dry-run=client -f config/manager/manager.yaml -o json | jq --arg image "$IMAGE" '
    .spec.template.spec.containers[0] |= (.image = $image |
      .imagePullPolicy = (if ($image | startswith("ghcr.io/mirzawho/paas-engine-operator@sha256:")) then "IfNotPresent" else "Never" end))' | k create -f -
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
fi
verify_manager() {
  pod=$(k get pods -l app.kubernetes.io/name="$manager" -o json | jq -er --arg image "$IMAGE" '
    .items | select(length == 1) | .[0] |
    select(.metadata.deletionTimestamp == null and .spec.containers[0].image == $image and
      .status.containerStatuses[0].ready == true) | .metadata.name')
  k logs "$pod" | jq -Rse --arg sha "$GIT_COMMIT" --arg arch "$ARCH" --arg date "$BUILD_DATE" --arg version "$VERSION" \
    'split("\n") | map(fromjson? | select(type == "object")) | any(.[]; .msg == "starting manager" and .build.gitCommit == $sha and .build.arch == $arch and .build.buildDate == $date and .build.version == $version)'
}
verify_manager
if [[ -z ${INSTALL_FILE:-} ]]; then k create namespace project-demo; fi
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
# The native job is capped at 30 minutes. Include the startup-probe
# failure budget and allow for signer backdating, then verify the result.
for actor in provisioners configuration-writers management; do
  request="fixture-$actor"
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$request/O=paas-engine:$actor" \
    -keyout "$dir/$actor.key" -out "$dir/$actor.csr" 2>"$dir/openssl.log"
  jq -n --arg name "$request" --arg request "$(base64 -w0 "$dir/$actor.csr")" '
    {apiVersion:"certificates.k8s.io/v1",kind:"CertificateSigningRequest",metadata:{name:$name},
     spec:{request:$request,signerName:"kubernetes.io/kube-apiserver-client",expirationSeconds:2400,usages:["client auth"]}}' | k create -f -
  k certificate approve "$request"
  k wait --for=jsonpath='{.status.certificate}' csr/"$request" --timeout=45s
  k get csr "$request" -o jsonpath='{.status.certificate}' | base64 -d > "$dir/$actor.crt"
  openssl x509 -in "$dir/$actor.crt" -noout -checkend 1800
done
export TEST_CONTEXT="kind-$cluster" TEST_DISPOSABLE=true OPERATOR_IMAGE="$IMAGE" PAAS_RBAC_E2E_CONTEXT="kind-$cluster"
run_checked() {
  "$@" | tee "$dir/result"
  if grep -Eq '^[[:space:]]*--- SKIP:' "$dir/result"; then
    echo 'Unexpected skipped workload test' >&2
    return 1
  fi
}
run_suite() {
  local suite=$1 timeout=$2
  GOTOOLCHAIN=go1.27.5 run_checked go test -v -tags=e2e ./tests/e2e -run "^($suite)$" -count=1 -timeout="$timeout"
}
run_suite "$security_suite" 15m
# Exercise the historical provisioning and recovery path with scoped identities.
(
  module=$PWD
  source tests/image/legacy.sh
  app=applications.paas.mhmirzaei.ir
  resource=applicationcontrols.paas.mhmirzaei.ir
  if [[ -n ${INSTALL_FILE:-} ]]; then
    cp "$admission_sample" "$dir/application.yaml"
  else
    cp config/samples/application_minimal.yaml "$dir/application.yaml"
  fi
  cp "$KUBECONFIG" "$dir/administration-config"
  export KUBECONFIG="$dir/administration-config"
  cd "$dir"
  for actor in provisioners configuration-writers management; do
    kubectl --kubeconfig "$KUBECONFIG" config set-credentials "$actor" \
      --client-certificate="$dir/$actor.crt" --client-key="$dir/$actor.key" >/dev/null
    kubectl --kubeconfig "$KUBECONFIG" config set-context "$actor" --cluster="kind-$cluster" --user="$actor" >/dev/null
  done
  PROVISION_CONTEXT=provisioners OBSERVE_CONTEXT=configuration-writers MANAGE_CONTEXT=management
  DIAG_CONTEXT="kind-$cluster"
  APP_NAMESPACE=project-demo APP_NAME=web
  kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" create --dry-run=server -f application.yaml
  if [[ -n ${INSTALL_FILE:-} ]]; then
    INSTALL_CONTEXT="kind-$cluster"
    if kubectl --context "$INSTALL_CONTEXT" -n "$APP_NAMESPACE" \
      create --dry-run=server -f application.yaml 2>denied.log; then
      exit 1
    fi
    grep -F 'writer role required' denied.log
    kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" \
      create --dry-run=server -f application.yaml
    echo 'Historical installer: denied and authorized server dry-runs passed'
  fi
  echo 'Provisioner dry-run passed after protected registration'
  provision_application stopped
  k create role fixture-lifecycle --verb=get,patch --resource=applicationcontrols.paas.mhmirzaei.ir --resource-name="$CONTROL_NAME"
  k create rolebinding fixture-lifecycle --role=fixture-lifecycle --group=paas-engine:management
  verify_lifecycle() {
    local generation=$1 ready=$2 stopped=$3 result
    for attempt in {1..60}; do
      result=$(current)
      if jq -e --argjson generation "$generation" --arg uid "$CONTROL_UID" --arg ready "$ready" --arg stopped "$stopped" '
        .generation as $appGen | $appGen == .observedGeneration and
        .observedControl == {uid:$uid, generation:$generation} and
        any(.conditions[]; .type == "Ready" and .observedGeneration == $appGen and .status == $ready) and
        any(.conditions[]; .type == "Stopped" and .observedGeneration == $appGen and .status == $stopped)
      ' <<<"$result" >/dev/null; then
        echo "Historical lifecycle: $result"
        return
      fi
      sleep 1
    done
    return 1
  }
  verify_lifecycle 1 False True
  if [[ -n ${INSTALL_FILE:-} ]]; then
    wait_for_request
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
    verify_lifecycle 1 False True
    echo 'Historical installer: denied replica update preserved the stored Application'
  fi
  for intent in running stopped stopped; do
    set_intent "$intent"
    generation=$(jq -er '.metadata.generation' <<<"$result")
    if [[ $intent == running ]]; then
      test "$generation" = 2
      verify_lifecycle "$generation" True False
    else
      test "$generation" = 3
      verify_lifecycle "$generation" False True
    fi
    wait_for_request
    verify_workload "$intent"
  done
  delete_application
  k delete rolebinding fixture-lifecycle
  k delete role fixture-lifecycle
  echo 'Historical lifecycle: provisioning, Start, Stop and repeated Stop passed'

  # Check the two-replica workload before the Go suite reuses its name.
  if [[ -n ${INSTALL_FILE:-} ]]; then
    CLIENT_POD=quickstart-client
    client() { kubectl --context "$DIAG_CONTEXT" -n project-demo "$@"; }
    client run "$CLIENT_POD" --restart=Never --overrides='{"spec":{"automountServiceAccountToken":false}}' \
      --image=nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652 --command -- sleep 600
    client wait --for=condition=Ready "pod/$CLIENT_POD" --timeout=120s
    APP_NAME=internal-web
    cp "$module/config/samples/application-internal.yaml" application.yaml
    provision_application running
    k create role fixture-quick --verb=get,patch --resource="$resource" --resource-name="$CONTROL_NAME"
    k create rolebinding fixture-quick --role=fixture-quick --group=paas-engine:management
    for attempt in {1..20}; do
      if kubectl --context "$MANAGE_CONTEXT" -n "$ns" auth can-i get "$resource/$CONTROL_NAME" --quiet; then break; fi
      sleep 1
    done
    wait_for_request
    jq -e '.generation==1 and .replicas==2' <<<"$status" >/dev/null
    verify_lifecycle 1 True False
    verify_http
    # Check a repeat with traffic-bearing replicas. The same Deployment,
    # Pods and Service must survive, and the live webhook must still reject.
    workload_snapshot() {
      client get deployments,replicasets,pods,services -o json |
        jq -ceS --arg uid "$APP_UID" '
          [.items[] | select(.metadata.labels["paas.mhmirzaei.ir/application-uid"]==$uid or
            any(.metadata.ownerReferences[]?; .uid==$uid)) |
            {kind, uid:.metadata.uid, generation:.metadata.generation, ip:.spec.clusterIP,
             restarts:.status.containerStatuses[0].restartCount}] |
          select((map(select(.kind=="Pod"))|length)==2 and
            any(.[]; .kind=="Deployment") and any(.[]; .kind=="Service")) | sort_by(.uid)'
    }
    workload_snapshot >"$dir/running"
    source_record="$dir/$cluster-record"
    cp "$source_record" "$dir/running-record"
    bash "$installer" --context "kind-$cluster" \
      --cluster-uid "$(jq -er .clusterUID "$source_record")" \
      --confirm-disposable --record "$source_record" --dev-local-ca
    cmp "$source_record" "$dir/running-record"
    workload_snapshot >"$dir/repeated"
    cmp "$dir/running" "$dir/repeated"
    verify_lifecycle 1 True False
    verify_http
    if client create --dry-run=server -f "$module/config/samples/application_minimal.yaml" 2>"$dir/denied"; then
      exit 1
    fi
    grep -q 'writer role required' "$dir/denied"
    echo 'Active repeat preserved workload, Service, HTTP and admission'
    change_replicas 3
    verify_lifecycle 1 True False
    status=$(current)
    confirmed "$request" <<<"$status"
    test "$(jq -r .replicas <<<"$status")" = 3
    if change_replicas 0 2>"$dir/rejection"; then exit 1; fi
    after=$(current)
    jq -e --argjson before "$status" '
      .uid == $before.uid and .generation == $before.generation and .replicas == 3' <<<"$after"
    confirmed "$request" <<<"$after"
    grep -q 'replicas' "$dir/rejection"
    kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" get "$app" "$APP_NAME" -o json |
      jq -e --arg uid "$APP_UID" '.metadata.uid == $uid and .metadata.generation == 2 and .spec.replicas == 3'
    verify_lifecycle 1 True False
    echo 'Historical workload: scaling and invalid update preservation passed'
    set_readiness /missing
    verify_lifecycle 1 False False
    observed_failure=false
    for attempt in {1..60}; do
      failed=$(client get pods -l "paas.mhmirzaei.ir/application-uid=$APP_UID" -o json |
        jq -r '.items[] | select(.spec.containers[0].readinessProbe.httpGet.path=="/missing" and
          .status.containerStatuses[0].ready==false) | .metadata.uid')
      if [[ -n $failed ]] && client get events --field-selector "involvedObject.uid=$failed" -o json |
        jq -e 'any(.items[]; .reason=="Unhealthy" and (.message | ascii_downcase | contains("readiness probe failed")))' >/dev/null; then
        observed_failure=true
        break
      fi
      sleep 1
    done
    test "$observed_failure" = true
    set_readiness /
    verify_lifecycle 1 True False
    verify_http
    echo 'Historical probes: failed readiness and recovery passed'
    intent=stopped
    set_intent "$intent"
    verify_lifecycle 2 False True
    wait_for_request
    verify_workload stopped
    change_replicas 1
    verify_lifecycle 2 False True
    wait_for_request
    verify_workload stopped
    intent=running
    set_intent "$intent"
    verify_lifecycle 3 True False
    wait_for_request
    verify_workload running
    test "$(jq -r .replicas <<<"$status")" = 1
    verify_http
    echo 'Historical lifecycle: drain, stopped edit and latest settings on Start passed'
    delete_application
    client wait --for=delete "$app/$APP_NAME" --timeout=90s
    client wait --for=delete deployments,replicasets,pods -l "paas.mhmirzaei.ir/application-uid=$APP_UID" --timeout=90s
    client get services -o json | jq -e --arg uid "$APP_UID" 'all(.items[].metadata.ownerReferences[]?; .uid != $uid)'
    # A control has no cross-namespace owner reference. Only the isolated
    # administrator can clean up a proven orphan with UID and version guards.
    retained=$(k get "$resource" "$CONTROL_NAME" --ignore-not-found -o name)
    if [[ -n $retained ]]; then
      echo 'Historical workload: retained control requires explicit cleanup'
      if delete_orphan wrong; then exit 1; fi
      delete_orphan "$CONTROL_UID"
    fi
    remaining=$(k get "$resource" "$CONTROL_NAME" --ignore-not-found -o name)
    test -z "$remaining"
    client delete pod "$CLIENT_POD" --timeout=90s
    k delete rolebinding fixture-quick
    k delete role fixture-quick
    echo 'Historical workload: running nginx, current readiness, internal HTTP, invalid update and cleanup passed'
  fi
)
if [[ -n ${INSTALL_FILE:-} ]]; then
  run_suite "$bundle_suite" 10m
  run_checked make test-e2e
elif [[ $IMAGE == ghcr.io/mirzawho/paas-engine-operator@sha256:* ]]; then
  run_suite TestApplicationStopStart 15m
else
  run_checked make test-e2e
fi
# Lifecycle tests restart the manager. Verify the replacement before
# correlating shutdown with the live watches.
k rollout status deployment/"$manager" --timeout=120s
verify_manager
k delete validatingwebhookconfiguration paas-engine-webhook
k logs -f "$pod" >"$dir/manager.log" &
logs=$!
# ResponseStarted identifies a live API request. Match its audit ID to
# ResponseComplete after SIGTERM, excluding unrelated controller watches.
audit_watches() {
  kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n kube-system logs "kube-apiserver-$cluster-control-plane" | jq -Rc '
    fromjson? | select(type=="object" and .verb=="watch" and
    .user.username=="system:serviceaccount:paas-engine-system:paas-engine-operator" and
    .objectRef.apiGroup=="paas.mhmirzaei.ir") |
    {id:.auditID,resource:.objectRef.resource,stage,at:.stageTimestamp}'
}
audit_watches > "$dir/watches"
jq -se '
  [group_by(.id)[] | select(any(.[]; .stage=="ResponseStarted") and
    (any(.[]; .stage=="ResponseComplete") | not)) | .[0]] |
  select(any(.[]; .resource=="applications") and any(.[]; .resource=="applicationcontrols")) |
  map(.id)' "$dir/watches" > "$dir/active"
echo 'Active manager Application and control watches verified before termination'
k scale deployment/"$manager" --replicas=0
k wait --for=delete pod/"$pod" --timeout=60s
wait "$logs"
grep -q 'manager stopped after cancellation' "$dir/manager.log"
signal=$(jq -Rr 'fromjson? | select(type=="object" and .msg=="manager stopped after cancellation") | (.signalUnixMicros / 1000000)' "$dir/manager.log")
test -n "$signal"
for attempt in {1..20}; do
  audit_watches > "$dir/watches"
  if jq -se --argjson signal "$signal" --slurpfile active "$dir/active" '
    def epoch: capture("(?<time>[^.]+)[.](?<fraction>[0-9]+)Z") |
      ((.time+"Z") | fromdateiso8601) + (("0."+.fraction) | tonumber);
    [ .[] | select(.stage=="ResponseComplete" and (.at | epoch) >= $signal) | .id ] as $completed |
    ($active[0] - $completed | length) == 0' "$dir/watches" >/dev/null; then
    echo 'Manager stopped cleanly and API watches closed'
    exit 0
  fi
  sleep 1
done
echo 'Manager watch completion was not observed' >&2
exit 1
