# The caller must verify the disposable kind endpoint and trust before use.
application_fixture() (
  set -euo pipefail
  local manifest=$1 count live uid attempt
  [[ ${TEST_DISPOSABLE:?} == true && ${TEST_CONTEXT:?} == "kind-image-${GITHUB_RUN_ID:?}-${GITHUB_RUN_ATTEMPT:?}" ]]
  [[ $TEST_CONTEXT == "${PAAS_RBAC_E2E_CONTEXT:?}" && ${OPERATOR_IMAGE:?} == "${IMAGE:?}" ]]
  local -a admin=(kubectl --kubeconfig "${KUBECONFIG:?}" --context "$TEST_CONTEXT" -n project-demo)
  local -a client=("${admin[@]}" --user fixture-writer)
  local -a scaler=("${admin[@]}" --user fixture-scaler)
  [[ $("${admin[@]}" get namespace paas-engine-system -o jsonpath='{.metadata.uid}') == "${PAAS_RBAC_FIXTURE_UID:?}" ]]
  kubectl --kubeconfig "$KUBECONFIG" --context "$TEST_CONTEXT" -n paas-engine-system \
    get deployment paas-engine-operator -o json |
    jq -e --arg image "$IMAGE" '.spec.template.spec.containers[0].image == $image' >/dev/null
  "${client[@]}" get applications -o json | jq -e '.items | length == 0' >/dev/null

  "${client[@]}" apply -f "$manifest"
  "${client[@]}" get applications
  uid=$("${client[@]}" get application nginx -o jsonpath='{.metadata.uid}')
  test -n "$uid"
  wait_for_count() {
    local count=$1
    for attempt in {1..90}; do
      live=$("${client[@]}" get application nginx -o json)
      if jq -e --arg uid "$uid" --argjson count "$count" '
        .metadata.generation as $generation |
        .metadata.uid == $uid and .metadata.deletionTimestamp == null and
        .spec.replicas == $count and .status.replicas == $count and .status.observedGeneration == $generation and
        any(.status.conditions[]?; .type == "Ready" and .observedGeneration == $generation and
          .status == (if $count == 0 then "False" else "True" end)) and
        any(.status.conditions[]?; .type == "Stopped" and .observedGeneration == $generation and
          .status == (if $count == 0 then "True" else "False" end))
      ' <<<"$live" >/dev/null; then return 0; fi
      sleep 1
    done
    return 1
  }
  wait_for_count 1
  for count in 2 3 0 1; do
    "${scaler[@]}" scale application nginx --replicas="$count"
    wait_for_count "$count"
  done
  "${client[@]}" delete -f "$manifest"
  "${client[@]}" wait --for=delete application/nginx --timeout=90s
  echo 'One Application: apply, get, scale 1→2→3→0→1 and delete verified'
)
