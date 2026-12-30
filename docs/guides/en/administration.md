# Administrative provisioning, Stop and Start

Use this procedure on an authorized disposable baseline installation. The manager verifies the drain before confirming Stop and prepares the current target at zero before Start. Follow the [baseline installation](installation.md) first. The [Application guide](README.md) covers configuration. The [lifecycle contract](../../papers/yellow-paper.md#application-lifecycle) defines the required execution behavior.

## Provision a new instance

Use a trusted platform administrator now and Core later. Verify the approved context, Project namespace, permissions, admission protection and authorized configuration. The namespace must already exist. These POSIX shell examples use kubectl, jq and openssl. Supply `PROVISION_CONTEXT`, `APP_NAMESPACE`, `APP_NAME` and an explicitly authorized `INITIAL_INTENT` of `running` or `stopped`. Verify the manifest name and namespace before creation.

```sh
set -eu
: "${PROVISION_CONTEXT:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}"
case "${INITIAL_INTENT:?}" in running|stopped) ;; *) exit 1 ;; esac
app=applications.paas.mhmirzaei.ir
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
```

Record the returned identities and verify the binding against the live Application. Use a single Application manifest. Verify the created object before using its UID. Recheck both objects after provisioning. If either create has an uncertain outcome, inspect the objects before retrying. Never use this procedure to recreate a missing control automatically. Verify prior intent independently or obtain a new authorized decision. A provisioner must not allow an ordinary writer to bypass a stop by replacing the Application.

## Identify an existing instance

Use separate authorized observer and management contexts for the same cluster. Supply `APP_NAMESPACE`, `APP_NAME`, `APP_UID` and `CONTROL_NAME` from the trusted record. The management identity needs only named control access.

```sh
set -eu
: "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${APP_UID:?}" "${CONTROL_NAME:?}"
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
  --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" --arg control "$CONTROL_NAME" '
  length == 1 and (.[0] | .kind == "ApplicationControl" and .metadata.name == $control
    and .metadata.namespace == "paas-engine-system" and .metadata.deletionTimestamp == null
    and (.metadata.uid | strings | length > 0) and (.metadata.resourceVersion | strings | length > 0)
    and .spec.applicationRef == {namespace:$ns, name:$name, uid:$uid}
    and (.spec.intent == "running" or .spec.intent == "stopped"))
' >/dev/null
```

Run the identification and request blocks in the same shell. Each read must succeed and return exactly one matching object. Stop if either identity is missing, replaced or deleting. Never submit a patch after a failed, empty or ambiguous read. For a stop, set `intent=stopped`. For a start, set `intent=running`. Read both records again before each distinct operation. If the intent already matches, keep the current revision and check convergence.

## Submit a conditional request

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

The patch tests reject replacement or concurrent modification of the control. The Application and control writes are separate. A later change requires a fresh assessment. On conflict or an uncertain response, reread the control and check the authorized request before retrying. Never overwrite a newer decision blindly. Kubernetes authorizes the patch. The Operator observes it and reconciles the workload.

## Verify the result

An authorized observer can read the Application without granting the management identity access to its configuration or Secrets.

```sh
live=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get applications.paas.mhmirzaei.ir "$APP_NAME" -o json)
printf '%s\n' "$live" | jq -se --arg uid "$APP_UID" --arg name "$APP_NAME" --arg ns "$APP_NAMESPACE" '
  select(length == 1) | .[0] |
  select(.kind == "Application" and .metadata.name == $name and .metadata.namespace == $ns
         and .metadata.uid == $uid and .metadata.deletionTimestamp == null) |
  {uid:.metadata.uid, generation:.metadata.generation,
   observedGeneration:.status.observedGeneration,
   observedControl:.status.observedControl, conditions:.status.conditions}'
```

Reread the control using the management context. Compare the instance UID, current configuration generation and observed control UID and generation against the latest records. For Stop, require current `Stopped=True` and `Ready=False` conditions with the matching generations. For Start, require current `Ready=True`, `Stopped=False` and workload convergence. The [termination checks](../../papers/yellow-paper.md#stopping-and-termination-evidence) distinguish a requested stop from a completed drain. If a newer request superseded the operation, follow the latest authorized intent.

Keep controls and the installation namespace during normal removal. Follow the [admission and removal ordering](../../papers/yellow-paper.md#operational-scope-and-installation). For a missing record, use the [recovery policy](../../papers/yellow-paper.md#registration-loss-and-cleanup). Never infer permission to run from a missing record or from status alone.
