#!/usr/bin/env bash

# Standalone CLI. Release and cluster content is data, never executable.
set +x
export LC_ALL=C

# Static PaaS Engine logo: BlurVision ASCII font; author Aiden Neuding.
# Source: patorjk/figlet.js, fonts/BlurVision ASCII.flf
# Revision: 07aa5933dfdbdd662de4e419320b9dd74233e73d
# https://github.com/patorjk/figlet.js/blob/07aa5933dfdbdd662de4e419320b9dd74233e73d/fonts/BlurVision%20ASCII.flf
# Font SHA-256: 8fb892feff7e9015da7faff92b3b1f699242eac47aeea04852c07467eb02068e
# License: https://github.com/patorjk/figlet.js/blob/07aa5933dfdbdd662de4e419320b9dd74233e73d/LICENSE.txt
# Prepared offline from glyph data; no font engine or downloaded code at runtime.
# UTF-8 block/shade characters require single-cell terminal rendering (77 x 15).
#
# The MIT License (MIT)
#
# Copyright (C) 2014-present Patrick Gillespie and other contributors
#
# Permission is hereby granted, free of charge, to any person obtaining a copy
# of this software and associated documentation files (the "Software"), to deal
# in the Software without restriction, including without limitation the rights
# to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
# copies of the Software, and to permit persons to whom the Software is
# furnished to do so, subject to the following conditions:
#
# The above copyright notice and this permission notice shall be included in
# all copies or substantial portions of the Software.
#
# THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
# IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
# FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
# AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
# LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
# OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
# THE SOFTWARE.
show_logo() {
    cat <<'LOGO'
░▒▓███████▓▒░  ░▒▓██████▓▒░  ░▒▓██████▓▒░  ░▒▓███████▓▒░
░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓███████▓▒░ ░▒▓████████▓▒░░▒▓████████▓▒░ ░▒▓██████▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░       ░▒▓█▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░       ░▒▓█▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓███████▓▒░

░▒▓████████▓▒░░▒▓███████▓▒░  ░▒▓██████▓▒░ ░▒▓█▓▒░░▒▓███████▓▒░ ░▒▓████████▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓██████▓▒░  ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒▒▓███▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓██████▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓█▓▒░       ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░
░▒▓████████▓▒░░▒▓█▓▒░░▒▓█▓▒░ ░▒▓██████▓▒░ ░▒▓█▓▒░░▒▓█▓▒░░▒▓█▓▒░░▒▓████████▓▒░
LOGO
}

usage() {
    cat <<'HELP'
Usage: bash paasctl.sh COMMAND [OPTIONS]
Commands: install, update, uninstall, status, help [COMMAND]
AI agents and automation: read COMMAND --help, then use COMMAND --plan
--output json. Redirected execution never prompts. Plans/status are read-only.
Execution consumes install.yaml, operator-image.tar, metadata.txt and SHA256SUMS
from a fixed, explicitly selected GitHub release. Human execution without a
version offers numbered published versions; automation must supply --version.

Common options:
  --output human|json     Default: human (plain text)
  --no-color              Plain output (currently always plain)
  --timeout SECONDS       Positive integer; default: 120 per API request
  --help                  Standalone help; no clients or cluster required

JSON stdout is one object: schemaVersion:1, command, mode (plan|execute|status), status
(success|incomplete|error), context, data, missing, changes, completedStages,
failedStage and message. Plans never claim completed mutation stages.
Exit codes: 0 success; 2 usage/missing inputs; 3 prerequisites/discovery;
4 ownership/conflict/unsupported settings; 5 operation/readiness; 130 interrupted.
The archive image must ALREADY be available on every eligible Linux arm64 node.
No image import method is selected here. Node image availability is not verified;
the manifest uses Never pull policy. No registry image is probed or published.
HELP
    case "$1" in
        install|update) cat <<'HELP'

install/update options:
  --plan                             Read-only; no --yes required
  --yes                              Execution confirmation, not a choice
  --version operator-vMAJOR.MINOR.PATCH  Required in noninteractive mode
  --ingress-class NAME                One discovered class is automatic;
                                     many require a choice
  --network-mode http|traefik-https    Install default: http
  --traefik-http-entrypoint NAME      Default: web
  --traefik-https-entrypoint NAME     Default: websecure
  --traefik-certificate-resolver NAME Default: letsencrypt
Traefik identifiers: 1..63 ASCII characters, initial alphanumeric, then
alphanumeric, "_" or "-"; entrypoints must differ. Nondefault Traefik settings
require HTTPS. HTTPS requires Traefik and an established Middleware API.
Only settings already represented by the downloaded manifest can be changed.
operator-v0.1.0 is restricted and HTTP-only; it lacks all-namespace and HTTPS
capability. Update preserves unspecified settings. No Application API changes,
automatic rollback, adoption, downgrade or CRD replacement are performed.
Plans do not download or validate a target package and are not verified upgrades.
HELP
        ;;
        uninstall) cat <<'HELP'

uninstall options:
  --plan                    Read-only intended changes
  --yes                     Execution confirmation
  --remove-applications     Requires repeated exact --application selections
  --application NS/NAME     Explicit targets; requires --remove-applications
Default scope preserves Applications, workloads, shared sources, CRD and
namespaces. Generic labels do not grant deletion or adoption rights. Removal is
limited to receipt-recorded UIDs with resourceVersion preconditions. The obsolete
validating webhook is removed so it cannot point at a removed Service.
HELP
        ;;
        status) printf '\nstatus reports installation/version/Deployment readiness; no IngressClass is required.\n' ;;
    esac
}

quote_json() {
    local value=$1 char i code
    printf '"'
    for ((i=0; i<${#value}; i++)); do
        char=${value:i:1}
        case "$char" in
            '"') printf '\\"' ;;
            '\') printf '\\\\' ;;
            *) printf -v code '%d' "'$char"
               if ((code<32)); then printf '\\u%04x' "$code"; else printf '%s' "$char"; fi ;;
        esac
    done
    printf '"'
}

emit() {
    if [[ $output == json ]]; then
        printf '{"schemaVersion":1,"command":'; quote_json "$command"
        printf ',"mode":'; quote_json "$mode"
        printf ',"status":'; quote_json "$1"
        printf ',"context":'; quote_json "$context"
        printf ',"data":%s,"missing":%s,"changes":%s,"completedStages":%s,"failedStage":' "$data" "$missing" "$changes" "$completed_stages"
        quote_json "$failed_stage"; printf ',"message":'; quote_json "$2"; printf '}\n'
    else
        printf '%s %s: %s\n%s\n' "$command" "$mode" "$1" "$2"
        [[ -z $context ]] || printf 'Context: %s\n' "$context"
        [[ $data == '{}' ]] || printf 'Data: %s\n' "$data"
        [[ $missing == '[]' ]] || printf 'Missing: %s\n' "$missing"
        [[ $changes == '[]' ]] || printf 'Intended changes: %s\n' "$changes"
    fi
}

fail() {
    local message=$2
    if [[ $execution_started == true ]]; then
        failed_stage=$current_stage installation=partial ready=false installed_version=''
        refresh_data
        message+=' Installation is incomplete; completed changes were retained. Inspect status and the operation receipt before retrying; automatic rollback is not implemented.'
    fi
    emit error "$message"
    exit "$1"
}

add_missing() { missing=${missing%]}; [[ $missing == '[' ]] || missing+=,; missing+="\"$1\"]"; }
release_version() { [[ $1 =~ ^operator-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; }
identifier() { [[ ${#1} -ge 1 && ${#1} -le 63 && $1 =~ ^[A-Za-z0-9][A-Za-z0-9_-]*$ ]]; }
dns_label() { [[ ${#1} -le 63 && $1 =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ ]]; }
dns_subdomain() { [[ ${#1} -le 253 && $1 =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$ ]]; }

validate_network() {
    [[ $network == http || $network == traefik-https ]] || fail 2 'Invalid network mode.'
    identifier "$http_entry" && identifier "$https_entry" && identifier "$resolver" || fail 2 'Invalid Traefik identifier.'
    [[ $http_entry != "$https_entry" ]] || fail 2 'HTTP and HTTPS entrypoints must differ.'
    [[ $network != http || ( $http_entry == web && $https_entry == websecure && $resolver == letsencrypt ) ]] || fail 2 'Nondefault HTTPS settings require traefik-https mode.'
}

query() {
    local response
    if ! response=$(kubectl --context="$context" --request-timeout="${timeout}s" "$@" 2>&1); then
        [[ $execution_started != true ]] || fail 5 'Installation resource inspection failed; no destructive rollback was attempted.'
        case "$response" in
            *Forbidden*|*forbidden*) fail 3 'Forbidden: cannot read the requested cluster resource in the selected context.' ;;
            *'context does not exist'*|*'invalid context'*) fail 3 'Invalid context: selected context does not exist.' ;;
            *) fail 3 'Discovery failed: the selected context is unreachable or resource access failed.' ;;
        esac
    fi
    query_result=$response
}

refresh_data() {
    data=$(jq -cn --arg state "$installation" --arg installed "$installed_version" --arg target "$version" \
        --argjson ready "$ready" --argjson config "$stored_configuration" --argjson classes "$classes" --argjson resources "$cluster_resources" '
        {installationState:$state,installedVersion:$installed,targetVersion:$target,
         readiness:{ready:$ready,scope:"Operator Deployment only; not end-to-end routing"},
         configuration:$config,ingressClasses:$classes,knownClusterResources:$resources,
         imageAvailability:{verified:false,prerequisite:"Archive image already available on every eligible node; import method not selected"}}')
}

resource_name() {
    case "$1" in
        Namespace) resource_result=namespaces ;; ConfigMap) resource_result=configmaps ;;
        ServiceAccount) resource_result=serviceaccounts ;; Service) resource_result=services ;;
        Job) resource_result=jobs.batch ;; Deployment) resource_result=deployments.apps ;;
        Role) resource_result=roles.rbac.authorization.k8s.io ;; RoleBinding) resource_result=rolebindings.rbac.authorization.k8s.io ;;
        ClusterRole) resource_result=clusterroles.rbac.authorization.k8s.io ;; ClusterRoleBinding) resource_result=clusterrolebindings.rbac.authorization.k8s.io ;;
        CustomResourceDefinition) resource_result=customresourcedefinitions.apiextensions.k8s.io ;;
        ValidatingWebhookConfiguration) resource_result=validatingwebhookconfigurations.admissionregistration.k8s.io ;;
        Secret) resource_result=secrets ;; Application) resource_result=applications.paas.mhmirzaei.ir ;;
        *) fail 4 'Unknown installation resource identity.' ;;
    esac
}

