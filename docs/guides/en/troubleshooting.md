# Troubleshoot an Application

[Guide index](README.md) · [Documentation home](../../README.md)

A denied write leaves the previous configuration in place. A saved change can still stall. Follow the arrows for a running workload. For stopped intent, [check drain](administration.md#stop-and-verify-drain) instead of looking for ready Pods. Use steps 2–3 only. Do not issue a new Stop while diagnosing a previous request.

![Check whether Kubernetes saved the change, then verify control, current status, Pods and Service. Follow the first failure.](../../diagrams/diagnosis.svg)

1. **Rejected write** · Check the role, manifest and admission response. If the manager is unavailable, ask an administrator to [check the installation](installation.md#recover-safely).
2. **Saved change** · Verify the current binding and both generations. For Stop, confirm the current intent and follow [drain checks](administration.md#stop-and-verify-drain) in steps 2–3. If a newer command superseded it, follow that command.
3. **Running workload** · Check the latest Pods. Only then investigate Service traffic.

## Check the current request

Use your verified disposable cluster. Set `APP_NAMESPACE`, `APP_NAME`, `APP_UID`, `CONTROL_NAME` and `CONTROL_UID` from trusted inventory. Use `OBSERVE_CONTEXT` for the Application and `MANAGE_CONTEXT` for the named control.

```sh
kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
  get applications.paas.mhmirzaei.ir "$APP_NAME" -o json |
  jq '{uid:.metadata.uid, deleting:.metadata.deletionTimestamp, generation:.metadata.generation,
       replicas:(.spec.replicas // 1), port:.spec.port,
       observed:.status.observedGeneration, control:.status.observedControl,
       conditions:[.status.conditions[]? | {type,status,reason,observedGeneration}]}'
kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system \
  get applicationcontrols.paas.mhmirzaei.ir "$CONTROL_NAME" -o json |
  jq '{uid:.metadata.uid, deleting:.metadata.deletionTimestamp, generation:.metadata.generation,
       ref:.spec.applicationRef, intent:.spec.intent}'
```

Check both UIDs against the record. Compare the control reference with the Application namespace, name and UID. Stop on a missing, replaced or deleting object. A failed read cannot prove absence. For missing intent, follow [control recovery](administration.md#recover-a-missing-or-stale-control).

Compare `observed` with the Application generation. Each condition must refer to that generation. The observed control UID and generation must match the live control. If they differ, follow the latest authorized request.

## Find the symptom

### Kubernetes rejected a write

- **`Forbidden`** · Check the context and namespace. Ask the administrator to verify the resource grant.
- **`writer role required`** · Check the admission group and the requested operation. The configuration writer cannot start a stopped Application.
- **Field error** · Check [supported fields](application.md#choose-the-running-capacity). Zero replicas is invalid. To stop, use the protected control.
- **Webhook timeout or TLS error** · Keep writers isolated. Have an administrator check manager readiness, the webhook Service endpoint, CA, DNS identity and API server route. Preserve fail-closed admission.

### The request was saved

- **`ControlUnavailable`** · Verify the binding. Follow [control recovery](administration.md#recover-a-missing-or-stale-control).
- **`OwnershipConflict`** · Compare controller UIDs. Leave foreign resources alone.
- **`DependencyFailed` or `ApplyFailed`** · Check manager permissions and the owned Deployment and Service.
- **`Progressing`** · Compare the target Deployment generation and new Pods.
- **`Unschedulable`** · Check quota, capacity and placement. Allow for the extra rollout Pod.
- **`ImagePullFailed`** · Check the reference and node access to the registry.
- **`CrashLoopBackOff`** · Check exit reasons, resource limits and startup probes.
- **`Ready=False`** · Check new Pods for `Unhealthy` events. Restore a path the image actually serves.

For a stalled Stop or Start, check for a newer command, terminating Pods, missing parents or disconnected nodes. Never force-delete Pods or scale the Deployment manually. [Verify the operation](administration.md#verify-the-result) against the latest intent.

## Inspect the workload

Use a trusted diagnostic context, `DIAG_CONTEXT`, with read access to the workloads, Services and events in the Project namespace. Follow controller references from the Application through the Deployment and ReplicaSets to the Pods. Labels alone cannot establish ownership.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" \
  get deployments,replicasets,services,pods \
  -o json | jq -c '.items[] | {kind,name:.metadata.name,uid:.metadata.uid,
    owner:[.metadata.ownerReferences[]? | select(.controller==true) | .uid]}'
```

Compare the image, resources and probe paths in the Deployment and owned ReplicaSets. The revision and template help distinguish the target from an old ReplicaSet. Follow its UID to the new Pod.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get deployments,replicasets -o json |
  jq -c '.items[] | {name:.metadata.name, uid:.metadata.uid,
    revision:.metadata.annotations["deployment.kubernetes.io/revision"],
    container:(.spec.template.spec.containers[0] |
      {image,resources,startupProbe,readinessProbe})}'
```

Set `POD` to that verified name and check scheduling, pull and probe events.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get events \
  --field-selector "involvedObject.kind=Pod,involvedObject.name=$POD" \
  -o custom-columns=REASON:.reason,COUNT:.count
```

Inspect messages privately. Share only redacted observations. Exclude credentials, full objects, Secret contents and private application data.

## A ready workload has no HTTP response

1. Check `spec.port`. A worker without a port has no Service. For a web workload, find the ClusterIP Service owned by this Application UID.
2. Check the port, named target `app` and ready endpoints. Set `SERVICE` to that verified Service name. Use a diagnostic context with EndpointSlice read access.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get service "$SERVICE" -o json |
  jq -e --arg uid "$APP_UID" '
    select(any(.metadata.ownerReferences[]?; .controller==true and .uid==$uid)) |
    {type:.spec.type,ip:.spec.clusterIP,ports:.spec.ports}'
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get endpointslices \
  -l "kubernetes.io/service-name=$SERVICE" \
  -o 'custom-columns=NAME:.metadata.name,READY:.endpoints[*].conditions.ready'
```

3. Verify that the container listens on the declared port and the client can reach it under network policy. Retry the actual port and path. For the tutorial sample, [repeat the internal HTTP request](quickstart.md#check-the-http-response).

## After a correction

Read both records again. [Verify the latest generation and conditions](administration.md#verify-the-result) before reporting recovery. For the sample, [repeat the Service check](quickstart.md#check-the-http-response). The Operator does not roll back changes automatically.

After deletion, a retained control can require [guarded administrator cleanup](quickstart.md#check-for-a-retained-control). Never remove an object on an uncertain read.
