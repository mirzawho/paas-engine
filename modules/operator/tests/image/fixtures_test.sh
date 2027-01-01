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

# Reject privilege, trust and distribution drift in the generated installation.
python3 -B - <<'PY'
import copy
from pathlib import Path
import subprocess
import tempfile

import yaml

raw = subprocess.check_output(["make", "--no-print-directory", "-s", "render-bundle"])
objects = list(yaml.safe_load_all(raw))
with tempfile.TemporaryDirectory() as temp:
    manifest = Path(temp) / "install.yaml"
    def verify(resources, valid):
        manifest.write_text(yaml.safe_dump_all(resources))
        result = subprocess.run(["python3", "../../scripts/release/validate-bundle.py", str(manifest)],
                                capture_output=True)
        if (result.returncode == 0) != valid:
            raise SystemExit("Incorrect bundle validation result")

    verify(objects, True)
    for kind, changes in [
        ("Deployment", {"hostNetwork": True}),
        ("Deployment", {"hostPID": True}),
        ("Deployment", {"shareProcessNamespace": True}),
        ("Service", {"type": "LoadBalancer"}),
        ("ClusterRole", {"aggregationRule": {"clusterRoleSelectors": [{}]}}),
        ("ServiceAccount", {"imagePullSecrets": [{"name": "unexpected"}]}),
    ]:
        modified = copy.deepcopy(objects)
        obj = next(o for o in modified if o["kind"] == kind)
        if kind == "Deployment":
            obj = obj["spec"]["template"]["spec"]
        elif kind == "Service":
            obj = obj["spec"]
        obj.update(changes)
        verify(modified, False)
    modified = copy.deepcopy(objects)
    manager = next(o for o in modified if o["kind"] == "Deployment")
    manager["spec"]["template"]["spec"]["containers"][0]["envFrom"] = [{"secretRef": {"name": "unexpected"}}]
    verify(modified, False)
    verify(objects + [objects[0]], False)
    verify(objects[1:], False)
PY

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
# Simulate local kind import and registry identities without invoking Docker.
(
  dir=$work
  RUNNER_TEMP=$work
  ARCH=arm64
  cluster=fixture
  config_id=sha256:$(printf 'config' | sha256sum | cut -d' ' -f1)
  index=sha256:$(printf 'index' | sha256sum | cut -d' ' -f1)
  printf '{"schemaVersion":2,"config":{"digest":"%s"}}' "$config_id" >"$dir/content"
  manifest_digest=sha256:$(sha256sum "$dir/content" | cut -d' ' -f1)
  docker() {
    case "$*" in
      "image inspect -f {{.Id}} $IMAGE") echo "$config_id" ;;
      "exec fixture-control-plane ctr -n k8s.io content get $manifest_digest") cat "$dir/content" ;;
      "exec fixture-control-plane ctr -n k8s.io content get ${imported_index:-none}") cat "$dir/index" ;;
      "exec fixture-control-plane ctr -n k8s.io content get ${wrapper_digest:-none}") cat "$dir/wrapper" ;;
      *) return 1 ;;
    esac
  }
  IMAGE=paas-engine/operator:dev
  verify_runtime_image "docker.io/library/import@$manifest_digest"
  # The kind importer can expose the local OCI index rather than its manifest.
  printf '{"schemaVersion":2,"manifests":[{"digest":"%s","platform":{"os":"linux","architecture":"%s"}}]}' \
    "$manifest_digest" "$ARCH" >"$dir/index"
  imported_index=sha256:$(sha256sum "$dir/index" | cut -d' ' -f1)
  verify_runtime_image "docker.io/library/import@$imported_index"
  ARCH=amd64
  reject verify_runtime_image "docker.io/library/import@$imported_index"
  ARCH=arm64
  # Docker's archive can wrap a platform index with an unlabelled descriptor.
  printf '{"schemaVersion":2,"manifests":[{"digest":"%s"}]}' "$imported_index" >"$dir/wrapper"
  wrapper_digest=sha256:$(sha256sum "$dir/wrapper" | cut -d' ' -f1)
  verify_runtime_image "docker.io/library/import@$wrapper_digest"
  ARCH=amd64
  reject verify_runtime_image "docker.io/library/import@$wrapper_digest"
  ARCH=arm64
  printf '{"schemaVersion":2,"manifests":[{"digest":"%s"},{"digest":"%s"}]}' "$manifest_digest" "$imported_index" >"$dir/wrapper"
  wrapper_digest=sha256:$(sha256sum "$dir/wrapper" | cut -d' ' -f1)
  reject verify_runtime_image "docker.io/library/import@$wrapper_digest"
  reject verify_runtime_image "$index"
  reject verify_runtime_image invalid
  IMAGE="ghcr.io/mirzawho/paas-engine-operator@$index"
  printf '%s %s %s\n' "$ARCH" "$manifest_digest" "$config_id" >"$RUNNER_TEMP/verified-image"
  for id in "$index" "$manifest_digest" "$config_id"; do
    verify_runtime_image "ghcr.io/mirzawho/paas-engine-operator@$id"
  done
  reject verify_runtime_image "sha256:$(printf 'other' | sha256sum | cut -d' ' -f1)"
  ARCH=amd64
  reject verify_runtime_image "$manifest_digest"
  ARCH=arm64
  printf '%s %s %s\n' "$ARCH" "$manifest_digest" "$index" >"$RUNNER_TEMP/verified-image"
  reject verify_runtime_image "$manifest_digest"
)