get_descriptor() {
    local entry=$1 ns kind name
    kind=$(printf '%s' "$entry" | jq -r .kind); ns=$(printf '%s' "$entry" | jq -r '.namespace//""'); name=$(printf '%s' "$entry" | jq -r .name)
    resource_name "$kind"
    local args=(get "$resource_result/$name" --ignore-not-found)
    [[ -z $ns ]] || args+=(--namespace="$ns")
    if [[ $kind == Secret ]]; then args+=('-o=jsonpath-as-json={.metadata}'); else args+=(-o json); fi
    query "${args[@]}"
    if [[ $kind == Secret && -n $query_result ]]; then query_result=$(printf '%s' "$query_result" | jq -c '{apiVersion:"v1",kind:"Secret",metadata:.}'); fi
}

deployment_ready() {
    jq -e '(.spec.replicas//1) as $n | .metadata.deletionTimestamp==null and $n>0 and
      .status.observedGeneration>=.metadata.generation and .status.updatedReplicas==$n and
      .status.replicas==$n and .status.readyReplicas>=$n and .status.availableReplicas>=$n and
      any(.status.conditions[]?;.type=="Available" and .status=="True")' >/dev/null 2>&1
}

discover_installation() {
    local objects record deployment entry object resources_intact=true
    query get deployments,configmaps,serviceaccounts,services,jobs,roles,rolebindings --namespace=paas-system -o json
    objects=$query_result
    printf '%s' "$objects" | jq -e '.items|type=="array"' >/dev/null 2>&1 || fail 3 'Invalid installation discovery response.'
    record=$(printf '%s' "$objects" | jq -c '[.items[]|select(.kind=="ConfigMap" and .metadata.name=="paasctl-installation")][0]//null')
    deployment=$(printf '%s' "$objects" | jq -c '[.items[]|select(.kind=="Deployment" and .metadata.name=="operator")][0]//null')
    if [[ $record != null ]]; then
        state_object=$record
        receipt=$(printf '%s' "$record" | jq -c '.data.state|fromjson?' 2>/dev/null)
        if [[ -z $receipt ]] || ! printf '%s' "$record" | jq -e --argjson s "${receipt:-null}" '
          .metadata.labels["app.kubernetes.io/managed-by"]=="paasctl" and
          .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$s.installationId and .metadata.deletionTimestamp==null and
          ($s.installationId|type=="string" and test("^paas-[0-9a-f]{32}$")) and
          ($s.targetPackage.release_version|type=="string" and test("^operator-v[0-9]+\\.[0-9]+\\.[0-9]+$")) and
          ($s.targetPackage.source_revision|type=="string" and test("^([0-9a-f]{40}|[0-9a-f]{64})$")) and
          $s.targetPackage.image_reference==("paas-engine/operator:"+$s.targetPackage.source_revision) and
          ($s.installedVersion=="" or $s.installedVersion==$s.installedPackage.release_version) and
          ($s.operation.command|IN("install","update","uninstall")) and
          ($s.operation.stage|IN("bootstrap","runtime","admission","complete")) and
          ($s.operation.completedStages|type=="array" and all(.[];IN("preflight","bootstrap","runtime","admission"))) and
          ($s.operation.stage!="complete" or ($s.installedVersion==$s.targetPackage.release_version and
            $s.installedPackage==$s.targetPackage and $s.operation.completedStages==["preflight","bootstrap","runtime","admission"])) and
          ($s.configuration|
            type=="object" and (keys==(["ingressClass","networkMode","traefikHttpEntrypoint","traefikHttpsEntrypoint","traefikCertificateResolver"]|sort)) and
            (.ingressClass|type=="string" and length>0 and length<=253 and test("^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$")) and
            (.networkMode=="http" or .networkMode=="traefik-https") and
            all(.traefikHttpEntrypoint,.traefikHttpsEntrypoint,.traefikCertificateResolver;type=="string" and test("^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$")) and
            .traefikHttpEntrypoint!=.traefikHttpsEntrypoint and
            (.networkMode!="http" or (.traefikHttpEntrypoint=="web" and .traefikHttpsEntrypoint=="websecure" and .traefikCertificateResolver=="letsencrypt"))) and
          ($s.resources|type=="array") and
          all($s.resources[]; (.uid|type=="string" and length>0) and (.resourceVersion|type=="string" and length>0) and
            (.name|type=="string" and test("^[a-z0-9][a-z0-9.-]*$")) and
            (.namespace|type=="string" and (length==0 or test("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$"))) and
            (if .kind=="CustomResourceDefinition" then .apiVersion=="apiextensions.k8s.io/v1" and .namespace=="" and .name=="applications.paas.mhmirzaei.ir"
             elif .kind=="Secret" then .apiVersion=="v1" and .namespace=="paas-system" and .name=="operator-webhook-tls"
             elif .kind=="ValidatingWebhookConfiguration" then .apiVersion=="admissionregistration.k8s.io/v1" and .namespace=="" and .name=="operator-validating-webhook"
             elif .kind=="ServiceAccount" then .apiVersion=="v1" and .namespace=="paas-system" and (.name|IN("operator","operator-bootstrap"))
             elif .kind=="Service" then .apiVersion=="v1" and .namespace=="paas-system" and .name=="operator-webhook"
             elif .kind=="Job" then .apiVersion=="batch/v1" and .namespace=="paas-system" and .name=="operator-bootstrap"
             elif .kind=="Deployment" then .apiVersion=="apps/v1" and .namespace=="paas-system" and .name=="operator"
             elif .kind=="ClusterRole" or .kind=="ClusterRoleBinding" then .apiVersion=="rbac.authorization.k8s.io/v1" and .namespace=="" and (.name|IN("operator","operator-bootstrap","operator-ingress-class"))
             elif .kind=="Role" or .kind=="RoleBinding" then .apiVersion=="rbac.authorization.k8s.io/v1" and
               ((.namespace=="paas-system" and .name=="operator-bootstrap") or
                (. as $e|.name=="operator" and ($s.targetPackage.target_namespaces//""|split(",")|index($e.namespace))!=null))
             else false end))' >/dev/null 2>&1; then
            installation=conflict
        else
            installation=partial
            installation_id=$(printf '%s' "$receipt" | jq -r .installationId)
            installed_version=$(printf '%s' "$receipt" | jq -r '.installedVersion//""')
            stored_configuration=$(printf '%s' "$receipt" | jq -c .configuration)
            while IFS= read -r entry; do
                get_descriptor "$entry"; object=$query_result
                if [[ -z $object ]]; then installation=partial; installed_version=''; resources_intact=false; continue; fi
                if ! printf '%s' "$object" | jq -e --argjson e "$entry" --arg id "$installation_id" '
                  .metadata.uid==$e.uid and .metadata.deletionTimestamp==null and
                  .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
                  (if .kind=="Secret" or .kind=="ValidatingWebhookConfiguration" or .kind=="CustomResourceDefinition" then
                    (.metadata.labels["paas.mhmirzaei.ir/installation-id"]//$id)==$id
                   else .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id end)' >/dev/null 2>&1; then installation=conflict; fi
            done < <(printf '%s' "$receipt" | jq -c '.resources[]')
            if [[ $resources_intact == true && $deployment != null && $installation != conflict && -n $installed_version && $(printf '%s' "$receipt" | jq -r .operation.stage) == complete ]]; then
                if printf '%s' "$deployment" | jq -e --argjson s "$receipt" '
                  .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$s.installationId and
                  .spec.template.spec.containers[0].image==$s.installedPackage.image_reference and
                  .spec.template.spec.containers[0].args==$s.runtimeArgs' >/dev/null 2>&1; then
                    installation=installed
                    if printf '%s' "$deployment" | deployment_ready; then ready=true; fi
                else installation=conflict; fi
            fi
        fi
    elif [[ $deployment != null || $(printf '%s' "$objects" | jq '[.items[]|select(.metadata.labels["paas.mhmirzaei.ir/install-stage"]!=null)]|length') != 0 ]]; then
        installation=partial
    fi
    local resource
    for resource in clusterroles.rbac.authorization.k8s.io/operator-bootstrap clusterrolebindings.rbac.authorization.k8s.io/operator-bootstrap validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook; do
        query get "$resource" --ignore-not-found -o json
        if [[ -n $query_result ]]; then
            if ! printf '%s' "$query_result" | jq -e '.metadata.labels["app.kubernetes.io/managed-by"]|IN("paas-engine","paasctl")' >/dev/null 2>&1; then installation=conflict; ready=false
            elif [[ $installation == absent ]]; then installation=partial; fi
            cluster_resources=$(printf '%s' "$cluster_resources" | jq -c --argjson o "$query_result" '.+[{kind:$o.kind,name:$o.metadata.name,ownershipVerified:false}]')
        fi
    done
    refresh_data
}

read_answer() {
    printf '%s' "$2"
    if ! IFS= read -r answer; then add_missing "$1"; emit incomplete 'Terminal input ended; no changes performed.'; exit 2; fi
    printf '\n'
}

prompt_network() {
    printf 'Network modes\n  1. HTTP (default)\n  2. Traefik HTTPS\n'
    while :; do
        read_answer network-mode 'Network choice [1]: '
        case "$answer" in ''|1) network=http; return ;; 2) network=traefik-https; return ;; *) printf '[input] Enter 1 or 2.\n' ;; esac
    done
}

prompt_identifier() {
    local key=$1 question=$2 default=$3 other=${4:-}
    while :; do
        read_answer "$key" "$question [$default]: "
        [[ -n $answer ]] || answer=$default
        if identifier "$answer" && [[ $answer != "$other" ]]; then return; fi
        printf '[input] Use a distinct 1..63-character ASCII identifier with an alphanumeric start.\n'
    done
}

prompt_install_network() {
    [[ $set_network == true ]] || prompt_network
    if [[ $network == traefik-https ]]; then
        if [[ $set_http == false ]]; then
            local other=''
            [[ $set_https == false ]] || other=$https_entry
            prompt_identifier traefik-http-entrypoint 'HTTP entrypoint' web "$other"; http_entry=$answer
        fi
        if [[ $set_https == false ]]; then prompt_identifier traefik-https-entrypoint 'HTTPS entrypoint' websecure "$http_entry"; https_entry=$answer; fi
        if [[ $set_resolver == false ]]; then prompt_identifier traefik-certificate-resolver 'Certificate resolver' letsencrypt; resolver=$answer; fi
    fi
}

prompt_version() {
    local response versions count i
    command -v curl >/dev/null 2>&1 || fail 3 'Cannot fetch release versions: curl is unavailable.'
    response=$(curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time "$timeout" --max-filesize 4194304 \
        'https://api.github.com/repos/mirzawho/paas-engine/releases' 2>/dev/null) || fail 3 'Release version list request failed.'
    versions=$(printf '%s' "$response" | jq -ce 'if type!="array" then error("releases") else
      [.[]|select(.draft!=true and .prerelease!=true)|.tag_name|select(type=="string" and
      test("^operator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$"))] |
      unique | sort_by(ltrimstr("operator-v")|split(".")|map(tonumber)) end' 2>/dev/null) || fail 3 'Release version list is invalid or unavailable.'
    count=$(printf '%s' "$versions" | jq length)
    ((count>0)) || fail 3 'No published Operator versions are available; release list is empty.'
    printf 'Published Operator versions\n'
    for ((i=0;i<count;i++)); do printf '  %s. %s\n' "$((i+1))" "$(printf '%s' "$versions" | jq -r --argjson i "$i" '.[$i]')"; done
    while :; do
        read_answer version 'Version choice (required number): '
        for ((i=1;i<=count;i++)); do
            if [[ $answer == "$i" ]]; then version=$(printf '%s' "$versions" | jq -r --argjson i "$((i-1))" '.[$i]'); return; fi
        done
        printf '[input] Choose a displayed number; there is no default.\n'
    done
}

discover_ingress() {
    local count i controller
    query get ingressclasses.networking.k8s.io -o json
    classes=$(printf '%s' "$query_result" | jq -ce '[.items[]|{name:.metadata.name,controller:.spec.controller,default:(.metadata.annotations["ingressclass.kubernetes.io/is-default-class"]=="true")}]' 2>/dev/null) || fail 3 'Invalid IngressClass discovery response.'
    count=$(printf '%s' "$classes" | jq length)
    ((count>0)) || fail 3 'No IngressClass is available in the selected context.'
    if [[ -z $ingress_class ]]; then
        if ((count==1)); then ingress_class=$(printf '%s' "$classes" | jq -r '.[0].name')
        elif [[ $interactive == true ]]; then
            printf 'IngressClass choices\n'
            for ((i=0;i<count;i++)); do printf '  %s. %s\n' "$((i+1))" "$(printf '%s' "$classes" | jq -r --argjson i "$i" '.[$i].name')"; done
            while [[ -z $ingress_class ]]; do
                read_answer ingress-class 'IngressClass choice (required number): '
                for ((i=1;i<=count;i++)); do [[ $answer != "$i" ]] || ingress_class=$(printf '%s' "$classes" | jq -r --argjson i "$((i-1))" '.[$i].name'); done
            done
        else add_missing ingress-class; return; fi
    fi
    controller=$(printf '%s' "$classes" | jq -r --arg name "$ingress_class" '.[]|select(.name==$name)|.controller')
    [[ -n $controller ]] || fail 2 'Selected IngressClass does not exist.'
    if [[ $interactive == true && $command == install && $yes == false ]]; then prompt_install_network; validate_network; fi
    if [[ $network == traefik-https ]]; then
        [[ $controller == traefik.io/ingress-controller ]] || fail 3 'HTTPS requires a Traefik IngressClass controller.'
        query get customresourcedefinitions.apiextensions.k8s.io/middlewares.traefik.io --ignore-not-found -o json
        printf '%s' "$query_result" | jq -e '.spec.group=="traefik.io" and .spec.names.kind=="Middleware" and .spec.scope=="Namespaced" and any(.spec.versions[]?;.name=="v1alpha1" and .served==true) and any(.status.conditions[]?;.type=="Established" and .status=="True")' >/dev/null 2>&1 || fail 3 'An established Traefik Middleware API is required.'
    fi
    stored_configuration=$(jq -cn --arg i "$ingress_class" --arg n "$network" --arg h "$http_entry" --arg s "$https_entry" --arg r "$resolver" '{ingressClass:$i,networkMode:$n,traefikHttpEntrypoint:$h,traefikHttpsEntrypoint:$s,traefikCertificateResolver:$r}')
    refresh_data
}

cleanup_workspace() {
    [[ -n $workspace ]] || return
    # Only our fixed private workspace, never downloaded paths, is removed.
    rm -f "$workspace"/* 2>/dev/null
    rmdir "$workspace" 2>/dev/null || :
}

installer_workspace() {
    local tool
    for tool in curl mktemp rm rmdir wc cmp tar awk sort uniq grep openssl; do command -v "$tool" >/dev/null 2>&1 || fail 3 'A documented installer prerequisite is unavailable.'; done
    if command -v sha256sum >/dev/null 2>&1; then hash_tool=sha256sum
    elif command -v shasum >/dev/null 2>&1; then hash_tool=shasum
    else fail 3 'SHA-256 utility is unavailable.'; fi
    umask 077
    workspace=$(mktemp -d "${TMPDIR:-/tmp}/paasctl.XXXXXX" 2>/dev/null) || fail 3 'Cannot create private installer workspace.'
    trap cleanup_workspace EXIT
}

hash_file() {
    local result
    if [[ $hash_tool == sha256sum ]]; then result=$(sha256sum "$1" 2>/dev/null); else result=$(shasum -a 256 "$1" 2>/dev/null); fi
    digest_result=${result%% *}
    [[ $digest_result =~ ^[0-9a-f]{64}$ ]] || fail 3 'Cannot hash release asset.'
}

prepare_package() {
    local asset limit bytes key value line config member image_id image_reference source scope targets
    for asset in install.yaml operator-image.tar metadata.txt SHA256SUMS; do
        case "$asset" in install.yaml) limit=8388608 ;; operator-image.tar) limit=536870912 ;; metadata.txt) limit=65536 ;; *) limit=4096 ;; esac
        curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time "$timeout" --max-filesize "$limit" \
            --output "$workspace/$asset" "https://github.com/mirzawho/paas-engine/releases/download/$version/$asset" 2>/dev/null || fail 3 'A fixed versioned release asset could not be downloaded.'
        [[ -f $workspace/$asset && ! -L $workspace/$asset ]] || fail 3 'Invalid release asset file.'
        bytes=$(wc -c < "$workspace/$asset"); ((bytes>0 && bytes<=limit)) || fail 3 'Release asset is empty or exceeds its size bound.'
    done
    : > "$workspace/expected-sums"
    for asset in install.yaml operator-image.tar metadata.txt; do hash_file "$workspace/$asset"; printf '%s  %s\n' "$digest_result" "$asset" >> "$workspace/expected-sums"; done
    cmp -s "$workspace/expected-sums" "$workspace/SHA256SUMS" || fail 4 'Release asset SHA256 checksums do not match.'
    asset_hashes=$(jq -Rn '[inputs|split("  ")|{key:.[1],value:.[0]}]|from_entries' < "$workspace/expected-sums")
    package_metadata='{}'
    while IFS= read -r line || [[ -n $line ]]; do
        [[ $line == *=* ]] || fail 4 'Invalid release metadata line.'
        key=${line%%=*}; value=${line#*=}
        [[ $key =~ ^[a-z][a-z0-9_]*$ && ! $value =~ [[:cntrl:]] ]] || fail 4 'Invalid release metadata field.'
        printf '%s' "$package_metadata" | jq -e --arg k "$key" 'has($k)|not' >/dev/null || fail 4 'Duplicate release metadata field.'
        package_metadata=$(printf '%s' "$package_metadata" | jq -c --arg k "$key" --arg v "$value" '.+{($k):$v}')
    done < "$workspace/metadata.txt"
    printf '%s' "$package_metadata" | jq -e --arg v "$version" '
      .release_version==$v and (.source_revision|test("^([0-9a-f]{40}|[0-9a-f]{64})$")) and
      .image_reference==("paas-engine/operator:"+.source_revision) and (.image_id|test("^sha256:[0-9a-f]{64}$")) and
      .platform=="linux/arm64" and (.ingress_class|type=="string" and length>0) and
      (((.namespace_scope//"")=="all" and (.target_namespaces//"")=="") or
       ((.namespace_scope//"")=="" and (.target_namespaces|type=="string" and length>0)))' >/dev/null 2>&1 || fail 4 'Release version, source revision, image identity or scope metadata is inconsistent.'
    source=$(printf '%s' "$package_metadata" | jq -r .source_revision)
    image_reference=$(printf '%s' "$package_metadata" | jq -r .image_reference)
    image_id=$(printf '%s' "$package_metadata" | jq -r .image_id)
    # Read named archive members to stdout only; never extract archive paths.
    tar -tf "$workspace/operator-image.tar" > "$workspace/members" 2>/dev/null || fail 4 'Invalid image archive.'
    (( $(sort "$workspace/members" | uniq -d | wc -l) == 0 )) || fail 4 'Duplicate image archive members.'
    awk '/^\// || /(^|\/)\.\.(\/|$)/ {exit 1}' "$workspace/members" || fail 4 'Unsafe image archive member path.'
    tar -xOf "$workspace/operator-image.tar" manifest.json > "$workspace/archive-manifest" 2>/dev/null || fail 4 'Image archive manifest is missing.'
    jq -e --arg image "$image_reference" --arg id "${image_id#sha256:}" '
      type=="array" and length==1 and .[0].RepoTags==[$image] and
      (.[0].Config==($id+".json") or .[0].Config==("blobs/sha256/"+$id)) and
      (.[0].Layers|type=="array" and length>0)' "$workspace/archive-manifest" >/dev/null 2>&1 || fail 4 'Image archive reference or ID differs from release metadata.'
    member=$(jq -r '.[0].Config' "$workspace/archive-manifest")
    tar -xOf "$workspace/operator-image.tar" "$member" > "$workspace/archive-config" 2>/dev/null || fail 4 'Image archive config is missing.'
    hash_file "$workspace/archive-config"
    [[ sha256:$digest_result == "$image_id" ]] || fail 4 'Image archive config ID differs from metadata.'
    jq -e --arg source "$source" '.os=="linux" and .architecture=="arm64" and .config.Labels["org.opencontainers.image.revision"]==$source' "$workspace/archive-config" >/dev/null 2>&1 || fail 4 'Image archive source revision or platform differs from metadata.'
    # Containerd Docker-save archives also expose an OCI entrypoint. Reconcile
    # that path too, so its image reference/config cannot disagree with Docker.
    if grep -qx 'index.json' "$workspace/members"; then
        local oci_digest
        tar -xOf "$workspace/operator-image.tar" index.json > "$workspace/archive-index" 2>/dev/null || fail 4 'Cannot read OCI image archive index.'
        jq -e --arg image "$image_reference" --arg source "$source" '
          .schemaVersion==2 and (.manifests|length)==1 and
          (.manifests[0].digest|test("^sha256:[0-9a-f]{64}$")) and
          .manifests[0].mediaType=="application/vnd.oci.image.manifest.v1+json" and
          all(.manifests[0].annotations//{}|to_entries[];
            if .key=="io.containerd.image.name" then (.value==$image or .value==("docker.io/"+$image))
            elif .key=="org.opencontainers.image.ref.name" then .value==$source else true end)' "$workspace/archive-index" >/dev/null 2>&1 || fail 4 'OCI image archive reference differs from metadata.'
        oci_digest=$(jq -r '.manifests[0].digest' "$workspace/archive-index")
        tar -xOf "$workspace/operator-image.tar" "blobs/sha256/${oci_digest#sha256:}" > "$workspace/oci-manifest" 2>/dev/null || fail 4 'OCI image archive manifest is missing.'
        hash_file "$workspace/oci-manifest"
        [[ sha256:$digest_result == "$oci_digest" ]] || fail 4 'OCI image archive manifest digest differs from index.'
        jq -e --arg id "$image_id" '.config.digest==$id' "$workspace/oci-manifest" >/dev/null 2>&1 || fail 4 'OCI image archive config ID differs from metadata.'
    fi
    # kubectl decodes the ORIGINAL YAML. This is local client dry-run, not apply,
    # and its JSON is private working data, never an additional release asset.
    if ! kubectl --context="$context" --request-timeout="${timeout}s" create --dry-run=client --validate=false -f "$workspace/install.yaml" -o json > "$workspace/decoded" 2>/dev/null; then fail 4 'Cannot decode the release installation YAML.'; fi
    jq -sce '[.[]|if .kind=="List" then .items[] else . end] | select(length>0)' "$workspace/decoded" > "$workspace/objects" 2>/dev/null || fail 4 'Invalid installation manifest.'
    scope=$(printf '%s' "$package_metadata" | jq -r '.namespace_scope//""'); targets=$(printf '%s' "$package_metadata" | jq -r '.target_namespaces//""')
    if [[ -n $targets ]]; then
        local namespace
        local namespaces=()
        IFS=, read -r -a namespaces <<< "$targets"
        for namespace in "${namespaces[@]}"; do dns_label "$namespace" || fail 4 'Invalid restricted namespace metadata.'; done
    fi
    jq -e --arg image "$image_reference" --arg scope "$scope" --arg targets "$targets" --arg ingress "$(printf '%s' "$package_metadata" | jq -r .ingress_class)" '
      def stage: .metadata.labels["paas.mhmirzaei.ir/install-stage"];
      all(.[]; (stage=="bootstrap" or stage=="runtime") and (.metadata.name|type=="string") and
        (.metadata.uid==null and .metadata.resourceVersion==null)) and
      ([.[]|[.apiVersion,.kind,(.metadata.namespace//""),.metadata.name]]|unique|length)==length and
      ([.[]|select(.kind=="Job")]|length)==1 and ([.[]|select(.kind=="Deployment")]|length)==1 and
      all(.[]|select(.kind=="Job" or .kind=="Deployment");
        (.spec.template.spec.containers|length)==1 and .spec.template.spec.containers[0] as $c |
        $c.image==$image and $c.imagePullPolicy=="Never" and
        ($c.args|type=="array" and all(.[];type=="string" and startswith("--")) and (unique|length)==length) and
        ($c.args|index("--ingress-class="+$ingress))!=null and
        (if $scope=="all" then ($c.args|index("--all-namespaces"))!=null else ($c.args|index("--namespaces="+$targets))!=null end) and
        (if .kind=="Job" then stage=="bootstrap" and ($c.args|map(select(.=="--bootstrap-only")))==["--bootstrap-only"]
         else stage=="runtime" and ($c.args|map(select(startswith("--bootstrap-only")))|length)==0 end))' "$workspace/objects" >/dev/null 2>&1 || fail 4 'Manifest image, scope, bootstrap argument or release identity is inconsistent.'
    # Rebind only settings the manifest already exposes. Missing newer flags are
    # not license to add capabilities to the published historical binary.
    jq -e --argjson c "$stored_configuration" '
      {"--network-mode":$c.networkMode,"--traefik-http-entrypoint":$c.traefikHttpEntrypoint,
       "--traefik-https-entrypoint":$c.traefikHttpsEntrypoint,"--traefik-certificate-resolver":$c.traefikCertificateResolver} as $wanted |
      {"--network-mode":"http","--traefik-http-entrypoint":"web","--traefik-https-entrypoint":"websecure","--traefik-certificate-resolver":"letsencrypt"} as $defaults |
      all(.[]|select(.kind=="Job" or .kind=="Deployment"); .spec.template.spec.containers[0].args as $args |
        all($wanted|to_entries[]; . as $e | $e.value==$defaults[$e.key] or any($args[];startswith($e.key+"="))))' "$workspace/objects" >/dev/null 2>&1 || fail 4 'Requested network settings are unsupported: downloaded manifest does not expose those settings.'
    if [[ $network == traefik-https ]]; then
        jq -e 'any(.[];.kind=="ClusterRole" and .metadata.name=="operator-ingress-class") and
          any(.[];.kind=="ClusterRoleBinding" and .metadata.name=="operator-ingress-class")' "$workspace/objects" >/dev/null 2>&1 || fail 4 'Requested HTTPS settings are unsupported: manifest lacks selected IngressClass access.'
    fi
    jq -c --argjson c "$stored_configuration" '
      {"--ingress-class":$c.ingressClass,"--network-mode":$c.networkMode,"--traefik-http-entrypoint":$c.traefikHttpEntrypoint,
       "--traefik-https-entrypoint":$c.traefikHttpsEntrypoint,"--traefik-certificate-resolver":$c.traefikCertificateResolver} as $values |
      map(if .kind=="Job" or .kind=="Deployment" then .spec.template.spec.containers[0].args |=
        map(. as $a|split("=")[0] as $f|if $values|has($f) then $f+"="+$values[$f] else $a end)
        elif .kind=="ClusterRole" and .metadata.name=="operator-ingress-class" then
          (.rules[]|select(.resources|index("ingressclasses"))).resourceNames=[$c.ingressClass]
        else . end)' "$workspace/objects" > "$workspace/effective" || fail 4 'Cannot bind manifest settings.'
    jq -S -c '.[]|select(.kind=="CustomResourceDefinition")|.spec' "$workspace/objects" > "$workspace/crd-spec"
}

permission_check() {
    local response
    local args=(auth can-i "$1" "$2")
    [[ -z ${3:-} ]] || args+=(--namespace="$3")
    response=$(kubectl --context="$context" --request-timeout="${timeout}s" "${args[@]}" 2>/dev/null) || fail 3 'Required Kubernetes action is not authorized.'
    [[ $response == yes ]] || fail 3 'Required Kubernetes action is not authorized.'
}

preflight() {
    local object entry kind ns
    query version -o json
    printf '%s' "$query_result" | jq -e '.serverVersion.gitVersion|test("^v1\\.37\\.[0-9]+([+.-][A-Za-z0-9.-]+)?$")' >/dev/null 2>&1 || fail 3 'This installer requires Kubernetes 1.37.'
    query get nodes -o json
    printf '%s' "$query_result" | jq -e '[.items[]|select(.spec.unschedulable!=true)] as $n|($n|length)>0 and all($n[];.status.nodeInfo.architecture=="arm64" and .status.nodeInfo.operatingSystem=="linux")' >/dev/null 2>&1 || fail 3 'All eligible nodes must be Linux arm64; mixed platforms are unsupported.'
    while IFS= read -r entry; do
        get_descriptor "$entry"; object=$query_result
        kind=$(printf '%s' "$entry" | jq -r .kind); ns=$(printf '%s' "$entry" | jq -r .namespace)
        if [[ -n $object ]]; then
            if [[ $kind == CustomResourceDefinition ]]; then
                printf '%s' "$object" | normalize_crd > "$workspace/live-crd"
                cmp -s "$workspace/live-crd" "$workspace/crd-spec" || fail 4 'Live CRD differs from target; CRD replacement is not performed.'
                printf '%s' "$object" | jq -e '.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine"' >/dev/null || fail 4 'Cannot adopt a foreign CRD.'
            else verify_owned "$entry" "$object"; fi
        elif [[ $command == update ]]; then fail 4 'An installed component is missing; refusing to recreate it.'; fi
        resource_name "$kind"
        permission_check get "$resource_result" "$ns"
        permission_check create "$resource_result" "$ns"
        permission_check patch "$resource_result" "$ns"
    done < <(jq -c '.[]|{apiVersion,kind,namespace:(.metadata.namespace//""),name:.metadata.name}' "$workspace/effective")
    for entry in '{"apiVersion":"v1","kind":"Secret","namespace":"paas-system","name":"operator-webhook-tls"}' '{"apiVersion":"admissionregistration.k8s.io/v1","kind":"ValidatingWebhookConfiguration","namespace":"","name":"operator-validating-webhook"}'; do
        get_descriptor "$entry"
        [[ -z $query_result ]] || verify_owned "$entry" "$query_result"
    done
    query get namespaces/paas-system --ignore-not-found -o json
    namespace_object=$query_result
    if [[ -n $namespace_object ]]; then printf '%s' "$namespace_object" | jq -e '.metadata.deletionTimestamp==null and .status.phase!="Terminating"' >/dev/null || fail 4 'System namespace is terminating.'; fi
    [[ -n $namespace_object ]] || permission_check create namespaces
    permission_check create configmaps paas-system
    permission_check update configmaps/paasctl-installation paas-system
    permission_check watch jobs.batch paas-system
    permission_check watch deployments.apps paas-system
    permission_check watch customresourcedefinitions.apiextensions.k8s.io
    permission_check create applications.paas.mhmirzaei.ir paas-system
}

normalize_crd() {
    jq -S -c '.spec|if .conversion=={strategy:"None"} then del(.conversion) else . end|if .preserveUnknownFields==false then del(.preserveUnknownFields) else . end'
}

verify_owned() {
    local entry=$1 object=$2 recorded
    recorded=$(printf '%s' "$receipt" | jq -c --argjson e "$entry" '[.resources[]?|select(.kind==$e.kind and .name==$e.name and .namespace==$e.namespace)][0]//null')
    [[ $recorded != null ]] || fail 4 'An installation identity already exists without a matching receipt; refusing adoption.'
    printf '%s' "$object" | jq -e --argjson e "$recorded" --arg id "$installation_id" '
      .metadata.uid==$e.uid and .metadata.deletionTimestamp==null and
      .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
      (if .kind=="Secret" or .kind=="ValidatingWebhookConfiguration" or .kind=="CustomResourceDefinition" then
         (.metadata.labels["paas.mhmirzaei.ir/installation-id"]//$id)==$id
       else .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id end)' >/dev/null 2>&1 || fail 4 'Recorded component was replaced, has foreign ownership or is terminating; refusing mutation.'
}

api_write() {
    local body=$1 verb=$2 response
    response=$(printf '%s' "$body" | kubectl --context="$context" --request-timeout="${timeout}s" "$verb" -f - -o json 2>/dev/null) || fail 5 'Installation write failed or conflicted.'
    printf '%s' "$response" | jq -e --argjson b "$body" '.kind==$b.kind and .metadata.name==$b.metadata.name and (.metadata.namespace//"")==($b.metadata.namespace//"") and (.metadata.uid|type=="string" and length>0) and (.metadata.resourceVersion|type=="string" and length>0) and .metadata.deletionTimestamp==null and ($b.metadata.uid==null or .metadata.uid==$b.metadata.uid)' >/dev/null 2>&1 || fail 5 'Installation write did not return the expected observed identity.'
    api_result=$response
    changes=$(printf '%s' "$changes" | jq -c --arg v "$verb" --argjson o "$response" '.+[{action:$v,kind:$o.kind,namespace:($o.metadata.namespace//""),name:$o.metadata.name,uid:$o.metadata.uid}]')
}

persist_state() {
    local body uid rv
    uid=$(printf '%s' "$state_object" | jq -r .metadata.uid); rv=$(printf '%s' "$state_object" | jq -r .metadata.resourceVersion)
    query get configmaps/paasctl-installation --namespace=paas-system -o json
    printf '%s' "$query_result" | jq -e --arg u "$uid" --arg r "$rv" '.metadata.uid==$u and .metadata.resourceVersion==$r and .metadata.deletionTimestamp==null' >/dev/null 2>&1 || fail 4 'Installation receipt changed concurrently.'
    body=$(printf '%s' "$state_object" | jq -c --argjson s "$receipt" '.data.state=($s|tojson)')
    api_write "$body" replace
    state_object=$api_result
}

record_object() {
    local object=$1
    receipt=$(printf '%s' "$receipt" | jq -c --argjson o "$object" '
      {apiVersion:$o.apiVersion,kind:$o.kind,namespace:($o.metadata.namespace//""),name:$o.metadata.name,uid:$o.metadata.uid,resourceVersion:$o.metadata.resourceVersion} as $e |
      .resources=([.resources[]|select(.uid!=$e.uid)]+[$e])')
    persist_state
}

complete_stage() {
    receipt=$(printf '%s' "$receipt" | jq -c --arg s "$current_stage" '.operation.completedStages+=[$s]')
    persist_state
    completed_stages=$(printf '%s' "$receipt" | jq -c .operation.completedStages)
}

execution_wait() {
    if [[ $interactive == true ]]; then printf '[wait] %s; timeout %ss\n' "$*" "$timeout"; fi
    kubectl --context="$context" --request-timeout="${timeout}s" "$@" --timeout="${timeout}s" >/dev/null 2>&1 || fail 5 'Installation readiness condition was not met within the requested timeout.'
}

execution_progress() {
    if [[ $output == human && -t 0 && -t 1 ]]; then printf '[%s/4] %s\n' "$1" "$2"; fi
}

apply_stage() {
    local stage=$1 object entry response existing
    while IFS= read -r object; do
        entry=$(printf '%s' "$object" | jq -c '{apiVersion,kind,namespace:(.metadata.namespace//""),name:.metadata.name}')
        get_descriptor "$entry"; existing=$query_result
        if [[ -n $existing ]]; then
            if [[ $(printf '%s' "$entry" | jq -r .kind) == CustomResourceDefinition ]]; then record_object "$existing"; continue; fi
            verify_owned "$entry" "$existing"
            # Completed Jobs are immutable; retain the UID until explicit update
            # deletes it with preconditions before applying the real Job again.
            if [[ $(printf '%s' "$entry" | jq -r .kind) == Job ]]; then continue; fi
            object=$(printf '%s' "$object" | jq -c --argjson old "$existing" '.metadata.uid=$old.metadata.uid|.metadata.resourceVersion=$old.metadata.resourceVersion')
        fi
        object=$(printf '%s' "$object" | jq -c --arg id "$installation_id" --arg v "$version" --arg s "$(printf '%s' "$package_metadata" | jq -r .source_revision)" '
          .metadata.labels["app.kubernetes.io/managed-by"]="paas-engine"|.metadata.labels["paas.mhmirzaei.ir/installation-id"]=$id|
          .metadata.annotations["paas.mhmirzaei.ir/release-version"]=$v|.metadata.annotations["paas.mhmirzaei.ir/source-revision"]=$s')
        api_write "$object" apply
        record_object "$api_result"
    done < <(jq -c --arg s "$stage" '.[]|select(.metadata.labels["paas.mhmirzaei.ir/install-stage"]==$s)' "$workspace/effective")
}

capture_admission() {
    local entry object
    for entry in '{"apiVersion":"v1","kind":"Secret","namespace":"paas-system","name":"operator-webhook-tls"}' '{"apiVersion":"admissionregistration.k8s.io/v1","kind":"ValidatingWebhookConfiguration","namespace":"","name":"operator-validating-webhook"}'; do
        get_descriptor "$entry"; object=$query_result
        printf '%s' "$object" | jq -e '.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and .metadata.deletionTimestamp==null and (.metadata.uid|type=="string" and length>0) and (.metadata.resourceVersion|type=="string" and length>0)' >/dev/null 2>&1 || fail 5 'Bootstrap admission resources are missing or conflicting.'
        record_object "$object"
    done
}

verify_runtime() {
    query get deployments.apps/operator --namespace=paas-system -o json
    local desired
    desired=$(jq -c '.[]|select(.kind=="Deployment")' "$workspace/effective")
    printf '%s' "$query_result" | jq -e --argjson d "$desired" '.spec.template.spec.containers[0].image==$d.spec.template.spec.containers[0].image and .spec.template.spec.containers[0].args==$d.spec.template.spec.containers[0].args' >/dev/null 2>&1 && printf '%s' "$query_result" | deployment_ready || fail 5 'Operator Deployment is not current and available with the requested image and configuration.'
}

verify_admission() {
    local hook rv uid probe
    query get validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook -o json
    hook=$query_result
    printf '%s' "$hook" | jq -e '.metadata.deletionTimestamp==null and (.webhooks|length)==1 and (.webhooks[0]|.failurePolicy=="Fail" and .sideEffects=="None" and (.namespaceSelector//{})=={} and (.objectSelector//{})=={} and (.matchConditions//[]|length)==0 and .clientConfig.service=={namespace:"paas-system",name:"operator-webhook",path:"/validate-application",port:443} and (.clientConfig.caBundle|length)>0)' >/dev/null 2>&1 || fail 5 'Admission webhook wiring or fail-closed profile is invalid.'
    uid=$(printf '%s' "$hook" | jq -r .metadata.uid); rv=$(printf '%s' "$hook" | jq -r .metadata.resourceVersion)
    probe='{"apiVersion":"paas.mhmirzaei.ir/v1alpha1","kind":"Application","metadata":{"namespace":"paas-system","name":"paasctl-admission-check"},"spec":{"image":"nginx:latest","resources":{"cpu":"100m","memory":"64Mi"},"port":80}}'
    printf '%s' "$probe" | kubectl --context="$context" --request-timeout="${timeout}s" create --dry-run=server -f - -o json >/dev/null 2>&1 || fail 5 'Server-side Application dry-run could not reach admission.'
    query get validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook -o json
    printf '%s' "$query_result" | jq -e --arg u "$uid" --arg r "$rv" '.metadata.uid==$u and .metadata.resourceVersion==$r and .metadata.deletionTimestamp==null' >/dev/null 2>&1 || fail 5 'Admission changed during verification.'
}

confirm_operation() {
    [[ $interactive == true && $yes == false ]] || return 0
    printf '[review] %s, context %s, version %s\nConfiguration: %s\n' "$command" "$context" "$version" "$stored_configuration"
    read_answer yes 'Proceed? [y/N]: '
    case "$answer" in y|Y|yes|YES) return 0 ;; *) changes='[]'; emit success 'Cancelled; no changes performed.'; return 1 ;; esac
}

delete_owned() {
    local entry=$1 object=$2 api kind ns name plural path options
    api=$(printf '%s' "$entry" | jq -r .apiVersion); kind=$(printf '%s' "$entry" | jq -r .kind)
    ns=$(printf '%s' "$entry" | jq -r .namespace); name=$(printf '%s' "$entry" | jq -r .name)
    printf '%s' "$object" | jq -e --argjson e "$entry" '.metadata.uid==$e.uid and (.metadata.resourceVersion|type=="string" and length>0)' >/dev/null 2>&1 || fail 4 'Foreign replacement or missing deletion precondition.'
    resource_name "$kind"; plural=${resource_result%%.*}
    if [[ $api == */* ]]; then path="/apis/$api"; else path="/api/$api"; fi
    [[ -z $ns ]] || path+="/namespaces/$ns"
    path+="/$plural/$name"
    options=$(printf '%s' "$object" | jq -c '{apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:.metadata.uid,resourceVersion:.metadata.resourceVersion},propagationPolicy:"Foreground"}')
    printf '%s' "$options" | kubectl --context="$context" --request-timeout="${timeout}s" delete --raw "$path" -f - >/dev/null 2>&1 || fail 5 'Preconditioned deletion failed or object changed concurrently.'
    changes=$(printf '%s' "$changes" | jq -c --argjson e "$entry" '.+[$e+{action:"delete"}]')
}

