#!/usr/bin/env bash
# Run only on a fresh native CI runner. This fixture uses temporary RBAC identities.
set -euo pipefail
umask 077
source tests/image/preflight.sh
source tests/image/application.sh
[[ ${GITHUB_ACTIONS:-} == true && ${GITHUB_RUN_ID:?} =~ ^[0-9]+$ && ${GITHUB_RUN_ATTEMPT:?} =~ ^[0-9]+$ ]]
test -z "${INSTALL_FILE:-}${INSTALL_SHA256:-}"
test "${GIT_COMMIT:?}" = "$(git rev-parse HEAD)"
[[ ${IMAGE:?} == paas-engine/operator:dev || $IMAGE =~ ^ghcr.io/mirzawho/paas-engine-operator@sha256:[a-f0-9]{64}$ ]]
security_suite='TestOperatorRBACPositive|TestOperatorRBACNegative|TestOwnerReferenceAuthorization|TestOperatorSecurityContext|TestOperatorReadOnlyFilesystem|TestOperatorDebugExposure'
bundle_suite='TestBundleInstall|TestNewNamespace|TestUnsupportedFieldRejected|TestBundleOwnership'
verify_tests "$security_suite"
verify_tests "$bundle_suite"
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
        resources: ["applications"]
      - group: apps
        resources: ["deployments"]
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
kind get kubeconfig --name "$cluster" >"$dir/expected-config"
for file in "$KUBECONFIG" "$dir/expected-config"; do
  kubectl --kubeconfig "$file" --context "kind-$cluster" config view --raw --minify --flatten -o json |
    jq -ce '.clusters[0].cluster | select(."insecure-skip-tls-verify"!=true and .["certificate-authority-data"]!=null)' >"$file.endpoint"
done
cmp "$KUBECONFIG.endpoint" "$dir/expected-config.endpoint"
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
# The renderer and the tested image must come from the same checkout. No
# published snapshot or installer is involved in this native build fixture.
make --no-print-directory -s render-bundle >"$dir/rendered.yaml"
make --no-print-directory -s render-bundle >"$dir/second.yaml"
cmp "$dir/rendered.yaml" "$dir/second.yaml"
python3 ../../scripts/release/validate-bundle.py "$dir/rendered.yaml"
export TEST_BUNDLE_FILE="$dir/install.yaml"
python3 - "$dir/rendered.yaml" "$TEST_BUNDLE_FILE" "$IMAGE" <<'PYTHON'
from pathlib import Path
import sys
import yaml

source, target, image = sys.argv[1:]
objects = list(yaml.safe_load_all(Path(source).read_text()))
manager, = (obj for obj in objects if obj["kind"] == "Deployment")
container, = manager["spec"]["template"]["spec"]["containers"]
if container["image"] != "ghcr.io/mirzawho/paas-engine-operator:unconfigured":
    raise SystemExit("Unexpected source image")
container["image"] = image
container["imagePullPolicy"] = "IfNotPresent" if "@sha256:" in image else "Never"
Path(target).write_text(yaml.safe_dump_all(objects, explicit_start=True, sort_keys=True))
namespace, = (obj for obj in objects if obj["kind"] == "Namespace")
Path(target).with_name("namespace.yaml").write_text(yaml.safe_dump(namespace))
PYTHON
k apply --server-side --field-manager=paas-engine-install -f "$dir/namespace.yaml"
export PAAS_RBAC_FIXTURE_UID=$(k get namespace "$ns" -o jsonpath='{.metadata.uid}')
test -n "$PAAS_RBAC_FIXTURE_UID"
k create secret generic paas-engine-webhook-tls --from-file="$dir/tls.crt" --from-file="$dir/tls.key" --from-file="ca.crt=$dir/tls.crt"
k apply --server-side --field-manager=paas-engine-install -f "$TEST_BUNDLE_FILE"
k wait --for=condition=Established crd/applications.paas.mhmirzaei.ir --timeout=90s
k get crd -o json | jq -e '[.items[] | select(.spec.group == "paas.mhmirzaei.ir") | .metadata.name] == ["applications.paas.mhmirzaei.ir"]'
k get crd -o json | jq -e 'all(.items[]; .spec.group != "cert-manager.io" and .spec.group != "monitoring.coreos.com")'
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
go run ./tests/image "$dir/tls.crt" >"$dir/registration.json"
k create -f "$dir/registration.json"
k get validatingwebhookconfiguration paas-engine-webhook -o json | jq -e --slurpfile expected "$dir/registration.json" '
  .webhooks | length == 1 and .[0].failurePolicy == "Fail" and .[0].rules == $expected[0].webhooks[0].rules and
  .[0].clientConfig == $expected[0].webhooks[0].clientConfig' >/dev/null
