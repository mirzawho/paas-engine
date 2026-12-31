#!/usr/bin/env bash
# Exercise the installer against synthetic responses. Never contact a cluster.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export fixture=$work
export assets=$PWD/scripts/candidates/s02
export KUBECONFIG=$work/original
export uid=12345678-4321-1234-4321-123456789abc
export PATH="$work:$PATH"
export scenario=normal
export manager=paas-engine-operator
image=$(jq -er '.imageRepository+"@"+.indexDigest' "$assets/candidate.json")
export image
printf 'unchanged\n' >"$KUBECONFIG"
cat >"$work/curl" <<'STUB'
#!/usr/bin/env bash
set -eu
if [[ $* == "-q --version" ]]; then echo "curl 8.0.0"; exit; fi
if [[ $* == *--cacert* ]]; then
  if [[ $scenario == serving-error ]]; then exit 28; fi
  cat "$fixture/tls.crt"
  exit
fi
while [[ $1 != --output ]]; do shift; done
file=$2
url=${!#}
[[ $url == https://raw.githubusercontent.com/mirzawho/paas-engine/4f4007e0d03f5a6330bdfaa8d79acb2f1b08f7707b18f12ae0a57d1bf4e479e3/scripts/candidates/s02/* ]]
cp "$assets/${url##*/}" "$file"
case $scenario in
  http) exit 22 ;;
  redirect) printf 302; exit ;;
  truncation) head -c 512 "$file" >"$fixture/short"; mv "$fixture/short" "$file" ;;
  mutable) sed 's/@sha256:[a-f0-9]*/:latest/' "$file" >"$fixture/changed"; mv "$fixture/changed" "$file" ;;
  other-image) sed 's/0be5cb0b/0be5cb0c/g' "$file" >"$fixture/changed"; mv "$fixture/changed" "$file" ;;
  wrong-source) if [[ $file == */candidate.json ]]; then
      jq '.repositoryId=0' "$file" >"$fixture/changed"; mv "$fixture/changed" "$file"
    fi ;;
  provenance) if [[ $file == */candidate.json ]]; then printf '{}' >"$file"; fi ;;
esac
printf 200
STUB
cat >"$work/kubectl" <<'STUB'
#!/usr/bin/env bash
set -eu
if [[ $1 == --context ]]; then
  [[ $2 == fixture && $3 == config && $4 == view ]]
  if [[ $scenario == changed-context && -e $fixture/identity-read ]]; then
    echo '{"users":[{"user":{"token":"changed"}}]}'
    exit
  fi
  if [[ $scenario == signal ]]; then kill -TERM "$PPID"; fi
  if [[ $scenario == drift && -e $fixture/config-read ]]; then exit 1; fi
  touch "$fixture/config-read"
  cat <<'JSON'
{"current-context":"fixture","contexts":[{"name":"fixture","context":{"cluster":"local","user":"admin"}}],"clusters":[{"name":"local","cluster":{"server":"https://127.0.0.1:1234","certificate-authority-data":"dGVzdA=="}}],"users":[{"name":"admin","user":{"token":"synthetic-private-value"}}]}
JSON
  exit