remove_entry() {
    local entry=$1
    get_descriptor "$entry"
    [[ -z $query_result ]] || delete_owned "$entry" "$query_result"
    receipt=$(printf '%s' "$receipt" | jq -c --argjson e "$entry" '.resources|=map(select(.uid!=$e.uid))')
    persist_state
}

stop_runtime() {
    local object uid rv replicas selector name
    query get deployments.apps/operator --namespace=paas-system -o json; object=$query_result
    verify_owned '{"kind":"Deployment","namespace":"paas-system","name":"operator"}' "$object"
    rv=$(printf '%s' "$object" | jq -r .metadata.resourceVersion); replicas=$(printf '%s' "$object" | jq -r '.spec.replicas//1')
    kubectl --context="$context" --request-timeout="${timeout}s" scale deployment/operator --namespace=paas-system --replicas=0 --current-replicas="$replicas" --resource-version="$rv" >/dev/null 2>&1 || fail 5 'Current runtime could not be stopped with its verified identity.'
    selector=$(printf '%s' "$object" | jq -r '.spec.selector.matchLabels|to_entries|map(.key+"="+.value)|join(",")')
    [[ -n $selector ]] || fail 4 'Runtime has no usable Pod selector.'
    query get pods -l "$selector" --namespace=paas-system -o json
    while IFS= read -r name; do [[ -z $name ]] || execution_wait wait "pod/$name" --namespace=paas-system --for=delete; done < <(printf '%s' "$query_result" | jq -r '.items[]?.metadata.name')
    query get pods -l "$selector" --namespace=paas-system -o json
    [[ $(printf '%s' "$query_result" | jq '.items|length') == 0 ]] || fail 5 'Old Operator Pods are still present; refusing overlapping runtimes.'
}

