# Historical two-object fixture. Only manager.sh calls these helpers, after
# creating the disposable cluster and issuing its scoped test identities.
provision() { kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" "$@"; }
provision_system() { kubectl --context "$PROVISION_CONTEXT" -n paas-engine-system "$@"; }
observe() { kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" "$@"; }
manage() { kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system "$@"; }
diagnose() { kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" "$@"; }

application_uid() {
  jq -ser --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" '
    select(length == 1) | .[0] |
    select(.kind == "Application" and .metadata.namespace == $ns and .metadata.name == $name
      and .metadata.deletionTimestamp == null) | .metadata.uid | strings | select(length > 0)'
}

check_control() {
  jq -se --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" \
    --arg control "$CONTROL_NAME" --arg id "$CONTROL_UID" '
    length == 1 and (.[0] | .kind == "ApplicationControl" and .metadata.namespace == "paas-engine-system"
      and .metadata.name == $control and .metadata.uid == $id and .metadata.deletionTimestamp == null
      and (.metadata.resourceVersion | strings | length > 0)
      and .spec.applicationRef == {namespace:$ns,name:$name,uid:$uid}
      and (.spec.intent == "running" or .spec.intent == "stopped"))' >/dev/null
}

provision_application() {
  local initial=$1 digest control existing
  case $initial in running|stopped) ;; *) return 1 ;; esac
  provision create --dry-run=server -f application.yaml -o json |
    jq -se --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" '
      length == 1 and (.[0] | .kind == "Application" and .metadata.namespace == $ns
        and .metadata.name == $name)' >/dev/null || return 1
  APP_UID=$(provision create -f application.yaml -o json | application_uid) || return 1
  test "$(provision get "$app" "$APP_NAME" -o json | application_uid)" = "$APP_UID" || return 1
  digest=$(printf '%s' "$APP_UID" | openssl dgst -sha256 -r) || return 1
  digest=${digest%% *}
  test "${#digest}" -eq 64 || return 1
  CONTROL_NAME="app-${digest:0:32}.${digest:32}"
  existing=$(provision_system get "$resource" "$CONTROL_NAME" --ignore-not-found -o name) || return 1
  test -z "$existing" || return 1
  control=$(jq -n --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" \
    --arg control "$CONTROL_NAME" --arg intent "$initial" '
    {apiVersion:"paas.mhmirzaei.ir/v1alpha1",kind:"ApplicationControl",
     metadata:{namespace:"paas-engine-system",name:$control},
     spec:{applicationRef:{namespace:$ns,name:$name,uid:$uid},intent:$intent}}') || return 1
  result=$(printf '%s\n' "$control" | provision_system create -f - -o json) || return 1
  CONTROL_UID=$(jq -er '.metadata.uid | strings | select(length > 0)' <<<"$result") || return 1
  check_control <<<"$result" || return 1
  result=$(provision_system get "$resource" "$CONTROL_NAME" -o json) || return 1
  check_control <<<"$result" || return 1
  jq -e --argjson control "$control" '.spec == $control.spec' <<<"$result" >/dev/null
}

read_control() {
  live=$(observe get "$app" "$APP_NAME" -o json) || return 1
  test "$(application_uid <<<"$live")" = "$APP_UID" || return 1
  record=$(manage get "$resource" "$CONTROL_NAME" -o json) || return 1
  check_control <<<"$record"
}

set_intent() {
  local intent=$1 patch live record
  case $intent in running|stopped) ;; *) return 1 ;; esac
  read_control || return 1
  if jq -e --arg intent "$intent" '.spec.intent == $intent' <<<"$record" >/dev/null; then
    result=$record
  else
    patch=$(jq -c --arg intent "$intent" '[
      {op:"test",path:"/metadata/uid",value:.metadata.uid},
      {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
      {op:"test",path:"/spec/applicationRef",value:.spec.applicationRef},
      {op:"replace",path:"/spec/intent",value:$intent}]' <<<"$record") || return 1
    result=$(manage patch "$resource" "$CONTROL_NAME" --type=json --patch "$patch" -o json) || return 1
  fi
  check_control <<<"$result" || return 1
  jq -e --arg intent "$intent" '.spec.intent == $intent and (.metadata.generation | type == "number")' \
    <<<"$result" >/dev/null
}

current() {
  local record live
  read_control || return 1
  jq -ce --argjson control "$record" '
    {uid:.metadata.uid, generation:.metadata.generation, replicas:(.spec.replicas // 1),
     control:{uid:$control.metadata.uid,generation:$control.metadata.generation,intent:$control.spec.intent},
     observedGeneration:.status.observedGeneration,
     observedControl:.status.observedControl,conditions:.status.conditions}' <<<"$live"
}

confirmed() {
  jq -e --argjson request "$1" '
    .control == $request and .observedGeneration == .generation and
    .observedControl == (.control | {uid,generation}) and
    (.generation as $g | .control.intent as $i |
      any(.conditions[]?; .type=="Ready" and .observedGeneration==$g and
        .status==(if $i=="running" then "True" else "False" end)) and
      any(.conditions[]?; .type=="Stopped" and .observedGeneration==$g and
        .status==(if $i=="running" then "False" else "True" end)))' >/dev/null
}

wait_for_request() {
  local attempt
  request=$(jq -ce '{uid:.metadata.uid,generation:.metadata.generation,intent:.spec.intent}' <<<"$result")
  for attempt in {1..60}; do
    status=$(current)
    jq -e --argjson expected "$request" '.control == $expected' <<<"$status" >/dev/null
    if confirmed "$request" <<<"$status"; then return 0; fi
    sleep 5
  done
  echo 'Missing current lifecycle observation' >&2
  return 1
}

verify_workload() {
  local intent=$1 count
  count=$(jq -er .replicas <<<"$status")
  diagnose get deployments,replicasets,pods -o json |
    jq -e --arg uid "$APP_UID" --argjson count "$count" --arg intent "$intent" '
      def owned($ids): select(any(.metadata.ownerReferences[]?;
        .controller == true and (.uid as $id | $ids | index($id))));
      [.items[] | select(.kind=="Deployment") | owned([$uid])] as $ds |
      [.items[] | select(.kind=="ReplicaSet") | owned($ds | map(.metadata.uid))] as $rs |
      [.items[] | select(.kind=="Pod") | owned($rs | map(.metadata.uid))] as $pods |
      if $intent == "stopped" then
        ($ds|length) <= 1 and ($pods|length) == 0 and
        all($ds[],$rs[]; .metadata.deletionTimestamp == null and .spec.replicas == 0 and
          .status.observedGeneration == .metadata.generation and
          (.status.replicas // 0) == 0 and (.status.terminatingReplicas // 0) == 0)
      else
        ($ds|length) == 1 and $ds[0].spec.replicas == $count and ($pods|length) == $count and
        all($pods[]; .metadata.deletionTimestamp == null and .status.containerStatuses[0].ready == true and
          .spec.containers[0].image == $ds[0].spec.template.spec.containers[0].image and
          .spec.containers[0].resources == $ds[0].spec.template.spec.containers[0].resources)
      end'
}

patch_configuration() {
  local change=$1 live uid patch
  live=$(observe get "$app" "$APP_NAME" -o json) || return 1
  uid=$(application_uid <<<"$live") || return 1
  test "$uid" = "$APP_UID" || return 1
  patch=$(jq -ce --argjson change "$change" '
    select(.metadata.resourceVersion | strings | length > 0) |
    select($change.path != "/spec/probe" or (.spec.port == 80 and .spec.probe.startup == null)) |
    [{op:"test",path:"/metadata/uid",value:.metadata.uid},
     {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion}, $change]' <<<"$live") ||
    return 1
  observe patch "$app" "$APP_NAME" --type=json --patch "$patch"
}

change_replicas() {
  patch_configuration "$(jq -cn --argjson count "$1" '{op:"add",path:"/spec/replicas",value:$count}')"
}

set_readiness() {
  patch_configuration "$(jq -cn --arg path "$1" '{op:"add",path:"/spec/probe",value:{readiness:{path:$path}}}')"
}

verify_http() {
  local service
  service=$(diagnose get services -o json |
    jq -er --arg uid "$APP_UID" --arg name "$APP_NAME" '
      [.items[] | select(.metadata.deletionTimestamp == null and
        any(.metadata.ownerReferences[]?; .controller == true and
          .kind == "Application" and .name == $name and .uid == $uid))] |
      select(length == 1) | .[0] |
      select(.spec.type == "ClusterIP" and .spec.ports[0].port == 80 and
             .spec.ports[0].targetPort == "app") |
      .spec.clusterIP | strings | select(length > 0 and . != "None")')
  diagnose exec "$CLIENT_POD" -- curl -fsS --max-time 5 "http://$service:80/" | grep -F 'Welcome to nginx!'
}

delete_application() {
  local attempt remaining
  jq -n --arg uid "$APP_UID" '{apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:$uid}}' |
    kubectl --context "$PROVISION_CONTEXT" delete \
      --raw="/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/$APP_NAMESPACE/applications/$APP_NAME" -f - >/dev/null
  provision wait --for=delete "$app/$APP_NAME" --timeout=90s
  for attempt in {1..30}; do
    remaining=$(diagnose get deployments,replicasets,pods,services -o json |
      jq -ce --arg uid "$APP_UID" '
        [.items[] | select(.metadata.labels["paas.mhmirzaei.ir/application-uid"]==$uid or
          any(.metadata.ownerReferences[]?; .uid==$uid))] | length')
    if [[ $remaining == 0 ]]; then return 0; fi
    sleep 3
  done
  return 1
}

delete_orphan() {
  local expected_uid=$1 orphan options remaining
  remaining=$(diagnose get "$app" "$APP_NAME" --ignore-not-found -o name) || return 1
  test -z "$remaining" || return 1
  orphan=$(k get "$resource" "$CONTROL_NAME" -o json) || return 1
  check_control <<<"$orphan" || return 1
  options=$(jq -ce --arg uid "$expected_uid" '
    select(.metadata.uid==$uid and
      ([.metadata.ownerReferences,.metadata.finalizers,.metadata.labels,.metadata.annotations] |
        all(.[]; length == 0))) |
    {apiVersion:"v1",kind:"DeleteOptions",
     preconditions:{uid:.metadata.uid,resourceVersion:.metadata.resourceVersion}}' <<<"$orphan") || return 1
  printf '%s\n' "$options" | kubectl --context "$DIAG_CONTEXT" delete \
    --raw="/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/paas-engine-system/applicationcontrols/$CONTROL_NAME" -f - >/dev/null ||
    return 1
  k wait --for=delete "$resource/$CONTROL_NAME" --timeout=90s
}
