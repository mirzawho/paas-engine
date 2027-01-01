#!/usr/bin/env bash
# Exercise the fixture inputs and preflight without contacting a cluster.
set -euo pipefail
cd "$(dirname "$0")/../.."
source tests/image/preflight.sh
source tests/image/application.sh
source tests/image/legacy.sh

snapshot=../../scripts/candidates/s02
export INSTALL_FILE=$snapshot/install.yaml
export INSTALL_SHA256=$(jq -er .bundle.sha256 "$snapshot/candidate.json")
export IMAGE=$(jq -er '.imageRepository + "@" + .indexDigest' "$snapshot/candidate.json")
export VERSION=$(jq -er .buildVersion "$snapshot/candidate.json")
export GIT_COMMIT=$(jq -er .sourceCommit "$snapshot/candidate.json")
verify_bundle

reject() {
  if "$@" > /dev/null 2>&1; then
    echo "Unexpected acceptance of $*" >&2
    exit 1
  fi
}
reject env IMAGE=wrong bash -ec 'source tests/image/preflight.sh; verify_bundle'
reject env GIT_COMMIT=wrong bash -ec 'source tests/image/preflight.sh; verify_bundle'
reject env VERSION=wrong bash -ec 'source tests/image/preflight.sh; verify_bundle'
reject env INSTALL_SHA256=wrong bash -ec 'source tests/image/preflight.sh; verify_bundle'
reject env INSTALL_FILE=config/samples/application-internal.yaml bash -ec 'source tests/image/preflight.sh; verify_bundle'
verify_tests 'TestOperatorRBACPositive|TestOperatorRBACNegative'
reject bash -ec 'source tests/image/preflight.sh; verify_tests "TestOperatorRBACPositive|TestMissing"'

# A stale or foreign observation must never satisfy the historical lifecycle.
request='{"uid":"control","generation":2,"intent":"running"}'
status='{"control":{"uid":"control","generation":2,"intent":"running"},"generation":3,
  "observedGeneration":3,"observedControl":{"uid":"control","generation":2},
  "conditions":[{"type":"Ready","status":"True","observedGeneration":3},
                {"type":"Stopped","status":"False","observedGeneration":3}]}'
confirmed "$request" <<<"$status"
reject confirmed "$request" <<<"$(jq '.observedControl.uid="foreign"' <<<"$status")"
reject confirmed "$request" <<<"$(jq '.conditions[0].observedGeneration=2' <<<"$status")"
reject confirmed "$request" <<<"$(jq '.observedGeneration=2' <<<"$status")"

# Record operations and serve synthetic observations without a real client.
manifest=tests/image/application.yaml
python3 - "$manifest" <<'PY'
from pathlib import Path
import sys

import yaml

app = yaml.safe_load(Path(sys.argv[1]).read_text())
assert app["apiVersion"] == "paas.mhmirzaei.ir/v1alpha1" and app["kind"] == "Application"
assert app["metadata"] == {"name": "nginx", "namespace": "project-demo"}
spec = app["spec"]
assert set(spec) == {"image", "resources", "port", "probe"}
assert spec["image"] == "nginx" and spec["port"] == 80
assert spec["probe"] == {"readiness": {"path": "/"}}
assert spec["resources"] == {
    "requests": {"cpu": "100m", "memory": "64Mi"},
    "limits": {"cpu": "250m", "memory": "128Mi"},
}
PY
work=$(mktemp -d)
export work
trap 'rm -rf -- "$work"' EXIT
export TEST_DISPOSABLE=true GITHUB_RUN_ID=123 GITHUB_RUN_ATTEMPT=1
export TEST_CONTEXT=kind-image-123-1 PAAS_RBAC_E2E_CONTEXT=kind-image-123-1
export IMAGE=synthetic-operator
export OPERATOR_IMAGE=$IMAGE PAAS_RBAC_FIXTURE_UID=synthetic-system KUBECONFIG=$work/config
export inventory='{"items":[]}'
touch "$KUBECONFIG"
(
  APP_NAME=web APP_NAMESPACE=project-demo app=applications.paas.mhmirzaei.ir
  resource=applicationcontrols.paas.mhmirzaei.ir
  provision() {
    echo '{"kind":"Application","metadata":{"name":"web","namespace":"project-demo","uid":"instance"}}'
  }
  provision_system() {
    if [[ $1 == get ]]; then return 1; fi
    echo "$*" >>"$work/requests"
  }
  reject provision_application stopped
  test ! -e "$work/requests"

  APP_UID=instance CONTROL_NAME=legacy CONTROL_UID=control
  diagnose() { return 1; }
  k() { echo "$*" >>"$work/requests"; }
  reject delete_orphan "$CONTROL_UID"
  test ! -e "$work/requests"
  diagnose() { :; }
  k() {
    echo '{"kind":"ApplicationControl","metadata":{"namespace":"paas-engine-system",
      "name":"legacy","uid":"control","resourceVersion":"1"},
      "spec":{"applicationRef":{"namespace":"project-demo","name":"web","uid":"instance"},"intent":"stopped"}}'
  }
  reject delete_orphan wrong
  test ! -e "$work/requests"

  # A second read would see a different port, startup probe and version.
  valid='{"kind":"Application","metadata":{"name":"web","namespace":"project-demo",
    "uid":"instance","resourceVersion":"1"},"spec":{"port":80}}'
  observation=$valid
  observe() {
    if [[ $1 == get ]]; then
      if [[ -e $work/read ]]; then
        touch "$work/second-read"
        jq '.metadata.resourceVersion="2" | .spec.port=81 | .spec.probe.startup.path="/startup"' <<<"$valid"
        return
      fi
      touch "$work/read"
      test -n "$observation" || return 1
      echo "$observation"
    else
      test "$1" = patch
      echo "${!#}" >"$work/patch"
    fi
  }
  set_readiness /missing
  jq -e '. == [
    {op:"test",path:"/metadata/uid",value:"instance"},
    {op:"test",path:"/metadata/resourceVersion",value:"1"},
    {op:"add",path:"/spec/probe",value:{readiness:{path:"/missing"}}}
  ]' "$work/patch" >/dev/null
  rm "$work/patch"
  for invalid in 'del(.metadata.uid)' '.metadata.uid="foreign"' 'del(.metadata.resourceVersion)' \
      '.spec.port=81' '.spec.probe.startup.path="/startup"'; do
    rm "$work/read"
    observation=$(jq "$invalid" <<<"$valid")
    reject set_readiness /
    test ! -e "$work/patch"
  done
  rm "$work/read"
  observation=
  reject set_readiness /
  test ! -e "$work/patch"
  test ! -e "$work/second-read"
)