install_operation() {
    local entry body original_receipt=$receipt
    confirm_operation || return 0
    changes='[]'
    [[ $installation == absent || ( $installation == partial && -n $receipt ) || $command == update ]] || fail 4 'Fresh install cannot adopt existing resources.'
    if [[ $command == install && -n $receipt ]]; then
        [[ $(printf '%s' "$receipt" | jq -r .operation.command) == install ]] || fail 4 'Interrupted update or uninstall requires explicit recovery, not automatic install resume.'
        stored_configuration=$(printf '%s' "$receipt" | jq -c .configuration)
    fi
    installer_workspace
    execution_progress 1 'Verify package, identity, prior image prerequisite and permissions'
    prepare_package
    if [[ $command == update ]]; then
        [[ $installation == installed ]] || fail 4 'Update requires an installed receipt.'
        [[ $version == "$installed_version" ]] || version_gt "$version" "$installed_version" || fail 4 'Downgrades are refused.'
        query get deployments.apps/operator --namespace=paas-system -o json
        printf '%s' "$query_result" | jq -e --argjson s "$receipt" '.spec.template.spec.containers[0].args==$s.runtimeArgs and .spec.template.spec.containers[0].image==$s.installedPackage.image_reference' >/dev/null 2>&1 || fail 4 'Live runtime configuration drifted; refusing to reset it.'
    elif [[ -n $receipt ]]; then
        [[ $(printf '%s' "$receipt" | jq -r .operation.command) == install && $(printf '%s' "$receipt" | jq -r .targetPackage.release_version) == "$version" ]] || fail 4 'Resume requires the exact interrupted fresh-install target.'
        jq -en --argjson old "$(printf '%s' "$receipt" | jq -c .targetPackage)" --argjson new "$package_metadata" '$old==$new' >/dev/null || fail 4 'Release identity changed since the interrupted install.'
        jq -en --argjson old "$(printf '%s' "$receipt" | jq -c .assetHashes)" --argjson new "$asset_hashes" '$old==$new' >/dev/null || fail 4 'Release asset bytes changed since the interrupted install.'
        stored_configuration=$(printf '%s' "$receipt" | jq -c .configuration)
    fi
    preflight
    if [[ -z $receipt ]]; then
        installation_id="paas-$(openssl rand -hex 16 2>/dev/null)"
        [[ $installation_id =~ ^paas-[0-9a-f]{32}$ ]] || fail 3 'Installation identity entropy is unavailable.'
        receipt=$(jq -cn --arg id "$installation_id" --argjson c "$stored_configuration" --argjson p "$package_metadata" --argjson hashes "$asset_hashes" '{installationId:$id,installedVersion:"",configuration:$c,installedPackage:null,targetPackage:$p,assetHashes:$hashes,operation:{command:"install",stage:"bootstrap",completedStages:["preflight"]},resources:[]}')
        execution_started=true current_stage=bootstrap completed_stages='["preflight"]'
        if [[ -z $namespace_object ]]; then api_write '{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"paas-system"}}' create; fi
        body=$(jq -cn --arg id "$installation_id" --argjson s "$receipt" '{apiVersion:"v1",kind:"ConfigMap",metadata:{namespace:"paas-system",name:"paasctl-installation",labels:{"app.kubernetes.io/managed-by":"paasctl","paas.mhmirzaei.ir/installation-id":$id}},data:{state:($s|tojson)}}')
        api_write "$body" create; state_object=$api_result
    else
        execution_started=true current_stage=bootstrap completed_stages='["preflight"]'
        receipt=$(printf '%s' "$receipt" | jq -c --arg cmd "$command" --argjson p "$package_metadata" --argjson c "$stored_configuration" --argjson hashes "$asset_hashes" '.targetPackage=$p|.configuration=$c|.assetHashes=$hashes|.operation={command:$cmd,stage:"bootstrap",completedStages:["preflight"]}')
        persist_state
        if [[ $command == update ]]; then
            stop_runtime
            while IFS= read -r entry; do remove_entry "$entry"; done < <(printf '%s' "$receipt" | jq -c '.resources[]|select(.kind=="Job")')
        fi
    fi
    execution_progress 2 'Apply bootstrap dependencies and wait for Job Complete'
    apply_stage bootstrap
    execution_wait wait jobs.batch/operator-bootstrap --namespace=paas-system --for=condition=Complete
    query get jobs.batch/operator-bootstrap --namespace=paas-system -o json
    verify_owned '{"kind":"Job","namespace":"paas-system","name":"operator-bootstrap"}' "$query_result"
    printf '%s' "$query_result" | jq -e 'any(.status.conditions[]?;.type=="Complete" and .status=="True") and (any(.status.conditions[]?;.type=="Failed" and .status=="True")|not)' >/dev/null 2>&1 || fail 5 'Bootstrap Job did not complete.'
    capture_admission
    complete_stage
    current_stage=runtime
    execution_progress 3 'Apply runtime resources and wait for current readiness'
    receipt=$(printf '%s' "$receipt" | jq -c '.operation.stage="runtime"'); persist_state
    apply_stage runtime
    execution_wait wait customresourcedefinitions.apiextensions.k8s.io/applications.paas.mhmirzaei.ir --for=condition=Established
    execution_wait rollout status deployments.apps/operator --namespace=paas-system
    verify_runtime
    complete_stage
    current_stage=admission
    execution_progress 4 'Verify admission and finalize the installed version'
    receipt=$(printf '%s' "$receipt" | jq -c '.operation.stage="admission"'); persist_state
    verify_admission
    receipt=$(printf '%s' "$receipt" | jq -c --arg v "$version" --argjson a "$(jq -c '.[]|select(.kind=="Deployment")|.spec.template.spec.containers[0].args' "$workspace/effective")" '.installedVersion=$v|.installedPackage=.targetPackage|.runtimeArgs=$a|.operation.stage="complete"|.operation.completedStages+=["admission"]')
    persist_state
    completed_stages='["preflight","bootstrap","runtime","admission"]' installed_version=$version installation=installed ready=true failed_stage=''
    refresh_data
    emit success 'Installation completed after bootstrap, runtime readiness and admission checks. Image import method and prior node availability remain operator prerequisites; live routing is not verified.'
}

