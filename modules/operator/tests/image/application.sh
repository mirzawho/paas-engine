# The standalone journey is for the native-scale target. Only the synthetic
# test calls it until the runtime cutover. The caller must verify kind first.
application_fixture() (
  set -euo pipefail
  local manifest=$1 count live uid attempt
  [[ ${TEST_DISPOSABLE:?} == true && ${TEST_CONTEXT:?} == "kind-image-${GITHUB_RUN_ID:?}-${GITHUB_RUN_ATTEMPT:?}" ]]
  [[ $TEST_CONTEXT == "${PAAS_RBAC_E2E_CONTEXT:?}" && ${OPERATOR_IMAGE:?} == "${IMAGE:?}" ]]
  local -a client=(kubectl --kubeconfig "${KUBECONFIG:?}" --context "$TEST_CONTEXT" -n project-demo)
  [[ $("${client[@]}" get namespace paas-engine-system -o jsonpath='{.metadata.uid}') == "${PAAS_RBAC_FIXTURE_UID:?}" ]]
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
      ' <<<"$live" >/dev/null; then break; fi
      sleep 1
    done
    test "$attempt" -lt 90
  }
  wait_for_count 1
  for count in 3 0 1; do
    "${client[@]}" scale application nginx --replicas="$count"
    wait_for_count "$count"
  done
  "${client[@]}" delete -f "$manifest"
)
