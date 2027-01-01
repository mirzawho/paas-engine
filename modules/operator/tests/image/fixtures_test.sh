#!/usr/bin/env bash
# Exercise the fixture inputs and preflight without contacting a cluster.
set -euo pipefail
cd "$(dirname "$0")/../.."
source tests/image/preflight.sh
source tests/image/application.sh

reject() {
  if "$@" > /dev/null 2>&1; then
    echo "Unexpected acceptance of $*" >&2
    exit 1
  fi
}
verify_tests 'TestOperatorRBACPositive|TestOperatorRBACNegative'
reject bash -ec 'source tests/image/preflight.sh; verify_tests "TestOperatorRBACPositive|TestMissing"'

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
  if [[ $* == "get namespace paas-engine-system -o jsonpath={.metadata.uid}" ]]; then
    echo synthetic-system
    return
  fi
  [[ $1 == --user ]]
  if [[ $3 == scale ]]; then
    [[ $2 == fixture-scaler ]]
  else
    [[ $2 == fixture-writer ]]
  fi
  shift 2
  case "$*" in
    "get applications -o json") echo "$inventory" ;;
    "get application nginx -o jsonpath={.metadata.uid}") echo synthetic ;;
    "get application nginx -o json")
      local poll
      poll=$(cat "$work/poll")
      echo "$((poll + 1))" >"$work/poll"
      if (( poll < 89 )); then export stale=1; fi
      jq -n --argjson count "$(cat "$work/count")" --argjson generation "$(wc -l <"$work/requests")" '
        {metadata:{uid:($ENV.foreign_uid // "synthetic"), generation:$generation}, spec:{replicas:$count},
         status:{observedGeneration:($generation - ($ENV.stale // "0" | tonumber)), replicas:$count, conditions:[
           {type:"Ready", observedGeneration:$generation, status:(if $count==0 then "False" else "True" end)},
           {type:"Stopped", observedGeneration:$generation, status:(if $count==0 then "True" else "False" end)}
          ]}}'
      ;;
    "wait --for=delete application/nginx --timeout=90s") echo "$*" >>"$work/requests" ;;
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
reject env foreign_uid=wrong bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
test "$(cat "$work/poll")" -eq 90
printf '%s\n' "apply -f $manifest" 'get applications' >"$work/expected"
cmp "$work/expected" "$work/requests"
rm "$work/requests"
echo 0 >"$work/poll"
reject env stale=1 bash -ec 'source tests/image/application.sh; application_fixture tests/image/application.yaml'
test "$(cat "$work/poll")" -eq 90
cmp "$work/expected" "$work/requests"
rm "$work/requests"
# The first current observation arrives on the last permitted poll.
echo 0 >"$work/poll"
application_fixture "$manifest"
test "$(cat "$work/poll")" -eq 94
cat >"$work/expected" <<EOF
apply -f $manifest
get applications
scale application nginx --replicas=2
scale application nginx --replicas=3
scale application nginx --replicas=0
scale application nginx --replicas=1
delete -f $manifest
wait --for=delete application/nginx --timeout=90s
EOF
cmp "$work/expected" "$work/requests"
echo 'Test selection, target guards and synthetic one-Application commands verified'
