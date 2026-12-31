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
printf 'unchanged\n' >"$KUBECONFIG"
cat >"$work/curl" <<'STUB'
#!/usr/bin/env bash
set -eu
if [[ $* == "-q --version" ]]; then echo "curl 8.0.0"; exit; fi
while [[ $1 != --output ]]; do shift; done
file=$2
url=${!#}
[[ $url == https://raw.githubusercontent.com/mirzawho/paas-engine/4f4007e0d03f5a6330bdfaa8d79acb2f1b08f7707b18f12ae0a57d1bf4e479e3/scripts/candidates/s02/* ]]
cp "$assets/${url##*/}" "$file"
case $scenario in
  http) exit 22 ;;
  redirect) printf 302; exit ;;
  truncation) printf broken >"$file" ;;
  provenance) if [[ $file == */candidate.json ]]; then printf '{}' >"$file"; fi ;;
esac
printf 200
STUB
cat >"$work/kubectl" <<'STUB'
#!/usr/bin/env bash
set -eu
if [[ $1 == --context ]]; then
  [[ $2 == fixture && $3 == config && $4 == view ]]
  if [[ $scenario == signal ]]; then kill -TERM "$PPID"; fi
  if [[ $scenario == drift && -e $fixture/config-read ]]; then exit 1; fi
  touch "$fixture/config-read"
  cat <<'JSON'
{"current-context":"fixture","contexts":[{"name":"fixture","context":{"cluster":"local","user":"admin"}}],"clusters":[{"name":"local","cluster":{"server":"https://127.0.0.1:1234","certificate-authority-data":"dGVzdA=="}}],"users":[{"name":"admin","user":{"token":"synthetic-private-value"}}]}
JSON
  exit
fi
[[ $1 == --kubeconfig && -f $2 && $3 == --context && $4 == fixture && $5 == --request-timeout=20s ]]
shift 5
if [[ $1 == -n ]]; then [[ $2 == paas-engine-system ]]; shift 2; fi
case "$1 $2" in
  'auth whoami') echo '{"status":{"userInfo":{"username":"admin","groups":["trusted"]}}}' ;;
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
  'get '*)
    if [[ $scenario == foreign ]]; then echo 'clusterrole/foreign'; fi
    if [[ $scenario == unreadable ]]; then exit 1; fi ;;
  'create '*)
    if [[ $* == *--dry-run=client* ]]; then
      echo '{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"paas-engine-system"}}'
      exit
    fi
    printf '%s\n' "$1" >>"$fixture/writes"
    if [[ $scenario != partial || -e $fixture/created ]]; then exit 1; fi
    touch "$fixture/created"
    echo '{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"paas-engine-system","uid":"test-namespace"}}' ;;
  *)
    printf '%s\n' "$1" >>"$fixture/writes"; exit 1 ;;
esac
STUB
chmod 700 "$work/curl" "$work/kubectl"
args=(--context fixture --cluster-uid "$uid" --confirm-disposable --record "$work/record")
run() {
  local expected=$1 status=0
  shift
  rm -f "$work/config-read" "$work/writes"
  bash scripts/install.sh "$@" >"$work/output" 2>&1 || status=$?
  if [[ $status != "$expected" ]]; then cat "$work/output" >&2; exit 1; fi
  ! grep -q 'synthetic-private-value\|PRIVATE KEY' "$work/output" || exit 1
  [[ $(cat "$KUBECONFIG") == unchanged && ! -e $work/record ]]
  if compgen -G "$work/.install.*" >/dev/null; then exit 1; fi
  if [[ $scenario != partial ]]; then [[ ! -e $work/writes ]]; fi
}
run 0 --help
run 2 --context fixture
run 2 "${args[@]}" --dev-local-ca --dev-local-ca
run 2 "${args[@]}" --dev-local-ca --admission-dir "$work"
run 2 "${args[@]}" --dev-local-ca --timeout 601
run 2 "${args[@]}" --dev-local-ca --unknown
run 2 "${args[@]}" --context fixture --dev-local-ca
run 0 "${args[@]}" --dev-local-ca --dry-run
grep -q 'Read-only plan' "$work/output"
for scenario in http redirect truncation provenance drift signal forbidden excess external broad metrics foreign unreadable named-denied watch-denied; do
  run 1 "${args[@]}" --dev-local-ca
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
grep -q 'Serving key mismatch' "$work/output" || { cat "$work/output"; exit 1; }
scenario=partial
run 1 "${args[@]}" --dev-local-ca
[[ -e $work/writes && $(wc -l <"$work/writes") -eq 2 ]] || { cat "$work/output"; exit 1; }
grep -q 'Keep writers isolated' "$work/output"
echo 'Installer preflight, trust and interrupted bootstrap checks passed'
