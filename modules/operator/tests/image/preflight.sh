# Verify that every named native test is present exactly once.
verify_tests() {
  local suite=$1 output expected selected
  output=$(GOTOOLCHAIN=go1.27.5 go test -tags=e2e ./tests/e2e -list "^($suite)$") || return 1
  expected=$(tr '|' '\n' <<<"$suite" | sort)
  selected=$(grep -E "^($suite)$" <<<"$output" | sort)
  if [[ $selected != "$expected" ]]; then
    echo "Missing or duplicate tests for $suite" >&2
    return 1
  fi
}

# Resolve the running manager's image to the verified native build. A kind
# import can have its own manifest digest even when the config is identical.
verify_runtime_image() {
  local id=$1 digest=${1##*@} config descriptor index
  [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]] || return 1
  config=$(docker image inspect -f '{{.Id}}' "$IMAGE") || return 1
  [[ $config =~ ^sha256:[a-f0-9]{64}$ ]] || return 1
  if [[ $IMAGE == ghcr.io/mirzawho/paas-engine-operator@sha256:* ]]; then
    index=${IMAGE#*@}
    descriptor=$(awk -v arch="$ARCH" -v config="$config" '
      $1 == arch && $3 == config { print $2 }
    ' "${RUNNER_TEMP:?}/verified-image") || return 1
    [[ $descriptor =~ ^sha256:[a-f0-9]{64}$ ]] || return 1
    [[ $digest == "$index" || $digest == "$descriptor" || $digest == "$config" ]] || return 1
  elif [[ $digest != "$config" ]]; then
    # Query only the node created by this job. Match the actual manifest
    # bytes to the digest reported by the Pod, then verify its config ID.
    docker exec "$cluster-control-plane" ctr -n k8s.io content get "$digest" >"$dir/runtime-manifest" || return 1
    printf '%s  %s\n' "${digest#sha256:}" "$dir/runtime-manifest" | sha256sum -c - || return 1
    jq -e --arg config "$config" '.schemaVersion == 2 and .config.digest == $config' "$dir/runtime-manifest" >/dev/null || return 1
  fi
  printf 'Verified runtime image ID: %s on linux/%s, config %s\n' "$id" "$ARCH" "$config"
}