k rollout status deployment/"$manager" --timeout=120s
verify_manager() {
  pod=$(k get pods -l app.kubernetes.io/name="$manager" -o json | jq -er --arg image "$IMAGE" '
    .items | select(length == 1) | .[0] |
    select(.metadata.deletionTimestamp == null and .spec.containers[0].image == $image and
      .status.containerStatuses[0].ready == true) | .metadata.name')
  runtime_id=$(k get pod "$pod" -o json | jq -er '.status.containerStatuses | select(length == 1) | .[0] | select(.ready) | .imageID')
  verify_runtime_image "$runtime_id"
  k logs "$pod" | jq -Rse --arg sha "$GIT_COMMIT" --arg arch "$ARCH" --arg date "$BUILD_DATE" --arg version "$VERSION" \
    'split("\n") | map(fromjson? | select(type == "object")) | any(.[]; .msg == "starting manager" and .build.gitCommit == $sha and .build.arch == $arch and .build.buildDate == $date and .build.version == $version)'
}
verify_manager
k create namespace project-demo
project() { kubectl --kubeconfig "$KUBECONFIG" --context "kind-$cluster" -n project-demo "$@"; }
project create --dry-run=server -f config/samples/application_minimal.yaml
# CN-only users receive ordinary namespaced RBAC. The scaler needs a parent
# get for named kubectl scale and has no Application or workload writes.
for actor in writer reader scaler; do
  request="fixture-$actor"
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$request" \
    -keyout "$dir/$actor.key" -out "$dir/$actor.csr" 2>"$dir/openssl.log"
  jq -n --arg name "$request" --arg request "$(base64 -w0 "$dir/$actor.csr")" '
    {apiVersion:"certificates.k8s.io/v1",kind:"CertificateSigningRequest",metadata:{name:$name},
     spec:{request:$request,signerName:"kubernetes.io/kube-apiserver-client",expirationSeconds:3600,usages:["client auth"]}}' | k create -f -
  k certificate approve "$request"
  k wait --for=jsonpath='{.status.certificate}' csr/"$request" --timeout=45s
  k get csr "$request" -o jsonpath='{.status.certificate}' | base64 -d > "$dir/$actor.crt"
  openssl x509 -in "$dir/$actor.crt" -noout -checkend 3000
  kubectl --kubeconfig "$KUBECONFIG" config set-credentials "$request" \
    --client-certificate="$dir/$actor.crt" --client-key="$dir/$actor.key"
  project --user "$request" auth whoami -o json | jq -e --arg user "$request" '
    .status.userInfo | .username == $user and .groups == ["system:authenticated"]' >/dev/null
  jq -n --arg actor "$actor" --arg name "$request" '
    def rule($resource; $verbs): {apiGroups:["paas.mhmirzaei.ir"], resources:[$resource], verbs:$verbs};
    {apiVersion:"rbac.authorization.k8s.io/v1", kind:"Role", metadata:{name:$name},
    rules: (if $actor == "writer" then [rule("applications"; ["get","list","watch","create","update","patch","delete"])]
      elif $actor == "reader" then [rule("applications"; ["get","list","watch"])]
      else [rule("applications"; ["get"]), rule("applications/scale"; ["get","patch","update"])] end)}' | project create -f -
  project create rolebinding "$request" --role="$request" --user="$request"
done
export TEST_CONTEXT="kind-$cluster" TEST_DISPOSABLE=true OPERATOR_IMAGE="$IMAGE" PAAS_RBAC_E2E_CONTEXT="kind-$cluster"
for attempt in {1..30}; do
  if project --user fixture-writer auth can-i create applications.paas.mhmirzaei.ir >/dev/null &&
     project --user fixture-reader auth can-i get applications.paas.mhmirzaei.ir >/dev/null &&
     project --user fixture-scaler auth can-i patch applications.paas.mhmirzaei.ir --subresource=scale >/dev/null; then
    break
  fi
  if [[ $attempt == 30 ]]; then
    echo 'Scoped Application and Scale grants unavailable' >&2
    exit 1
  fi
  sleep 1
done
application_fixture tests/image/application.yaml

# Prove both write paths fail closed against the same unreachable backend.
# Only the verified disposable manager is stopped for this fault injection.
project --user fixture-writer create -f tests/image/application.yaml
project wait --for=condition=Ready application/nginx --timeout=120s
before=$(project get application nginx -o json | jq -cS '{uid:.metadata.uid,generation:.metadata.generation,spec}')
k scale deployment/"$manager" --replicas=0
k wait --for=delete pod/"$pod" --timeout=90s
for target in application scale; do
  args=()
  if [[ $target == scale ]]; then args+=(--subresource=scale); fi
  if project patch application nginx "${args[@]}" --type=merge -p '{"spec":{"replicas":0}}' >"$dir/denial" 2>&1; then
    echo "Unexpected write with admission unavailable: $target" >&2
    exit 1
  fi
  grep -Fq 'failed calling webhook' "$dir/denial"
  test "$before" = "$(project get application nginx -o json | jq -cS '{uid:.metadata.uid,generation:.metadata.generation,spec}')"
done
k scale deployment/"$manager" --replicas=1
k rollout status deployment/"$manager" --timeout=120s
verify_manager
project --user fixture-writer patch application nginx --type=merge -p '{"metadata":{"labels":{"example.test/recovered":"true"}}}'
project --user fixture-scaler scale application nginx --replicas=0
project wait --for=condition=Stopped application/nginx --timeout=120s
project --user fixture-writer delete -f tests/image/application.yaml
echo 'Application and scale failed closed with no spec change and recovered after admission restart'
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
run_suite "$bundle_suite" 10m
run_checked make test-e2e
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
    ((.objectRef.apiGroup=="paas.mhmirzaei.ir" and .objectRef.resource=="applications") or
     (.objectRef.apiGroup=="apps" and .objectRef.resource=="deployments"))) |
    {id:.auditID,resource:.objectRef.resource,stage,at:.stageTimestamp}'
}
audit_watches > "$dir/watches"
jq -se '
  [group_by(.id)[] | select(any(.[]; .stage=="ResponseStarted") and
    (any(.[]; .stage=="ResponseComplete") | not)) | .[0]] |
  select(any(.[]; .resource=="applications") and any(.[]; .resource=="deployments")) |
  map(.id)' "$dir/watches" > "$dir/active"
echo 'Active manager Application and Deployment watches verified before termination'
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
