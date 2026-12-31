# Troubleshoot an Application

Start with the current request. A rejected write leaves the previous valid configuration in place. A saved request can still fail during rollout. Check which happened before changing anything.

## Check the current request

Use the verified disposable cluster and identities from [administration](administration.md). Set `APP_NAMESPACE`, `APP_NAME`, `APP_UID`, `CONTROL_NAME`, `OBSERVE_CONTEXT` and `MANAGE_CONTEXT` from the trusted record. Use the observer for the Application and the named management grant for the control. Compare UIDs, generations and conditions as described in [Verify the result](administration.md#verify-the-result).

```sh
kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" get applications.paas.mhmirzaei.ir "$APP_NAME" -o json |
  jq '{uid:.metadata.uid, generation:.metadata.generation, port:.spec.port,
       observed:.status.observedGeneration, control:.status.observedControl,
       conditions:[.status.conditions[]? | {type,status,reason,observedGeneration}]}'
kubectl --context "$MANAGE_CONTEXT" -n paas-engine-system get applicationcontrols.paas.mhmirzaei.ir "$CONTROL_NAME" -o json |
  jq '{uid:.metadata.uid, generation:.metadata.generation, ref:.spec.applicationRef, intent:.spec.intent}'
```

Stop on a missing, replaced or deleting object. A missing control is not permission to start. A failed read is not proof of absence.

## Find the symptom

| Symptom | What to check and what to do |
| --- | --- |
| `Forbidden` or `writer role required` | Confirm the context and namespace. Check the Kubernetes grant and the admission group for that operation. Ask the administrator to correct the scoped grant. |
| Webhook timeout or TLS error | Have the administrator check the Service endpoint, CA, certificate identity and API server route. Keep writers disabled until [admission works](installation.md#recover-safely). |
| `Progressing` with no workload, or `ControlUnavailable` | Verify the protected record and binding. Ask a trusted provisioner to reconcile the original request. Never create running intent from an empty read. |
| `OwnershipConflict` | Compare the live controller owner and UID with the Application. Stop on a foreign object or wrong binding. Do not adopt or delete it. |
| `Unschedulable` or pending Pod | Check events for capacity, quotas or placement constraints. Account for the extra Pod during rollout. Correct the request or arrange capacity. |
| `ImagePullFailed` | Check the image reference and node access to the registry. Use an available trusted image. A valid reference can still fail to pull. |
| `CrashLoopBackOff` | Check exit reasons and startup probe failures. Verify the image, command it runs and resource settings. |
| `Ready=False` during rollout | Inspect the new Pods and probe paths. Check for `Unhealthy` events. A healthy older replica does not certify the new generation. Restore a path the image actually serves. |
| No Service or HTTP response | A worker without a port needs no Service. With a port, verify the owned ClusterIP Service, named target `app`, ready endpoints, listening port and network policy. Test from inside the cluster. |
| `DependencyFailed` or `ApplyFailed` | Inspect the manager's access and the owned Deployment and Service. Check rollout progress and events. Correct the cause and verify the latest revision. |
| Stop or Start stalls | Check for a newer command, terminating descendants, a missing parent or a disconnected node. Do not force-delete Pods or scale the Deployment manually. Follow the [drain and recovery checks](administration.md#verify-the-result). |

## Inspect the workload

Use a separate authorized diagnostic context, `DIAG_CONTEXT`, with project read access. These commands show candidates for inspection. Labels alone cannot establish ownership. Follow controller references from the Application to the Deployment, ReplicaSets and Pods. Set `POD` to the verified Pod name before checking events.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get deployments,replicasets,services,pods \
  -o custom-columns=KIND:.kind,NAME:.metadata.name,UID:.metadata.uid,OWNER:.metadata.ownerReferences[0].uid
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get events \
  --field-selector "involvedObject.kind=Pod,involvedObject.name=$POD" \
  -o custom-columns=REASON:.reason,COUNT:.count
```

Inspect event messages privately if necessary. Share only relevant, redacted observations. Exclude credentials, complete objects, Secret contents and private application data.

After correction, recheck the live control and current generation. For a web workload, [repeat the HTTP request](quickstart.md#check-the-http-response). The Operator does not roll back your changes automatically.
