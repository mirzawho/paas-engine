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

read_runtime_blob() {
  local digest=$1
  docker exec "$cluster-control-plane" ctr -n k8s.io content get "$digest" >"$dir/runtime-manifest" || return 1
  printf '%s  %s\n' "${digest#sha256:}" "$dir/runtime-manifest" | sha256sum -c -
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
    # The kind importer may expose an OCI index. Resolve only its native
    # descriptor and verify both content hashes before comparing config IDs.
    read_runtime_blob "$digest" || return 1
    if jq -e 'has("manifests")' "$dir/runtime-manifest" >/dev/null; then
      descriptor=$(jq -er --arg arch "$ARCH" '
        select(.schemaVersion == 2) |
        [.manifests[] | select(.platform.os == "linux" and .platform.architecture == $arch)] |
        select(length == 1) | .[0].digest | select(test("^sha256:[a-f0-9]{64}$"))
      ' "$dir/runtime-manifest") || return 1
      read_runtime_blob "$descriptor" || return 1
    fi
    jq -e --arg config "$config" '.schemaVersion == 2 and .config.digest == $config' "$dir/runtime-manifest" >/dev/null || {
      echo "Runtime manifest does not match the tested native config" >&2
      return 1
    }
  fi
  printf 'Verified runtime image ID: %s on linux/%s, config %s\n' "$id" "$ARCH" "$config"
}
