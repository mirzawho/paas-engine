#!/usr/bin/env bash
# Install only the reviewed evaluation candidate on an isolated disposable cluster.
set +x
set -Eeuo pipefail
umask 077

usage() {
  cat <<'HELP'
Usage: install.sh --context NAME --cluster-uid UID --confirm-disposable
                  --record PATH (--dev-local-ca | --admission-dir PATH)
                  [--dry-run] [--timeout SECONDS]

Use a trusted administrator and a dedicated disposable cluster. Verify the
endpoint, CA, administrator and kube-system UID independently. Confirm the
API server can reach the webhook Service and keep writers isolated throughout.
Use a new absolute record path in a private directory. Keep the original
record for repeats. Bootstrap alone does not authorize enabling writers.
HELP
}
invalid() { usage >&2; exit 2; }
exec 3>&2
fail() { printf 'Installation stopped: %s. Keep writers isolated.\n' "$1" >&3; exit 1; }

if [[ $# == 1 && $1 == --help ]]; then usage; exit 0; fi
(( BASH_VERSINFO[0] >= 5 )) || fail 'Bash 5 or newer required'
context='' cluster_uid='' record='' mode='' supplied='' confirmed='' dry='' timeout=''
while (( $# )); do
  case $1 in
    --context|--cluster-uid|--record|--admission-dir|--timeout)
      [[ $# -ge 2 && -n $2 && $2 != -* ]] || invalid
      case $1 in
        --context) [[ -z $context ]] || invalid; context=$2 ;;
        --cluster-uid) [[ -z $cluster_uid ]] || invalid; cluster_uid=$2 ;;
        --record) [[ -z $record ]] || invalid; record=$2 ;;
        --admission-dir) [[ -z $mode ]] || invalid; mode=supplied; supplied=$2 ;;
        --timeout) [[ -z $timeout ]] || invalid; timeout=$2 ;;
      esac
      shift ;;
    --confirm-disposable) [[ -z $confirmed ]] || invalid; confirmed=yes ;;
    --dev-local-ca) [[ -z $mode ]] || invalid; mode=evaluation ;;
    --dry-run) [[ -z $dry ]] || invalid; dry=yes ;;
    *) invalid ;;
  esac
  shift
done
timeout=${timeout:-180}
[[ $context =~ ^[[:alnum:]][[:alnum:]_./:@-]*$ && $cluster_uid =~ ^[a-f0-9-]{36}$ &&
   $record == /* && $record != */ && $confirmed && $mode && $timeout =~ ^[1-9][0-9]{1,2}$ ]] || invalid