kubectl() {
  [[ $1 == --kubeconfig && $2 == "$KUBECONFIG" && $3 == --context && $4 == "$TEST_CONTEXT" && $5 == -n ]]
  local namespace=$6
  shift 6
  if [[ $namespace == paas-engine-system ]]; then
    [[ $* == "get deployment paas-engine-operator -o json" ]]
    jq -n --arg image "${fixture_image:-$IMAGE}" '{spec:{template:{spec:{containers:[{image:$image}]}}}}'
    return
  fi
  [[ $namespace == project-demo ]]
  case "$*" in
    "get namespace paas-engine-system -o jsonpath={.metadata.uid}") echo synthetic-system ;;
    "get applications -o json") echo "$inventory" ;;
    "get application nginx -o jsonpath={.metadata.uid}") echo synthetic ;;
    "get application nginx -o json")
      local poll
      poll=$(cat "$work/poll")
      echo "$((poll + 1))" >"$work/poll"
      if (( poll < 89 )); then export stale=1; fi
      jq -n --argjson count "$(cat "$work/count")" --argjson generation "$(wc -l <"$work/requests")" '
        {metadata:{uid:"synthetic", generation:$generation}, spec:{replicas:$count},
         status:{observedGeneration:($generation - ($ENV.stale // "0" | tonumber)), replicas:$count, conditions:[
           {type:"Ready", observedGeneration:$generation, status:(if $count==0 then "False" else "True" end)},
           {type:"Stopped", observedGeneration:$generation, status:(if $count==0 then "True" else "False" end)}
          ]}}'
      ;;
    *)
      echo "$*" >>"$work/requests"
      case "$1" in
        apply) echo 1 >"$work/count" ;;
        scale) echo "${4#--replicas=}" >"$work/count" ;;
      esac
      ;;
  esac
}
export -f kubectl
sleep() { :; }
export -f sleep
reject env TEST_DISPOSABLE=false bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
reject env TEST_CONTEXT=wrong bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
reject env PAAS_RBAC_FIXTURE_UID=wrong bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
reject env fixture_image=other bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
reject env 'inventory={"items":[{}]}' bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
test ! -e "$work/requests"
echo 0 >"$work/poll"
reject env stale=1 bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
test "$(cat "$work/poll")" -eq 90
printf '%s\n' "apply -f $manifest" 'get applications' >"$work/expected"
cmp "$work/expected" "$work/requests"
rm "$work/requests"
# The first current observation arrives on the last permitted poll.
echo 0 >"$work/poll"
application_fixture "$manifest"
test "$(cat "$work/poll")" -eq 93
cat >"$work/expected" <<EOF
apply -f $manifest
get applications
scale application nginx --replicas=3
scale application nginx --replicas=0
scale application nginx --replicas=1
delete -f $manifest
EOF
cmp "$work/expected" "$work/requests"
echo 'Historical bundle identity, test selection and synthetic one-Application commands verified'