version_gt() {
    jq -en --arg a "${1#operator-v}" --arg b "${2#operator-v}" '($a|split(".")|map(tonumber))>($b|split(".")|map(tonumber))' >/dev/null
}

uninstall_operation() {
    local entry kind target ns name object
    [[ -n $receipt && ( $installation == installed || $installation == partial ) ]] || fail 4 'Uninstall requires an owned installed or partial receipt.'
    confirm_operation || return 0
    changes='[]' execution_started=true current_stage=runtime completed_stages='[]'
    receipt=$(printf '%s' "$receipt" | jq -c '.operation={command:"uninstall",stage:"runtime",completedStages:[]}'); persist_state
    # Preserve the existing bootstrap Job deletion behavior; no Pod-window fix.
    for kind in Job ValidatingWebhookConfiguration Secret Deployment Service ClusterRoleBinding ClusterRole RoleBinding Role ServiceAccount; do
        while IFS= read -r entry; do remove_entry "$entry"; done < <(printf '%s' "$receipt" | jq -c --arg k "$kind" '.resources[]|select(.kind==$k)')
        if [[ $kind == ValidatingWebhookConfiguration || $kind == Secret ]]; then
            # A partial bootstrap can create admission before its UID is recorded.
            # Only these fixed engine-owned identities qualify for legacy cleanup.
            if [[ $kind == Secret ]]; then entry='{"apiVersion":"v1","kind":"Secret","namespace":"paas-system","name":"operator-webhook-tls"}'
            else entry='{"apiVersion":"admissionregistration.k8s.io/v1","kind":"ValidatingWebhookConfiguration","namespace":"","name":"operator-validating-webhook"}'; fi
            get_descriptor "$entry"; object=$query_result
            if [[ -n $object ]] && printf '%s' "$object" | jq -e --arg id "$installation_id" '
              (.metadata.labels["app.kubernetes.io/managed-by"]|IN("paas-engine","paasctl")) and
              (.metadata.labels["paas.mhmirzaei.ir/installation-id"]//$id)==$id' >/dev/null 2>&1; then
                entry=$(printf '%s' "$entry" | jq -c --arg uid "$(printf '%s' "$object" | jq -r .metadata.uid)" '.uid=$uid')
                delete_owned "$entry" "$object"
            fi
        fi
    done
    for target in "${applications[@]}"; do
        ns=${target%%/*}; name=${target#*/}
        entry=$(jq -cn --arg n "$ns" --arg name "$name" '{apiVersion:"paas.mhmirzaei.ir/v1alpha1",kind:"Application",namespace:$n,name:$name}')
        get_descriptor "$entry"; object=$query_result
        [[ -n $object ]] || continue
        entry=$(printf '%s' "$entry" | jq -c --arg uid "$(printf '%s' "$object" | jq -r .metadata.uid)" '.uid=$uid')
        delete_owned "$entry" "$object"
    done
    entry=$(printf '%s' "$state_object" | jq -c '{apiVersion,kind,namespace:.metadata.namespace,name:.metadata.name,uid:.metadata.uid}')
    delete_owned "$entry" "$state_object"
    installation=absent installed_version='' ready=false stored_configuration='{}' failed_stage=''
    refresh_data
    emit success 'Operator installation removed. Selected Applications, if any, were removed; unrelated Applications, workloads, shared sources, the CRD and namespaces were preserved.'
}

main() {
    command=${1:-help} mode=execute output=human context='' timeout=120
    data='{}' missing='[]' changes='[]' completed_stages='[]' failed_stage='' execution_started=false current_stage='' workspace='' receipt=''
    version='' ingress_class='' network=http http_entry=web https_entry=websecure resolver=letsencrypt
    local yes=false remove=false flag value supplied item previous='' original_configuration
    local set_ingress=false set_network=false set_http=false set_https=false set_resolver=false interactive=false answer
    local applications=()
    classes='[]' cluster_resources='[]' stored_configuration='{}' installation=absent installed_version='' ready=false
    [[ $# == 0 ]] || shift
    for item in "$@"; do
        case "$item" in --output=json|--output=human) output=${item#*=} ;; json|human) [[ $previous != --output ]] || output=$item ;; esac
        [[ $item != --plan || $command == status ]] || mode=plan
        previous=$item
    done
    if [[ $output == human && -t 0 && -t 1 ]]; then show_logo; fi
    case "$command" in
        help|--help|-h) [[ $# -le 1 ]] || fail 2 'Help accepts at most one command.'; case "${1:-help}" in help|install|update|uninstall|status) usage "${1:-help}"; return ;; *) fail 2 'Unknown help command.' ;; esac ;;
        status) mode=status ;; install|update|uninstall) ;; *) fail 2 'Unknown command. Use help.' ;;
    esac
    while (($#)); do
        flag=$1; shift; supplied=false
        if [[ $flag == *=* ]]; then value=${flag#*=}; flag=${flag%%=*}; supplied=true; fi
        case "$flag" in
            --help|-h) [[ $supplied == false && $# == 0 ]] || fail 2 'Help accepts no value or trailing arguments.'; usage "$command"; return ;;
            --plan|--yes|--no-color|--remove-applications)
                [[ $supplied == false ]] || fail 2 'Boolean options do not take values.'
                case "$flag" in --plan) [[ $command != status ]] || fail 2 'Status does not take --plan.'; mode=plan ;; --yes) [[ $command != status ]] || fail 2 'Status does not take --yes.'; yes=true ;; --remove-applications) [[ $command == uninstall ]] || fail 2 'Application removal is only valid for uninstall.'; remove=true ;; esac ;;
            --output|--timeout|--version|--ingress-class|--network-mode|--traefik-http-entrypoint|--traefik-https-entrypoint|--traefik-certificate-resolver|--application)
                if [[ $supplied == false ]]; then [[ $# -gt 0 && $1 != --* ]] || fail 2 'An option requires a value.'; value=$1; shift; fi
                [[ -n $value ]] || fail 2 'Option values must not be empty.'
                case "$flag" in
                    --output) [[ $value == human || $value == json ]] || fail 2 'Output must be human or json.'; output=$value ;;
                    --timeout) [[ $value =~ ^[0-9]+$ && $value =~ [1-9] && ${#value} -le 6 ]] || fail 2 'Timeout must be a positive integer.'; timeout=$value ;;
                    --application) [[ $command == uninstall && $value == */* ]] && dns_label "${value%%/*}" && dns_subdomain "${value#*/}" || fail 2 'Application requires an exact namespace/name for uninstall.'; applications+=("$value") ;;
                    *) [[ $command == install || $command == update ]] || fail 2 'This option is only valid for install/update.'
                       case "$flag" in
                          --version) release_version "$value" || fail 2 'Version must be operator-vMAJOR.MINOR.PATCH.'; version=$value ;;
                          --ingress-class) dns_subdomain "$value" || fail 2 'IngressClass must be a resource name.'; ingress_class=$value; set_ingress=true ;;
                          --network-mode) network=$value; set_network=true ;; --traefik-http-entrypoint) http_entry=$value; set_http=true ;;
                          --traefik-https-entrypoint) https_entry=$value; set_https=true ;; --traefik-certificate-resolver) resolver=$value; set_resolver=true ;;
                       esac ;;
                esac ;;
            *) fail 2 'Unknown option or unexpected positional argument. Use command --help.' ;;
        esac
    done
    [[ ${#applications[@]} == 0 || $remove == true ]] || fail 2 'Application selections require --remove-applications.'
    [[ $remove != true || ${#applications[@]} -gt 0 ]] || add_missing application
    if [[ $command == install ]]; then validate_network; fi
    [[ $network == http || $network == traefik-https ]] || fail 2 'Invalid network mode.'
    identifier "$http_entry" && identifier "$https_entry" && identifier "$resolver" || fail 2 'Invalid Traefik identifier.'
    if [[ $output == human && -t 0 && -t 1 && $mode == execute ]]; then interactive=true; fi
    if [[ $command == install || $command == update ]]; then [[ -n $version || $interactive == true ]] || add_missing version; fi
    [[ $mode != execute || $yes == true || $interactive == true ]] || add_missing yes
    if [[ $missing != '[]' && $mode != plan ]]; then emit incomplete 'Required inputs are missing; no prompting or changes performed.'; return 2; fi
    command -v jq >/dev/null 2>&1 || fail 3 'Prerequisite missing: jq.'
    command -v kubectl >/dev/null 2>&1 || fail 3 'Prerequisite missing: kubectl.'
    trap 'fail 130 "Interrupted; inspect status before recovery."' INT
    context=$(kubectl --request-timeout="${timeout}s" config current-context 2>/dev/null) || fail 3 'No current context is available.'
    [[ -n $context && ! $context =~ [[:cntrl:]] ]] || fail 3 'No valid current context is available.'
    discover_installation
    original_configuration=$stored_configuration
    if [[ $command == status ]]; then
        [[ $installation != conflict ]] || fail 4 'Installation ownership or metadata conflict.'
        [[ $installation != partial ]] || fail 5 'Partial installation detected; readiness unavailable.'
        [[ $installation != installed || $ready == true ]] || fail 5 'Installed Operator Deployment is not ready.'
        emit success 'Installation discovery complete; readiness is limited to the Operator Deployment.'; return
    fi
    [[ $installation != conflict ]] || fail 4 'Installation ownership or metadata conflict; no adoption rights inferred.'
    if [[ $command == update ]]; then
        [[ $installation == installed ]] || fail 4 'Update requires a supported installed state, not an absent or partial installation.'
        [[ $set_ingress == true ]] || ingress_class=$(printf '%s' "$stored_configuration" | jq -r .ingressClass)
        [[ $set_network == true ]] || network=$(printf '%s' "$stored_configuration" | jq -r .networkMode)
        [[ $set_http == true ]] || http_entry=$(printf '%s' "$stored_configuration" | jq -r .traefikHttpEntrypoint)
        [[ $set_https == true ]] || https_entry=$(printf '%s' "$stored_configuration" | jq -r .traefikHttpsEntrypoint)
        [[ $set_resolver == true ]] || resolver=$(printf '%s' "$stored_configuration" | jq -r .traefikCertificateResolver)
    fi
    if [[ $command == install || $command == update ]]; then
        if [[ -z $version && $interactive == true ]]; then prompt_version; fi
        validate_network
        discover_ingress
        [[ $missing == '[]' ]] || { emit incomplete 'Required choices remain unresolved; select a version and any ambiguous IngressClass.'; return 2; }
        if [[ $command == update && $version == "$installed_version" && $stored_configuration == "$original_configuration" ]]; then
            changes='[]'; refresh_data; emit success 'No change: requested version and configuration match the installation.'; return
        fi
        if [[ $command == install && $installation == installed ]]; then
            if [[ $version == "$installed_version" && $stored_configuration == "$original_configuration" ]]; then changes='[]'; refresh_data; emit success 'No change: requested version and configuration match the installation.'; return; fi
            fail 4 'Already installed; install never silently becomes update.'
        fi
        changes='["Validate release identity and permissions; apply bootstrap, wait, then runtime; preserve Applications and unspecified settings."]'
    else changes='["Remove only receipt-recorded installation identities; preserve CRD, Applications, workloads, shared sources and namespaces by default."]'; fi
    refresh_data
    if [[ $mode == plan ]]; then emit success 'Read-only plan. Package and CRD validation are deferred to execution; resolver selection is not TLS verification.'; return; fi
    if [[ $command == uninstall ]]; then uninstall_operation; else install_operation; fi
}

main "$@"
