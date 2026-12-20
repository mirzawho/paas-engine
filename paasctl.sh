#!/usr/bin/env bash

# Standalone CLI. Downloaded/cluster-supplied content is data, never executable.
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
--output json for noninteractive discovery. Redirected execution never prompts.
Plans/status are read-only. Execution consumes a published schema-v1 lifecycle
package for an explicit operator-vMAJOR.MINOR.PATCH target. No lifecycle package
is published yet: the only public release, operator-v0.1.0, is the historical
restricted archive format, not this lifecycle package. Install/update therefore
fail closed until a matching package is published; they never invent a target.

Common options:
  --output human|json     Default: human (plain text)
  --no-color              Plain output (currently always plain)
  --timeout SECONDS       Positive integer; default: 120 per API request
  --help                  Standalone help; no clients or cluster required

JSON stdout is one object: schemaVersion:1, command, mode (plan|execute|status),
status (success|incomplete|error), context, data object, missing array,
changes array, completedStages array, failedStage string, message string.
Plans never claim completed mutation stages. Errors do not include raw client logs.
Exit codes: 0 success; 2 usage/missing inputs; 3 prerequisites/discovery;
4 ownership/conflict/unsupported migration; 5 operation/readiness failure;
130 interrupted. See docs/paasctl.md for scope and verification limits.
HELP
    case "$1" in
        install|update)
            cat <<'HELP'

install/update options:
  --plan                             Read-only; no --yes required
  --yes                              Execution confirmation, not a choice
  --version operator-vMAJOR.MINOR.PATCH  Explicit target; no latest discovery
  --ingress-class NAME                One discovered class is automatic;
                                     many require a choice, even with a default
  --network-mode http|traefik-https    Install default: http
  --traefik-http-entrypoint NAME      Default: web
  --traefik-https-entrypoint NAME     Default: websecure
  --traefik-certificate-resolver NAME Default: letsencrypt
Traefik identifiers: 1..63 ASCII characters, initial alphanumeric, then
alphanumeric, "_" or "-"; entrypoints must differ. HTTP accepts these exact
defaults, including explicitly supplied defaults, but not nondefault overrides.
HTTPS requires a Traefik spec.controller and an established Middleware API.
A resolver name is selection only, not proof of resolver configuration or TLS.
Update preserves unspecified settings. Install never silently becomes update.
Package/source-target/CRD validation is deferred to execution; plans are not
verified upgrades. Only execution downloads fixed release assets, and a missing
published package is a reported prerequisite failure, never a fabricated target.
HELP
            ;;
        uninstall)
            cat <<'HELP'

uninstall options:
  --plan                    Read-only intended changes
  --yes                     Execution confirmation
  --remove-applications     Requires repeated exact --application selections
  --application NS/NAME     Explicit targets; requires --remove-applications
Default scope preserves Applications, workloads, shared sources, CRD and
namespaces. Generic labels do not grant deletion or adoption rights. Removal is
limited to receipt-recorded UIDs with resourceVersion preconditions, and the
obsolete validating-webhook configuration is deleted so it cannot block
Application requests by pointing at a removed Service.
HELP
            ;;
        status)
            printf '\nstatus reads the current context and reports installation/version/readiness.\n'
            printf 'No IngressClass prerequisite is required, including for an absent installation.\n'
            ;;
    esac
}

# Dependency-free encoding keeps usage errors machine-readable even without jq.
quote_json() {
    local value=$1 char i code
    printf '"'
    for ((i=0; i<${#value}; i++)); do
        char=${value:i:1}
        case "$char" in
            '"') printf '\\"' ;;
            '\') printf '\\\\' ;;
            *)
                printf -v code '%d' "'$char"
                if ((code < 32)); then
                    printf '\\u%04x' "$code"
                else
                    printf '%s' "$char"
                fi
                ;;
        esac
    done
    printf '"'
}

emit() {
    local status=$1 message=$2
    if [[ $output == json ]]; then
        printf '{"schemaVersion":1,"command":'; quote_json "$command"
        printf ',"mode":'; quote_json "$mode"
        printf ',"status":'; quote_json "$status"
        printf ',"context":'; quote_json "$context"
        printf ',"data":%s,"missing":%s,"changes":%s,' "$data" "$missing" "$changes"
        printf '"completedStages":%s,"failedStage":' "$completed_stages"; quote_json "$failed_stage"
        printf ',"message":'; quote_json "$message"
        printf '}\n'
    else
        printf '%s %s: %s\n' "$command" "$mode" "$status"
        printf '%s\n' "$message"
        [[ -z $context ]] || printf 'Context: %s\n' "$context"
        [[ $data == '{}' ]] || printf 'Data: %s\n' "$data"
        [[ $missing == '[]' ]] || printf 'Missing: %s\n' "$missing"
        [[ $changes == '[]' ]] || printf 'Intended changes: %s\n' "$changes"
    fi
}

fail() {
    local message=$2
    if [[ $execution_started == true ]]; then
        failed_stage=$current_stage
        # Discovery predates these writes. Report known execution progress
        # without another cluster read or treating an incomplete install as ready.
        if [[ $changes != '[]' ]]; then
            [[ $installation == conflict ]] || installation=partial
        fi
        installed_version='' ready=false
        refresh_data
        if [[ $command == install ]]; then
            message+=" Installation is incomplete; completed changes were retained. Inspect status and the operation receipt. An interrupted fresh install can be resumed by rerunning install with its recorded target version; automatic rollback is not implemented."
        else
            message+=" Installation is incomplete; completed changes were retained. Inspect status and the operation receipt before retrying; automatic rollback is not implemented."
        fi
    fi
    emit error "$message"
    exit "$1"
}

add_missing() {
    [[ $missing == '[]' ]] && missing='[' || missing=${missing%]}
    [[ $missing == '[' ]] || missing+=,
    missing+="\"$1\"]"
}

