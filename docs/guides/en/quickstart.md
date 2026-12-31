# Deploy your first application

[Guide index](README.md) · [Documentation home](../../README.md)

Run **two replicas** of a web application, confirm that the current version is ready and request a page through its internal Service. We’ll use nginx because it serves a familiar page. It’s an example container image.

1. [Prepare the cluster and roles](#prepare-your-cluster-and-roles)
2. [Define the Application](#define-the-application)
3. [Provision the sample](#provision-the-sample)
4. [Check current readiness](#check-current-readiness)
5. [Check the HTTP response](#check-the-http-response)
6. [Clean up this Application](#clean-up-this-application)

## Prepare your cluster and roles

Ask a trusted cluster administrator for a [verified installation](installation.md) on a disposable single-node kind cluster, an empty `project-demo` namespace and a trusted test client Pod there. The client needs curl and network access to the Service. Use IPv4 for this exercise.

Use Bash 5, kubectl 1.37, jq and OpenSSL 3. Verify the same API endpoint and CA for each role, then check each identity and grant. Set these variables to the authorized contexts. Each person uses their own credentials.

- **`PROVISION_CONTEXT`** · A trusted provisioner creates, reads and deletes this Application and creates and reads its control.
- **`OBSERVE_CONTEXT`** · Read the Application. The optional exercise requires a configuration writer with patch access.
- **`MANAGE_CONTEXT`** · Read this one control. The administrator grants access after provisioning.
- **`DIAG_CONTEXT`** · Read workloads and Services and run curl in the approved test client. Set `CLIENT_POD` to its verified name.

Keep the same Bash session for each role. Use a trusted administrator to coordinate the examples. If you split the work, exchange verified names, UIDs, generations and intent through trusted inventory. Each person uses their own credentials. Stop on an unexpected result and check the [failure guide](troubleshooting.md) before continuing.

## Define the Application

An **Application** describes what to run. Here, each replica requests one tenth of a CPU and 64 MiB of memory. Port 80 asks for an internal ClusterIP Service. The [sample manifest](../../../modules/operator/config/samples/application-internal.yaml) uses `nginx:latest` for this exercise. Use a trusted digest for reproducible deployments.

Create a fresh working directory and write `application.yaml`. The authorized initial intent is `running`. It belongs to a separate control.

```sh
set -euo pipefail
umask 077
APP_NAMESPACE=project-demo
APP_NAME=internal-web
INITIAL_INTENT=running
work=$(mktemp -d)
cd "$work"
cat >application.yaml <<'YAML'
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: internal-web
  namespace: project-demo
spec:
  image: nginx:latest
  replicas: 2
  port: 80
  resources:
    requests:
      cpu: 100m
      memory: 64Mi
    limits:
      cpu: 250m
      memory: 128Mi
YAML
```

Check the file before submitting it. No resources have been created yet.

## Provision the sample

The **provisioner** checks the manifest with a server dry run, creates the Application and reads its Kubernetes UID. An **ApplicationControl** in `paas-engine-system` ties the authorized decision to that exact instance. Until the matching running control exists, the Operator cannot start the workload.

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

Expect two distinct UIDs and a control name. Store these values and the initial intent and generation from `bound` in trusted inventory. The administrator can now grant the management identity read access to this control alone. If people split the steps, each uses their own context. Have the observer and manager [read their records separately](troubleshooting.md#check-the-current-request) and compare the same revisions and conditions below. The combined commands assume a trusted administrator coordinating the distinct contexts. For separate reads, use the recorded intent and generation in place of `bound` and compare the Application status to the manager's live control. Do not exchange kubeconfigs.

> [!IMPORTANT]
> If a create fails or its response is lost, check both objects against the trusted record. Never recreate a control from a failed read. Follow [recovery](administration.md#recover-a-missing-or-stale-control) before proceeding.

## Check current readiness

A Ready column can describe an earlier request. Read the live control and Application. Compare the two independent generations and the control UID. The check below waits up to five minutes for the Operator to report both conditions for this request. For separate reads, require `status.observedGeneration` and both condition generations to match the Application generation. Match `status.observedControl` to the live control UID and generation. Check that the authorized command still says `running`.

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
  intent:.spec.intent}' <<<"$bound")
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
jq -e '.generation==1 and .replicas==2' <<<"$status" >/dev/null
printf '%s\n' 'Ready=True, Stopped=False' 'replicas=2'
```

Expected result

```text
Ready=True, Stopped=False
replicas=2
```

If the check stops, compare the latest intent and generations before retrying. A newer command, pending Pod or failed image pull needs [investigation](troubleshooting.md#check-the-current-request).

## Check the HTTP response

With the diagnostic identity, find the Service owned by this Application UID. Request the page from the test client inside the cluster. The sample has no HTTP readiness probe, so check the response directly.

```sh
: "${DIAG_CONTEXT:?}" "${CLIENT_POD:?}"
service=$(kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get services -o json |
  jq -er --arg uid "$APP_UID" --arg name "$APP_NAME" '
    [.items[] | select(.metadata.deletionTimestamp == null and
      any(.metadata.ownerReferences[]?; .controller == true and
          .kind == "Application" and .name == $name and .uid == $uid))] |
    select(length == 1) | .[0] |
    select(.spec.type == "ClusterIP" and .spec.ports[0].port == 80 and
           .spec.ports[0].targetPort == "app") |
    .spec.clusterIP | strings | select(length > 0 and . != "None")')
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" exec "$CLIENT_POD" -- \
  curl -fsS --max-time 5 "http://$service:80/"
```

Look for **Welcome to nginx!** in the response. If it fails, [check the Service and ready endpoints](troubleshooting.md#a-ready-workload-has-no-http-response). A direct Pod connection would bypass the Service.

**Optional before cleanup** · [Scale and test rejection](#try-a-change) or [try a failing readiness probe](application.md#try-a-failed-readiness-check) with a configuration writer. A manager with named patch access can [stop and start it](administration.md#stop-and-verify-drain). Return here for cleanup.

## Clean up this Application

Ask the provisioner to remove only this instance. Coordinate with other writers, confirm the UID and check for remaining dependents. The delete request protects a replacement with the same name.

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

Expect `Owned resources gone` after garbage collection. Allow time for cleanup. Inspect any remaining object by UID. Leave the test client, namespace and Operator alone.

### Check for a retained control

The control lives in a different namespace and can remain after deletion. Have the administrator check the exact control name in `paas-engine-system`. If it is absent, cleanup is complete. Otherwise, record the retained control. Only a separately authorized administrator can remove a proven orphan in this disposable exercise.

Set `CLEANUP_CONTEXT` to that administrator's verified context on the same cluster. Confirm exclusive access and the original binding. Stop on a failed read, replacement or unexpected metadata.

```sh
set -eu
: "${CLEANUP_CONTEXT:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${APP_UID:?}" "${CONTROL_NAME:?}" "${CONTROL_UID:?}"
remaining=$(kubectl --context "$CLEANUP_CONTEXT" -n "$APP_NAMESPACE" get \
  applications.paas.mhmirzaei.ir "$APP_NAME" --ignore-not-found -o name)
test -z "$remaining"
orphan=$(kubectl --context "$CLEANUP_CONTEXT" -n paas-engine-system get \
  applicationcontrols.paas.mhmirzaei.ir "$CONTROL_NAME" -o json)
options=$(printf '%s\n' "$orphan" | jq -ce --arg name "$CONTROL_NAME" --arg cid "$CONTROL_UID" \
  --arg ns "$APP_NAMESPACE" --arg app "$APP_NAME" --arg uid "$APP_UID" '
  select(.kind == "ApplicationControl" and .metadata.name == $name and
         .metadata.namespace == "paas-engine-system" and .metadata.uid == $cid and
         .metadata.deletionTimestamp == null and (.metadata.resourceVersion | strings | length > 0) and
         .spec.applicationRef == {namespace:$ns,name:$app,uid:$uid} and
         (.spec.intent == "running" or .spec.intent == "stopped") and
         ([.metadata.ownerReferences,.metadata.finalizers,.metadata.labels,.metadata.annotations] |
          all(.[]; length == 0))) |
  {apiVersion:"v1",kind:"DeleteOptions",
   preconditions:{uid:.metadata.uid,resourceVersion:.metadata.resourceVersion}}')
printf '%s\n' "$options" | kubectl --context "$CLEANUP_CONTEXT" delete \
  --raw="/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/paas-engine-system/applicationcontrols/$CONTROL_NAME" -f - >/dev/null
kubectl --context "$CLEANUP_CONTEXT" -n paas-engine-system wait --for=delete \
  "applicationcontrols.paas.mhmirzaei.ir/$CONTROL_NAME" --timeout=90s
```

The API server rejects a changed UID or resource version. On a conflict, stop and inspect again. Never delete by prefix or label. [Automatic cleanup is pending](https://github.com/mirzawho/paas-engine/issues/54).

[Configure your own workload](application.md) or return to the [guide index](README.md).

## Try a change

This optional exercise belongs **before cleanup**, while the same instance is running. Use the configuration writer's context for `OBSERVE_CONTEXT`. Choose a cluster with capacity for a third replica.

```sh
change_replicas() {
  local live patch
  live=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
    get "$app" "$APP_NAME" -o json) || return 1
  patch=$(jq -ce --arg uid "$APP_UID" --argjson count "$1" '
    select(.metadata.uid==$uid and .metadata.deletionTimestamp==null) |
    [{op:"test",path:"/metadata/uid",value:$uid},
     {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
     {op:"add",path:"/spec/replicas",value:$count}]' <<<"$live") || return 1
  kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" patch "$app" "$APP_NAME" \
    --type=json --patch "$patch"
}
change_replicas 3
```

Wait for the new generation to converge. Then verify three replicas and try zero. Admission must reject zero with a replica validation error. A permission failure tells you nothing about the replica rule.

```sh
status=$(current)
confirmed "$request" <<<"$status"
test "$(jq -r .replicas <<<"$status")" = 3
if change_replicas 0; then
  echo 'Unexpected acceptance. Stop and investigate admission.' >&2
  exit 1
fi
after=$(current)
jq -e --argjson before "$status" '
  .uid==$before.uid and .generation==$before.generation and .replicas==3
' <<<"$after"
confirmed "$request" <<<"$after"
```

Expect the rejection followed by `true`. Check the stored UID, generation and count before continuing. To suspend the workload, use [protected Stop](administration.md#stop-and-verify-drain). Return to [cleanup](#clean-up-this-application) when done.

Next, [choose the fields for your own workload](application.md).
