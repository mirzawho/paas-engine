# Administrative Stop and Start

This is a proposed procedure for an installed Operator. The repository currently has no runnable Operator or control API. The [Application guide](../guides/en/README.md) covers configuration. The [lifecycle contract](../papers/yellow-paper.md#application-lifecycle) defines the required execution behavior.

## Identify the instance

Use an approved Kubernetes context and an identity authorized for this Application. Confirm its namespace, name and UID from a trusted source. Use the existing control name for that UID. The proposed resource is `applicationcontrols.paas.mhmirzaei.ir` in `paas-engine-system`. Do not create a replacement record when it is missing.

The commands below assume a POSIX shell and `jq` for JSON handling. The administrator supplies the four variables from the authorized request and the verified control identity. Obtain the name from the installation administrator or derive it using the documented UID hash. No custom plugin or management server is required.

```sh
set -eu
: "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${APP_UID:?}" "${CONTROL_NAME:?}"
resource=applicationcontrols.paas.mhmirzaei.ir
control() {
  kubectl --namespace paas-engine-system "$@" "$resource" "$CONTROL_NAME" -o json
}
record=$(control get)
printf '%s\n' "$record" | jq -e \
  --arg ns "$APP_NAMESPACE" --arg name "$APP_NAME" --arg uid "$APP_UID" '
  .spec.applicationRef == {namespace:$ns, name:$name, uid:$uid}
  and .metadata.deletionTimestamp == null
  and (.spec.intent == "running" or .spec.intent == "stopped")
  ' >/dev/null
```

Check the live Application UID with an authorized reader. Confirm the trusted registration and control binding. Stop if the instance was replaced, is deleting or cannot be verified. For a stop, set `intent=stopped`. For a start, set `intent=running`. Read the record again before each distinct operation. If the current intent already matches, keep the current revision and check convergence.

## Submit a conditional request

```sh
case "$intent" in running|stopped) ;; *) exit 1 ;; esac
patch=$(printf '%s\n' "$record" | jq -c --arg intent "$intent" '[
  {op:"test", path:"/metadata/uid", value:.metadata.uid},
  {op:"test", path:"/metadata/resourceVersion", value:.metadata.resourceVersion},
  {op:"test", path:"/spec/applicationRef", value:.spec.applicationRef},
  {op:"replace", path:"/spec/intent", value:$intent}
]')
result=$(kubectl -n paas-engine-system patch "$resource" "$CONTROL_NAME" \
  --type=json --patch "$patch" -o json)
printf '%s\n' "$result" | jq '{uid:.metadata.uid, generation:.metadata.generation, intent:.spec.intent}'
```

The test operations reject replacement or concurrent modification of the control. On conflict or an uncertain response, reread the control and check the authorized request before retrying. Never overwrite a newer decision blindly. Kubernetes authorizes the patch. The Operator observes it and reconciles the workload.

## Verify the result

An authorized observer can read the Application without granting the management identity access to its configuration or Secrets.

```sh
kubectl -n "$APP_NAMESPACE" get applications.paas.mhmirzaei.ir "$APP_NAME" -o json |
  jq '{uid:.metadata.uid, generation:.metadata.generation,
       observedGeneration:.status.observedGeneration,
       observedControl:.status.observedControl, conditions:.status.conditions}'
```

Compare the instance UID, current configuration generation and observed control UID and generation against the latest records. For Stop, require current `Stopped=True` and `Ready=False` conditions with the matching generations. For Start, require current `Ready=True` and workload convergence. The [termination checks](../papers/yellow-paper.md#stopping-and-termination-evidence) distinguish a requested stop from a completed drain. If a newer request superseded the operation, follow the latest authorized intent.

Keep controls and the installation namespace during normal removal. For a missing record, use the [recovery policy](../papers/yellow-paper.md#registration-loss-and-cleanup). Never infer permission to run from a missing record or from status alone.
