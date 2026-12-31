# Manage an Application

[Guide index](README.md) · [Documentation home](../../README.md)

A trusted **provisioner** creates the Application and its ApplicationControl. An authorized **manager** can then stop or start that instance. The configuration writer can still edit the image or replica count while it is stopped.

[Provision](#provision-a-new-instance) · [Stop](#stop-and-verify-drain) · [Start](#start-with-the-latest-settings) · [Recover](#recover-a-missing-or-stale-control) · [Delete](#delete-safely)

## Before you begin

Use Bash 5, kubectl 1.37, jq and OpenSSL 3 on a [verified disposable installation](installation.md). Confirm the endpoint, cluster CA and identity for each context. Keep the Project namespace and the management namespace distinct. Agree on one operation at a time.

- **`PROVISION_CONTEXT`** · Create, read and delete Applications in the Project namespace. Create and read controls in `paas-engine-system`. Admission checks `paas-engine:provisioners` on creation.
- **`OBSERVE_CONTEXT`** · Read the Application. A configuration writer in `paas-engine:configuration-writers` can also patch supported configuration. Keep it separate from provisioning and lifecycle management.
- **`MANAGE_CONTEXT`** · Read and patch the named control only. Admission limits `paas-engine:management` to intent changes.
- **`DIAG_CONTEXT`** · Read Deployments, ReplicaSets, Pods and Services in this Project. Use a separately authorized identity. The HTTP exercise additionally needs permission to open a `pods/exec` session in the trusted test client.

Kubernetes role-based access control (RBAC) grants resource operations. Admission restricts what can change. Keep creation, deletion and direct workload writes out of ordinary configuration access. Never share credentials.

## Provision a new instance

1. Review one `application.yaml` in the current directory. Set `APP_NAMESPACE` and `APP_NAME` to the manifest's namespace and name. Set `INITIAL_INTENT` to the authorized `running` or `stopped`.
2. As provisioner, dry-run the manifest, create the Application and check the returned Kubernetes UID against the live object. The control name derives from that UID. Its binding includes the namespace, name and UID.
3. Record both returned UIDs, the control name, generation and intent in trusted inventory. The administrator can now grant access to this control alone.

```sh
set -euo pipefail
: "${PROVISION_CONTEXT:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}"
case "${INITIAL_INTENT:?}" in running|stopped) ;; *) exit 1 ;; esac
app=applications.paas.mhmirzaei.ir
resource=applicationcontrols.paas.mhmirzaei.ir
provision() { kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" "$@"; }
system() { kubectl --context "$PROVISION_CONTEXT" -n paas-engine-system "$@"; }
check_app() {
  jq -ser --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" '
    select(length == 1) | .[0] |
    select(.kind=="Application" and .metadata.namespace==$ns and
           .metadata.name==$name and .metadata.deletionTimestamp==null) |
    .metadata.uid | strings | select(length>0)'
}
register_control() {
  : "${APP_UID:?}"
  case "${INITIAL_INTENT:?}" in running|stopped) ;; *) exit 1 ;; esac
  live_uid=$(provision get "$app" "$APP_NAME" -o json | check_app)
  test "$live_uid" = "$APP_UID"
  hash=$(printf '%s' "$APP_UID" | openssl dgst -sha256 -r)
  digest=${hash%% *}
  test "${#digest}" -eq 64
  CONTROL_NAME="app-${digest:0:32}.${digest:32}"
  existing=$(system get "$resource" "$CONTROL_NAME" --ignore-not-found -o name)
  test -z "$existing"
  control=$(jq -n --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" \
    --arg control "$CONTROL_NAME" --arg intent "$INITIAL_INTENT" '
    {apiVersion:"paas.mhmirzaei.ir/v1alpha1",kind:"ApplicationControl",
     metadata:{namespace:"paas-engine-system",name:$control},
     spec:{applicationRef:{namespace:$ns,name:$name,uid:$uid},intent:$intent}}')
  check_control() {
    jq -ser --argjson expected "$control" '
      select(length==1) | .[0] | select(.kind==$expected.kind and .spec==$expected.spec and
        .metadata.name==$expected.metadata.name and .metadata.namespace==$expected.metadata.namespace and
        .metadata.deletionTimestamp==null) | .metadata.uid | strings | select(length>0)'
  }
  CONTROL_UID=$(printf '%s\n' "$control" | system create -f - -o json | check_control)
  bound=$(system get "$resource" "$CONTROL_NAME" -o json)
  test "$(check_control <<<"$bound")" = "$CONTROL_UID"
  printf 'Application UID %s\nControl %s UID %s\n' "$APP_UID" "$CONTROL_NAME" "$CONTROL_UID"
  jq -ce '{generation:.metadata.generation,intent:.spec.intent}' <<<"$bound"
}
provision create --dry-run=server -f application.yaml -o json |
  jq -se --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" '
    length==1 and (.[0] | .kind=="Application" and .metadata.name==$name and
      .metadata.namespace==$ns)' >/dev/null
APP_UID=$(provision create -f application.yaml -o json | check_app)
register_control
```

Expect an Application UID and a different control UID. An initial `stopped` decision creates no workload. If a create fails or the response is lost, [inspect both records](#recover-a-missing-or-stale-control) before retrying.

## Stop and verify drain

![The manager requests Stop, the Operator waits for Pod termination, then a later Start verifies the latest template at zero before restoring capacity](../../diagrams/lifecycle.svg)

1. Record the owned Deployment and ReplicaSet UIDs using [workload inspection](troubleshooting.md#inspect-the-workload). Set `intent=stopped`. Check the [instance](#identify-an-existing-instance), then [submit the request](#submit-a-conditional-request).
2. [Verify the result](#verify-the-result). Wait for `Stopped=True` and `Ready=False` on the current Application and control. A failed pull or probe does not block the Stop request.
3. Use the diagnostic context to confirm drain. Compare the Deployment and ReplicaSet UIDs to the known workload inventory. Check zero observed replicas and no owned Pods, including terminating ones.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get deployments,replicasets,pods -o json |
  jq -e --arg uid "$APP_UID" '
    def owned($ids): select(any(.metadata.ownerReferences[]?; .controller==true and (.uid as $id | $ids | index($id))));
    [.items[] | select(.kind=="Deployment") | owned([$uid])] as $ds |
    ($ds | map(.metadata.uid)) as $parents |
    [.items[] | select(.kind=="ReplicaSet") | owned($parents)] as $rs |
    ($rs | map(.metadata.uid)) as $sets |
    ($ds|length)<=1 and
    all($ds[],$rs[]; .metadata.deletionTimestamp==null and .spec.replicas==0 and
      .status.observedGeneration==.metadata.generation and
      (.status.replicas // 0)==0 and (.status.terminatingReplicas // 0)==0) and
    ([.items[] | select(.kind=="Pod") | owned($sets)] | length)==0'
```

Expect `true`. Compare all recorded parent UIDs before accepting that result. An empty chain also returns true for a never-started instance. A missing parent or a label query alone cannot prove drain. Investigate [uncertain termination](../../papers/yellow-paper.md#stopping-and-termination-evidence) if a parent disappeared, a node disconnected or a Pod was forcibly deleted. Kubernetes observations cannot prove physical process exit on an unreachable node.

The requested count stays positive. A required Service keeps its allocation. Temporary Pod data can disappear. The configuration writer can now change the image, resources or replicas without starting the workload.

## Start with the latest settings

1. Confirm the authorized configuration and set `intent=running`. Repeat [identity checks](#identify-an-existing-instance) and [submit the request](#submit-a-conditional-request).
2. [Verify the result](#verify-the-result) for the new command. Expect `Ready=True` and `Stopped=False`. If Start arrived during drain, wait for termination first.
3. Use the diagnostic context to check the requested Pod count and the image and resources in the current template. Compare the Deployment with the latest authorized Application before accepting the result.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get deployments,replicasets,pods -o json |
  jq -e --arg uid "$APP_UID" --argjson count "$(jq -r .replicas <<<"$status")" '
    def owned($ids): select(any(.metadata.ownerReferences[]?; .controller==true and (.uid as $id | $ids | index($id))));
    [.items[] | select(.kind=="Deployment") | owned([$uid])] as $ds |
    [.items[] | select(.kind=="ReplicaSet") | owned($ds | map(.metadata.uid))] as $rs |
    [.items[] | select(.kind=="Pod") | owned($rs | map(.metadata.uid))] as $pods |
    ($ds|length)==1 and ($ds[0].spec.replicas==$count) and ($pods|length)==$count and
    all($pods[]; .metadata.deletionTimestamp==null and .status.containerStatuses[0].ready==true and
      .spec.containers[0].image==$ds[0].spec.template.spec.containers[0].image and
      .spec.containers[0].resources==$ds[0].spec.template.spec.containers[0].resources)'
```

Expect `true`. For a web workload, test the actual port and path from a trusted client. For the sample, [test internal HTTP](quickstart.md#check-the-http-response). If a dependency fails, [diagnose the current request](troubleshooting.md#check-the-current-request).

On first Start, the Operator verifies absence and creates the workload. After an applied stop it checks the latest template and matching ReplicaSet at zero before restoring the positive count. If this was the tutorial sample, [return to cleanup](quickstart.md#clean-up-this-application).

## Identify an existing instance

Set `APP_NAMESPACE`, `APP_NAME`, `APP_UID`, `CONTROL_NAME` and `CONTROL_UID` from trusted inventory. Read both objects immediately before each command. A replacement can reuse the name but has a different UID.

```sh
set -euo pipefail
: "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${APP_UID:?}" "${CONTROL_NAME:?}" "${CONTROL_UID:?}"
: "${OBSERVE_CONTEXT:?}" "${MANAGE_CONTEXT:?}"
live=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get applications.paas.mhmirzaei.ir "$APP_NAME" -o json)
printf '%s\n' "$live" | jq -se --arg uid "$APP_UID" --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
  length == 1 and (.[0] | .kind == "Application" and .metadata.name == $name and
    .metadata.namespace == $ns and .metadata.uid == $uid and .metadata.deletionTimestamp == null)
' >/dev/null
resource=applicationcontrols.paas.mhmirzaei.ir
record=$(kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system get "$resource" "$CONTROL_NAME" -o json)
printf '%s\n' "$record" | jq -se \
  --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" --arg control "$CONTROL_NAME" --arg controlUID "$CONTROL_UID" '
  length == 1 and (.[0] | .kind == "ApplicationControl" and .metadata.name == $control
    and .metadata.namespace == "paas-engine-system" and .metadata.deletionTimestamp == null
    and .metadata.uid == $controlUID and (.metadata.resourceVersion | strings | length > 0)
    and .spec.applicationRef == {namespace:$ns, name:$name, uid:$uid}
    and (.spec.intent == "running" or .spec.intent == "stopped"))
' >/dev/null
```

Continue only if both checks succeed. Verify the current intent and generation against the authorized operation. Stop on a failed, empty or ambiguous read, deletion or replacement.

## Submit a conditional request

Run this block in the same shell, with `intent` set to `stopped` or `running`. The patch checks the control UID, resource version and binding before replacing intent. An equivalent request leaves the revision alone.

```sh
case "$intent" in running|stopped) ;; *) exit 1 ;; esac
if printf '%s\n' "$record" | jq -e --arg intent "$intent" '.spec.intent == $intent' >/dev/null; then
  result=$record
else
  patch=$(printf '%s\n' "$record" | jq -c --arg intent "$intent" '[
  {op:"test", path:"/metadata/uid", value:.metadata.uid},
  {op:"test", path:"/metadata/resourceVersion", value:.metadata.resourceVersion},
  {op:"test", path:"/spec/applicationRef", value:.spec.applicationRef},
  {op:"replace", path:"/spec/intent", value:$intent}
]')
  result=$(kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system patch "$resource" "$CONTROL_NAME" \
    --type=json --patch "$patch" -o json)
fi
printf '%s\n' "$result" | jq -se --arg intent "$intent" --argjson previous "$record" '
  select(length == 1) | .[0] |
  select(.metadata.uid == $previous.metadata.uid and .spec.applicationRef == $previous.spec.applicationRef
         and .spec.intent == $intent and (.metadata.generation | type == "number")) |
  {uid:.metadata.uid, generation:.metadata.generation, intent:.spec.intent}'
```

Record the returned UID, generation and intent. This confirms the request. On a conflict or uncertain response, reread both objects and confirm the latest authorized decision before attempting any new command.

## Verify the result

Run this block to read the current state. The next block checks the request for up to five minutes. If another writer intervenes, confirm the new intent and repeat the identity checks.

```sh
current() {
  : "${OBSERVE_CONTEXT:?}" "${MANAGE_CONTEXT:?}"
  local control app
  control=$(kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system \
    get applicationcontrols.paas.mhmirzaei.ir "$CONTROL_NAME" -o json) || return 1
  app=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
    get applications.paas.mhmirzaei.ir "$APP_NAME" -o json) || return 1
  jq -ce --argjson c "$control" --arg ns "$APP_NAMESPACE" \
    --arg name "$APP_NAME" \
    --arg uid "$APP_UID" --arg id "$CONTROL_UID" --arg control "$CONTROL_NAME" '
    select(.kind=="Application" and .metadata.name==$name and .metadata.namespace==$ns and
      .metadata.uid==$uid and .metadata.deletionTimestamp==null and
      $c.kind=="ApplicationControl" and $c.metadata.name==$control and
      $c.metadata.namespace=="paas-engine-system" and $c.metadata.uid==$id and
      $c.metadata.deletionTimestamp==null and
      $c.spec.applicationRef=={namespace:$ns,name:$name,uid:$uid} and
      ($c.spec.intent=="running" or $c.spec.intent=="stopped")) |
    {uid:.metadata.uid, generation:.metadata.generation, replicas:(.spec.replicas // 1),
     control:{uid:$c.metadata.uid,generation:$c.metadata.generation,intent:$c.spec.intent},
     observedGeneration:.status.observedGeneration,
     observedControl:.status.observedControl,conditions:.status.conditions}
  ' <<<"$app"
}
current
```

Compare both independent revisions. The Application generation must match `observedGeneration` and both conditions. The control UID and generation must match `observedControl`. Check the request against the current status below in the same shell. For initial provisioning or recovery, use `result=$bound` instead of a patch response. In a fresh shell, [identify the existing instance](#identify-an-existing-instance). Match the control UID, generation and intent to trusted inventory, then set `result=$record` for this read-only check.

```sh
confirmed() {
  jq -e --argjson request "$1" '
    .control==$request and .observedGeneration==.generation and
    .observedControl==(.control | {uid,generation}) and
    (.generation as $g | .control.intent as $i |
      any(.conditions[]?; .type=="Ready" and .observedGeneration==$g and
        .status==(if $i=="running" then "True" else "False" end)) and
      any(.conditions[]?; .type=="Stopped" and .observedGeneration==$g and
        .status==(if $i=="running" then "False" else "True" end)))
  ' >/dev/null
}
request=$(jq -ce '{uid:.metadata.uid,generation:.metadata.generation,
  intent:.spec.intent}' <<<"$result")
for attempt in {1..60}; do
  status=$(current)
  jq -e --argjson expected "$request" '.control==$expected' \
    <<<"$status" >/dev/null
  if confirmed "$request" <<<"$status"; then break; fi
  sleep 5
done
if ! confirmed "$request" <<<"$status"; then
  echo 'Pending. Inspect the current request before proceeding.' >&2
  exit 1
fi
jq -r '"Confirmed \(.control.intent) at Application generation \(.generation), control generation \(.control.generation)"' <<<"$status"
```

Expect `Confirmed stopped` or `Confirmed running` with both generations. A nonzero check can mean the request is pending or superseded. Check the current output before retrying the read. [Investigate a stalled transition](troubleshooting.md#find-the-symptom) before issuing a new command.

## Recover a missing or stale control

1. Stop changes. Have the trusted provisioner check the Application UID and the expected control name against independent records. Distinguish a failed read from a confirmed absence.
2. If an older command was superseded, follow the latest authorized decision. If a binding or UID changed, stop and investigate. Do not patch a replacement.
3. If the control is genuinely missing, determine whether provisioning was interrupted or intent was lost. Only the trusted provisioner can recover a verified decision or obtain a fresh authorization.
4. For a surviving Application, load the setup and function definitions in [Provision a new instance](#provision-a-new-instance). Set `APP_UID` from trusted inventory and `INITIAL_INTENT` to the authorized decision. Stop before the dry run. Run `register_control` alone. It checks the live UID and absence of the derived control before creating it. Skip the Application create.
5. Record the new control UID, generation and intent. Recheck management access to that exact name and [verify the current result](#verify-the-result).

Missing control prevents activation and growth. Existing capacity may continue. Never infer running intent from a healthy workload. See [registration and recovery](../../papers/yellow-paper.md#registration-loss-and-cleanup).

## Delete safely

Coordinate with other writers. [Check both identities](#identify-an-existing-instance), then have the provisioner remove only this Application with its UID precondition. The diagnostic identity checks dependent cleanup.

```sh
: "${APP_UID:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${PROVISION_CONTEXT:?}"
: "${DIAG_CONTEXT:?}"
jq -n --arg uid "$APP_UID" '{apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:$uid}}' |
  kubectl --context "$PROVISION_CONTEXT" delete \
    --raw="/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/$APP_NAMESPACE/applications/$APP_NAME" -f - >/dev/null
kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" wait \
  --for=delete "applications.paas.mhmirzaei.ir/$APP_NAME" --timeout=90s
for attempt in {1..30}; do
  remaining=$(kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" \
    get deployments,replicasets,pods,services -o json |
    jq -ce --arg uid "$APP_UID" '
      [.items[] | select(.metadata.labels["paas.mhmirzaei.ir/application-uid"]==$uid or
        any(.metadata.ownerReferences[]?; .uid==$uid))] | length')
  if [[ $remaining == 0 ]]; then break; fi
  sleep 3
done
test "$remaining" = 0
echo 'Owned resources gone'
```

Expect `Owned resources gone` after garbage collection. If the check fails, inspect remaining objects by UID. Keep the installation and other workloads. A control can remain in the system namespace. Follow the [guarded orphan check](quickstart.md#check-for-a-retained-control) with a separately authorized administrator.

For the next operation, [choose the workload settings](application.md) or [inspect a failure](troubleshooting.md).