# Preflight the stamped, digest-pinned bundle without contacting a cluster.
(
  export GITHUB_ACTIONS=true GIT_COMMIT=$(git rev-parse HEAD) VERSION=dev
  export S02_BUNDLE_FILE="$work/fixture.yaml" IMAGE="ghcr.io/mirzawho/paas-engine-operator@sha256:$(printf 'fixture' | sha256sum | cut -d' ' -f1)"
  # This synthetic runner always refuses cluster creation. Its only permitted
  # operation proves that the authenticated bytes reached the kind guard.
  kind() {
    touch "$work/attempted"
    if [[ $* == "get clusters" ]]; then
      cmp "$S02_BUNDLE_FILE" "$TEST_BUNDLE_FILE" || exit 1
      touch "$work/checked"
    fi
    echo "occupied"
  }
  export -f kind
  python3 - "$S02_BUNDLE_FILE" <<'PY'
from pathlib import Path
import os
import subprocess
import sys

import yaml

objects = list(yaml.safe_load_all(subprocess.check_output(["make", "--no-print-directory", "-s", "render-bundle"])))
manager, = (obj for obj in objects if obj["kind"] == "Deployment")
manager["spec"]["template"]["spec"]["containers"][0]["image"] = os.environ["IMAGE"]
manager["metadata"]["annotations"] = {
    "paas.mhmirzaei.ir/image-source": os.environ["GIT_COMMIT"],
    "paas.mhmirzaei.ir/image-version": os.environ["VERSION"],
}
Path(sys.argv[1]).write_text(yaml.safe_dump_all(objects, explicit_start=True, sort_keys=True))
PY
  export S02_BUNDLE_SHA256=$(sha256sum "$S02_BUNDLE_FILE" | cut -d' ' -f1)
  reject bash tests/image/manager.sh
  test -f "$work/checked"
  rm "$work/checked" "$work/attempted"
  reject env -u S02_BUNDLE_SHA256 bash tests/image/manager.sh
  reject env -u S02_BUNDLE_FILE bash tests/image/manager.sh
  reject env S02_BUNDLE_SHA256=wrong bash tests/image/manager.sh
  reject env IMAGE=paas-engine/operator:dev bash tests/image/manager.sh
  reject env IMAGE="ghcr.io/mirzawho/paas-engine-operator@sha256:$(printf other | sha256sum | cut -d' ' -f1)" bash tests/image/manager.sh
  reject env GIT_COMMIT=wrong bash tests/image/manager.sh
  reject env VERSION=wrong bash tests/image/manager.sh
  reject env INSTALL_FILE="$S02_BUNDLE_FILE" bash tests/image/manager.sh
  printf '\n' >>"$S02_BUNDLE_FILE"
  reject bash tests/image/manager.sh
  printf 'kind: Secret\nmetadata: {name: unexpected}\n' >>"$S02_BUNDLE_FILE"
  export S02_BUNDLE_SHA256=$(sha256sum "$S02_BUNDLE_FILE" | cut -d' ' -f1)
  reject bash tests/image/manager.sh
  test ! -e "$work/attempted"
)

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