fi
[[ $1 == --kubeconfig && -f $2 && $3 == --context && $4 == fixture ]]
shift 4
if [[ $1 == --request-timeout=20s ]]; then shift; else [[ $3 == port-forward ]]; fi
if [[ $1 == -n ]]; then [[ $2 == paas-engine-system ]]; shift 2; fi
case "$1 $2" in
  'auth whoami')
    if [[ ( $scenario == changed-identity && -e $fixture/identity-read ) ||
          ( $scenario == mid-write && -e $fixture/namespace ) ]]; then
      echo '{"status":{"userInfo":{"username":"other"}}}'
    else
      echo '{"status":{"userInfo":{"username":"admin","groups":["trusted"]}}}'
    fi
    touch "$fixture/identity-read" ;;
  'auth can-i')
    if [[ $* == *--as=* ]]; then
      if [[ $scenario == excess ]]; then echo yes; exit; fi
      echo no; exit 1
    fi
    if [[ $scenario == forbidden ]]; then exit 1; fi
    if [[ $scenario == named-denied && $3 == get && $4 == replicasets.apps ]]; then exit 1; fi
    if [[ $scenario == watch-denied && $3 == watch && $4 == deployments.apps ]]; then exit 1; fi ;;
  'version -o') echo '{"clientVersion":{"gitVersion":"v1.37.4"},"serverVersion":{"gitVersion":"v1.37.0"}}' ;;
  'get namespace')
    if [[ $3 == kube-system ]]; then printf %s "$uid"; fi ;;
  'get nodes') echo '{"items":[{"status":{"nodeInfo":{"operatingSystem":"linux","kubeletVersion":"v1.37.0","architecture":"arm64"},"conditions":[{"type":"Ready","status":"True"}]}}]}' ;;
  'get clusterroles')
    if [[ $scenario == metrics ]]; then
      echo '{"items":[{"metadata":{"name":"system:discovery"},"rules":[{"nonResourceURLs":["/metrics"],"verbs":["get"]}]}]}'
    elif [[ $scenario == broad ]]; then
      echo '{"items":[{"metadata":{"name":"system:discovery"},"rules":[{"resources":["pods"],"verbs":["create"]}]}]}'
    else echo '{"items":[{"metadata":{"name":"system:cluster-trust-bundle-discovery"},"rules":[{"apiGroups":["certificates.k8s.io"],"resources":["clustertrustbundles"],"verbs":["get","list","watch"]}]}]}'; fi ;;
  'get clusterrolebindings'|'get rolebindings')
    if [[ $scenario == external ]]; then
      echo '{"items":[{"metadata":{"name":"extra"},"subjects":[{"kind":"Group","name":"system:serviceaccounts"}]}]}'
    else echo '{"items":[{"metadata":{"name":"system:cluster-trust-bundle-discovery"},"roleRef":{"name":"system:cluster-trust-bundle-discovery"},"subjects":[{"kind":"Group","name":"system:serviceaccounts"}]}]}'; fi ;;
  'wait '*) exit ;;
  'get configmap') cat "$fixture/template" ;;
  'get secret')
    if [[ $scenario == after-secret ]]; then touch "$fixture/secret-read-failed"; exit 1; fi
    cat "$fixture/secret" ;;
  'get pods')
    if [[ $scenario == manager-timeout ]]; then echo '{"items":[]}'; exit; fi
    jq -n --arg image "$image" --arg manager "$manager" '
      {items:[{metadata:{name:"manager",uid:"pod",ownerReferences:[{controller:true,kind:"ReplicaSet",name:"rs",uid:"rs"}]},
               status:{phase:"Running"},spec:{serviceAccountName:$manager,containers:[{image:$image}]}}]}' ;;
  'get deployment/'*) printf deployment ;;
  'get replicaset/'*) echo '{"metadata":{"uid":"rs","ownerReferences":[{"controller":true,"kind":"Deployment","uid":"deployment"}]}}' ;;
  'get endpointslices') echo '{"items":[{"endpoints":[{"targetRef":{"uid":"pod"},"conditions":{"ready":true}}]}]}' ;;
  'port-forward '*)
    echo "$$" >"$fixture/forward-pid"
    echo 'Forwarding from 127.0.0.1:12345 -> 9443'
    trap 'exit 0' TERM
    while :; do sleep 1; done ;;
  'get validatingwebhookconfiguration/'*)
    if [[ $* != *--ignore-not-found* ]]; then
      if [[ $scenario == after-registration ]]; then exit 1; fi
      jq '.webhooks[0].matchPolicy="Equivalent"' "$fixture/policy"
    fi ;;
  'rollout status') exit 1 ;;
  'get '*)
    if [[ $scenario == foreign ]]; then echo 'clusterrole/foreign'; fi
    if [[ $2 == namespace/paas-engine-system && -e $fixture/namespace ]]; then echo "$2"; fi
    if [[ $scenario == unreadable ]]; then exit 1; fi ;;
  'create secret')
    echo Secret >>"$fixture/writes"
    if [[ $scenario == before-secret ]]; then touch "$fixture/secret-create-failed"; exit 1; fi
    shift 4
    for part in ca.crt tls.crt tls.key; do
      [[ $1 == --from-file="$part="* ]]
      openssl base64 -A -in "${1#*=*=}" >"$fixture/$part.encoded"
      shift
    done
    jq -n --rawfile ca "$fixture/ca.crt.encoded" --rawfile cert "$fixture/tls.crt.encoded" \
      --rawfile key "$fixture/tls.key.encoded" '
      {metadata:{uid:"secret"},type:"Opaque",data:{"ca.crt":$ca,"tls.crt":$cert,"tls.key":$key}}' >"$fixture/secret"
    cat "$fixture/secret" ;;
  'create '*)
    if [[ $2 == --dry-run=client ]]; then touch "$fixture/client-create"; fi
    if [[ $2 == --dry-run=client ]]; then file=$5; else file=$4; fi
    case $file in
      */object-9.yaml) cat "$fixture/template" ;;
      */policy)
        jq -e '.webhooks[0].failurePolicy=="Fail"' "$file" >/dev/null
        if [[ $2 == --dry-run=client ]]; then cat "$file"; exit; fi
        if [[ $scenario != before-registration ]]; then cp "$file" "$fixture/policy"; fi
        jq '.metadata.uid="webhook" | .webhooks[0].matchPolicy="Equivalent"' "$file" ;;
      */object-*.yaml)
        jq -n --arg name "${file##*/}" '{apiVersion:"v1",kind:"Fixture",metadata:{name:$name,uid:$name}}' ;;
      *) exit 1 ;;
    esac
    if [[ $2 == --dry-run=client ]]; then exit; fi
    echo "${file##*/}" >>"$fixture/writes"
    if [[ $file == */object-1.yaml ]]; then touch "$fixture/namespace"; fi
    if [[ $scenario == partial && $file == */object-2.yaml ]]; then
      echo 'AlreadyExists' >&2
      exit 1
    fi
    if [[ $scenario == interrupted && $file == */object-11.yaml ]]; then
      kill -TERM "$PPID"
      touch "$fixture/signalled"
    fi
    if [[ $scenario == before-registration && $file == */policy ]]; then exit 1; fi ;;
  *)
    printf '%s\n' "$1" >>"$fixture/writes"; exit 1 ;;