(( timeout <= 600 )) || invalid
[[ $mode != supplied || $supplied == /* ]] || invalid

for tool in jq kubectl openssl curl awk cmp mktemp stat; do
  command -v "$tool" >/dev/null || fail "Missing $tool"
done
[[ $(openssl version) == 'OpenSSL 3.'* && $(jq --version) =~ ^jq-([2-9]|1\.[6-9]) &&
   $(curl -q --version) == 'curl 8.'* ]] || fail 'Require OpenSSL 3, jq 1.6+ and curl 8'
private() {
  local permissions
  [[ -O $1 && ! -L $1 ]] || return 1
  permissions=$(stat -c '%a' "$1" 2>/dev/null || stat -f '%Lp' "$1")
  [[ $permissions == 700 || $permissions == 600 || $permissions == 400 ]]
}
parent=${record%/*}
if [[ ! -d $parent ]] || ! private "$parent"; then fail 'Use an administrator-owned private record directory'; fi
[[ ! -L $record && ( ! -e $record || -f $record ) ]] || fail 'Invalid record path'
if [[ -e $record ]]; then private "$record" || fail 'Untrusted installation record'; fi

tmp=$(mktemp -d "$parent/.install.XXXXXXXX")
forward=
cleanup() {
  if [[ -n $forward ]]; then
    kill "$forward" 2>/dev/null || true
    wait "$forward" 2>/dev/null || true
  fi
  rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
phase='preflight'
# Raw API errors, private configuration and key material never enter logs.
exec 2>"$tmp/errors"
trap 'printf "Stopped during %s. Keep writers isolated. Check the target and inventory before recovery.\n" "$phase" >&3' ERR

ns=paas-engine-system
manager=paas-engine-operator
service=paas-engine-webhook
secret=paas-engine-webhook-tls
dns=$service.$ns.svc
webhook=validatingwebhookconfiguration/$service
sa=system:serviceaccount:$ns:$manager
source_commit=b389d3d5203b94748758db5dfb1c67d8f9bdf37736c26a63886a2ef631ee86f6
image=ghcr.io/mirzawho/paas-engine-operator@sha256:0be5cb0baf0d26daa2e8721d0ea7c58d1328ffb66c31a40c44aaee425a7f0774
root=https://raw.githubusercontent.com/mirzawho/paas-engine/4f4007e0d03f5a6330bdfaa8d79acb2f1b08f7707b18f12ae0a57d1bf4e479e3/scripts/candidates/s02
bundle_hash=b70f13c64574e3bc521439e534bce4abe84016878459fcf45938012a5553d667
metadata_hash=940dc4413c5e0ab295f85d84d8b2a0e37e8dceedf0f20daa03b6ca2a98d0d985
printf 'Evaluation context: %s\nImage: %s\nTrust: %s\n' "$context" "$image" "$mode"
hash_file() { openssl dgst -sha256 -r "$1" | awk '{print $1}'; }
fetch() {
  local code
  code=$(curl -q --proto '=https' --fail --silent --show-error --connect-timeout 10 \
    --max-time "$timeout" --max-filesize 1048576 --output "$tmp/$1" --write-out '%{http_code}' "$root/$1") ||
    fail "Download failed: $1"
  [[ $code == 200 && $(hash_file "$tmp/$1") == "$2" ]] || fail "Unexpected bytes or status: $1"
}
phase='verifying the immutable candidate'
fetch install.yaml "$bundle_hash"
fetch candidate.json "$metadata_hash"
jq -e --arg image "$image" --arg commit "$source_commit" --arg hash "$bundle_hash" '
  .schema=="paas-engine-s02/v1" and .repositoryId==1514228696 and
  (.imageRepository+"@"+.indexDigest)==$image and .buildVersion=="dev" and
  .sourceCommit==$commit and .bundle.sha256==$hash and
  .bundle.sourceCommit=="038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9" and
  (.platformDigests|keys)==["linux/amd64","linux/arm64"] and
  (.configDigests|keys)==["linux/amd64","linux/arm64"]
' "$tmp/candidate.json" >/dev/null || fail 'Incompatible provenance'
# Only the exact hashed generator output is split. Never interpret YAML as shell.
awk -v dir="$tmp" '/^---$/ { n++; next } n { print > (dir "/object-" n ".yaml") }
  END { if (n != 11) exit 1 }' "$tmp/install.yaml"
kinds=(Namespace CustomResourceDefinition CustomResourceDefinition ServiceAccount ClusterRole ClusterRole
       RoleBinding ClusterRoleBinding ConfigMap Service Deployment)
names=("$ns" applicationcontrols.paas.mhmirzaei.ir applications.paas.mhmirzaei.ir "$manager"
       "$manager" "$manager-system" "$manager-system" "$manager" paas-engine-admission "$service" "$manager")
for i in "${!kinds[@]}"; do
  file=$tmp/object-$((i+1)).yaml
  if ! grep -Fxq "kind: ${kinds[i]}" "$file" || ! grep -Fxq "  name: ${names[i]}" "$file"; then
    fail 'Unexpected bundle inventory'
  fi
done
grep -Fxq "        image: $image" "$tmp/object-11.yaml" || fail 'Unexpected manager image'
grep -Fq 'failurePolicy\": \"Fail\"' "$tmp/object-9.yaml" || fail 'Expected fail-closed template'
printf 'Verified bundle and provenance\n'

phase='verifying the administrator and cluster'
read_config() {
  kubectl --context "$context" config view --minify -o json |
    jq -e '(.users[0].user | has("exec") or has("auth-provider") or has("tokenFile") or has("as") | not)' >/dev/null ||
    fail 'Dynamic or impersonated credentials are unsupported'
  kubectl --context "$context" config view --minify --raw --flatten -o json >"$1"
}
read_config "$tmp/config"
jq -e --arg ctx "$context" '
  .["current-context"]==$ctx and (.contexts|length)==1 and .contexts[0].name==$ctx and
  (.users|length)==1 and (.clusters|length)==1 and
  (.clusters[0].cluster |
    (.server|test("^https://[a-zA-Z0-9.:-]+$")) and
    (.["certificate-authority-data"]|strings|length>0) and
    (keys - ["certificate-authority-data","server"] | length==0)) and
  (.users[0].user |
    ((keys==["token"] and (.token|strings|length>0)) or
     (keys==["client-certificate-data","client-key-data"] and
      (.["client-certificate-data"]|strings|length>0) and (.["client-key-data"]|strings|length>0))))
' "$tmp/config" >/dev/null || fail 'Expected static credentials and a verified HTTPS endpoint with explicit CA'
k() {
  kubectl --kubeconfig "$tmp/config" --context "$context" --request-timeout=20s "$@"
}
system() { k -n "$ns" "$@"; }
verify_target() {
  read_config "$tmp/current"
  cmp -s "$tmp/current" "$tmp/config" || fail 'Selected context or credentials changed'
  k auth whoami -o json | jq -ceS '.status.userInfo | select(.username and .username!="system:anonymous")' >"$tmp/identity"
  if [[ ! -e $tmp/administrator ]]; then cp "$tmp/identity" "$tmp/administrator"; fi
  cmp -s "$tmp/identity" "$tmp/administrator" || fail 'Administrator identity changed'
  [[ $(k get namespace kube-system -o jsonpath='{.metadata.uid}') == "$cluster_uid" ]] ||
    fail 'Unexpected kube-system UID'
}
verify_target
k version -o json | jq -e '
  (.clientVersion.gitVersion | test("^v1[.]37[.]")) and .serverVersion.gitVersion=="v1.37.0"
' >/dev/null || fail 'Require kubectl 1.37 and Kubernetes v1.37.0'
arch=$(k get nodes -o json | jq -er '
  .items | select(length==1) | .[0] |
  select(.metadata.deletionTimestamp==null and .status.nodeInfo.operatingSystem=="linux" and
    .status.nodeInfo.kubeletVersion=="v1.37.0" and
    any(.status.conditions[]; .type=="Ready" and .status=="True")) |
  .status.nodeInfo.architecture | select(.=="amd64" or .=="arm64")
') || fail 'Require one Ready Linux amd64 or arm64 node'
printf 'Verified cluster UID %s, Kubernetes v1.37.0, linux/%s\n' "$cluster_uid" "$arch"

phase='checking permissions and inventory'
state=fresh
if [[ -f $record ]]; then state=repeat; fi
# Inspect external grants before creating even the namespace. The future
# ServiceAccount also inherits its namespace, global and authenticated groups.
groups=(system:serviceaccounts "system:serviceaccounts:$ns" system:authenticated)
as_operator=(--as="$sa")
for group in "${groups[@]}"; do as_operator+=(--as-group="$group"); done
check_grants() {
  local kind
  for kind in clusterrolebindings rolebindings; do
    k get "$kind" --all-namespaces -o json | jq -e --arg ns "$ns" --arg name "$manager" \
      --arg sa "$sa" --arg state "${1:-$state}" '
      all(.items[]; . as $binding |
        if any(.subjects[]?;
          (.kind=="ServiceAccount" and .name==$name and (.namespace // $binding.metadata.namespace)==$ns)
          or (.kind=="User" and .name==$sa)
          or (.kind=="Group" and (.name=="system:serviceaccounts" or
            .name==("system:serviceaccounts:"+$ns) or .name=="system:authenticated")))
        then
          (.metadata.namespace==null and
            (.metadata.name=="system:discovery" or .metadata.name=="system:basic-user" or
             .metadata.name=="system:public-info-viewer" or .metadata.name=="system:service-account-issuer-discovery" or
             .metadata.name=="system:cluster-trust-bundle-discovery")
            and .roleRef.name==.metadata.name)
          or ($state=="repeat" and
              ((.metadata.name==$name and .metadata.namespace==null) or
               (.metadata.name==($name+"-system") and .metadata.namespace==$ns)))
        else true end)
    ' >/dev/null || fail 'Unexpected role binding for the Operator or its groups'
  done
  # Kubernetes 1.37 enables ClusterTrustBundle discovery for service accounts.
  k get clusterroles -o json | jq -e '
    all(.items[] | select(.metadata.name=="system:discovery" or .metadata.name=="system:basic-user" or
       .metadata.name=="system:public-info-viewer" or .metadata.name=="system:service-account-issuer-discovery" or
             .metadata.name=="system:cluster-trust-bundle-discovery");
       .metadata.name as $role |
       all(.rules[];
         ((.resources // [])==[] and .verbs==["get"] and (.nonResourceURLs|length)>0 and
           (if $role=="system:discovery" then
              (.nonResourceURLs - ["/livez","/readyz","/healthz","/version","/version/",
                "/openapi","/openapi/*","/api","/api/*","/apis","/apis/*"] | length)==0
            elif $role=="system:public-info-viewer" then
              (.nonResourceURLs - ["/livez","/readyz","/healthz","/version","/version/"] | length)==0
            elif $role=="system:service-account-issuer-discovery" then
              (.nonResourceURLs - ["/.well-known/openid-configuration","/.well-known/openid-configuration/",
                "/openid/v1/jwks","/openid/v1/jwks/"] | length)==0
            else false end)) or
         ($role=="system:cluster-trust-bundle-discovery" and
           .apiGroups==["certificates.k8s.io"] and .resources==["clustertrustbundles"] and
           (.verbs|sort)==["get","list","watch"]) or
         ($role=="system:basic-user" and .verbs==["create"] and
           (if .apiGroups==["authorization.k8s.io"] then
              (.resources - ["selfsubjectaccessreviews","selfsubjectrulesreviews"] | length)==0
            elif .apiGroups==["authentication.k8s.io"] then .resources==["selfsubjectreviews"]
            else false end))))
  ' >/dev/null || fail 'Unexpected default role grants'
  local result
  for verb in get list watch create update patch delete; do
    if result=$(system auth can-i "$verb" secrets "${as_operator[@]}"); then
      fail 'Operator has unexpected Secret access'
    fi
    [[ $result == no ]] || fail 'Unable to verify effective Operator permissions'
  done
  if result=$(system auth can-i create pods "${as_operator[@]}"); then
    fail 'Operator has unexpected Pod creation permission'
  fi
  [[ $result == no ]] || fail 'Unable to verify effective Pod permissions'
}
check_grants
check_permissions() {
  local scope=$1 resource
  shift
  for resource in "$@"; do
    "$scope" auth can-i get "$resource" --quiet || fail "Missing read permission: $resource"
    if [[ $state == fresh ]]; then
      "$scope" auth can-i create "$resource" --quiet || fail "Missing create permission: $resource"
    fi
  done
}
check_permissions k namespaces customresourcedefinitions.apiextensions.k8s.io \
  clusterroles.rbac.authorization.k8s.io clusterrolebindings.rbac.authorization.k8s.io \
  validatingwebhookconfigurations.admissionregistration.k8s.io
check_permissions system serviceaccounts rolebindings.rbac.authorization.k8s.io configmaps services deployments.apps secrets
for resource in pods endpointslices.discovery.k8s.io; do
  system auth can-i list "$resource" --quiet || fail "Missing inspection permission: $resource"
done
for resource in pods replicasets.apps; do
  system auth can-i get "$resource" --quiet || fail "Missing named read permission: $resource"
done
k auth can-i watch customresourcedefinitions.apiextensions.k8s.io --quiet || fail 'Missing CRD watch permission'
system auth can-i watch deployments.apps --quiet || fail 'Missing rollout watch permission'
system auth can-i list deployments.apps --quiet || fail 'Missing rollout list permission'
system auth can-i create pods --subresource=portforward --quiet || fail 'Missing port-forward permission'

if [[ $state == fresh ]]; then
  for resource in "namespace/$ns" "crd/${names[1]}" "crd/${names[2]}" "clusterrole/$manager" \
      "clusterrole/$manager-system" "clusterrolebinding/$manager" "$webhook"; do
    found=$(k get "$resource" --ignore-not-found -o name) || fail "Cannot inspect $resource"
    [[ -z $found ]] || fail "Existing resource without a verified record: $resource"
  done
else
  jq -e --arg uid "$cluster_uid" --arg hash "$bundle_hash" --arg mode "$mode" '
    .clusterUID==$uid and .bundleSHA256==$hash and .trustMode==$mode and
    (.objects|length)==13 and (.caSHA256|strings|length)==64 and (.leafSHA256|strings|length)==64
  ' "$record" >/dev/null || fail 'Installation record does not match target and candidate'
fi

phase='checking admission trust'
if [[ $state == repeat ]]; then
  system get secret "$secret" -o json >"$tmp/secret"
  jq -e '.type=="Opaque" and (.data|keys)==["ca.crt","tls.crt","tls.key"]' "$tmp/secret" >/dev/null ||
    fail 'Unexpected serving Secret'
  for part in ca.crt tls.crt tls.key; do
    jq -er --arg part "$part" '.data[$part]' "$tmp/secret" | openssl base64 -A -d >"$tmp/$part"
  done
fi
if [[ $mode == supplied ]]; then
  if [[ ! -d $supplied ]] || ! private "$supplied"; then fail 'Use a private admission directory'; fi
  for part in ca.crt tls.crt tls.key; do
    if [[ ! -f $supplied/$part ]] || ! private "$supplied/$part"; then fail "Unsafe file: $part"; fi
    if [[ $state == repeat ]]; then
      cmp -s "$supplied/$part" "$tmp/$part" || fail "Supplied trust differs: $part"
    else
      cp "$supplied/$part" "$tmp/$part"
    fi
  done
elif [[ $state == fresh && -z $dry ]]; then
  openssl req -new -x509 -newkey rsa:3072 -nodes -sha256 -days 30 \
    -subj '/CN=PaaS Engine Evaluation CA' -set_serial "0x$(openssl rand -hex 16)" \
    -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
    -addext 'keyUsage=critical,keyCertSign,cRLSign' -addext 'subjectKeyIdentifier=hash' \
    -keyout "$tmp/ca.key" -out "$tmp/ca.crt"
  openssl req -new -newkey rsa:3072 -nodes -sha256 -subj "/CN=$dns" \
    -keyout "$tmp/tls.key" -out "$tmp/tls.csr"
  printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature,keyEncipherment' \
    'extendedKeyUsage=serverAuth' "subjectAltName=DNS:$dns" 'authorityKeyIdentifier=keyid' >"$tmp/extensions"
  openssl x509 -req -in "$tmp/tls.csr" -CA "$tmp/ca.crt" -CAkey "$tmp/ca.key" \
    -set_serial "0x$(openssl rand -hex 16)" -days 14 -sha256 -extfile "$tmp/extensions" -out "$tmp/tls.crt"
  rm -f -- "$tmp/ca.key"
fi
check_trust() {
  local cert
  # The parsers accept trailing data. Restrict each file to exactly one PEM.
  for cert in "$tmp/ca.crt" "$tmp/tls.crt" "$tmp/tls.key"; do
    awk -v key="$([[ $cert == *.key ]] && echo yes || echo no)" '
      NR==1 {
        if (key=="yes" && $0 ~ /^-----BEGIN (RSA |EC )?PRIVATE KEY-----$/) {
          end=$0; sub("BEGIN","END",end)
        } else if (key=="no" && $0=="-----BEGIN CERTIFICATE-----") {
          end="-----END CERTIFICATE-----"
        } else exit 1
        next
      }
      done { exit 1 }
      $0==end {done=1; next}
      !/^[a-zA-Z0-9+\/=]+$/ {exit 1}
      END {if (!done || NR<3) exit 1}
    ' "$cert" || fail 'Expected one complete PEM per file'
  done
  for cert in "$tmp/ca.crt" "$tmp/tls.crt"; do
    openssl x509 -in "$cert" -noout -checkend 86400 >/dev/null || fail 'Certificate expires within 24 hours'
  done
  openssl x509 -in "$tmp/ca.crt" -noout -ext basicConstraints | grep -q 'CA:TRUE' ||
    fail 'Expected an issuing CA'
  openssl x509 -in "$tmp/tls.crt" -noout -ext basicConstraints | grep -q 'CA:FALSE' ||
    fail 'Expected a serving leaf'
  openssl x509 -in "$tmp/tls.crt" -noout -ext extendedKeyUsage | grep -q 'TLS Web Server Authentication' ||
    fail 'Expected server authentication'
  [[ $(openssl x509 -in "$tmp/tls.crt" -noout -ext subjectAltName | tail -n 1 | awk '{$1=$1;print}') == "DNS:$dns" ]] ||
    fail 'Unexpected admission DNS SAN'
  openssl verify -no-CApath -no-CAstore -CAfile "$tmp/ca.crt" -purpose sslserver \
    -verify_hostname "$dns" "$tmp/tls.crt" >/dev/null || fail 'Admission certificate verification failed'
  openssl pkey -in "$tmp/tls.key" -passin pass: -check -noout >/dev/null || fail 'Invalid serving key'
  openssl pkey -in "$tmp/tls.key" -passin pass: -pubout >"$tmp/key.pub"
  openssl x509 -in "$tmp/tls.crt" -noout -pubkey >"$tmp/cert.pub"
  cmp -s "$tmp/key.pub" "$tmp/cert.pub" || fail 'Serving key mismatch'
  ca_hash=$(hash_file "$tmp/ca.crt")
  leaf_hash=$(hash_file "$tmp/tls.crt")
}
if [[ -f $tmp/tls.crt ]]; then check_trust; fi

stable_objects() {
  jq -cS '.items | sort_by(.kind,.metadata.name) |
    map(del(.status,.metadata.managedFields,.metadata.resourceVersion,.metadata.creationTimestamp,
      .metadata.annotations["deployment.kubernetes.io/revision"]) |
      if .metadata.annotations=={} then del(.metadata.annotations) else . end)'
}
# Record UIDs and stable API content, excluding volatile status and server
# metadata. No Secret data or kubeconfig is included in the external record.
inventory() {
  local resource
  k get -f "$tmp/install.yaml" -o json >"$tmp/resources"
  jq -e --arg image "$image" --arg name "$manager" '
    (.items|length)==11 and all(.items[]; .metadata.uid and .metadata.deletionTimestamp==null) and
    any(.items[]; .kind=="Deployment" and .spec.replicas==1 and .spec.template.spec.serviceAccountName==$name
      and (.spec.template.spec.containers|length)==1 and .spec.template.spec.containers[0].image==$image) and
    any(.items[]; .kind=="Service" and .spec.publishNotReadyAddresses==true and
      .spec.selector["app.kubernetes.io/name"]==$name and .spec.ports[0].targetPort==9443)
  ' "$tmp/resources" >/dev/null || fail 'Mismatched installed resources'
  k get "$webhook" -o json >"$tmp/registration"
  system get secret "$secret" -o json >"$tmp/secret-live"
  for resource in registration secret-live; do
    jq -e '.metadata.uid and .metadata.deletionTimestamp==null' "$tmp/$resource" >/dev/null ||
      fail 'Missing or deleting trust resource'
  done
  jq -ceS --slurpfile registration "$tmp/registration" --slurpfile secret "$tmp/secret-live" '
    (.items+[$registration[0],$secret[0]]) | map({
      kind, name:.metadata.name, namespace:.metadata.namespace, uid:.metadata.uid
    }) | sort_by(.kind,.name)
  ' "$tmp/resources" >"$tmp/uids"
  stable_objects <"$tmp/resources" >"$tmp/stable"
  jq -nS --arg uid "$cluster_uid" --arg hash "$bundle_hash" --arg mode "$mode" \
    --arg ca "$ca_hash" --arg leaf "$leaf_hash" --arg spec "$(hash_file "$tmp/stable")" \
    --slurpfile objects "$tmp/uids" \
    '{clusterUID:$uid,bundleSHA256:$hash,trustMode:$mode,caSHA256:$ca,leafSHA256:$leaf,
      resourceSHA256:$spec,objects:$objects[0]}' >"$tmp/record"
  if [[ $state == fresh ]]; then
    jq -r '.[].uid' "$tmp/uids" | sort >"$tmp/observed-uids"
    sort "$tmp/created-uids" | cmp -s - "$tmp/observed-uids" || fail 'Replaced installation resource'
    jq -s '{items:map(select(.kind!="ValidatingWebhookConfiguration"))}' "$tmp/create-responses" |
      stable_objects >"$tmp/expected-live"
    cmp -s "$tmp/expected-live" "$tmp/stable" || fail 'Installed content changed during bootstrap'
    cmp -s "$tmp/live-secret" "$tmp/secret-live" || fail 'Serving Secret changed during installation'
  else
    cmp -s "$tmp/record" "$record" || fail 'Installation identities, trust or resources changed'
    cmp -s "$tmp/secret" "$tmp/secret-live" || fail 'Serving Secret changed during verification'
  fi
}
registration_template() {
  system get configmap paas-engine-admission -o json >"$tmp/template"
  jq -ce --arg ca "$(openssl base64 -A -in "$tmp/ca.crt")" \
    --arg ns "$ns" --arg service "$service" '
      .data["registration.json"] | fromjson |
      select(.kind=="ValidatingWebhookConfiguration" and .metadata.name==$service and
        (.webhooks|length)==1 and .webhooks[0].failurePolicy=="Fail" and
        .webhooks[0].clientConfig=={service:{name:$service,namespace:$ns,path:"/validate",port:443}}) |
      .webhooks[0].clientConfig.caBundle=$ca
    ' "$tmp/template" >"$tmp/policy" || fail 'Invalid admission template'
}
check_policy() {
  k get "$webhook" -o json | jq -e --slurpfile policy "$tmp/policy" '
    .metadata.deletionTimestamp==null and
    ([.webhooks[] | del(.matchPolicy,.namespaceSelector,.objectSelector)]==$policy[0].webhooks) and
    all(.webhooks[]; (.matchPolicy=="Equivalent") and
        (.namespaceSelector // {})=={} and (.objectSelector // {})=={})
  ' >/dev/null || fail 'Unexpected live registration'
}
if [[ $state == repeat ]]; then
  inventory
  registration_template
  check_policy
fi
verify_target
if [[ $dry ]]; then
  printf 'Read-only plan: %s installation. No resources written. Serving, image pull, readiness and live admission checks deferred.\n' "$state"
  exit 0
fi

# Compare the API response with the pinned input before using the object.
# Allow only Kubernetes defaults for the tested version, never extra RBAC
# rules, webhook selectors, Policy data, container arguments or mounts.
create() {
  local file=$1
  system create --dry-run=client --validate=false -f "$file" -o json >"$tmp/expected"
  verify_target
  system create --field-manager=paas-engine-install -f "$file" -o json >"$tmp/created"
  jq -e --slurpfile wanted "$tmp/expected" '
    def relevant:
      {apiVersion,kind,metadata:{name:.metadata.name,namespace:.metadata.namespace},
       rules,subjects,roleRef,data,webhooks,spec};
    def normalize:
      if .kind=="Namespace" then .spec=null
      elif .kind=="CustomResourceDefinition" then
        if .spec.conversion=={strategy:"None"} then del(.spec.conversion) else . end
      elif .kind=="Service" then
        del(.spec.clusterIP,.spec.clusterIPs,.spec.ipFamilies,.spec.ipFamilyPolicy) |
        if .spec.type=="ClusterIP" and .spec.sessionAffinity=="None" and
           .spec.internalTrafficPolicy=="Cluster" and .spec.ports[0].protocol=="TCP" then
          del(.spec.type,.spec.sessionAffinity,.spec.internalTrafficPolicy,.spec.ports[0].protocol)
        else . end
      elif .kind=="Deployment" then
        .spec |= (
          if .strategy=={type:"RollingUpdate",rollingUpdate:{maxUnavailable:"25%",maxSurge:"25%"}} and
              .revisionHistoryLimit==10 and .progressDeadlineSeconds==600 then
            del(.strategy,.revisionHistoryLimit,.progressDeadlineSeconds)
          else . end |
          .template.spec |= (
            if .dnsPolicy=="ClusterFirst" and .restartPolicy=="Always" and .schedulerName=="default-scheduler" and
               .serviceAccount==.serviceAccountName and .volumes[0].secret.defaultMode==420 then
              del(.dnsPolicy,.restartPolicy,.schedulerName,.serviceAccount,.volumes[0].secret.defaultMode)
            else . end |
            .containers[0] |= (
              if .terminationMessagePath=="/dev/termination-log" and .terminationMessagePolicy=="File" and
                 all(.ports[]; .protocol=="TCP") then
                del(.terminationMessagePath,.terminationMessagePolicy,.ports[].protocol)
              else . end |
              (.livenessProbe,.readinessProbe) |= (
                if .failureThreshold==3 and .periodSeconds==10 and .timeoutSeconds==1 and
                   .successThreshold==1 and .httpGet.scheme=="HTTP" then
                  del(.failureThreshold,.periodSeconds,.timeoutSeconds,.successThreshold,.httpGet.scheme)
                else . end))))
      elif .kind=="ValidatingWebhookConfiguration" then
        if .webhooks[0].matchPolicy=="Equivalent" and (.webhooks[0].namespaceSelector // {})=={} and
           (.webhooks[0].objectSelector // {})=={} then
          del(.webhooks[0].matchPolicy,.webhooks[0].namespaceSelector,.webhooks[0].objectSelector)
        else . end
      else . end;
    .metadata.uid and .metadata.deletionTimestamp==null and
      ((relevant|normalize)==($wanted[0]|relevant))
  ' "$tmp/created" >/dev/null || fail "Server changed the requested object: $(basename "$file")"
  jq -c '.' "$tmp/created" >>"$tmp/create-responses"
  jq -cr '.metadata.uid' "$tmp/created" >>"$tmp/created-uids"
  if [[ $file == "$tmp/object-9.yaml" ]]; then
    cp "$tmp/created" "$tmp/configmap"
  fi
  jq -r '.kind+"/"+.metadata.name' "$tmp/created"
}
if [[ $state == fresh ]]; then
  phase='creating the namespace and CRDs'
  create "$tmp/object-1.yaml"
  create "$tmp/object-2.yaml"
  create "$tmp/object-3.yaml"
  k wait --for=condition=Established --timeout="${timeout}s" "crd/${names[1]}" "crd/${names[2]}"
  phase='creating scoped access and admission prerequisites'
  for i in {4..10}; do create "$tmp/object-$i.yaml"; done
  check_grants repeat
  registration_template
  jq -e --slurpfile original "$tmp/configmap" '
    .metadata.uid==$original[0].metadata.uid and .data==$original[0].data
  ' "$tmp/template" >/dev/null || fail 'Registration template changed'
  verify_target
  system create secret generic "$secret" --from-file="ca.crt=$tmp/ca.crt" \
    --from-file="tls.crt=$tmp/tls.crt" --from-file="tls.key=$tmp/tls.key" -o json >"$tmp/created-secret"
  jq -er '.metadata.uid | strings | select(length>0)' "$tmp/created-secret" >>"$tmp/created-uids"
  system get secret "$secret" -o json >"$tmp/live-secret"
  jq -e --slurpfile created "$tmp/created-secret" --arg ca "$(openssl base64 -A -in "$tmp/ca.crt")" \
    --arg leaf "$(openssl base64 -A -in "$tmp/tls.crt")" '
      .type=="Opaque" and (.data|keys)==["ca.crt","tls.crt","tls.key"] and
      .metadata.uid==$created[0].metadata.uid and .data==$created[0].data and
      .data["ca.crt"]==$ca and .data["tls.crt"]==$leaf
    ' "$tmp/live-secret" >/dev/null || fail 'Unexpected live serving trust'
  jq -er '.data["tls.key"]' "$tmp/live-secret" | openssl base64 -A -d | cmp -s - "$tmp/tls.key" ||
    fail 'Serving key changed'
  create "$tmp/object-11.yaml"
fi

phase='verifying the manager and webhook endpoint'
selector=app.kubernetes.io/name=$manager
end=$((SECONDS+timeout))
while (( SECONDS < end )); do
  system get pods -l "$selector" -o json >"$tmp/pods"
  if jq -e --arg image "$image" --arg manager "$manager" '
    .items | length==1 and (.[0] | .metadata.deletionTimestamp==null and .status.phase=="Running" and
      .spec.serviceAccountName==$manager and (.spec.containers|length)==1 and
      .spec.containers[0].image==$image)
  ' "$tmp/pods" >/dev/null; then break; fi
  sleep 1
done
(( SECONDS < end )) || fail 'Manager did not start. Check scheduling, image access and mounted trust'
pod=$(jq -er '.items[0].metadata.name' "$tmp/pods")
pod_uid=$(jq -er '.items[0].metadata.uid' "$tmp/pods")
rs=$(jq -er '.items[0].metadata.ownerReferences[] | select(.controller and .kind=="ReplicaSet") | .name' "$tmp/pods")
rs_uid=$(jq -er '.items[0].metadata.ownerReferences[] | select(.controller and .kind=="ReplicaSet") | .uid' "$tmp/pods")
deployment_uid=$(system get "deployment/$manager" -o jsonpath='{.metadata.uid}')
system get "replicaset/$rs" -o json | jq -e --arg uid "$rs_uid" --arg owner "$deployment_uid" '
  .metadata.uid==$uid and any(.metadata.ownerReferences[]; .controller and .kind=="Deployment" and .uid==$owner)
' >/dev/null || fail 'Unexpected manager ownership'
while (( SECONDS < end )); do
  if system get endpointslices -l "kubernetes.io/service-name=$service" -o json |
     jq -e --arg uid "$pod_uid" '
       [.items[].endpoints[]] | length==1 and
       (.[0].targetRef.uid==$uid and .[0].conditions.ready==true)
     ' >/dev/null; then break; fi
  sleep 1
done
(( SECONDS < end )) || fail 'Webhook Service endpoint unavailable'
kubectl --kubeconfig "$tmp/config" --context "$context" -n "$ns" port-forward \
  --address 127.0.0.1 "pod/$pod" :9443 >"$tmp/forward" 2>&1 &
forward=$!
while (( SECONDS < end )); do
  kill -0 "$forward" 2>/dev/null || fail 'Port-forward failed'
  port=$(awk '/^Forwarding from 127[.]0[.]0[.]1:[0-9]+ -> 9443$/ {split($3, a, ":");print a[2]}' "$tmp/forward")
  [[ $port =~ ^[0-9]+$ ]] && break
  sleep 1
done
(( SECONDS < end )) || fail 'Timed out waiting for the local port'
curl -q --proto '=https' --noproxy '*' --silent --show-error --max-time 10 --cacert "$tmp/ca.crt" \
  --resolve "$dns:$port:127.0.0.1" "https://$dns:$port/validate" \
  --output /dev/null --write-out '%{certs}' >"$tmp/served" || fail 'Admission HTTPS check failed'
openssl x509 -in "$tmp/served" -outform DER >"$tmp/served.der"
openssl x509 -in "$tmp/tls.crt" -outform DER >"$tmp/leaf.der"
cmp -s "$tmp/served.der" "$tmp/leaf.der" || fail 'Unexpected serving certificate'
kill "$forward"
wait "$forward" 2>/dev/null || true
forward=
printf 'Verified the webhook serving certificate and endpoint\n'

phase='registering fail-closed admission'
if [[ $state == fresh ]]; then create "$tmp/policy"; fi
check_policy
phase='waiting for manager readiness'
system rollout status "deployment/$manager" --timeout="${timeout}s"
system get "pod/$pod" -o json | jq -er --arg uid "$pod_uid" --arg image "$image" \
  --arg arch "linux/$arch" --slurpfile metadata "$tmp/candidate.json" '
    select(.metadata.uid==$uid and .metadata.deletionTimestamp==null and .spec.containers[0].image==$image)
    | .status.containerStatuses | select(length==1) | .[0] | select(.ready==true)
    | .imageID as $id | ($id | split("@")[-1]) as $digest
    | $metadata[0] | select($digest==.indexDigest or $digest==.platformDigests[$arch] or
          $digest==.configDigests[$arch]) | $id
  ' >"$tmp/imageID" || fail 'Manager readiness or runtime image identity mismatch'
verify_target
inventory
check_policy
if [[ $state == fresh ]]; then
  # The private directory and record share a filesystem. Never replace a record.
  if [[ -e $record || -L $record ]] || ! ln "$tmp/record" "$record"; then
    fail 'Cannot preserve the installation record'
  fi
  cmp -s "$tmp/record" "$record" || fail 'Installation record was not preserved'
fi
printf 'Manager ready. Runtime image: %s\n' "$(cat "$tmp/imageID")"
printf 'Bootstrap complete (%s). Access verification pending.\n' "$state"
printf 'Keep writers isolated. Verify scoped permissions and live allow/deny admission before granting access.\n'
