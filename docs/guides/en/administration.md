# Provision, stop and start an Application

Use this procedure on the [installed baseline](installation.md) in an authorized disposable cluster. To run the nginx example, start with the [quickstart](quickstart.md). To change an existing instance, begin with [identity checks](#identify-an-existing-instance).

The Application describes what to run. An ApplicationControl in `paas-engine-system` records whether that exact instance may run. Its binding includes the Application’s namespace, name and Kubernetes UID. A replacement with the same name has a different UID.

## Before you begin

Use a POSIX shell with kubectl, jq and OpenSSL. Verify the endpoint, cluster CA, identity and permissions for each context as in [Prepare the cluster](installation.md#prepare-the-cluster). Confirm admission is active, the Project namespace exists and the operation is authorized.

| Identity | Grant |
| --- | --- |
| Trusted provisioner, `PROVISION_CONTEXT` | Create, get and delete Applications in the Project namespace. Create and get controls in the system namespace. Admission checks `paas-engine:provisioners` on creation. |
| Configuration writer | Get and patch permitted Application configuration in the Project namespace with `paas-engine:configuration-writers`. No creation, deletion, status writes, direct workload mutation or control access. |
| Observer, `OBSERVE_CONTEXT` | Read the Application and its status. A configuration writer can perform this read. |
| Management, `MANAGE_CONTEXT` | Get and patch only the authorized control name. Admission checks `paas-engine:management` and permits only intent changes. |
| Operator | Reconcile owned resources and write status. It never chooses intent. See the [retained control check](quickstart.md#check-for-a-retained-control) after Application deletion. |

Keep these privileges separate. Kubernetes role-based access control (RBAC) limits access to resources. Admission enforces the field boundary. A trusted administrator must prevent writers from replacing Applications to bypass an administrative stop.

## Provision a new instance

The provisioner needs one reviewed manifest named `application.yaml` in the working directory. Set `APP_NAMESPACE` and `APP_NAME` to its namespace and name. Set `INITIAL_INTENT` to the explicitly authorized `running` or `stopped`. Check the manifest before running the block.

The first request checks the manifest without storing it. The provisioner then creates the Application and verifies its live UID. The control name derives from that UID. The second create binds the control to this instance and records the initial intent. An initially stopped Application creates no workload.

```sh
set -eu
: "${PROVISION_CONTEXT:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}"
case "${INITIAL_INTENT:?}" in running|stopped) ;; *) exit 1 ;; esac
app=applications.paas.mhmirzaei.ir
sample=$(kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" create --dry-run=server -f application.yaml -o json)
printf '%s\n' "$sample" |
  jq -se --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
    length == 1 and (.[0] | .kind == "Application" and .metadata.name == $name and
    .metadata.namespace == $ns)' >/dev/null
created=$(kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" create -f application.yaml -o json)
APP_UID=$(printf '%s\n' "$created" | jq -ser --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
  select(length == 1) | .[0] |
  select(.kind == "Application" and .metadata.name == $name and
         .metadata.namespace == $ns and .metadata.deletionTimestamp == null) |
  .metadata.uid | strings | select(length > 0)')
live=$(kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" get "$app" "$APP_NAME" -o json)
printf '%s\n' "$live" | jq -se --arg uid "$APP_UID" --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
  length == 1 and (.[0] | .kind == "Application" and .metadata.name == $name and
    .metadata.namespace == $ns and .metadata.uid == $uid and .metadata.deletionTimestamp == null)
' >/dev/null
hash=$(printf '%s' "$APP_UID" | openssl dgst -sha256 -r)
digest=${hash%% *}
test "${#digest}" -eq 64
CONTROL_NAME="app-$(printf '%s' "$digest" | cut -c1-32).$(printf '%s' "$digest" | cut -c33-64)"
control=$(jq -n --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" \
  --arg control "$CONTROL_NAME" --arg intent "$INITIAL_INTENT" '
  {apiVersion:"paas.mhmirzaei.ir/v1alpha1",kind:"ApplicationControl",
   metadata:{namespace:"paas-engine-system",name:$control},
   spec:{applicationRef:{namespace:$ns,name:$name,uid:$uid},intent:$intent}}')
created_control=$(printf '%s\n' "$control" |
  kubectl --context "$PROVISION_CONTEXT" -n paas-engine-system create -f - -o json)
printf '%s\n' "$created_control" | jq -se --argjson expected "$control" '
  length == 1 and (.[0] | .kind == $expected.kind and .spec == $expected.spec and
    .metadata.name == $expected.metadata.name and .metadata.namespace == $expected.metadata.namespace and
    (.metadata.uid | strings | length > 0))
' >/dev/null

CONTROL_UID=$(printf '%s\n' "$created_control" | jq -er '.metadata.uid')
resource=applicationcontrols.paas.mhmirzaei.ir
bound=$(kubectl --context "$PROVISION_CONTEXT" -n paas-engine-system get "$resource" "$CONTROL_NAME" -o json)
printf '%s\n' "$bound" | jq -se --arg uid "$CONTROL_UID" --argjson expected "$control" '
  length == 1 and (.[0] | .kind == $expected.kind and .spec == $expected.spec and
    .metadata.name == $expected.metadata.name and .metadata.namespace == $expected.metadata.namespace and
    .metadata.uid == $uid and .metadata.deletionTimestamp == null)' >/dev/null
printf 'Application UID %s\nControl %s UID %s\n' "$APP_UID" "$CONTROL_NAME" "$CONTROL_UID"
```

Record `APP_UID`, `CONTROL_NAME`, `CONTROL_UID`, the control generation and intent from `bound` in the trusted record. Verify the binding against both live objects. The administrator can now grant management access to this one control name.

**If a create is interrupted**, inspect both objects before retrying. Verify their UIDs and intent against independent records. A missing control blocks activation and growth. The Operator does not infer running intent or automatically shut down existing capacity. Only the trusted provisioner can distinguish interrupted provisioning from lost intent. Recover a verified previous decision or obtain a new authorized one. Never recreate a control just because a read failed or a workload appears healthy. See [registration and recovery](../../papers/yellow-paper.md#registration-loss-and-cleanup).

## Identify an existing instance

Set `APP_NAMESPACE`, `APP_NAME`, `APP_UID`, `CONTROL_NAME` and `CONTROL_UID` from the trusted record. Use the observer and management contexts for the same verified cluster. Stop on a failed, empty or ambiguous read, a replacement or a deleting object.

```sh
set -eu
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

Check the recorded intent and revision against the requested operation. For each command, repeat the identity checks in the same shell immediately before submitting the request.

## Submit a conditional request

Set `intent=stopped` for Stop or `intent=running` for Start. Run the block below after the identity checks. A repeated request for the same intent leaves the current revision in place.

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

The patch checks the control UID, resource version and binding before changing intent. A concurrent change rejects the patch. The two objects have separate revisions. If the response is uncertain or the patch conflicts, read both again and confirm the latest authorized decision. Never blindly retry a stale request.

## Verify the result

The response confirms that Kubernetes recorded the intent. To check execution, read the control and Application again. Repeat the block at intervals for up to five minutes, then [investigate](troubleshooting.md) if the result is still pending. Reread both objects if another writer may have changed them during the check.

```sh
latest=$(kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system \
  get applicationcontrols.paas.mhmirzaei.ir "$CONTROL_NAME" -o json)
printf '%s\n' "$latest" | jq -se --arg name "$CONTROL_NAME" --arg controlUID "$CONTROL_UID" \
  --arg ns "$APP_NAMESPACE" --arg app "$APP_NAME" --arg uid "$APP_UID" '
  length == 1 and (.[0] | .kind == "ApplicationControl" and .metadata.name == $name and
    .metadata.namespace == "paas-engine-system" and .metadata.uid == $controlUID and
    .metadata.deletionTimestamp == null and
    .spec.applicationRef == {namespace:$ns,name:$app,uid:$uid} and
    (.spec.intent == "running" or .spec.intent == "stopped"))' >/dev/null
live=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get applications.paas.mhmirzaei.ir "$APP_NAME" -o json)
printf '%s\n' "$live" | jq -se --argjson current "$latest" --arg uid "$APP_UID" --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
  select(length == 1) | .[0] |
  select(.kind == "Application" and .metadata.name == $name and .metadata.namespace == $ns
         and .metadata.uid == $uid and .metadata.deletionTimestamp == null) |
  {uid:.metadata.uid, generation:.metadata.generation,
   control:{uid:$current.metadata.uid, generation:$current.metadata.generation, intent:$current.spec.intent},
   observedGeneration:.status.observedGeneration,
   observedControl:.status.observedControl, conditions:.status.conditions}'
```

First check that the live control still matches the UID, generation and intent returned by the request. If a newer command superseded it, follow the latest authorized intent. Require `observedGeneration` and both conditions’ `observedGeneration` to equal the Application generation. Require `observedControl` to match the live control UID and generation. These are independent counters.

- **Stop** requires `Stopped=True` and `Ready=False`. The Operator scales an existing owned Deployment to zero without changing the requested replicas. Check that Kubernetes observed the zero generation, all owned ReplicaSets have zero replicas and no owned Pods remain, including terminating ones. Follow controller UIDs through the ownership chain. A missing parent or a label query alone cannot establish a drain. A required Service retains its identity and allocation. Check [termination evidence](../../papers/yellow-paper.md#stopping-and-termination-evidence) before confirming the stop.
- **Start** requires `Ready=True`, `Stopped=False` and convergence to the latest authorized image, resources and positive replica count. After an applied stop, the Operator waits for drain, verifies the current template and matching ReplicaSet at zero, then restores capacity. Check the actual target Pods and, for a web workload, [test HTTP](quickstart.md#check-the-http-response).

A stopped workload can still have a Service. Editing the Application while stopped does not start it. A failed pull or probe cannot prevent a stop. A disconnected node or forced deletion may leave a process running after its Pod disappears. If termination is uncertain, report it as unconfirmed. Kubernetes observations cannot guarantee physical fencing.

Keep controls and the installation namespace during ordinary removal. Follow the [admission and removal ordering](../../papers/yellow-paper.md#operational-scope-and-installation).