identifier() {
    [[ ${#1} -ge 1 && ${#1} -le 63 && $1 =~ ^[A-Za-z0-9][A-Za-z0-9_-]*$ ]]
}

release_version() {
    [[ $1 =~ ^operator-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
}

dns_label() {
    [[ ${#1} -le 63 && $1 =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ ]]
}

dns_subdomain() {
    [[ ${#1} -le 253 && $1 =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$ ]]
}

validate_network() {
    [[ $network == http || $network == traefik-https ]] || fail 2 'Invalid network mode.'
    identifier "$http_entry" && identifier "$https_entry" && identifier "$resolver" ||
        fail 2 'Traefik identifiers must be 1..63 ASCII characters with an initial alphanumeric.'
    [[ $http_entry != "$https_entry" ]] || fail 2 'HTTP and HTTPS entrypoints must differ.'
    if [[ $network == http && ( $http_entry != web || $https_entry != websecure || $resolver != letsencrypt ) ]]; then
        fail 2 'Nondefault HTTPS settings require traefik-https mode.'
    fi
}

# Client errors are classified but never copied: they can contain paths/tokens.
query() {
    local response
    if ! response=$(kubectl --context="$context" --request-timeout="${timeout}s" "$@" 2>&1); then
        if [[ $execution_started == true ]]; then
            fail 5 'Installation resource inspection failed; no destructive rollback was attempted.'
        fi
        case "$response" in
            *Forbidden*|*forbidden*) fail 3 'Forbidden: cannot read the requested cluster resource in the selected context.' ;;
            *'context does not exist'*|*'invalid context'*) fail 3 'Invalid context: selected context does not exist.' ;;
            *) fail 3 'Discovery failed: selected context is unreachable or resource access failed.' ;;
        esac
    fi
    query_result=$response
}

discover_installation() {
    local objects record deployment residual valid image_version
    query get deployments,configmaps,serviceaccounts,services,jobs,roles,rolebindings \
        --namespace=paas-system -o json
    objects=$query_result
    printf '%s' "$objects" | jq -e '.items | type == "array"' >/dev/null 2>&1 ||
        fail 3 'Invalid installation discovery response.'
    record=$(printf '%s' "$objects" | jq -c '[.items[] | select(.kind == "ConfigMap" and .metadata.name == "paasctl-installation")][0] // null')
    deployment=$(printf '%s' "$objects" | jq -c '[.items[] | select(.kind == "Deployment" and .metadata.name == "operator")][0] // null')
    residual=$(printf '%s' "$objects" | jq '[.items[] | select(.metadata.labels["paas.mhmirzaei.ir/install-stage"] != null)] | length')
    installation=absent installed_version='' ready=false stored_configuration='{}'
    if [[ $record != null || $deployment != null || $residual != 0 ]]; then
        installation=partial
    fi
    record_is_modern=false
    if [[ $record != null ]] && printf '%s' "$record" | jq -e '.data|has("state")' >/dev/null 2>&1; then
        record_is_modern=true
        read_modern_record "$record"
    elif [[ $record != null ]]; then
        valid=$(printf '%s' "$record" | jq '
            .metadata.labels["app.kubernetes.io/managed-by"] == "paasctl" and
            .metadata.labels["paas.mhmirzaei.ir/install-stage"] == "runtime" and
            .data.schemaVersion == "1" and
            ((.data.installedVersion // .data.version) | type == "string") and
            (.data.version == null or .data.installedVersion == null or
             .data.version == .data.installedVersion)')
        if [[ $valid != true ]]; then
            installation=conflict
        else
            installed_version=$(printf '%s' "$record" | jq -r '.data.installedVersion // .data.version // ""')
            stored_configuration=$(printf '%s' "$record" | jq -c '
                (.data.configuration | fromjson?) // null')
            if ! printf '%s' "$stored_configuration" | jq -e '
                type == "object" and
                (.ingressClass | type == "string" and length > 0 and length <= 253 and
                    test("\\A[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*\\z")) and
                (.networkMode == "http" or .networkMode == "traefik-https") and
                all(.traefikHttpEntrypoint,.traefikHttpsEntrypoint,.traefikCertificateResolver;
                    type == "string" and length >= 1 and length <= 63 and
                    test("^[A-Za-z0-9][A-Za-z0-9_-]*$")) and
                (.traefikHttpEntrypoint != .traefikHttpsEntrypoint) and
                (.networkMode != "http" or
                    (.traefikHttpEntrypoint == "web" and .traefikHttpsEntrypoint == "websecure" and
                     .traefikCertificateResolver == "letsencrypt")) and
                (.namespaces | type == "array") and
                all(.namespaces[]; type == "string" and length > 0 and length <= 63 and
                    test("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$"))' >/dev/null 2>&1; then
                installation=conflict
                stored_configuration='{}'
            else
                # Only known, non-secret configuration fields may enter output.
                stored_configuration=$(printf '%s' "$stored_configuration" | jq -c '
                    {ingressClass,networkMode,traefikHttpEntrypoint,
                     traefikHttpsEntrypoint,traefikCertificateResolver,namespaces}')
            fi
        fi
    fi
    if [[ $deployment != null ]]; then
        valid=$(printf '%s' "$deployment" | jq '
            .metadata.labels["app.kubernetes.io/managed-by"] == "paasctl" and
            .metadata.labels["paas.mhmirzaei.ir/install-stage"] == "runtime"')
        image_version=$(printf '%s' "$deployment" | jq -r '
            [.spec.template.spec.containers[]? | select(.name == "operator") | .image][0] // ""')
        image_version=${image_version##*:}
        if [[ $record_is_modern == true ]]; then
            if [[ $installation != conflict ]]; then
                local op_stage
                op_stage=$(printf '%s' "$modern_receipt" | jq -r .operation.stage)
                if ! printf '%s' "$deployment" | jq -e --argjson state "$modern_receipt" --arg stage "$op_stage" '
                    .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
                    .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$state.installationId and
                    .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1" and
                    .metadata.uid==([$state.resources[]|select(.id=="operator-deployment")][0].uid) and
                    (($stage=="complete" and
                        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$state.targetPackage.version and
                        ([.spec.template.spec.containers[]?|select(.name=="operator")][0].image)==
                          ($state.targetPackage.image.repository+"@"+$state.targetPackage.image.manifestDigest))
                     or
                     ($stage!="complete" and
                        ((.metadata.annotations["paas.mhmirzaei.ir/release-version"]==$state.targetPackage.version and
                          ([.spec.template.spec.containers[]?|select(.name=="operator")][0].image)==
                            ($state.targetPackage.image.repository+"@"+$state.targetPackage.image.manifestDigest))
                         or
                         ($state.installedPackage!=null and
                          .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$state.installedPackage.version and
                          ([.spec.template.spec.containers[]?|select(.name=="operator")][0].image)==
                            ($state.installedPackage.image.repository+"@"+$state.installedPackage.image.manifestDigest)))))' >/dev/null 2>&1; then
                    installation=conflict ready=false
                elif [[ $op_stage == complete && -n $installed_version ]]; then
                    installation=installed
                    ready=$(printf '%s' "$deployment" | jq '
                      (.spec.replicas//1) as $n | .metadata.deletionTimestamp==null and $n>0 and
                      .status.observedGeneration>=.metadata.generation and .status.updatedReplicas==$n and
                      .status.replicas==$n and .status.readyReplicas>=$n and .status.availableReplicas>=$n and
                      any(.status.conditions[]?;.type=="Available" and .status=="True")')
                else
                    installation=partial ready=false
                fi
            fi
        elif [[ $valid != true || $record == null || $installation == conflict || $image_version != "$installed_version" ]]; then
            installation=conflict
        else
            installation=installed
            ready=$(printf '%s' "$deployment" | jq '
                (.spec.replicas // 1) as $desired |
                .metadata.deletionTimestamp == null and
                $desired > 0 and
                (.status.observedGeneration // 0) >= (.metadata.generation // 1) and
                (.status.updatedReplicas // 0) == $desired and
                (.status.replicas // 0) == $desired and
                (.status.readyReplicas // 0) >= $desired and
                (.status.availableReplicas // 0) >= $desired and
                any(.status.conditions[]?; .type == "Available" and .status == "True")')
        fi
    fi
    if [[ $record_is_modern == true && $modern_receipt != '' ]]; then
        # A recorded component that is missing or replaced means the installation
        # is not healthy, even if the Deployment still looks ready.
        local rec_entry rec_object rec_uid
        while IFS= read -r rec_entry; do
            [[ $rec_entry != null ]] || continue
            get_descriptor "$rec_entry"
            rec_object=$query_result
            rec_uid=$(printf '%s' "$rec_entry" | jq -r .uid)
            if [[ -z $rec_object ]]; then
                [[ $installation == conflict ]] || installation=partial
                ready=false
                continue
            fi
            if [[ $(printf '%s' "$rec_entry" | jq -r .kind) == Secret ]]; then
                rec_object=$(printf '%s' "$rec_object" | jq -c '{metadata:.}')
            fi
            if ! printf '%s' "$rec_object" | jq -e --arg uid "$rec_uid" '.metadata.uid==$uid' >/dev/null 2>&1; then
                installation=conflict ready=false
            elif ! printf '%s' "$rec_object" | jq -e '.metadata.deletionTimestamp==null' >/dev/null 2>&1; then
                [[ $installation == conflict ]] || installation=partial
                ready=false
            fi
        done < <(printf '%s' "$modern_receipt" | jq -c '.resources[]')
    fi
    if [[ -n $installed_version && ! $installed_version =~ ^operator-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
        installed_version=''
        installation=conflict
        ready=false
    fi
    discover_cluster_resources
    refresh_data
}

read_modern_record() {
    local record=$1 state_string
    state_string=$(printf '%s' "$record" | jq -r '.data.state|select(type=="string")' 2>/dev/null)
    if [[ -z $state_string || ${#state_string} -gt 1048576 ]] ||
        ! printf '%s' "$state_string" | strict_json_stream; then
        installation=conflict
        return
    fi
    modern_receipt=$(printf '%s' "$state_string" | jq -c . 2>/dev/null)
    if ! printf '%s' "$record" | jq -e --argjson s "$modern_receipt" '
      def keys_are($expected): type=="object" and (keys==($expected|sort));
      def dns: type=="string" and length>0 and length<=253 and
        test("\\A[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*\\z");
      def config:
        keys_are(["networkMode","ingressClass","traefikHttpEntrypoint","traefikHttpsEntrypoint","traefikCertificateResolver"]) and
        (.ingressClass|dns) and (.networkMode=="http" or .networkMode=="traefik-https") and
        all(.traefikHttpEntrypoint,.traefikHttpsEntrypoint,.traefikCertificateResolver;
          type=="string" and test("\\A[A-Za-z0-9][A-Za-z0-9_-]{0,62}\\z")) and
        .traefikHttpEntrypoint!=.traefikHttpsEntrypoint and
        (.networkMode!="http" or (.traefikHttpEntrypoint=="web" and .traefikHttpsEntrypoint=="websecure" and .traefikCertificateResolver=="letsencrypt"));
      .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
      .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$s.installationId and
      .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1" and .metadata.deletionTimestamp==null and
      ($s|keys_are(["schemaVersion","installationId","installedVersion","configuration","installedPackage","targetPackage","operation","resources"])) and
      $s.schemaVersion==1 and
      ($s.installationId|type)=="string" and ($s.installationId|length)<=63 and
      ($s.installationId|test("\\A[a-z0-9]([-a-z0-9]*[a-z0-9])?\\z")) and
      ($s.configuration|config) and
      ($s.installedVersion=="" or ($s.installedVersion|test("\\Aoperator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z"))) and
      ($s.targetPackage|keys_are(["schemaVersion","component","version","sourceRevision","platform","kubernetesMinor","scope","namespace","upgradeFrom","image","configuration","applicationCRDSpecSHA256","resources","checksums"])) and
      $s.targetPackage.schemaVersion==1 and $s.targetPackage.component=="operator" and
      ($s.targetPackage.version|test("\\Aoperator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z")) and
      ($s.targetPackage.upgradeFrom==null or ($s.targetPackage.upgradeFrom|test("\\Aoperator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z"))) and
      $s.targetPackage.platform=="linux/arm64" and $s.targetPackage.kubernetesMinor=="1.37" and
      $s.targetPackage.scope=="all-namespaces" and $s.targetPackage.namespace=="paas-system" and
      ($s.targetPackage.sourceRevision|test("\\A([0-9a-f]{40}|[0-9a-f]{64})\\z")) and
      (.metadata.annotations["paas.mhmirzaei.ir/source-revision"]==$s.targetPackage.sourceRevision or
       ($s.installedPackage!=null and .metadata.annotations["paas.mhmirzaei.ir/source-revision"]==$s.installedPackage.sourceRevision)) and
      (.metadata.annotations["paas.mhmirzaei.ir/release-version"]==$s.targetPackage.version or
       ($s.installedVersion!="" and .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$s.installedVersion)) and
      ($s.targetPackage.image|keys_are(["repository","manifestDigest"])) and
      $s.targetPackage.image.repository=="ghcr.io/mirzawho/paas-engine/operator" and
      ($s.targetPackage.image.manifestDigest|test("\\Asha256:[0-9a-f]{64}\\z")) and
      ($s.targetPackage.applicationCRDSpecSHA256|test("\\Asha256:[0-9a-f]{64}\\z")) and
      ($s.targetPackage.checksums|keys_are(["install.json","metadata.json"])) and
      all($s.targetPackage.checksums[];type=="string" and test("\\A[0-9a-f]{64}\\z")) and
      ($s.targetPackage.resources|type)=="array" and ($s.targetPackage.resources|length)>=16 and
      ($s.operation|keys_are(["id","command","jobName","targetConfiguration","stage","completedStages"])) and
      ($s.operation.id|dns) and ($s.operation.jobName|dns) and ($s.operation.jobName|length)<=63 and
      ($s.operation.command|IN("install","update","uninstall")) and $s.operation.targetConfiguration==$s.configuration and
      ($s.operation.stage|IN("bootstrap","runtime","admission","complete")) and
      ($s.operation.completedStages|type)=="array" and
      all($s.operation.completedStages[]; IN("preflight","bootstrap","runtime","admission")) and
      ($s.operation.completedStages|unique|length)==($s.operation.completedStages|length) and
      ($s.resources|type)=="array" and
      all($s.resources[]; . as $r |
        keys_are(["id","apiVersion","kind","namespace","name","stage","origin","condition","retain","uid","resourceVersion"]) and
        (.uid|type)=="string" and (.uid|length)>0 and (.resourceVersion|type)=="string" and
        any($s.targetPackage.resources[]; .id==$r.id and .apiVersion==$r.apiVersion and .kind==$r.kind and
          .namespace==$r.namespace and
          (.name==$r.name or
           (.id=="bootstrap-job" and
            ($r.name==$s.operation.jobName or
             ($r.name|test("\\Aoperator-bootstrap-[0-9a-f]{24}\\z"))))))) and
      (if $s.installedVersion!="" then
        $s.installedPackage!=null and $s.installedPackage.version==$s.installedVersion and
        ($s.operation.stage!="complete" or
          ($s.installedVersion==$s.targetPackage.version and $s.installedPackage==$s.targetPackage and
           $s.operation.completedStages==["preflight","bootstrap","runtime","admission"]))
       else $s.installedPackage==null end)' >/dev/null 2>&1; then
        installation=conflict modern_receipt='' stored_configuration='{}'
        return
    fi
    installed_version=$(printf '%s' "$modern_receipt" | jq -r .installedVersion)
    stored_configuration=$(printf '%s' "$modern_receipt" | jq -c .configuration)
    installation=partial
}

discover_cluster_resources() {
    local resource object manager kind name
    # Fixed identities only: no global role/webhook inventory or Secret data.
    for resource in clusterroles.rbac.authorization.k8s.io/operator-bootstrap \
        clusterrolebindings.rbac.authorization.k8s.io/operator-bootstrap \
        validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook; do
        query get "$resource" --ignore-not-found -o json
        object=$query_result
        [[ -n $object ]] || continue
        printf '%s' "$object" | jq -e 'type == "object" and (.metadata.name | type == "string")' >/dev/null 2>&1 ||
            fail 3 'Invalid known cluster-resource discovery response.'
        manager=$(printf '%s' "$object" | jq -r '.metadata.labels["app.kubernetes.io/managed-by"] // ""')
        # These markers support conservative read consistency only. They never
        # establish final lifecycle ownership, adoption or deletion authority.
        if [[ $manager != paasctl && $manager != paas-engine ]]; then
            installation=conflict ready=false
        elif [[ $installation == absent ]]; then
            installation=partial ready=false
        fi
        if printf '%s' "$object" | jq -e '.metadata.deletionTimestamp != null' >/dev/null; then
            [[ $installation == conflict ]] || installation=partial
            ready=false
        fi
        kind=$(printf '%s' "$object" | jq -r '.kind')
        name=${resource#*/}
        cluster_resources=$(printf '%s' "$cluster_resources" | jq -c --arg kind "$kind" --arg name "$name" \
            '. + [{kind:$kind,name:$name,ownershipVerified:false}]')
    done
}

refresh_data() {
    data=$(jq -cn --arg state "$installation" --arg installed "$installed_version" \
        --arg target "$version" --argjson ready "$ready" --argjson config "$stored_configuration" \
        --argjson classes "$classes" --argjson resources "$cluster_resources" \
        '{installationState:$state,installedVersion:$installed,targetVersion:$target,
          readiness:{ready:$ready,scope:"Operator Deployment only; not end-to-end routing"},
          configuration:$config,ingressClasses:$classes,knownClusterResources:$resources}')
}

discover_ingress() {
    local class_count controller established
    query get ingressclasses.networking.k8s.io -o json
    printf '%s' "$query_result" | jq -e '
        (.items | type == "array") and
        all(.items[]; (.metadata.name | type == "string") and (.spec.controller | type == "string"))' >/dev/null 2>&1 ||
        fail 3 'Invalid IngressClass discovery response.'
    classes=$(printf '%s' "$query_result" | jq -c '[.items[] |
        {name:.metadata.name,controller:.spec.controller,
         default:(.metadata.annotations["ingressclass.kubernetes.io/is-default-class"] == "true")}]')
    class_count=$(printf '%s' "$classes" | jq length)
    configure_network
    ((class_count > 0)) || fail 3 'No IngressClass is available in the selected context.'
    if [[ -z $ingress_class ]]; then
        if ((class_count == 1)); then
            ingress_class=$(printf '%s' "$classes" | jq -r '.[0].name')
        elif [[ $interactive == true ]]; then
            prompt_class
        else
            add_missing ingress-class
            return
        fi
    fi
    controller=$(printf '%s' "$classes" | jq -r --arg name "$ingress_class" '.[] | select(.name == $name) | .controller')
    [[ -n $controller ]] || fail 2 'Selected IngressClass does not exist.'
    if [[ $interactive == true && $command == install && $yes == false ]]; then
        prompt_install_network
        validate_network
    fi
    if [[ $network == traefik-https ]]; then
        [[ $controller == traefik.io/ingress-controller ]] ||
            fail 3 'HTTPS mode requires a Traefik IngressClass spec.controller.'
        query get customresourcedefinitions.apiextensions.k8s.io middlewares.traefik.io \
            --ignore-not-found -o json
        established=$(printf '%s' "$query_result" | jq -r '
            .spec.group == "traefik.io" and .spec.names.kind == "Middleware" and
            .spec.scope == "Namespaced" and
            any(.spec.versions[]?; .name == "v1alpha1" and .served == true) and
            any(.status.conditions[]?; .type == "Established" and .status == "True")' 2>/dev/null)
        [[ $established == true ]] || fail 3 'An established Traefik Middleware API is required.'
    fi
    configure_network
}

configure_network() {
    stored_configuration=$(jq -cn --arg ingress "$ingress_class" --arg network "$network" \
        --arg http "$http_entry" --arg https "$https_entry" --arg resolver "$resolver" \
        --argjson existing "$stored_configuration" \
        '$existing + {ingressClass:$ingress,networkMode:$network,traefikHttpEntrypoint:$http,
          traefikHttpsEntrypoint:$https,traefikCertificateResolver:$resolver}')
    refresh_data
}

# Called directly, not in a subshell: answers are literal data, never shell code.
read_answer() {
    printf '%s' "$2"
    if ! IFS= read -r answer; then
        printf '\n'
        add_missing "$1"
        emit incomplete 'Terminal input ended; no changes performed.'
        exit 2
    fi
    printf '\n'
}

prompt_version() {
    while :; do
        read_answer version 'Target version (operator-vMAJOR.MINOR.PATCH, required): '
        if release_version "$answer"; then version=$answer; return; fi
        printf '[input] Enter a valid explicit release version; there is no default.\n'
    done
}

prompt_class() {
    local count choice i
    count=$(printf '%s' "$classes" | jq length)
    printf 'IngressClass choices (an explicit selection is required)\n'
    for ((i=0; i<count; i++)); do
        choice=$(printf '%s' "$classes" | jq -r --argjson i "$i" '.[$i] | .name + " (" + .controller + ")"')
        printf '  %s. %s\n' "$((i+1))" "$choice"
    done
    while :; do
        read_answer ingress-class 'IngressClass choice (required number): '
        # Compare literal strings rather than evaluating untrusted arithmetic.
        for ((i=1; i<=count; i++)); do
            if [[ $answer == "$i" ]]; then
                ingress_class=$(printf '%s' "$classes" | jq -r --argjson i "$((i-1))" '.[$i].name')
                return
            fi
        done
        printf '[input] Choose one of the displayed numbers; there is no default.\n'
    done
}

prompt_network() {
    printf 'Network modes\n  1. HTTP (default)\n  2. Traefik HTTPS\n'
    while :; do
        read_answer network-mode 'Network choice [1]: '
        case "$answer" in
            ''|1) network=http; return ;;
            2) network=traefik-https; return ;;
            *) printf '[input] Enter 1 or 2.\n' ;;
        esac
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
    if [[ $set_network == false ]]; then prompt_network; fi
    if [[ $network == traefik-https ]]; then
        if [[ $set_http == false ]]; then
            # A supplied HTTPS entrypoint is already resolved and must differ.
            local other=''
            [[ $set_https == false ]] || other=$https_entry
            prompt_identifier traefik-http-entrypoint 'HTTP entrypoint' web "$other"
            http_entry=$answer
        fi
        if [[ $set_https == false ]]; then
            prompt_identifier traefik-https-entrypoint 'HTTPS entrypoint' websecure "$http_entry"
            https_entry=$answer
        fi
        if [[ $set_resolver == false ]]; then
            prompt_identifier traefik-certificate-resolver 'Certificate resolver' letsencrypt
            resolver=$answer
        fi
    fi
}

confirm_operation() {
    printf '[review] %s; no changes have been performed.\n' "$command"
    printf 'Context: %s\nTarget version: %s\nConfiguration: %s\n' "$context" "${version:-not applicable}" "$stored_configuration"
    printf 'Intended changes: %s\n' "$changes"
    while :; do
        read_answer yes 'Proceed with this request? [y/N]: '
        case "$answer" in
            [yY]|[yY][eE][sS]) return 0 ;;
            ''|[nN]|[nN][oO]) printf 'Cancelled; no changes performed.\n'; return 1 ;;
            *) printf '[input] Enter yes or no; the default is NO.\n' ;;
        esac
    done
}

# Only explicit execution creates a private workspace. Never source its data.
cleanup_workspace() {
    [[ -n ${workspace:-} ]] || return 0
    rm -f "$workspace/install.json" "$workspace/metadata.json" "$workspace/SHA256SUMS" \
        "$workspace/expected-sums" "$workspace/package.jq" "$workspace/effective.json" \
        "$workspace/crd-spec.json" 2>/dev/null
    rmdir "$workspace" 2>/dev/null || :
}

hash_file() {
    local result
    if [[ $hash_tool == sha256sum ]]; then
        result=$(sha256sum "$1" 2>/dev/null) || fail 3 'Cannot hash package asset.'
    else
        result=$(shasum -a 256 "$1" 2>/dev/null) || fail 3 'Cannot hash package asset.'
    fi
    digest_result=${result%% *}
    [[ $digest_result =~ ^[0-9a-f]{64}$ ]] || fail 3 'Invalid package hash result.'
}

# jq --stream observes repeated keys before ordinary object decoding can discard
# them. An end event closes the parent of its path; entering a closed prefix a
# second time is a duplicate key, even if its child keys differ.
strict_json_file() {
    strict_json_stream < "$1" &&
        jq -se 'length==1 and (.[0]|type)=="object"' "$1" >/dev/null 2>&1
}

strict_json_stream() {
    jq --stream -ne '
      reduce inputs as $e ({seen:{},active:{}};
        if ($e[0]|length)>128 then error("depth")
        elif ($e|length)==2 then
          $e[0] as $path |
          reduce range(1;($path|length)+1) as $n (.;
            ($path[0:$n]|tojson) as $k |
            if .active[$k] then .
            elif .seen[$k] then error("duplicate")
            else .seen[$k]=true end |
            if $n<($path|length) then .active[$k]=true else . end)
        else .active[($e[0][0:-1]|tojson)]=false end) | true
    ' >/dev/null 2>&1
}

write_package_verifier() {
    # Trusted, embedded jq module, not a program read from a downloaded package.
    cat > "$workspace/package.jq" <<'PACKAGE_JQ'
def prefix: "paas.mhmirzaei.ir/";
def catalogue:
  "rbac.authorization.k8s.io/v1" as $rbac |
  [
    ["application-crd","apiextensions.k8s.io/v1","CustomResourceDefinition","","applications.paas.mhmirzaei.ir","runtime","manifest","always",true],
    ["bootstrap-account","v1","ServiceAccount","paas-system","operator-bootstrap","bootstrap","manifest","always",false],
    ["bootstrap-cluster-role",$rbac,"ClusterRole","","operator-bootstrap","bootstrap","manifest","always",false],
    ["bootstrap-cluster-binding",$rbac,"ClusterRoleBinding","","operator-bootstrap","bootstrap","manifest","always",false],
    ["bootstrap-role",$rbac,"Role","paas-system","operator-bootstrap","bootstrap","manifest","always",false],
    ["bootstrap-binding",$rbac,"RoleBinding","paas-system","operator-bootstrap","bootstrap","manifest","always",false],
    ["bootstrap-job","batch/v1","Job","paas-system","operator-bootstrap","bootstrap","manifest","always",false],
    ["operator-account","v1","ServiceAccount","paas-system","operator","runtime","manifest","always",false],
    ["operator-role",$rbac,"ClusterRole","","operator","runtime","manifest","always",false],
    ["operator-binding",$rbac,"ClusterRoleBinding","","operator","runtime","manifest","always",false],
    ["operator-service","v1","Service","paas-system","operator-webhook","runtime","manifest","always",false],
    ["operator-deployment","apps/v1","Deployment","paas-system","operator","runtime","manifest","always",false],
    ["ingressclass-role",$rbac,"ClusterRole","","operator-ingress-class","runtime","manifest","traefik-https",false],
    ["ingressclass-binding",$rbac,"ClusterRoleBinding","","operator-ingress-class","runtime","manifest","traefik-https",false],
    ["admission-secret","v1","Secret","paas-system","operator-webhook-tls","bootstrap","bootstrap","always",false],
    ["admission-webhook","admissionregistration.k8s.io/v1","ValidatingWebhookConfiguration","","operator-validating-webhook","bootstrap","bootstrap","always",false]
  ] | map({id:.[0],apiVersion:.[1],kind:.[2],namespace:.[3],name:.[4],
           stage:.[5],origin:.[6],condition:.[7],retain:.[8]}) | sort_by(.id);
def exactkeys($expected): (type=="object") and (keys==($expected|sort));
def dns: type=="string" and length>0 and length<=253 and
  test("\\A[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*\\z");
def identifier: type=="string" and test("\\A[A-Za-z0-9][A-Za-z0-9_-]{0,62}\\z");
def config:
  exactkeys(["networkMode","ingressClass","traefikHttpEntrypoint","traefikHttpsEntrypoint","traefikCertificateResolver"]) and
  (.ingressClass|dns) and (.networkMode=="http" or .networkMode=="traefik-https") and
  all(.traefikHttpEntrypoint,.traefikHttpsEntrypoint,.traefikCertificateResolver; identifier) and
  .traefikHttpEntrypoint!=.traefikHttpsEntrypoint and
  (.networkMode!="http" or (.traefikHttpEntrypoint=="web" and .traefikHttpsEntrypoint=="websecure" and .traefikCertificateResolver=="letsencrypt"));
def labels: {"app.kubernetes.io/managed-by":"paas-engine",(prefix+"installation-id"):"INSTALLATION_ID"};
def annotations($m): {(prefix+"package-schema"):"1",(prefix+"release-version"):$m.version,(prefix+"source-revision"):$m.sourceRevision};
def markers($m):
  . as $o |
  type=="object" and
  ([$o|keys[]|select(.=="uid" or .=="resourceVersion" or .=="generation" or .=="creationTimestamp" or .=="deletionTimestamp" or .=="deletionGracePeriodSeconds" or .=="managedFields" or .=="selfLink" or .=="generateName")]|length)==0 and
  ($o.labels|type)=="object" and ($o.annotations|type)=="object" and
  all($o.labels[],$o.annotations[]; type=="string") and
  all(labels|to_entries[]; . as $e | $o.labels[$e.key]==$e.value) and
  all(annotations($m)|to_entries[]; . as $e | $o.annotations[$e.key]==$e.value);
def template_syntax: contains("{{") or contains("}}") or contains("${") or contains("$(");
def placeholders:
  . as $o |
  all(..|objects|keys[]; (contains("INSTALLATION_ID") or template_syntax)|not) and
  all(paths(strings); . as $p | ($o|getpath($p)) as $v |
    ($v|template_syntax|not) and
    (if ($v|contains("INSTALLATION_ID")) then
      (($p==["metadata","labels",prefix+"installation-id"] or
        $p==["spec","template","metadata","labels",prefix+"installation-id"]) and $v=="INSTALLATION_ID") or
      ($o.kind=="Job" and ($p|length)==8 and $p[0:6]==["spec","template","spec","containers",0,"env"] and
       ($o|getpath($p[0:7])).name=="PAAS_INSTALLATION_ID" and
       (($p[7]=="name" and $v=="PAAS_INSTALLATION_ID") or ($p[7]=="value" and $v=="INSTALLATION_ID")))
     else true end));
def bindings: {
  "--network-mode":"networkMode","--ingress-class":"ingressClass",
  "--traefik-http-entrypoint":"traefikHttpEntrypoint",
  "--traefik-https-entrypoint":"traefikHttpsEntrypoint",
  "--traefik-certificate-resolver":"traefikCertificateResolver"};
def arguments:
  . as $args | if type!="array" or (all(.[];type=="string")|not) then error("args") else . end |
  reduce range(0;length) as $i ({skip:false,scope:false,configuration:{}};
    if .skip then .skip=false else
      ($args[$i]|split("=")[0]) as $flag |
      if $flag=="--namespace" or $flag=="--namespaces" then error("scope")
      elif $flag=="--all-namespaces" then
        if .scope or ($args[$i]!="--all-namespaces" and $args[$i]!="--all-namespaces=true") then error("scope") else .scope=true end
      elif (bindings|has($flag)) then
        (bindings[$flag]) as $key |
        if (.configuration|has($key)) then error("duplicate flag") else . end |
        if ($args[$i]|contains("=")) then .configuration[$key]=($args[$i]|split("=")[1:]|join("="))
        elif $i+1>=($args|length) or ($args[$i+1]|startswith("--")) then error("value")
        else .configuration[$key]=$args[$i+1] | .skip=true end
      elif ($flag|startswith("--traefik-") or startswith("--network-mode") or startswith("--ingress-class")) then error("unknown flag")
      else . end
    end) |
  if .scope and (.configuration|config) and .configuration.networkMode=="traefik-https" then .configuration else error("configuration") end;
def workload($m;$entry):
  . as $o | .spec.template as $t | $t.spec as $p | $p.containers[0] as $c |
  ($t.metadata|markers($m)) and ($p.containers|type)=="array" and ($p.containers|length)==1 and
  ($p|has("initContainers") or has("ephemeralContainers") or has("imagePullSecrets")|not) and
  $p.serviceAccountName==$entry.name and $c.image==($m.image.repository+"@"+$m.image.manifestDigest) and
  $c.imagePullPolicy=="IfNotPresent" and
  ($c.args|arguments)==$m.configuration and
  (if $o.kind=="Job" then
     $c.args[0]=="bootstrap" and ($c.env|type)=="array" and
     all($c.env[]; type=="object" and (.name|type)=="string" and (.name|length)>0) and
     all([["PAAS_INSTALLATION_ID","INSTALLATION_ID"],["PAAS_PACKAGE_SCHEMA","1"],["PAAS_RELEASE_VERSION",$m.version]][];
       . as $e | [$c.env[]|select(.name==$e[0])]==[{name:$e[0],value:$e[1]}])
   else true end);
def rule($group;$resources;$verbs): {apiGroups:[$group],resources:$resources,verbs:$verbs};
def normalize_rule:
  if type!="object" or (keys-["apiGroups","resources","verbs","resourceNames"]|length)>0 or
     (has("apiGroups") and has("resources") and has("verbs")|not) or
     (all(.[]; type=="array" and length>0 and
       all(.[];type=="string" and (contains("*")|not)) and (unique|length)==length)|not)
  then error("permissions") else with_entries(.value|=sort) end;
def profile($id;$class):
  ["get","list","watch"] as $read |
  ["get","list","watch","create","patch","update","delete"] as $write |
  if $id=="ingressclass-role" then [rule("networking.k8s.io";["ingressclasses"];["get"])+{resourceNames:[$class]}]
  elif $id=="bootstrap-cluster-role" then [rule("admissionregistration.k8s.io";["validatingwebhookconfigurations"];["get","create","patch","update"])]
  elif $id=="bootstrap-role" then [rule("";["secrets"];["get","create","patch","update"])]
  elif $id=="operator-role" then [
    rule("paas.mhmirzaei.ir";["applications"];$read),
    rule("paas.mhmirzaei.ir";["applications/status","applications/finalizers"];["get","patch","update"]),
    rule("apps";["deployments"];$write),
    rule("";["services","configmaps","secrets"];$write),
    rule("networking.k8s.io";["ingresses"];$write),
    rule("traefik.io";["middlewares"];["get","list","watch","create","patch","delete"])]
  else error("profile") end;
def permission($entry;$class):
  . as $o |
  if ($entry.kind=="ClusterRole" or $entry.kind=="Role") then
    (has("aggregationRule")|not) and (.rules|type)=="array" and
    ([.rules[]|normalize_rule]|sort)==([profile($entry.id;$class)[]|normalize_rule]|sort)
  elif ($entry.kind=="ClusterRoleBinding" or $entry.kind=="RoleBinding") then
    (if $entry.id=="bootstrap-binding" then "Role" else "ClusterRole" end) as $kind |
    (if $entry.id=="ingressclass-binding" then "operator-ingress-class"
     elif $entry.id=="bootstrap-binding" or $entry.id=="bootstrap-cluster-binding" then "operator-bootstrap" else "operator" end) as $role |
    (if $entry.id=="bootstrap-binding" or $entry.id=="bootstrap-cluster-binding" then "operator-bootstrap" else "operator" end) as $account |
    $o.roleRef=={apiGroup:"rbac.authorization.k8s.io",kind:$kind,name:$role} and
    $o.subjects==[{kind:"ServiceAccount",name:$account,namespace:"paas-system"}]
  else true end;
def verify($m;$l;$version;$fingerprint):
  ($m|exactkeys(["schemaVersion","component","version","sourceRevision","platform","kubernetesMinor","scope","namespace","upgradeFrom","image","configuration","applicationCRDSpecSHA256","resources"])) and
  $m.schemaVersion==1 and $m.component=="operator" and $m.version==$version and
  ($m.version|test("\\Aoperator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z")) and
  ($m.upgradeFrom==null or ($m.upgradeFrom|test("\\Aoperator-v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z"))) and
  ($m.upgradeFrom==null or $m.upgradeFrom!=$m.version) and
  ($m.sourceRevision|type)=="string" and ($m.sourceRevision|test("\\A([0-9a-f]{40}|[0-9a-f]{64})\\z")) and
  $m.platform=="linux/arm64" and $m.kubernetesMinor=="1.37" and $m.scope=="all-namespaces" and $m.namespace=="paas-system" and
  ($m.image|exactkeys(["repository","manifestDigest"])) and
  ($m.image.repository|type)=="string" and ($m.image.repository|length)<=255 and
  ($m.image.repository|test("\\Aghcr\\.io/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*\\z")) and
  ($m.image.manifestDigest|test("\\Asha256:[0-9a-f]{64}\\z")) and
  ($m.configuration|config) and $m.configuration.networkMode=="traefik-https" and
  $m.resources==catalogue and $m.applicationCRDSpecSHA256==$fingerprint and
  ($l|exactkeys(["apiVersion","kind","metadata","items"])) and $l.apiVersion=="v1" and $l.kind=="List" and
  $l.metadata=={labels:labels,annotations:annotations($m)} and
  ($l.items|type)=="array" and ($l.items|length)==([catalogue[]|select(.origin=="manifest")]|length) and
  all(catalogue[]|select(.origin=="manifest"); . as $entry |
    [$l.items[]|select(.apiVersion==$entry.apiVersion and .kind==$entry.kind and
      .metadata.name==$entry.name and (.metadata.namespace//"")==$entry.namespace)] as $matches |
    ($matches|length)==1 and
    ($matches[0] as $o | ($o|has("status")|not) and ($o.metadata|markers($m)) and
      (if ($o.metadata|has("namespace")) then $o.metadata.namespace==$entry.namespace else $entry.namespace=="" end) and
      $o.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
      $o.metadata.labels[prefix+"install-stage"]==$entry.stage and
      ($o|placeholders) and ($o|permission($entry;$m.configuration.ingressClass)) and
      (if $entry.kind=="Job" or $entry.kind=="Deployment" then $o|workload($m;$entry) else true end))) and
  ([$l.items[]|select(.kind=="CustomResourceDefinition")][0].spec |
    .group=="paas.mhmirzaei.ir" and .scope=="Namespaced" and .names.kind=="Application" and
    .names.plural=="applications" and (.versions|type)=="array" and
    any(.versions[];.name=="v1alpha1" and .served==true) and
    ([.versions[]|select(.storage==true)]|length)==1);
def rebind($config):
  . as $args |
  reduce range(0;length) as $i ({skip:false,args:[]};
    if .skip then .skip=false
    else ($args[$i]|split("=")[0]) as $flag |
      if (bindings|has($flag)) then
        .args+=[$flag+"="+$config[bindings[$flag]]] |
        if ($args[$i]|contains("=")|not) then .skip=true else . end
      else .args+=[$args[$i]] end
    end) | .args;
def materialize($l;$m;$config;$id;$job):
  [$l.items[] |
    . as $o |
    (catalogue[]|select(.origin=="manifest" and .apiVersion==$o.apiVersion and .kind==$o.kind and
      .name==$o.metadata.name and .namespace==($o.metadata.namespace//""))) as $entry |
    select($entry.condition=="always" or $config.networkMode=="traefik-https") |
    .metadata.labels[prefix+"installation-id"]=$id |
    if .kind=="Job" or .kind=="Deployment" then
      .spec.template.metadata.labels[prefix+"installation-id"]=$id |
      .spec.template.spec.containers[0].args |= rebind($config) |
      if .kind=="Job" then
        .metadata.name=$job |
        (.spec.template.spec.containers[0].env[]|select(.name=="PAAS_INSTALLATION_ID").value)=$id
      else . end
    elif $entry.id=="ingressclass-role" then .rules[0].resourceNames=[$config.ingressClass]
    else . end];
PACKAGE_JQ
}

prepare_package() {
    local asset limit bytes code
    for asset in install.json metadata.json SHA256SUMS; do
        case "$asset" in install.json) limit=8388608 ;; metadata.json) limit=1048576 ;; *) limit=4096 ;; esac
        code=0
        curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
            --max-time "$timeout" --max-filesize "$limit" \
            --output "$workspace/$asset" \
            "https://github.com/mirzawho/paas-engine/releases/download/$version/$asset" 2>/dev/null || code=$?
        if ((code == 22)); then
            # A missing asset is an unsupported target for an explicit update,
            # and a prerequisite/publication gap for a fresh install.
            if [[ ${package_context:-install} == update ]]; then
                fail 4 'The requested target version is not a published lifecycle package.'
            fi
            fail 3 'A fixed versioned release asset could not be downloaded.'
        elif ((code != 0)); then
            fail 3 'A fixed versioned release asset could not be downloaded.'
        fi
        [[ -f $workspace/$asset && ! -L $workspace/$asset ]] || fail 3 'Invalid release asset file.'
        bytes=$(wc -c < "$workspace/$asset")
        ((bytes>0 && bytes<=limit)) || fail 3 'Release asset is empty or exceeds its documented size bound.'
    done
    hash_file "$workspace/install.json"; install_hash=$digest_result
    hash_file "$workspace/metadata.json"; metadata_hash=$digest_result
    printf '%s  install.json\n%s  metadata.json\n' "$install_hash" "$metadata_hash" > "$workspace/expected-sums"
    cmp -s "$workspace/expected-sums" "$workspace/SHA256SUMS" || fail 4 'Release asset checksums do not match the exact ordered bytes.'
    strict_json_file "$workspace/install.json" && strict_json_file "$workspace/metadata.json" ||
        fail 4 'Release assets must contain one bounded JSON object with unique keys.'
    [[ $(jq -c '.schemaVersion' "$workspace/metadata.json" 2>/dev/null) == 1 ]] ||
        fail 4 'Unsupported package schema.'
    jq -S -c '.items[] | select(.kind=="CustomResourceDefinition" and .metadata.name=="applications.paas.mhmirzaei.ir") | .spec' \
        "$workspace/install.json" > "$workspace/crd-spec.json" 2>/dev/null || fail 4 'Invalid package CRD.'
    hash_file "$workspace/crd-spec.json"; crd_fingerprint="sha256:$digest_result"
    jq -S -c '.items[]|select(.kind=="CustomResourceDefinition" and .metadata.name=="applications.paas.mhmirzaei.ir")' \
        "$workspace/install.json" | normalize_crd_spec > "$workspace/crd-spec-normalized.json" 2>/dev/null ||
        fail 4 'Invalid package CRD.'
    write_package_verifier 2>/dev/null || fail 3 'Cannot prepare the embedded package verifier.'
    jq -en -L "$workspace" --slurpfile m "$workspace/metadata.json" --slurpfile l "$workspace/install.json" \
        --arg version "$version" --arg fingerprint "$crd_fingerprint" \
        'include "package"; verify($m[0];$l[0];$version;$fingerprint)' >/dev/null 2>&1 ||
        fail 4 'Package identity, catalogue, permissions, markers or configuration is invalid.'
    package_metadata=$(jq -c . "$workspace/metadata.json")
    source_revision=$(printf '%s' "$package_metadata" | jq -r .sourceRevision)
    image_repository=$(printf '%s' "$package_metadata" | jq -r .image.repository)
    image_digest=$(printf '%s' "$package_metadata" | jq -r .image.manifestDigest)
    # Initial executable releases are pinned to this public repository. Other
    # GHCR repositories can be schema-valid, but are not an authorized pull target.
    [[ $image_repository == ghcr.io/mirzawho/paas-engine/operator ]] ||
        fail 4 'This installer does not support the package image repository.'
    target_package=$(printf '%s' "$package_metadata" | jq -c --arg install "$install_hash" --arg metadata "$metadata_hash" \
        '.+{checksums:{"install.json":$install,"metadata.json":$metadata}}')
}

registry_get() {
    # The only credential transfer is this fixed, injection-checked config stdin.
    if ! registry_result=$(printf 'header = "Authorization: Bearer %s"\n' "$registry_token" |
        curl -q --config - --fail --silent --show-error --proto '=https' --max-time "$timeout" \
            --max-filesize 1048576 "$@" 2>/dev/null); then
        registry_token=''
        fail 3 'Anonymous public digest-image access failed.'
    fi
}

preflight_registry() {
    local headers response repo manifest config_digest manifest_json
    repo=${image_repository#ghcr.io/}
    if ! headers=$(curl -q --silent --show-error --head --proto '=https' --max-time "$timeout" \
        "https://ghcr.io/v2/$repo/manifests/$image_digest" 2>/dev/null); then
        fail 3 'Public registry is unreachable.'
    fi
    headers=${headers//$'\r'/}
    [[ $headers == *' 401'* ]] &&
      jq -en --arg headers "$headers" --arg scope "repository:$repo:pull" '
        [$headers|split("\n")[]|select(test("\\Awww-authenticate:[[:space:]]*Bearer[[:space:]]+";"i"))] |
        length==1 and (.[0] |
          {realm:capture("realm=\"(?<v>[^\"]*)\"").v,
           service:capture("service=\"(?<v>[^\"]*)\"").v,
           scope:capture("scope=\"(?<v>[^\"]*)\"").v})==
          {realm:"https://ghcr.io/token",service:"ghcr.io",scope:$scope}' >/dev/null 2>&1 ||
        fail 3 'Public registry did not return the supported anonymous Bearer challenge.'
    if ! response=$(curl -q --fail --silent --show-error --proto '=https' --max-time "$timeout" \
        --max-filesize 1048576 "https://ghcr.io/token?service=ghcr.io&scope=repository:$repo:pull" 2>/dev/null); then
        fail 3 'Anonymous public registry token access failed.'
    fi
    registry_token=$(printf '%s' "$response" | jq -er '
        .token // .access_token | select(type=="string" and length<=16384 and
          test("\\A[A-Za-z0-9._~-]+\\z"))' 2>/dev/null) ||
        fail 3 'Invalid anonymous registry token response.'
    [[ ${#registry_token} -le 16384 && $registry_token =~ ^[A-Za-z0-9._~-]+$ ]] ||
        { registry_token=''; fail 3 'Invalid anonymous registry token syntax.'; }
    response=''
    registry_get --head "https://ghcr.io/v2/$repo/manifests/$image_digest"
    jq -en --arg headers "${registry_result//$'\r'/}" --arg digest "$image_digest" '
        [$headers|split("\n")[]|select(test("\\ADocker-Content-Digest:";"i")) |
         capture("\\A[^:]+:[[:space:]]*(?<v>[^[:space:]]+)[[:space:]]*\\z").v]==[$digest]' >/dev/null 2>&1 ||
        fail 3 'Registry digest identity was not confirmed.'
    registry_get "https://ghcr.io/v2/$repo/manifests/$image_digest"
    manifest_json=$registry_result
    printf '%s' "$manifest_json" | jq -e --arg source "$source_revision" '
        .schemaVersion==2 and
        (.mediaType=="application/vnd.oci.image.manifest.v1+json" or .mediaType=="application/vnd.docker.distribution.manifest.v2+json") and
        (.config.digest|test("\\Asha256:[0-9a-f]{64}\\z")) and
        (.layers|type)=="array" and all(.layers[]; .digest|test("\\Asha256:[0-9a-f]{64}\\z")) and
        (.annotations["org.opencontainers.image.revision"]// $source)==$source' >/dev/null 2>&1 ||
        fail 3 'Registry manifest is not the supported direct-image profile.'
    config_digest=$(printf '%s' "$manifest_json" | jq -r .config.digest)
    registry_get "https://ghcr.io/v2/$repo/blobs/$config_digest"
    printf '%s' "$registry_result" | jq -e --arg source "$source_revision" '
        .architecture=="arm64" and .os=="linux" and .config.Labels["org.opencontainers.image.revision"]==$source' >/dev/null 2>&1 ||
        fail 3 'Image configuration does not declare the required platform/source.'
    # Availability checks, not cryptographic verification of manifest/blob bytes.
    # Real public publication/authenticity remains a separately evidenced gate.
    local layer
    while IFS= read -r layer; do
        registry_get --head "https://ghcr.io/v2/$repo/blobs/$layer"
    done < <(printf '%s' "$manifest_json" | jq -r '.layers[].digest')
    registry_token='' registry_result=''
}

resource_name() {
    case "$1" in
        Namespace) resource_result=namespaces ;;
        ConfigMap) resource_result=configmaps ;;
        ServiceAccount) resource_result=serviceaccounts ;;
        Service) resource_result=services ;;
        Job) resource_result=jobs.batch ;;
        Deployment) resource_result=deployments.apps ;;
        Role) resource_result=roles.rbac.authorization.k8s.io ;;
        RoleBinding) resource_result=rolebindings.rbac.authorization.k8s.io ;;
        ClusterRole) resource_result=clusterroles.rbac.authorization.k8s.io ;;
        ClusterRoleBinding) resource_result=clusterrolebindings.rbac.authorization.k8s.io ;;
        CustomResourceDefinition) resource_result=customresourcedefinitions.apiextensions.k8s.io ;;
        ValidatingWebhookConfiguration) resource_result=validatingwebhookconfigurations.admissionregistration.k8s.io ;;
        Secret) resource_result=secrets ;;
        Application) resource_result=applications.paas.mhmirzaei.ir ;;
        *) fail 4 'Unknown resource identity.' ;;
    esac
}

# Raw URI needs the bare plural and the exact group/version from apiVersion.
resource_plural() {
    case "$1" in
        ConfigMap) plural_result=configmaps ;;
        ServiceAccount) plural_result=serviceaccounts ;;
        Service) plural_result=services ;;
        Job) plural_result=jobs ;;
        Deployment) plural_result=deployments ;;
        Role) plural_result=roles ;;
        RoleBinding) plural_result=rolebindings ;;
        ClusterRole) plural_result=clusterroles ;;
        ClusterRoleBinding) plural_result=clusterrolebindings ;;
        CustomResourceDefinition) plural_result=customresourcedefinitions ;;
        ValidatingWebhookConfiguration) plural_result=validatingwebhookconfigurations ;;
        Secret) plural_result=secrets ;;
        Application) plural_result=applications ;;
        *) fail 4 'Unknown resource identity.' ;;
    esac
}

resource_path() {
    local api=$1 kind=$2 ns=$3 name=$4 base
    resource_plural "$kind"
    if [[ $api == */* ]]; then
        base="/apis/${api%%/*}/${api#*/}"
    else
        base="/api/$api"
    fi
    [[ -z $ns ]] || base+="/namespaces/$ns"
    printf '%s/%s/%s' "$base" "$plural_result" "$name"
}

# Deletion is limited to an exact recorded object identity. Foreground
# propagation removes only dependents Kubernetes itself attributes to it.
delete_owned() {
    local api=$1 kind=$2 ns=$3 name=$4 uid=$5 rv=$6 path options
    [[ -n $uid && -n $rv ]] || fail 4 'Refusing deletion without recorded UID and resourceVersion.'
    path=$(resource_path "$api" "$kind" "$ns" "$name")
    options=$(jq -cn --arg uid "$uid" --arg rv "$rv" \
        '{apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:$uid,resourceVersion:$rv},propagationPolicy:"Foreground"}')
    if ! api_result=$(printf '%s' "$options" | kubectl --context="$context" --request-timeout="${timeout}s" \
        delete --raw "$path" -f - 2>/dev/null); then
        fail 5 'A preconditioned deletion failed or the object changed concurrently.'
    fi
    changes=$(printf '%s' "$changes" | jq -c --arg kind "$kind" --arg ns "$ns" --arg name "$name" --arg uid "$uid" \
        '.+[{action:"delete",kind:$kind,namespace:$ns,name:$name,uid:$uid}]')
}


get_descriptor() {
    local entry=$1 ns name kind
    ns=$(printf '%s' "$entry" | jq -r .namespace)
    name=$(printf '%s' "$entry" | jq -r .name)
    kind=$(printf '%s' "$entry" | jq -r .kind)
    resource_name "$kind"
    local args=(get "$resource_result/$name" --ignore-not-found)
    [[ -z $ns ]] || args+=(--namespace="$ns")
    if [[ $kind == Secret ]]; then
        args+=('-o=jsonpath-as-json={.metadata}')
    else
        args+=(-o json)
    fi
    query "${args[@]}"
}

permission_check() {
    local verb=$1 resource=$2 ns=${3:-} response
    local args=(auth can-i "$verb" "$resource")
    [[ -z $ns ]] || args+=(--namespace="$ns")
    if ! response=$(kubectl --context="$context" --request-timeout="${timeout}s" "${args[@]}" 2>/dev/null) ||
        [[ $response != yes ]]; then
        fail 3 'Required Kubernetes action is not authorized.'
    fi
}

# Remove only documented apiserver defaults so a live CRD can be compared with
# the manifest-derived specification.
normalize_crd_spec() {
    jq -S -c '.spec
      | if ((.conversion // {}) | keys | sort) == ["strategy"] and .conversion.strategy=="None"
        then del(.conversion) else . end
      | if .preserveUnknownFields==false then del(.preserveUnknownFields) else . end'
}

preflight_install() {
    local entry kind ns id node_count
    [[ $installation == absent && $modern_receipt == '' ]] ||
        fail 4 'Fresh install requires an absent installation; an interrupted fresh install is resumed by rerunning install with its recorded target, while adoption and migration are not implemented.'
    query version -o json
    printf '%s' "$query_result" | jq -e '.serverVersion.gitVersion | test("\\Av1\\.37\\.[0-9]+([+.-][A-Za-z0-9.-]+)?\\z")' >/dev/null 2>&1 ||
        fail 3 'This package requires Kubernetes 1.37.'
    query get nodes -o json
    printf '%s' "$query_result" | jq -e '
        [.items[]|select(.spec.unschedulable!=true)] as $nodes |
        ($nodes|length)>0 and all($nodes[];
          .status.nodeInfo.architecture=="arm64" and .status.nodeInfo.operatingSystem=="linux" and
          .metadata.labels["kubernetes.io/arch"]=="arm64" and .metadata.labels["kubernetes.io/os"]=="linux")' >/dev/null 2>&1 ||
        fail 3 'All eligible nodes must be Linux arm64; mixed platforms are unsupported.'
    query get namespaces/paas-system --ignore-not-found -o json
    namespace_object=$query_result
    if [[ -n $namespace_object ]]; then
        printf '%s' "$namespace_object" | jq -e '.kind=="Namespace" and .metadata.deletionTimestamp==null and .status.phase!="Terminating"' >/dev/null 2>&1 ||
            fail 4 'Dedicated namespace is invalid or terminating.'
    else
        permission_check create namespaces
    fi
    # Catalogue includes the inactive HTTPS pair and dynamic identities: a fresh
    # install must not silently reuse any unrecorded collision.
    while IFS= read -r entry; do
        get_descriptor "$entry"
        if [[ -n $query_result ]]; then
            if [[ $(printf '%s' "$entry" | jq -r .id) == application-crd ]] &&
                printf '%s' "$query_result" | jq -e '.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine"' >/dev/null 2>&1; then
                printf '%s' "$query_result" | normalize_crd_spec > "$workspace/preserved-crd.json" 2>/dev/null ||
                    fail 4 'Cannot inspect the preserved Application CRD.'
                cmp -s "$workspace/preserved-crd.json" "$workspace/crd-spec-normalized.json" ||
                    fail 4 'The preserved Application CRD specification differs from the package; refusing to adopt it.'
                continue
            fi
            fail 4 'An expected installation identity already exists without a fresh-install receipt.'
        fi
    done < <(printf '%s' "$package_metadata" | jq -c '.resources[]')
    permission_check create configmaps paas-system
    permission_check update configmaps/paasctl-installation paas-system
    permission_check get configmaps/paasctl-installation paas-system
    permission_check create applications.paas.mhmirzaei.ir paas-system
    while IFS= read -r entry; do
        kind=$(printf '%s' "$entry" | jq -r .kind)
        ns=$(printf '%s' "$entry" | jq -r .namespace)
        resource_name "$kind"
        permission_check create "$resource_result" "$ns"
        permission_check get "$resource_result" "$ns"
    done < <(printf '%s' "$package_metadata" | jq -c --arg mode "$network" \
        '.resources[]|select(.origin=="manifest" and (.condition=="always" or $mode=="traefik-https"))')
    permission_check watch jobs.batch paas-system
    permission_check watch deployments.apps paas-system
    permission_check watch customresourcedefinitions.apiextensions.k8s.io
    preflight_registry
}

execution_progress() {
    if [[ $human_tty == true ]]; then printf '[%s/4] %s\n' "$1" "$2"; fi
}

api_write() {
    local body=$1 verb=$2 result
    shift 2
    if ! result=$(printf '%s' "$body" | kubectl --context="$context" --request-timeout="${timeout}s" \
        "$verb" "$@" -f - -o json 2>/dev/null); then
        fail 5 'A preconditioned installation write failed or conflicted.'
    fi
    printf '%s' "$result" | jq -e --argjson requested "$body" '
        . as $response | type=="object" and .apiVersion==$requested.apiVersion and .kind==$requested.kind and
        .metadata.name==$requested.metadata.name and (.metadata.namespace//"")==($requested.metadata.namespace//"") and
        .metadata.deletionTimestamp==null and
        (.metadata.uid|type)=="string" and (.metadata.uid|length)>0 and
        ($requested.metadata.uid==null or .metadata.uid==$requested.metadata.uid) and
        (.metadata.resourceVersion|type)=="string" and (.metadata.resourceVersion|length)>0 and
        all(($requested.metadata.labels//{})|to_entries[]; . as $e | $response.metadata.labels[$e.key]==$e.value) and
        all(($requested.metadata.annotations//{})|to_entries[]; . as $e | $response.metadata.annotations[$e.key]==$e.value)' >/dev/null 2>&1 ||
        fail 5 'Installation write did not return an observed object identity.'
    api_result=$result
    changes=$(printf '%s' "$changes" | jq -c --arg verb "$verb" --argjson object "$result" \
        '.+[{action:$verb,apiVersion:$object.apiVersion,kind:$object.kind,namespace:($object.metadata.namespace//""),
             name:$object.metadata.name,uid:$object.metadata.uid}]')
}

persist_state() {
    local before_uid before_rv body result
    before_uid=$(printf '%s' "$state_object" | jq -r .metadata.uid)
    before_rv=$(printf '%s' "$state_object" | jq -r .metadata.resourceVersion)
    query get configmaps/paasctl-installation --namespace=paas-system -o json
    printf '%s' "$query_result" | jq -e --arg uid "$before_uid" --arg rv "$before_rv" --arg id "$installation_id" '
        .metadata.uid==$uid and .metadata.resourceVersion==$rv and .metadata.deletionTimestamp==null and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
        .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1"' >/dev/null 2>&1 ||
        fail 4 'Installation receipt changed concurrently; refusing to overwrite it.'
    body=$(printf '%s' "$state_object" | jq -c --argjson state "$operation_state" '.data.state=($state|tojson)')
    if ! result=$(printf '%s' "$body" | kubectl --context="$context" --request-timeout="${timeout}s" \
        replace --namespace=paas-system -f - -o json 2>/dev/null); then
        fail 4 'Installation receipt changed concurrently; refusing to overwrite it.'
    fi
    printf '%s' "$result" | jq -e --argjson requested "$body" '
        . as $response | type=="object" and .apiVersion==$requested.apiVersion and .kind==$requested.kind and
        .metadata.name==$requested.metadata.name and .metadata.namespace==$requested.metadata.namespace and
        .metadata.deletionTimestamp==null and
        .metadata.uid==$requested.metadata.uid and
        (.metadata.resourceVersion|type)=="string" and (.metadata.resourceVersion|length)>0 and
        all(($requested.metadata.labels//{})|to_entries[]; . as $e | $response.metadata.labels[$e.key]==$e.value)' >/dev/null 2>&1 ||
        fail 4 'Installation receipt write did not return the expected object identity.'
    api_result=$result
    changes=$(printf '%s' "$changes" | jq -c --argjson object "$result" \
        '.+[{action:"replace",apiVersion:$object.apiVersion,kind:$object.kind,
             namespace:($object.metadata.namespace//""),name:$object.metadata.name,uid:$object.metadata.uid}]')
    state_object=$result
}

set_stage() {
    current_stage=$1
    operation_state=$(printf '%s' "$operation_state" | jq -c --arg stage "$current_stage" \
        --argjson completed "$completed_stages" '.operation.stage=$stage | .operation.completedStages=$completed')
    persist_state
}

complete_stage() {
    local completed
    completed=$(printf '%s' "$completed_stages" | jq -c --arg stage "$current_stage" '.+[$stage]')
    operation_state=$(printf '%s' "$operation_state" | jq -c --argjson completed "$completed" '.operation.completedStages=$completed')
    persist_state
    # Publish only the completion whose required receipt write succeeded.
    completed_stages=$completed
}

add_receipt() {
    local entry=$1 object=$2 mode=${3:-replace}
    if [[ $mode == append ]]; then
        operation_state=$(printf '%s' "$operation_state" | jq -c --argjson entry "$entry" --argjson object "$object" \
            '.resources += [$entry + {uid:$object.metadata.uid,resourceVersion:$object.metadata.resourceVersion}]')
    else
        operation_state=$(printf '%s' "$operation_state" | jq -c --argjson entry "$entry" --argjson object "$object" \
            '.resources = ([.resources[]|select(.id!=$entry.id)] + [$entry + {uid:$object.metadata.uid,resourceVersion:$object.metadata.resourceVersion}])')
    fi
    persist_state
}

create_component() {
    local id=$1 object entry ns
    entry=$(printf '%s' "$package_metadata" | jq -c --arg id "$id" --arg job "$job_name" \
        '.resources[]|select(.id==$id)|if .id=="bootstrap-job" then .name=$job else . end')
    object=$(jq -c --argjson entry "$entry" '.[]|select(.apiVersion==$entry.apiVersion and .kind==$entry.kind and
        .metadata.name==$entry.name and (.metadata.namespace//"")==$entry.namespace)' "$workspace/effective.json" 2>/dev/null)
    [[ -n $object ]] || fail 4 'Materialized component is missing.'
    ns=$(printf '%s' "$entry" | jq -r .namespace)
    local args=()
    [[ -z $ns ]] || args+=(--namespace="$ns")
    api_write "$object" create "${args[@]}"
    created_object=$api_result
    add_receipt "$entry" "$api_result" "${receipt_mode:-replace}"
}

execution_wait() {
    if [[ $human_tty == true ]]; then printf '[wait] %s; timeout %ss\n' "$*" "$timeout"; fi
    if ! kubectl --context="$context" --request-timeout="${timeout}s" "$@" --timeout="${timeout}s" >/dev/null 2>&1; then
        fail 5 'Installation readiness condition was not met within the requested timeout.'
    fi
}

dynamic_receipt() {
    local id=$1 entry object
    entry=$(printf '%s' "$package_metadata" | jq -c --arg id "$id" '.resources[]|select(.id==$id)')
    get_descriptor "$entry"
    object=$query_result
    if [[ $id == admission-secret ]]; then
        object=$(printf '%s' "$object" | jq -c '{apiVersion:"v1",kind:"Secret",metadata:.}' 2>/dev/null)
    fi
    printf '%s' "$object" | jq -e --argjson entry "$entry" --arg id "$installation_id" --arg version "$version" '
        .apiVersion==$entry.apiVersion and .kind==$entry.kind and .metadata.name==$entry.name and
        (.metadata.namespace//"")==$entry.namespace and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
        .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1" and
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$version and
        .metadata.deletionTimestamp==null and
        (.metadata.uid|type)=="string" and (.metadata.uid|length)>0 and
        (.metadata.resourceVersion|type)=="string"' >/dev/null 2>&1 ||
        fail 5 'Bootstrap admission identity is missing, conflicting or terminating.'
    add_receipt "$entry" "$object"
}

verify_admission() {
    query get services/operator-webhook --namespace=paas-system -o json
    local service=$query_result desired uid
    desired=$(jq -c '.[]|select(.kind=="Service")' "$workspace/effective.json")
    uid=$(printf '%s' "$operation_state" | jq -r '.resources[]|select(.id=="operator-service")|.uid')
    printf '%s' "$service" | jq -e --arg uid "$uid" --argjson wanted "$desired" '
        .metadata.uid==$uid and .metadata.deletionTimestamp==null and .spec.selector==$wanted.spec.selector and
        ([.spec.ports[]|{name,port,targetPort}])==([$wanted.spec.ports[]|{name,port,targetPort}])' >/dev/null 2>&1 ||
        fail 5 'Admission Service identity or wiring changed after creation.'
    query get validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook -o json
    local hook=$query_result uid probe observed_rv
    observed_rv=$(printf '%s' "$hook" | jq -r .metadata.resourceVersion)
    uid=$(printf '%s' "$operation_state" | jq -r '.resources[]|select(.id=="admission-webhook")|.uid')
    printf '%s' "$hook" | jq -e --arg uid "$uid" --arg id "$installation_id" --arg version "$version" '
      def unrestricted:
        .==null or (type=="object" and (keys-["matchLabels","matchExpressions"]|length)==0 and
          ((.matchLabels//{})|length)==0 and ((.matchExpressions//[])|length)==0);
      .metadata.uid==$uid and .metadata.deletionTimestamp==null and
      .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
      .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
      .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1" and
      .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$version and
      (.webhooks|length)==1 and (.webhooks[0] |
        .name=="applications.paas.mhmirzaei.ir" and .failurePolicy=="Fail" and .sideEffects=="None" and
        .admissionReviewVersions==["v1"] and (.matchPolicy=="Equivalent" or .matchPolicy=="Exact") and
        (.timeoutSeconds|type)=="number" and .timeoutSeconds>=1 and .timeoutSeconds<=30 and
        (.namespaceSelector|unrestricted) and (.objectSelector|unrestricted) and
        ((.matchConditions//[])|length)==0 and
        (.clientConfig|keys)==["caBundle","service"] and
        (.clientConfig.caBundle|type)=="string" and (.clientConfig.caBundle|length)>0 and
        .clientConfig.service=={namespace:"paas-system",name:"operator-webhook",path:"/validate-application",port:443} and
        (.rules|length)==1 and (.rules[0]|
          .apiGroups==["paas.mhmirzaei.ir"] and .apiVersions==["v1alpha1"] and
          .resources==["applications"] and (.operations|sort)==["CREATE","UPDATE"] and .scope=="Namespaced"))' >/dev/null 2>&1 ||
        fail 5 'Admission webhook is not an unrestricted fail-closed Application validation profile.'
    # TestAdmissionProbeMatchesRealValidator checks this payload against the real validator.
    probe=$(jq -cn --arg name "paasctl-admission-${operation_id#op-}" '
        {apiVersion:"paas.mhmirzaei.ir/v1alpha1",kind:"Application",metadata:{namespace:"paas-system",name:$name},
         spec:{image:"nginx:latest",resources:{cpu:"100m",memory:"64Mi"},port:80}}')
    if ! query_result=$(printf '%s' "$probe" | kubectl --context="$context" --request-timeout="${timeout}s" \
        create --dry-run=server --namespace=paas-system -f - -o json 2>/dev/null); then
        fail 5 'Server-side Application dry-run could not reach trusted admission.'
    fi
    printf '%s' "$query_result" | jq -e '.kind=="Application" and .apiVersion=="paas.mhmirzaei.ir/v1alpha1"' >/dev/null 2>&1 ||
        fail 5 'Invalid server-side admission response.'
    # The request must not have been accepted while a concurrently changed
    # profile bypassed the inspected rules/selectors/failure policy.
    query get validatingwebhookconfigurations.admissionregistration.k8s.io/operator-validating-webhook -o json
    printf '%s' "$query_result" | jq -e --arg uid "$uid" --arg rv "$observed_rv" '
        .metadata.uid==$uid and .metadata.resourceVersion==$rv and .metadata.deletionTimestamp==null' >/dev/null 2>&1 ||
        fail 5 'Admission profile changed during the server-side verification request.'
}

installer_workspace() {
    local tool
    for tool in curl mktemp rm rmdir wc cmp openssl; do
        command -v "$tool" >/dev/null 2>&1 || fail 3 'A documented installer prerequisite is unavailable.'
    done
    if command -v sha256sum >/dev/null 2>&1; then hash_tool=sha256sum
    elif command -v shasum >/dev/null 2>&1; then hash_tool=shasum
    else fail 3 'SHA-256 utility is unavailable.'; fi
    umask 077
    workspace=$(mktemp -d "${TMPDIR:-/tmp}/paasctl.XXXXXX" 2>/dev/null) || fail 3 'Cannot create private installer workspace.'
    trap cleanup_workspace EXIT
}

fresh_install() {
    local intended_changes=$changes tool entropy ns_object component deployment expected_uid expected_deployment
    changes='[]'
    # Confirmation precedes every download, permission probe and mutation.
    if [[ $interactive == true && $yes == false ]]; then
        changes=$intended_changes
        if ! confirm_operation; then changes='[]'; return 0; fi
        changes='[]'
    fi
    [[ $installation == absent ]] || fail 4 'Fresh install cannot adopt an existing or partial installation.'
    installer_workspace
    execution_progress 1 'Verify package, target, permissions and public image availability'
    package_context=install
    prepare_package
    preflight_install
    entropy=$(openssl rand -hex 16 2>/dev/null) || fail 3 'Installation identity entropy is unavailable.'
    [[ $entropy =~ ^[0-9a-f]{32}$ ]] || fail 3 'Invalid identity entropy.'
    installation_id="paas-$entropy"
    entropy=$(openssl rand -hex 12 2>/dev/null) || fail 3 'Operation identity entropy is unavailable.'
    [[ $entropy =~ ^[0-9a-f]{24}$ ]] || fail 3 'Invalid operation entropy.'
    operation_id="op-$entropy" job_name="operator-bootstrap-$entropy"
    effective_configuration=$(printf '%s' "$stored_configuration" | jq -c \
        '{networkMode,ingressClass,traefikHttpEntrypoint,traefikHttpsEntrypoint,traefikCertificateResolver}')
    jq -cn -L "$workspace" --slurpfile l "$workspace/install.json" --slurpfile m "$workspace/metadata.json" \
        --argjson config "$effective_configuration" --arg id "$installation_id" --arg job "$job_name" \
        'include "package"; materialize($l[0];$m[0];$config;$id;$job)' > "$workspace/effective.json" 2>/dev/null ||
        fail 4 'Cannot materialize the fixed package bindings.'
    execution_started=true completed_stages='["preflight"]' current_stage=bootstrap
    execution_progress 2 'Persist operation, create bootstrap dependencies and wait for Job Complete'
    operation_state=$(jq -cn --arg id "$installation_id" --arg op "$operation_id" --arg job "$job_name" \
        --argjson config "$effective_configuration" --argjson package "$target_package" --argjson completed "$completed_stages" '
        {schemaVersion:1,installationId:$id,installedVersion:"",configuration:$config,installedPackage:null,targetPackage:$package,
         operation:{id:$op,command:"install",jobName:$job,targetConfiguration:$config,stage:"bootstrap",completedStages:$completed},resources:[]}')
    if [[ -z $namespace_object ]]; then
        ns_object=$(jq -cn --arg id "$installation_id" '
            {apiVersion:"v1",kind:"Namespace",metadata:{name:"paas-system",
              labels:{"app.kubernetes.io/managed-by":"paas-engine","paas.mhmirzaei.ir/installation-id":$id},
              annotations:{"paas.mhmirzaei.ir/package-schema":"1"}}}')
        api_write "$ns_object" create
    fi
    state_object=$(jq -cn --arg id "$installation_id" --arg version "$version" --arg source "$source_revision" --argjson state "$operation_state" '
        {apiVersion:"v1",kind:"ConfigMap",metadata:{namespace:"paas-system",name:"paasctl-installation",
          labels:{"app.kubernetes.io/managed-by":"paas-engine","paas.mhmirzaei.ir/installation-id":$id},
          annotations:{"paas.mhmirzaei.ir/package-schema":"1","paas.mhmirzaei.ir/release-version":$version,"paas.mhmirzaei.ir/source-revision":$source}},
          data:{state:($state|tojson)}}')
    api_write "$state_object" create --namespace=paas-system
    state_object=$api_result
    installation=partial ready=false
    for component in bootstrap-account bootstrap-cluster-role bootstrap-cluster-binding bootstrap-role bootstrap-binding bootstrap-job; do
        create_component "$component"
    done
    execution_wait wait "jobs.batch/$job_name" --namespace=paas-system --for=condition=Complete
    query get "jobs.batch/$job_name" --namespace=paas-system -o json
    expected_uid=$(printf '%s' "$operation_state" | jq -r '.resources[]|select(.id=="bootstrap-job")|.uid')
    printf '%s' "$query_result" | jq -e --arg uid "$expected_uid" --arg id "$installation_id" \
        --arg version "$version" --arg source "$source_revision" '
        .metadata.uid==$uid and .metadata.deletionTimestamp==null and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
        .metadata.annotations["paas.mhmirzaei.ir/package-schema"]=="1" and
        .metadata.annotations["paas.mhmirzaei.ir/source-revision"]==$source and
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$version and
        any(.status.conditions[]?;.type=="Complete" and .status=="True") and
        (any(.status.conditions[]?;.type=="Failed" and .status=="True")|not)' >/dev/null 2>&1 ||
        fail 5 'Bootstrap Job did not complete with the expected identity.'
    dynamic_receipt admission-secret
    dynamic_receipt admission-webhook
    complete_stage
    set_stage runtime
    execution_progress 3 'Create runtime dependencies; wait for CRD Established and current Deployment'
    ensure_application_crd
    execution_wait wait customresourcedefinitions.apiextensions.k8s.io/applications.paas.mhmirzaei.ir --for=condition=Established
    query get customresourcedefinitions.apiextensions.k8s.io/applications.paas.mhmirzaei.ir -o json
    expected_uid=$(printf '%s' "$operation_state" | jq -r '.resources[]|select(.id=="application-crd")|.uid')
    printf '%s' "$query_result" | jq -e --arg uid "$expected_uid" --arg id "$installation_id" '
        .metadata.uid==$uid and .metadata.deletionTimestamp==null and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        .spec.group=="paas.mhmirzaei.ir" and .spec.names.kind=="Application" and .spec.scope=="Namespaced" and
        any(.spec.versions[];.name=="v1alpha1" and .served==true) and
        any(.status.conditions[]?;.type=="Established" and .status=="True")' >/dev/null 2>&1 ||
        fail 5 'Application CRD identity or served API changed before runtime startup.'
    for component in operator-account operator-role operator-binding operator-service; do create_component "$component"; done
    if [[ $network == traefik-https ]]; then
        create_component ingressclass-role
        create_component ingressclass-binding
    fi
    create_component operator-deployment
    execution_wait rollout status deployments.apps/operator --namespace=paas-system
    query get deployments.apps/operator --namespace=paas-system -o json
    deployment=$query_result
    expected_uid=$(printf '%s' "$operation_state" | jq -r '.resources[]|select(.id=="operator-deployment")|.uid')
    expected_deployment=$(jq -c '.[]|select(.kind=="Deployment")' "$workspace/effective.json")
    printf '%s' "$deployment" | jq -e --arg uid "$expected_uid" --argjson wanted "$expected_deployment" '
        (.spec.replicas//1) as $n | .metadata.uid==$uid and .metadata.deletionTimestamp==null and $n>0 and
        .apiVersion==$wanted.apiVersion and .kind==$wanted.kind and
        .metadata.name==$wanted.metadata.name and .metadata.namespace==$wanted.metadata.namespace and
        .metadata.labels["app.kubernetes.io/managed-by"]==$wanted.metadata.labels["app.kubernetes.io/managed-by"] and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$wanted.metadata.labels["paas.mhmirzaei.ir/installation-id"] and
        .metadata.annotations["paas.mhmirzaei.ir/package-schema"]==$wanted.metadata.annotations["paas.mhmirzaei.ir/package-schema"] and
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$wanted.metadata.annotations["paas.mhmirzaei.ir/release-version"] and
        .metadata.annotations["paas.mhmirzaei.ir/source-revision"]==$wanted.metadata.annotations["paas.mhmirzaei.ir/source-revision"] and
        .spec.template.spec.containers[0].image==$wanted.spec.template.spec.containers[0].image and
        .spec.template.spec.containers[0].args==$wanted.spec.template.spec.containers[0].args and
        .status.observedGeneration>=.metadata.generation and .status.updatedReplicas==$n and
        .status.replicas==$n and .status.readyReplicas>=$n and .status.availableReplicas>=$n and
        any(.status.conditions[]?;.type=="Available" and .status=="True")' >/dev/null 2>&1 ||
        fail 5 'Operator Deployment identity, configuration or current availability no longer matches the installation.'
    complete_stage
    set_stage admission
    execution_progress 4 'Inspect fail-closed webhook and issue a server-side Application dry-run'
    verify_admission
    # Admission includes persisting the verified installed version. Keep its
    # completion private until that single final receipt replacement succeeds.
    operation_state=$(printf '%s' "$operation_state" | jq -c --arg version "$version" \
        '.installedVersion=$version | .installedPackage=.targetPackage | .operation.stage="complete" |
         .operation.completedStages+=["admission"]')
    persist_state
    completed_stages=$(printf '%s' "$operation_state" | jq -c .operation.completedStages)
    installed_version=$version installation=installed ready=true
    stored_configuration=$effective_configuration
    modern_receipt=$operation_state
    failed_stage=''
    refresh_data
    emit success 'Fresh installation completed after bounded readiness and server-side admission verification. Source integration, publication authenticity and live routing acceptance remain separate gates.'
}

# ---- shared receipt and component helpers -----------------------------------

load_receipt() {
    [[ -n $modern_receipt ]] || fail 4 'A schema-v1 installation receipt is required for this operation.'
    installation_id=$(printf '%s' "$modern_receipt" | jq -r .installationId)
    operation_id=$(printf '%s' "$modern_receipt" | jq -r .operation.id)
    job_name=$(printf '%s' "$modern_receipt" | jq -r .operation.jobName)
    completed_stages=$(printf '%s' "$modern_receipt" | jq -c .operation.completedStages)
    current_stage=$(printf '%s' "$modern_receipt" | jq -r .operation.stage)
    query get configmaps/paasctl-installation --namespace=paas-system -o json
    state_object=$query_result
    operation_state=$modern_receipt
}

receipt_entry() {
    printf '%s' "$operation_state" | jq -c --arg id "$1" '[.resources[]|select(.id==$id)][0] // null'
}

receipt_uid() {
    receipt_entry "$1" | jq -r 'if .==null then "" else .uid end'
}

# An existing recorded component must still be the same object with our markers.
verify_component() {
    local id=$1 entry object
    entry=$(receipt_entry "$id")
    [[ $entry != null ]] || fail 4 'A recorded component identity is missing from the receipt.'
    # Look up the recorded identity itself (the bootstrap Job has a unique name,
    # not the catalogue name), then require the same UID and markers.
    get_descriptor "$entry"
    object=$query_result
    [[ -n $object ]] || fail 4 'A recorded installation component is missing; refusing to adopt or recreate it.'
    if [[ $(printf '%s' "$entry" | jq -r .kind) == Secret ]]; then
        object=$(printf '%s' "$object" | jq -c '{apiVersion:"v1",kind:"Secret",metadata:.}')
    fi
    printf '%s' "$object" | jq -e --argjson entry "$entry" --arg id "$installation_id" '
        .metadata.uid==$entry.uid and .metadata.deletionTimestamp==null and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        ($entry.id=="application-crd" or .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id)' >/dev/null 2>&1 ||
        fail 4 'A recorded installation component changed identity; refusing to adopt or replace it.'
}

ensure_component() {
    if [[ -n $(receipt_uid "$1") ]]; then verify_component "$1"; else create_component "$1"; fi
}

# A CRD preserved by a previous default uninstall may be reused only when it is
# engine-owned and semantically identical; it is then recorded for the new run.
ensure_application_crd() {
    local entry object
    if [[ -n $(receipt_uid application-crd) ]]; then verify_component application-crd; return; fi
    entry=$(printf '%s' "$package_metadata" | jq -c '.resources[]|select(.id=="application-crd")')
    get_descriptor "$entry"
    object=$query_result
    if [[ -z $object ]]; then create_component application-crd; return; fi
    printf '%s' "$object" | jq -e '.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine"' >/dev/null 2>&1 ||
        fail 4 'An existing Application CRD is not owned by this engine; refusing to adopt it.'
    printf '%s' "$object" | normalize_crd_spec > "$workspace/preserved-crd.json" 2>/dev/null ||
        fail 4 'Cannot inspect the preserved Application CRD.'
    cmp -s "$workspace/preserved-crd.json" "$workspace/crd-spec-normalized.json" ||
        fail 4 'The preserved Application CRD specification differs from the package; refusing to adopt it.'
    add_receipt "$entry" "$object"
}

# Read-only ownership check for dynamic admission identities (Secret metadata only).
verify_dynamic_identity() {
    local id=$1 entry object
    entry=$(receipt_entry "$id")
    [[ $entry != null ]] || return 0
    get_descriptor "$entry"
    object=$query_result
    [[ -n $object ]] || fail 4 'A recorded dynamic admission identity is missing.'
    if [[ $id == admission-secret ]]; then
        object=$(printf '%s' "$object" | jq -c '{apiVersion:"v1",kind:"Secret",metadata:.}')
    fi
    printf '%s' "$object" | jq -e --argjson entry "$entry" --arg id "$installation_id" '
        .metadata.uid==$entry.uid and .metadata.deletionTimestamp==null and
        .metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id' >/dev/null 2>&1 ||
        fail 4 'A recorded dynamic admission identity is foreign, missing or terminating.'
}

# Read-only check that the live runtime still carries the recorded package and
# configuration, so a configuration drift cannot be silently reset by an update.
verify_live_configuration() {
    local config image args
    config=$(printf '%s' "$modern_receipt" | jq -c .configuration)
    image=$(printf '%s' "$modern_receipt" | jq -r '.installedPackage.image.repository + "@" + .installedPackage.image.manifestDigest')
    query get deployments.apps/operator --namespace=paas-system -o json
    args=$(printf '%s' "$query_result" | jq -c '.spec.template.spec.containers[0].args')
    printf '%s' "$query_result" | jq -e --arg image "$image" \
        '.spec.template.spec.containers[0].image==$image' >/dev/null 2>&1 ||
        fail 4 'The live Operator image does not match the installed receipt.'
    printf '%s' "$args" | jq -e --argjson c "$config" '
        def val($f): [ .[] | select(startswith($f+"=")) | .[($f|length)+1:] ] |
            if length==1 then .[0] else error("binding") end;
        val("--network-mode")==$c.networkMode and
        val("--ingress-class")==$c.ingressClass and
        val("--traefik-http-entrypoint")==$c.traefikHttpEntrypoint and
        val("--traefik-https-entrypoint")==$c.traefikHttpsEntrypoint and
        val("--traefik-certificate-resolver")==$c.traefikCertificateResolver' >/dev/null 2>&1 ||
        fail 4 'The live Operator configuration does not match the installed receipt; refusing to reset it.'
}

# ---- uninstall and explicit Application removal -----------------------------

remove_recorded() {
    local id=$1 entry kind ns name uid rv object
    entry=$(receipt_entry "$id")
    [[ $entry != null ]] || return 0
    kind=$(printf '%s' "$entry" | jq -r .kind)
    ns=$(printf '%s' "$entry" | jq -r .namespace)
    name=$(printf '%s' "$entry" | jq -r .name)
    uid=$(printf '%s' "$entry" | jq -r .uid)
    rv=$(printf '%s' "$entry" | jq -r .resourceVersion)
    get_descriptor "$entry"
    object=$query_result
    # An already-removed component is tolerated, but its receipt entry must be
    # dropped so callers make progress. A foreign replacement is still refused.
    if [[ -z $object ]]; then
        operation_state=$(printf '%s' "$operation_state" | jq -c --arg uid "$uid" '.resources|=map(select(.uid!=$uid))')
        persist_state
        return 0
    fi
    if [[ $kind == Secret ]]; then
        object=$(printf '%s' "$object" | jq -c '{apiVersion:"v1",kind:"Secret",metadata:.}')
    fi
    printf '%s' "$object" | jq -e --arg uid "$uid" '.metadata.uid==$uid' >/dev/null 2>&1 ||
        fail 4 'A recorded component was replaced by a foreign object; refusing to delete it.'
    # Controllers bump resourceVersion for status updates, so use the live value
    # with the immutable recorded UID rather than the stale create-time value.
    rv=$(printf '%s' "$object" | jq -r .metadata.resourceVersion)
    delete_owned "$(printf '%s' "$entry" | jq -r .apiVersion)" "$kind" "$ns" "$name" "$uid" "$rv"
    # Remove only this exact recorded entry, not every entry sharing the id,
    # so a duplicate bootstrap-Job record cannot be skipped.
    operation_state=$(printf '%s' "$operation_state" | jq -c --arg uid "$uid" '.resources|=map(select(.uid!=$uid))')
    persist_state
}

remove_applications() {
    local target ns name object uid rv
    for target in "${applications[@]}"; do
        ns=${target%%/*} name=${target#*/}
        query get "applications.paas.mhmirzaei.ir/$name" --namespace="$ns" --ignore-not-found -o json
        object=$query_result
        if [[ -z $object ]]; then
            changes=$(printf '%s' "$changes" | jq -c --arg t "$target" '.+["Selected Application "+$t+" is already absent."]')
            continue
        fi
        printf '%s' "$object" | jq -e '
            .apiVersion=="paas.mhmirzaei.ir/v1alpha1" and .kind=="Application" and
            .metadata.deletionTimestamp==null' >/dev/null 2>&1 ||
            fail 4 'A selected removal target is not a live Application.'
        uid=$(printf '%s' "$object" | jq -r .metadata.uid)
        rv=$(printf '%s' "$object" | jq -r .metadata.resourceVersion)
        delete_owned 'paas.mhmirzaei.ir/v1alpha1' Application "$ns" "$name" "$uid" "$rv"
    done
}

remove_all_recorded() {
    local id=$1 guard=0
    while [[ -n $(receipt_uid "$id") ]]; do
        ((guard++ < 64)) || fail 4 'Recorded component removal did not make progress.'
        remove_recorded "$id"
    done
}

remove_owned_unrecorded() {
    local kind=$1 name=$2 ns=$3 object uid rv api
    resource_name "$kind"
    local args=(get "$resource_result/$name" --ignore-not-found)
    [[ -z $ns ]] || args+=(--namespace="$ns")
    if [[ $kind == Secret ]]; then args+=('-o=jsonpath-as-json={.metadata}'); else args+=(-o json); fi
    query "${args[@]}"
    object=$query_result
    [[ -n $object ]] || return 0
    if [[ $kind == Secret ]]; then
        object=$(printf '%s' "$object" | jq -c '{metadata:.}')
    fi
    printf '%s' "$object" | jq -e --arg id "$installation_id" '
        (.metadata.labels["app.kubernetes.io/managed-by"]=="paas-engine" or
         .metadata.labels["app.kubernetes.io/managed-by"]=="paasctl") and
        (.metadata.labels["paas.mhmirzaei.ir/installation-id"] // $id)==$id' >/dev/null 2>&1 || return 0
    uid=$(printf '%s' "$object" | jq -r .metadata.uid)
    rv=$(printf '%s' "$object" | jq -r .metadata.resourceVersion)
    api=$(printf '%s' "$object" | jq -r .apiVersion)
    delete_owned "$api" "$kind" "$ns" "$name" "$uid" "$rv"
}

uninstall_operation() {
    local id state_uid state_rv
    [[ $installation == installed || $installation == partial ]] ||
        fail 4 'Uninstall requires an owned installed or partial lifecycle installation.'
    # Confirmation precedes receipt-specific validation and every mutation.
    if [[ $interactive == true && $yes == false ]]; then
        if ! confirm_operation; then changes='[]'; return 0; fi
    fi
    changes='[]'
    load_receipt
    execution_started=true changes='[]' completed_stages='[]' current_stage=runtime
    operation_state=$(printf '%s' "$operation_state" | jq -c \
        '.operation.command="uninstall" | .operation.stage="runtime" | .operation.completedStages=[]')
    persist_state
    # Stop any bootstrap Job first: a running bootstrap could recreate the
    # admission objects after they are removed.
    remove_all_recorded bootstrap-job
    # Remove obsolete admission configuration so it cannot block Application
    # requests while pointing at a Service that is going away.
    for id in admission-webhook admission-secret; do remove_all_recorded "$id"; done
    # A partial bootstrap may have created these without recording them.
    remove_owned_unrecorded ValidatingWebhookConfiguration operator-validating-webhook ""
    remove_owned_unrecorded Secret operator-webhook-tls paas-system
    for id in operator-deployment operator-service ingressclass-binding ingressclass-role \
        operator-binding operator-role operator-account; do remove_all_recorded "$id"; done
    for id in bootstrap-binding bootstrap-role bootstrap-cluster-binding \
        bootstrap-cluster-role bootstrap-account; do remove_all_recorded "$id"; done
    if [[ ${#applications[@]} -gt 0 ]]; then remove_applications; fi
    state_uid=$(printf '%s' "$state_object" | jq -r .metadata.uid)
    state_rv=$(printf '%s' "$state_object" | jq -r .metadata.resourceVersion)
    delete_owned v1 ConfigMap paas-system paasctl-installation "$state_uid" "$state_rv"
    installation=absent installed_version='' ready=false modern_receipt='' stored_configuration='{}'
    cluster_resources='[]'
    failed_stage=''
    refresh_data
    if [[ $(printf '%s' "$changes" | jq '[.[]|select(.action=="delete" and .kind=="Application")]|length') -gt 0 ]]; then
        emit success 'Operator installation removed. Selected Applications were removed; unrelated Applications, workloads, shared sources, the CRD and namespaces were preserved.'
    elif [[ ${#applications[@]} -gt 0 ]]; then
        emit success 'Operator installation removed. Selected Applications were already absent; unrelated Applications, workloads, shared sources, the CRD and namespaces were preserved.'
    else
        emit success 'Operator installation removed. Applications, workloads, shared sources, the CRD and namespaces were preserved; reconciliation is unavailable until reinstall.'
    fi
}

# ---- supported update ------------------------------------------------------

version_gt() {
    local a b a1 a2 a3 b1 b2 b3
    a=${1#operator-v}; b=${2#operator-v}
    IFS=. read -r a1 a2 a3 <<<"$a"
    IFS=. read -r b1 b2 b3 <<<"$b"
    ((a1>b1)) || { ((a1==b1)) && { ((a2>b2)) || { ((a2==b2)) && ((a3>b3)); }; }; }
}

wait_pods_gone() {
    local names name selector
    query get deployments.apps/operator --namespace=paas-system -o json
    selector=$(printf '%s' "$query_result" | jq -r '.spec.selector.matchLabels // {} | to_entries | map("\(.key)=\(.value)") | join(",")')
    if [[ -z $selector ]]; then
        selector=$(printf '%s' "$query_result" | jq -r '
          [.spec.selector.matchExpressions[]? |
            if .operator=="In" then "\(.key) in (\(.values|join(",")))"
            elif .operator=="NotIn" then "\(.key) notin (\(.values|join(",")))"
            elif .operator=="Exists" then .key
            elif .operator=="DoesNotExist" then "!"+.key else empty end] | join(",")')
    fi
    [[ -n $selector ]] || fail 5 'The Operator Deployment has no usable Pod selector.'
    query get pods -l "$selector" --namespace=paas-system -o json
    names=$(printf '%s' "$query_result" | jq -r '.items[]?.metadata.name')
    for name in $names; do
        if ! kubectl --context="$context" --request-timeout="${timeout}s" \
            wait "pod/$name" --namespace=paas-system --for=delete --timeout="${timeout}s" >/dev/null 2>&1; then
            query get "pods/$name" --namespace=paas-system --ignore-not-found -o json
            [[ -z $query_result ]] || fail 5 'An old Operator Pod did not terminate within the bounded wait.'
        fi
    done
    query get pods -l "$selector" --namespace=paas-system -o json
    [[ $(printf '%s' "$query_result" | jq '.items|length') == 0 ]] ||
        fail 5 'Old Operator Pods are still present; refusing overlapping runtimes.'
}

replace_runtime() {
    local entry object uid rv ns
    entry=$(printf '%s' "$package_metadata" | jq -c '.resources[]|select(.id=="operator-deployment")')
    object=$(jq -c '.[]|select(.kind=="Deployment")' "$workspace/effective.json")
    [[ -n $object ]] || fail 4 'Materialized runtime Deployment is missing.'
    query get deployments.apps/operator --namespace=paas-system -o json
    uid=$(printf '%s' "$query_result" | jq -r .metadata.uid)
    [[ $uid == "$(receipt_uid operator-deployment)" ]] ||
        fail 4 'The runtime Deployment changed identity before replacement; refusing to overwrite it.'
    rv=$(printf '%s' "$query_result" | jq -r .metadata.resourceVersion)
    object=$(printf '%s' "$object" | jq -c --arg uid "$uid" --arg rv "$rv" \
        '.metadata.uid=$uid | .metadata.resourceVersion=$rv')
    ns=$(printf '%s' "$entry" | jq -r .namespace)
    api_write "$object" replace --namespace="$ns"
    operation_state=$(printf '%s' "$operation_state" | jq -c --argjson entry "$entry" --argjson object "$api_result" '
        .resources = ([.resources[]|select(.id!="operator-deployment")] + [$entry + {uid:$object.metadata.uid,resourceVersion:$object.metadata.resourceVersion}])')
    persist_state
}

update_operation() {
    local effective_configuration old_job_name old_job_uid old_job_rv old_job_entry
    local live_crd live_fingerprint target_fingerprint component desired_deployment
    local ingress_entry ingress_uid ingress_rv dep_uid dep_rv dep_replicas new_job_uid new_job_rv
    [[ $installation == installed ]] || fail 4 'Update requires an installed schema-v1 lifecycle installation.'
    # Confirmation precedes receipt-specific validation, the target download and
    # every mutation.
    if [[ $interactive == true && $yes == false ]]; then
        if ! confirm_operation; then changes='[]'; return 0; fi
    fi
    changes='[]'
    load_receipt
    completed_stages='[]'
    old_job_name=$job_name
    old_job_entry=$(receipt_entry bootstrap-job)
    old_job_uid=$(printf '%s' "$old_job_entry" | jq -r '.uid // ""')
    old_job_rv=$(printf '%s' "$old_job_entry" | jq -r '.resourceVersion // ""')
    effective_configuration=$(printf '%s' "$stored_configuration" | jq -c \
        '{networkMode,ingressClass,traefikHttpEntrypoint,traefikHttpsEntrypoint,traefikCertificateResolver}')
    if [[ $version == "$installed_version" ]] &&
        jq -en --argjson old "$(printf '%s' "$modern_receipt" | jq -c .configuration)" \
            --argjson new "$effective_configuration" '$old==$new' >/dev/null; then
        installation=installed ready=true failed_stage='' changes='[]'
        refresh_data
        emit success 'No change: requested version and configuration exactly match the installed receipt.'
        return 0
    fi
    version_gt "$version" "$installed_version" ||
        [[ $version == "$installed_version" ]] ||
        fail 4 'Downgrades and unsupported migrations are refused; no rollback is implemented.'
    installer_workspace
    # The target package is downloaded and verified before any mutation.
    package_context=update
    prepare_package
    # Public image availability is verified for the target digest as well.
    preflight_registry
    [[ $version == "$installed_version" || $(printf '%s' "$package_metadata" | jq -r '.upgradeFrom // ""') == "$installed_version" ]] ||
        fail 4 'The target package does not declare this installed version as its supported predecessor.'
    query get customresourcedefinitions.apiextensions.k8s.io/applications.paas.mhmirzaei.ir -o json
    live_crd=$query_result
    printf '%s' "$live_crd" | jq -e --arg uid "$(printf '%s' "$(receipt_entry application-crd)" | jq -r .uid)" '
        .metadata.uid==$uid and .metadata.deletionTimestamp==null and
        any(.status.conditions[]?;.type=="Established" and .status=="True")' >/dev/null 2>&1 ||
        fail 4 'The live Application CRD is missing, replaced or not established.'
    printf '%s' "$live_crd" | normalize_crd_spec > "$workspace/live-crd.json" 2>/dev/null ||
        fail 4 'Cannot inspect the live CRD specification.'
    cmp -s "$workspace/live-crd.json" "$workspace/crd-spec-normalized.json" ||
        fail 4 'The live CRD specification differs from the target package; CRD replacement is not performed.'
    # All retained identities and the live configuration are revalidated before
    # the first mutation so drift cannot be silently repaired or reset.
    for component in application-crd operator-account operator-role operator-binding operator-service \
        operator-deployment admission-webhook; do
        [[ -n $(receipt_uid "$component") ]] && verify_component "$component"
    done
    verify_dynamic_identity admission-secret
    verify_live_configuration
    # New operation identity is persisted before the first mutation.
    job_name="operator-bootstrap-$(openssl rand -hex 12 2>/dev/null)" || fail 3 'Operation identity entropy is unavailable.'
    [[ $job_name =~ ^operator-bootstrap-[0-9a-f]{24}$ ]] || fail 3 'Invalid operation identity.'
    operation_id="op-${job_name#operator-bootstrap-}"
    jq -cn -L "$workspace" --slurpfile l "$workspace/install.json" --slurpfile m "$workspace/metadata.json" \
        --argjson config "$effective_configuration" --arg id "$installation_id" --arg job "$job_name" \
        'include "package"; materialize($l[0];$m[0];$config;$id;$job)' > "$workspace/effective.json" 2>/dev/null ||
        fail 4 'Cannot materialize the target package bindings.'
    completed_stages='[]' current_stage=bootstrap
    operation_state=$(printf '%s' "$modern_receipt" | jq -c \
        --arg op "$operation_id" --arg job "$job_name" --argjson config "$effective_configuration" \
        --argjson package "$target_package" '
        .configuration=$config | .targetPackage=$package |
        .operation={id:$op,command:"update",jobName:$job,targetConfiguration:$config,
                    stage:"bootstrap",completedStages:["preflight"]}')
    persist_state
    # Publish the preflight completion only after the operation receipt write
    # succeeded; a failed first write is still a preflight refusal.
    completed_stages='["preflight"]'
    execution_started=true
    execution_progress 1 'Verify target package, CRD compatibility and safe runtime stop'
    # Stop the current runtime with its exact UID/resourceVersion, then wait for
    # the old owned Pods to actually disappear before starting a new bootstrap.
    query get deployments.apps/operator --namespace=paas-system -o json
    dep_uid=$(printf '%s' "$query_result" | jq -r .metadata.uid)
    dep_rv=$(printf '%s' "$query_result" | jq -r .metadata.resourceVersion)
    dep_replicas=$(printf '%s' "$query_result" | jq -r '.spec.replicas // 1')
    [[ $dep_uid == "$(receipt_uid operator-deployment)" ]] ||
        fail 4 'The running Operator Deployment was replaced; refusing to update it.'
    if ! api_result=$(kubectl --context="$context" --request-timeout="${timeout}s" \
        scale deployment/operator --namespace=paas-system --replicas=0 \
        --current-replicas="$dep_replicas" --resource-version="$dep_rv" -o json 2>/dev/null); then
        fail 5 'The current runtime could not be stopped with its verified identity.'
    fi
    changes=$(printf '%s' "$changes" | jq -c --argjson object "$api_result" \
        '.+[{action:"scale",kind:"Deployment",namespace:"paas-system",name:"operator",uid:$object.metadata.uid}]')
    wait_pods_gone
    execution_progress 2 'Create a unique bootstrap Job and wait for Complete'
    # Keep the previous Job entry until post-admission cleanup so its exact
    # identity remains auditable; the receipt validator accepts the previous
    # unique Job while the operation is not complete.
    receipt_mode=append
    create_component bootstrap-job
    receipt_mode=replace
    new_job_uid=$(printf '%s' "$created_object" | jq -r .metadata.uid)
    new_job_rv=$(printf '%s' "$created_object" | jq -r .metadata.resourceVersion)
    execution_wait wait "jobs.batch/$job_name" --namespace=paas-system --for=condition=Complete
    query get "jobs.batch/$job_name" --namespace=paas-system -o json
    printf '%s' "$query_result" | jq -e --arg uid "$new_job_uid" --arg id "$installation_id" \
        --arg version "$version" --arg source "$source_revision" '
        .metadata.uid==$uid and .metadata.deletionTimestamp==null and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$version and
        .metadata.annotations["paas.mhmirzaei.ir/source-revision"]==$source and
        any(.status.conditions[]?;.type=="Complete" and .status=="True") and
        (any(.status.conditions[]?;.type=="Failed" and .status=="True")|not)' >/dev/null 2>&1 ||
        fail 5 'The target bootstrap Job did not complete with the expected identity.'
    dynamic_receipt admission-secret
    dynamic_receipt admission-webhook
    complete_stage
    set_stage runtime
    execution_progress 3 'Replace the runtime Deployment and wait for current readiness'
    for component in operator-account operator-role operator-binding operator-service; do
        ensure_component "$component"
    done
    if [[ $effective_configuration == *'"networkMode":"traefik-https"'* ]]; then
        ensure_component ingressclass-role
        ensure_component ingressclass-binding
    fi
    replace_runtime
    execution_wait rollout status deployments.apps/operator --namespace=paas-system
    query get deployments.apps/operator --namespace=paas-system -o json
    desired_deployment=$(jq -c '.[]|select(.kind=="Deployment")' "$workspace/effective.json")
    printf '%s' "$query_result" | jq -e --argjson wanted "$desired_deployment" --arg uid "$(receipt_uid operator-deployment)" '
        (.spec.replicas//1) as $n | .metadata.uid==$uid and .metadata.deletionTimestamp==null and $n>0 and
        .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$wanted.metadata.labels["paas.mhmirzaei.ir/installation-id"] and
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$wanted.metadata.annotations["paas.mhmirzaei.ir/release-version"] and
        .spec.template.spec.containers[0].image==$wanted.spec.template.spec.containers[0].image and
        .spec.template.spec.containers[0].args==$wanted.spec.template.spec.containers[0].args and
        .status.observedGeneration>=.metadata.generation and .status.updatedReplicas==$n and
        .status.replicas==$n and .status.readyReplicas>=$n and .status.availableReplicas>=$n and
        any(.status.conditions[]?;.type=="Available" and .status=="True")' >/dev/null 2>&1 ||
        fail 5 'The updated Operator Deployment is not current and available with the target identity.'
    complete_stage
    set_stage admission
    execution_progress 4 'Verify admission trust, then finalize and clean obsolete access'
    verify_admission
    operation_state=$(printf '%s' "$operation_state" | jq -c --arg version "$version" '
        .installedVersion=$version | .installedPackage=.targetPackage | .operation.stage="complete" |
        .operation.completedStages+=["admission"]')
    # The receipt metadata annotations follow the verified target after success.
    state_object=$(printf '%s' "$state_object" | jq -c --arg version "$version" --arg source "$source_revision" '
        .metadata.annotations["paas.mhmirzaei.ir/release-version"]=$version |
        .metadata.annotations["paas.mhmirzaei.ir/source-revision"]=$source')
    persist_state
    completed_stages=$(printf '%s' "$operation_state" | jq -c .operation.completedStages)
    installed_version=$version installation=installed ready=true
    stored_configuration=$effective_configuration
    modern_receipt=$operation_state
    failed_stage=''
    # Cleanup is allowed only after successful target admission. The previous
    # completed Job and any obsolete HTTPS-only class access are removed by
    # exact recorded identity; the CRD and Applications are never touched.
    if [[ -n $old_job_uid ]]; then
        query get "jobs.batch/$old_job_name" --namespace=paas-system --ignore-not-found -o json
        if [[ -n $query_result ]]; then
            printf '%s' "$query_result" | jq -e --arg uid "$old_job_uid" '.metadata.uid==$uid' >/dev/null 2>&1 ||
                fail 4 'The previous bootstrap Job was replaced by a foreign object; refusing to delete it.'
            old_job_rv=$(printf '%s' "$query_result" | jq -r .metadata.resourceVersion)
            delete_owned batch/v1 Job paas-system "$old_job_name" "$old_job_uid" "$old_job_rv"
        fi
        operation_state=$(printf '%s' "$operation_state" | jq -c --arg name "$old_job_name" \
            '.resources|=map(select(.id!="bootstrap-job" or .name!=$name))')
        modern_receipt=$operation_state
        persist_state
    fi
    if [[ $effective_configuration != *'"networkMode":"traefik-https"'* ]]; then
        for component in ingressclass-binding ingressclass-role; do
            ingress_entry=$(receipt_entry "$component")
            [[ $ingress_entry != null ]] || continue
            ingress_uid=$(printf '%s' "$ingress_entry" | jq -r .uid)
            get_descriptor "$ingress_entry"
            [[ -n $query_result ]] || continue
            printf '%s' "$query_result" | jq -e --arg uid "$ingress_uid" '.metadata.uid==$uid' >/dev/null 2>&1 ||
                fail 4 'Obsolete IngressClass access was replaced by a foreign object; refusing to delete it.'
            ingress_rv=$(printf '%s' "$query_result" | jq -r .metadata.resourceVersion)
            delete_owned "$(printf '%s' "$ingress_entry" | jq -r .apiVersion)" \
                "$(printf '%s' "$ingress_entry" | jq -r .kind)" "" \
                "$(printf '%s' "$ingress_entry" | jq -r .name)" "$ingress_uid" "$ingress_rv"
            operation_state=$(printf '%s' "$operation_state" | jq -c --arg id "$component" \
                '.resources|=map(select(.id!=$id))')
            modern_receipt=$operation_state
            persist_state
        done
    fi
    refresh_data
    emit success 'Update completed after package verification, safe runtime replacement and admission verification. Applications and unspecified configuration were preserved.'
}

# ---- resume after an interrupted fresh install -----------------------------

resume_install() {
    local recorded component expected_deployment
    [[ $installation == partial ]] || fail 4 'Resume requires a partial lifecycle installation.'
    load_receipt
    recorded=$modern_receipt
    [[ $(printf '%s' "$recorded" | jq -r .operation.command) == install ]] ||
        fail 4 'Resume is only supported for an interrupted fresh install; an interrupted update or uninstall is not resumed automatically (uninstall and reinstall explicitly).'
    [[ $(printf '%s' "$recorded" | jq -r .targetPackage.version) == "$version" ]] ||
        fail 4 'Resume requires the exact target version recorded by the interrupted operation.'
    installer_workspace
    package_context=install
    prepare_package
    preflight_registry
    jq -en --argjson old "$(printf '%s' "$recorded" | jq -c .targetPackage)" --argjson new "$target_package" '
        ($old.version==$new.version) and ($old.sourceRevision==$new.sourceRevision) and
        ($old.image==$new.image) and ($old.checksums==$new.checksums) and
        ($old.applicationCRDSpecSHA256==$new.applicationCRDSpecSHA256)' >/dev/null 2>&1 ||
        fail 4 'The published package no longer matches the interrupted installation receipt.'
    effective_configuration=$(printf '%s' "$recorded" | jq -c .configuration)
    operation_state=$recorded
    completed_stages=$(printf '%s' "$recorded" | jq -c .operation.completedStages)
    current_stage=$(printf '%s' "$recorded" | jq -r .operation.stage)
    jq -cn -L "$workspace" --slurpfile l "$workspace/install.json" --slurpfile m "$workspace/metadata.json" \
        --argjson config "$effective_configuration" --arg id "$installation_id" --arg job "$job_name" \
        'include "package"; materialize($l[0];$m[0];$config;$id;$job)' > "$workspace/effective.json" 2>/dev/null ||
        fail 4 'Cannot materialize the recorded package bindings.'
    execution_started=true
    if ! printf '%s' "$completed_stages" | jq -e 'index("bootstrap")' >/dev/null 2>&1; then
        set_stage bootstrap
        for component in bootstrap-account bootstrap-cluster-role bootstrap-cluster-binding \
            bootstrap-role bootstrap-binding bootstrap-job; do ensure_component "$component"; done
        execution_wait wait "jobs.batch/$job_name" --namespace=paas-system --for=condition=Complete
        query get "jobs.batch/$job_name" --namespace=paas-system -o json
        printf '%s' "$query_result" | jq -e --arg uid "$(receipt_uid bootstrap-job)" --arg id "$installation_id" \
            --arg version "$version" --arg source "$source_revision" '
            .metadata.uid==$uid and .metadata.deletionTimestamp==null and
            .metadata.labels["paas.mhmirzaei.ir/installation-id"]==$id and
            .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$version and
            any(.status.conditions[]?;.type=="Complete" and .status=="True")' >/dev/null 2>&1 ||
            fail 5 'The recorded bootstrap Job did not complete with the expected identity.'
        dynamic_receipt admission-secret
        dynamic_receipt admission-webhook
        complete_stage
    fi
    if ! printf '%s' "$completed_stages" | jq -e 'index("runtime")' >/dev/null 2>&1; then
        set_stage runtime
        ensure_application_crd
        execution_wait wait customresourcedefinitions.apiextensions.k8s.io/applications.paas.mhmirzaei.ir --for=condition=Established
        for component in operator-account operator-role operator-binding operator-service; do ensure_component "$component"; done
        if [[ $effective_configuration == *'"networkMode":"traefik-https"'* ]]; then
            ensure_component ingressclass-role
            ensure_component ingressclass-binding
        fi
        if [[ -n $(receipt_uid operator-deployment) ]]; then
            verify_component operator-deployment
        else
            create_component operator-deployment
        fi
        execution_wait rollout status deployments.apps/operator --namespace=paas-system
        query get deployments.apps/operator --namespace=paas-system -o json
        expected_deployment=$(jq -c '.[]|select(.kind=="Deployment")' "$workspace/effective.json")
        printf '%s' "$query_result" | jq -e --argjson wanted "$expected_deployment" \
            --arg uid "$(receipt_uid operator-deployment)" '
            (.spec.replicas//1) as $n | .metadata.uid==$uid and .metadata.deletionTimestamp==null and $n>0 and
            .metadata.annotations["paas.mhmirzaei.ir/release-version"]==$wanted.metadata.annotations["paas.mhmirzaei.ir/release-version"] and
            .spec.template.spec.containers[0].image==$wanted.spec.template.spec.containers[0].image and
            .spec.template.spec.containers[0].args==$wanted.spec.template.spec.containers[0].args and
            .status.observedGeneration>=.metadata.generation and .status.updatedReplicas==$n and
            .status.replicas==$n and .status.readyReplicas>=$n and .status.availableReplicas>=$n and
            any(.status.conditions[]?;.type=="Available" and .status=="True")' >/dev/null 2>&1 ||
            fail 5 'The resumed Operator Deployment is not current and available with the recorded identity.'
        complete_stage
    fi
    if ! printf '%s' "$completed_stages" | jq -e 'index("admission")' >/dev/null 2>&1; then
        set_stage admission
        verify_admission
        operation_state=$(printf '%s' "$operation_state" | jq -c --arg version "$version" '
            .installedVersion=$version | .installedPackage=.targetPackage | .operation.stage="complete" |
            .operation.completedStages+=["admission"]')
        persist_state
        completed_stages=$(printf '%s' "$operation_state" | jq -c .operation.completedStages)
    fi
    installed_version=$version installation=installed ready=true
    stored_configuration=$effective_configuration
    modern_receipt=$operation_state
    failed_stage=''
    refresh_data
    emit success 'Interrupted fresh installation resumed from its recorded state and completed after bounded readiness and admission verification.'
}

main() {
    command=${1:-help} mode=execute output=human context='' timeout=120
    data='{}' missing='[]' changes='[]'
    completed_stages='[]' failed_stage='' execution_started=false current_stage='' workspace='' modern_receipt=''
    version='' ingress_class='' network=http http_entry=web https_entry=websecure resolver=letsencrypt
    local yes=false remove=false flag value supplied item original_configuration
    local set_ingress=false set_network=false set_http=false set_https=false set_resolver=false
    local human_tty=false interactive=false answer
    local applications=()
    classes='[]' stored_configuration='{}' installation=absent installed_version='' ready=false
    cluster_resources='[]'
    [[ $# == 0 ]] || shift
    # Determine machine-output intent even if a preceding command/option is invalid.
    local previous=''
    for item in "$@"; do
        case "$item" in
            --output=json|--output=human) output=${item#*=} ;;
            json|human) [[ $previous != --output ]] || output=$item ;;
        esac
        [[ $item != --plan || $command == status ]] || mode=plan
        previous=$item
    done
    if [[ $output == human && -t 0 && -t 1 ]]; then
        human_tty=true
        show_logo
    fi
    case "$command" in
        help|--help|-h)
            [[ $# -le 1 ]] || fail 2 'Help accepts at most one command and no trailing arguments.'
            case "${1:-help}" in
                help|install|update|uninstall|status) usage "${1:-help}"; return 0 ;;
                *) fail 2 'Unknown help command.' ;;
            esac
            ;;
        status) mode=status ;;
        install|update|uninstall) ;;
        *) fail 2 'Unknown command. Use help.' ;;
    esac
    while (($#)); do
        flag=$1; shift
        supplied=false
        if [[ $flag == *=* ]]; then value=${flag#*=}; flag=${flag%%=*}; supplied=true; fi
        case "$flag" in
            --help|-h)
                [[ $supplied == false ]] || fail 2 'Help does not take a value.'
                [[ $# == 0 ]] || fail 2 'Command help does not accept trailing arguments.'
                usage "$command"; return 0 ;;
            --plan|--yes|--no-color|--remove-applications)
                [[ $supplied == false ]] || fail 2 'Boolean options do not take values.'
                case "$flag" in
                    --plan) [[ $command != status ]] || fail 2 'Status does not take --plan.'; mode=plan ;;
                    --yes) [[ $command != status ]] || fail 2 'Status does not take --yes.'; yes=true ;;
                    --remove-applications) [[ $command == uninstall ]] || fail 2 'Application removal is only valid for uninstall.'; remove=true ;;
                esac
                ;;
            --output|--timeout|--version|--ingress-class|--network-mode|--traefik-http-entrypoint|--traefik-https-entrypoint|--traefik-certificate-resolver|--application)
                if [[ $supplied == false ]]; then
                    [[ $# -gt 0 && $1 != --* ]] || fail 2 'An option requires a value.'
                    value=$1; shift
                fi
                [[ -n $value ]] || fail 2 'Option values must not be empty.'
                case "$flag" in
                    --output) [[ $value == human || $value == json ]] || fail 2 'Output must be human or json.' ;;
                    --timeout) [[ $value =~ ^[0-9]+$ && $value =~ [1-9] ]] || fail 2 'Timeout must be a positive integer.'; timeout=$value ;;
                    --application)
                        [[ $command == uninstall && $value == */* ]] &&
                            dns_label "${value%%/*}" && dns_subdomain "${value#*/}" ||
                            fail 2 'Application selection requires uninstall and an exact namespace/name.'
                        applications+=("$value")
                        ;;
                    *)
                        [[ $command == install || $command == update ]] || fail 2 'This option is only valid for install/update.'
                        case "$flag" in
                            --version)
                                release_version "$value" ||
                                    fail 2 'Version must be operator-vMAJOR.MINOR.PATCH.'
                                version=$value ;;
                            --ingress-class)
                                dns_subdomain "$value" ||
                                    fail 2 'IngressClass must be a resource name.'
                                ingress_class=$value; set_ingress=true ;;
                            --network-mode) network=$value; set_network=true ;;
                            --traefik-http-entrypoint) http_entry=$value; set_http=true ;;
                            --traefik-https-entrypoint) https_entry=$value; set_https=true ;;
                            --traefik-certificate-resolver) resolver=$value; set_resolver=true ;;
                        esac
                        ;;
                esac
                ;;
            *) fail 2 'Unknown option or unexpected positional argument. Use command --help.' ;;
        esac
    done
    [[ ${#applications[@]} == 0 || $remove == true ]] ||
        fail 2 'Application selections require --remove-applications.'
    if [[ $command == install ]]; then validate_network; fi
    # Syntax validation before clients, including options that update may inherit.
    [[ $network == http || $network == traefik-https ]] || fail 2 'Invalid network mode.'
    identifier "$http_entry" && identifier "$https_entry" && identifier "$resolver" ||
        fail 2 'Traefik identifiers must be 1..63 ASCII characters with an initial alphanumeric.'
    if [[ $human_tty == true && $mode == execute ]]; then interactive=true; fi
    if [[ $command == install || $command == update ]]; then
        [[ -n $version || $interactive == true ]] || add_missing version
    fi
    [[ $mode != execute || $yes == true || $interactive == true ]] || add_missing yes
    if [[ $remove == true && ${#applications[@]} == 0 ]]; then add_missing application; fi
    if [[ $missing != '[]' && $mode != plan ]]; then
        emit incomplete 'Required inputs are missing; no prompting or changes performed.'
        return 2
    fi
    command -v jq >/dev/null 2>&1 || fail 3 'Prerequisite missing: jq.'
    command -v kubectl >/dev/null 2>&1 || fail 3 'Prerequisite missing: kubectl.'
    trap 'fail 130 "Interrupted; inspect status before any recovery."' INT
    local discovered
    if ! discovered=$(kubectl --request-timeout="${timeout}s" config current-context 2>/dev/null); then
        fail 3 'No current context is available.'
    fi
    [[ -n $discovered && ! $discovered =~ [[:cntrl:]] ]] || fail 3 'No valid current context is available.'
    context=$discovered
    discover_installation
    original_configuration=$stored_configuration
    if [[ $command == status ]]; then
        case "$installation" in
            conflict) fail 4 'Installation ownership or metadata conflict; no adoption rights inferred.' ;;
            partial) fail 5 'Partial installation detected; deployment readiness unavailable.' ;;
            installed) [[ $ready == true ]] || fail 5 'Installed Operator Deployment is not ready.' ;;
        esac
        emit success 'Installation discovery complete; readiness is limited to the Operator Deployment.'
        return 0
    fi
    [[ $installation != conflict ]] || fail 4 'Installation ownership or metadata conflict; no adoption rights inferred.'
    if [[ $command == update ]]; then
        [[ $installation == installed ]] || fail 4 'Update requires a supported installed state, not an absent or partial installation.'
        [[ $set_ingress == true ]] || ingress_class=$(printf '%s' "$stored_configuration" | jq -r '.ingressClass // ""')
        [[ $set_network == true ]] || network=$(printf '%s' "$stored_configuration" | jq -r '.networkMode // "http"')
        [[ $set_http == true ]] || http_entry=$(printf '%s' "$stored_configuration" | jq -r '.traefikHttpEntrypoint // "web"')
        [[ $set_https == true ]] || https_entry=$(printf '%s' "$stored_configuration" | jq -r '.traefikHttpsEntrypoint // "websecure"')
        [[ $set_resolver == true ]] || resolver=$(printf '%s' "$stored_configuration" | jq -r '.traefikCertificateResolver // "letsencrypt"')
    fi
    if [[ $command == install || $command == update ]]; then
        if [[ -z $version && $interactive == true ]]; then prompt_version; fi
        if [[ $command == install && $installation == installed && -n $version && $version != "$installed_version" ]]; then
            fail 4 'Already installed with another version; install does not perform updates.'
        fi
        validate_network
        discover_ingress
        if [[ $missing != '[]' ]]; then
            emit incomplete 'Required choices remain unresolved. Select the target version and any ambiguous IngressClass explicitly.'
            return 2
        fi
        if [[ $installation == installed && $version == "$installed_version" ]] &&
            jq -en --argjson old "$original_configuration" --argjson new "$stored_configuration" '$old == $new' >/dev/null; then
            changes='["No change: requested version and configuration exactly match discovered installation metadata."]'
        elif [[ $command == install && $installation == installed ]]; then
            fail 4 'Already installed with different configuration; install does not perform updates.'
        else
            changes='["Review ownership and package compatibility before any bootstrap or runtime change; preserve Applications and existing settings."]'
        fi
    else
        changes='["Review individually verified installation components for removal; preserve CRD, Applications, workloads, shared sources and namespaces by default."]'
        for item in "${applications[@]}"; do
            changes=$(printf '%s' "$changes" | jq -c --arg target "$item" '. + ["Explicitly selected Application " + $target + ": UID and owned targets must be verified before deletion."]')
        done
    fi
    if [[ $missing != '[]' ]]; then
        emit incomplete 'Required inputs remain unresolved; no changes performed.'
        return 2
    fi
    if [[ $mode == execute ]]; then
        case "$command" in
            install)
                if [[ $installation == partial && -n $modern_receipt ]]; then
                    resume_install 2>/dev/null
                else
                    fresh_install 2>/dev/null
                fi
                return
                ;;
            update)
                update_operation 2>/dev/null
                return
                ;;
            uninstall)
                uninstall_operation 2>/dev/null
                return
                ;;
        esac
        fail 5 'No lifecycle execution path matched the requested command.'
    fi
    emit success 'Read-only plan only. Package, source/target and CRD validation are deferred to execution. Resolver selection is not resolver/TLS verification; ownership and UID race checks remain required before mutation.'
}

main "$@"