esac
STUB
chmod 700 "$work/curl" "$work/kubectl"
args=(--context fixture --cluster-uid "$uid" --confirm-disposable --record "$work/record")
run() {
  local expected=$1 status=0 allow_writes=${ALLOW_WRITES:-no}
  shift
  rm -f "$work/config-read" "$work/identity-read" "$work/writes" "$work/forward-pid" "$work/client-create"
  bash -x scripts/install.sh "$@" >"$work/output" 2>&1 || status=$?
  if [[ $status != "$expected" ]]; then
    printf 'Scenario %s: expected exit %d, got %d\n' "$scenario" "$expected" "$status" >&2
    exit 1
  fi
  if grep -Eq 'synthetic-private-value|PRIVATE KEY|dGVzdA==|^\+.*(exec |jq |kubectl |openssl |curl )' "$work/output"; then exit 1; fi
  if [[ -f $work/key-copy ]]; then
    openssl base64 -A -in "$work/key-copy" >"$work/expected-key"
    if grep -Fqf "$work/expected-key" "$work/output"; then exit 1; fi
  fi
  if [[ -f $work/forward-pid ]] && kill -0 "$(cat "$work/forward-pid")" 2>/dev/null; then exit 1; fi
  [[ $(cat "$KUBECONFIG") == unchanged && ! -e $work/record ]]
  if compgen -G "$work/.install.*" >/dev/null; then exit 1; fi
  if [[ $allow_writes == no ]]; then [[ ! -e $work/writes && ! -e $work/client-create ]]; fi
  if [[ -e $work/writes ]] && grep -qE '^(apply|patch|replace|delete|config)' "$work/writes"; then exit 1; fi
}
run 0 --help
run 2 --context fixture
run 2 --cluster-uid "$uid" --confirm-disposable --record "$work/record" --dev-local-ca
run 1 --context unknown --cluster-uid "$uid" --confirm-disposable --record "$work/record" --dev-local-ca
run 2 "${args[@]}" --dev-local-ca --dev-local-ca
run 2 "${args[@]}" --dev-local-ca --admission-dir "$work"
run 2 "${args[@]}" --dev-local-ca --timeout 601
run 2 "${args[@]}" --dev-local-ca --unknown
run 2 "${args[@]}" --context fixture --dev-local-ca
run 0 "${args[@]}" --dev-local-ca --dry-run
grep -q 'Read-only plan' "$work/output"
grep -q 'Serving, image pull, readiness and live admission checks deferred' "$work/output"
for scenario in http redirect truncation provenance mutable other-image wrong-source drift changed-context changed-identity signal forbidden excess external broad metrics foreign unreadable named-denied watch-denied; do
  run 1 "${args[@]}" --dev-local-ca
  case $scenario in
    changed-context) grep -q 'Selected context or credentials changed' "$work/output" ;;
    changed-identity) grep -q 'Administrator identity changed' "$work/output" ;;
    http) grep -q 'Download failed' "$work/output" ;;
    redirect|truncation|mutable|other-image|wrong-source|provenance) grep -q 'Unexpected bytes or status' "$work/output" ;;
  esac
  printf 'Rejected %s without writes\n' "$scenario"
done
scenario=normal
run 1 --context fixture --cluster-uid 00000000-0000-0000-0000-000000000000 --confirm-disposable \
  --record "$work/record" --dev-local-ca
# Generate a distinct issuer and leaf, then try a replacement private key.
openssl req -new -x509 -newkey rsa:2048 -nodes -days 7 -subj '/CN=Test CA' \
  -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign' \
  -keyout "$work/issuer" -out "$work/ca.crt" 2>"$work/openssl"
openssl req -new -newkey rsa:2048 -nodes -subj '/CN=Serving' \
  -keyout "$work/tls.key" -out "$work/leaf" 2>"$work/openssl"
printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'extendedKeyUsage=serverAuth' \
  'subjectAltName=DNS:paas-engine-webhook.paas-engine-system.svc' >"$work/extensions"
openssl x509 -req -in "$work/leaf" -CA "$work/ca.crt" -CAkey "$work/issuer" \
  -days 5 -set_serial 123 -extfile "$work/extensions" -out "$work/tls.crt" 2>"$work/openssl"
run 0 "${args[@]}" --admission-dir "$work" --dry-run
cp "$work/tls.key" "$work/key-copy"
cat "$work/key-copy" >>"$work/tls.key"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Expected one complete PEM' "$work/output"
cp "$work/key-copy" "$work/tls.key"
printf 'trailing data\n' >>"$work/tls.crt"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Expected one complete PEM' "$work/output"
sed '$d' "$work/tls.crt" >"$work/leaf-copy"
mv "$work/leaf-copy" "$work/tls.crt"
cp "$work/issuer" "$work/tls.key"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Serving key mismatch' "$work/output"
cp "$work/key-copy" "$work/tls.key"
cp "$work/tls.crt" "$work/good-leaf"
cp "$work/ca.crt" "$work/good-ca"
chmod 644 "$work/tls.key"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Unsafe file: tls.key' "$work/output"
chmod 600 "$work/tls.key"
openssl req -x509 -new -key "$work/issuer" -days 7 -subj '/CN=Other CA' \
  -addext 'basicConstraints=critical,CA:TRUE' -out "$work/ca.crt" 2>"$work/openssl"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Admission certificate verification failed' "$work/output"
cp "$work/good-ca" "$work/ca.crt"
issue_leaf() {
  openssl x509 -req -in "$work/leaf" -CA "$work/ca.crt" -CAkey "$work/issuer" \
    -days "$1" -set_serial 124 -extfile "$2" -out "$work/tls.crt" 2>"$work/openssl"
}
sed 's/DNS:paas-engine-webhook/DNS:wrong/' "$work/extensions" >"$work/bad-host"
issue_leaf 5 "$work/bad-host"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Unexpected admission DNS SAN' "$work/output"
issue_leaf 0 "$work/extensions"
run 1 "${args[@]}" --admission-dir "$work"
grep -q 'Certificate expires within 24 hours' "$work/output"
cp "$work/good-leaf" "$work/tls.crt"
scenario=mid-write
ALLOW_WRITES=yes run 1 "${args[@]}" --dev-local-ca
grep -q 'Administrator identity changed' "$work/output"
[[ $(cat "$work/writes") == object-1.yaml ]]
rm -f "$work/namespace"
scenario=partial
ALLOW_WRITES=yes run 1 "${args[@]}" --dev-local-ca
[[ -e $work/writes && $(wc -l <"$work/writes") -eq 2 ]]
grep -q 'creating the namespace and CRDs' "$work/output"
run 1 "${args[@]}" --dev-local-ca
grep -q 'Existing resource without a verified record' "$work/output"
# Return only the synthetic fields the installer needs to reach each boundary.
# The real API/defaults, TLS endpoint and admission are exercised in kind.
jq -n '{metadata:{name:"paas-engine-admission",uid:"template"},kind:"ConfigMap",
  data:{"registration.json":({kind:"ValidatingWebhookConfiguration",
    metadata:{name:"paas-engine-webhook"},webhooks:[{failurePolicy:"Fail",
    clientConfig:{service:{name:"paas-engine-webhook",namespace:"paas-engine-system",
      path:"/validate",port:443}}}]}|tojson)}}' >"$work/template"
for scenario in before-secret after-secret interrupted manager-timeout serving-error before-registration after-registration rollout-timeout; do
  rm -f "$work/secret" "$work/policy" "$work/namespace" "$work/signalled" \
    "$work/secret-create-failed" "$work/secret-read-failed"
  ALLOW_WRITES=yes run 1 "${args[@]}" --admission-dir "$work" --timeout 10
  case $scenario in
    before-secret|after-secret) last=Secret
      grep -q 'creating scoped access and admission prerequisites' "$work/output" ;;
    interrupted|manager-timeout|serving-error) last=object-11.yaml ;;
    *) last=policy ;;
  esac
  {
    printf 'object-%s.yaml\n' {1..10}
    echo Secret
    if [[ $last != Secret ]]; then echo object-11.yaml; fi
    if [[ $last == policy ]]; then echo policy; fi
  } >"$work/expected"
  cmp "$work/expected" "$work/writes"
  if [[ $scenario == before-secret ]]; then
    [[ ! -e $work/secret && -e $work/secret-create-failed ]]
  else
    [[ -f $work/secret ]]
  fi
  if [[ $scenario == after-secret ]]; then [[ -e $work/secret-read-failed ]]; fi
  if [[ $scenario == after-registration || $scenario == rollout-timeout ]]; then
    [[ -f $work/policy ]]
  else
    [[ ! -e $work/policy ]]
  fi
  if [[ $scenario == before-registration ]]; then grep -q 'registering fail-closed admission' "$work/output"; fi
  if [[ $scenario == after-registration ]]; then grep -q 'Unexpected live registration' "$work/output"; fi
  if [[ $scenario == rollout-timeout ]]; then grep -q 'waiting for manager readiness' "$work/output"; fi
  if [[ $scenario == manager-timeout ]]; then grep -q 'Manager did not start' "$work/output"; fi
  if [[ $scenario == serving-error ]]; then grep -q 'Admission HTTPS check failed' "$work/output"; fi
  if [[ $scenario == interrupted ]]; then
    [[ -f $work/signalled ]]
  else
    grep -q 'Keep writers isolated' "$work/output"
  fi
  # Reuse the same simulated cluster after the failure. Without an
  # installation record the namespace is a conflict, even with valid trust.
  for part in namespace secret policy; do
    if [[ -f $work/$part ]]; then cp "$work/$part" "$work/$part-before"; fi
  done
  run 1 "${args[@]}" --admission-dir "$work"
  grep -q 'Existing resource without a verified record' "$work/output"
  for part in namespace secret policy; do
    if [[ -f $work/$part-before ]]; then cmp "$work/$part-before" "$work/$part"; else [[ ! -e $work/$part ]]; fi
    rm -f "$work/$part-before"
  done
  echo "Stopped at $scenario without retry or cleanup writes"
done
echo 'Installer preflight, trust and interrupted bootstrap checks passed'
