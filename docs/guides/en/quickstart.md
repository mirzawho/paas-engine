# Run nginx on a disposable cluster

You’ll run two nginx replicas, check that the Operator has finished the rollout and request the welcome page through an internal Service. The [tested sample](../../../modules/operator/config/samples/application-internal.yaml) uses `nginx:latest` and port 80. It creates no public route.

## Before you start

Use the [installed S02 candidate](installation.md) with admission verified. Ask your administrator for an empty Project namespace named `project-demo` and a trusted client Pod there with curl and network access to the Service. Use Bash, kubectl, jq and OpenSSL. Start from the repository root. Keep the same shell for the steps below.

An **Application** describes the image and resources. A separate **ApplicationControl** in `paas-engine-system` binds an explicit running or stopped decision to the Application’s unique Kubernetes ID (UID). A manifest alone cannot start the workload.

Work with your administrator. Each person should use their own authorized context. The examples assume a trusted administrator coordinating the following distinct identities. Never share credentials.

| Context variable | Access |
| --- | --- |
| `PROVISION_CONTEXT` | Trusted provisioner. Create, read and delete the Application and create and read its control. |
| `OBSERVE_CONTEXT` | Read the Application. The configuration writer can use this context for the optional update exercise. |
| `MANAGE_CONTEXT` | Read and patch only the named control. The administrator can grant this after provisioning. |
| `DIAG_CONTEXT` | Inspect workloads and Services. Use only a trusted identity authorized to run curl in the test client Pod. |

Set each variable to the verified context name for that role. Check the endpoint, CA and identity for each as in [Prepare the cluster](installation.md#prepare-the-cluster). Use the same disposable cluster throughout. If someone else performs a step, pass only the verified names, UIDs and expected revisions.

## Provision the sample

The commands below create a private working directory so that `application.yaml` cannot overwrite an existing manifest. The server dry-run checks the sample with your provisioner’s credentials. It should report creation without storing the object.

```sh
set -euo pipefail
APP_NAMESPACE=project-demo
APP_NAME=internal-web
INITIAL_INTENT=running
work=$(mktemp -d)
cp modules/operator/config/samples/application-internal.yaml "$work/application.yaml"
cd "$work"
kubectl --context "$PROVISION_CONTEXT" -n "$APP_NAMESPACE" create --dry-run=server -f application.yaml
```

Now run [Provision a new instance](administration.md#provision-a-new-instance) in this shell. The provisioner creates the Application, reads its UID and creates the matching control with `running` intent. Record the Application UID, control name, control UID and generation. If either create fails, follow the recovery instructions there before retrying.

## Check current readiness

Run [Identify an existing instance](administration.md#identify-an-existing-instance) to check both objects. For this new instance the control should have `running` intent. Run [Verify the result](administration.md#verify-the-result) and compare both revisions. Wait for `Ready=True` and `Stopped=False` for the current Application generation and control UID and generation. Allow up to five minutes for the first pull and rollout, then [investigate](troubleshooting.md) if it has not converged.

The sample requests two replicas. Check the Pods and the Service. The selector below helps locate the Pods. Use the current status and the live control to confirm readiness.

```sh
kubectl --context "$DIAG_CONTEXT" -n "$APP_NAMESPACE" get pods \
  -l "paas.mhmirzaei.ir/application-uid=$APP_UID"
```

Expect two ready Pods. An older Pod or a stale Ready column cannot confirm the current revision. This sample has no HTTP readiness probe, so test the response directly.

## Check the HTTP response

Set `CLIENT_POD` to the administrator’s verified test client in `project-demo`. Find the one ClusterIP Service controlled by this Application UID. Use its address from inside the cluster. This example assumes an IPv4 cluster.

```sh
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

Look for **Welcome to nginx!** in the response. If the request fails, [check the Service and ready endpoints](troubleshooting.md#find-the-symptom). A port-forward to a Pod would bypass the Service.

## Try a change

Before cleanup, you can [stop and start the workload](administration.md#submit-a-conditional-request) with the management identity. A configuration writer can change the requested capacity while stopped. After confirming Stop, use the patch below with a positive value such as `3` instead of `0`. Check that the new generation is still stopped, then request Start and verify three ready replicas. For the rejection exercise, compare the stored count with the value immediately before that test.

To practice a rejected update, use the configuration writer’s context for the following test. The UID test protects against replacement. The server must reject the zero count. A permissions error or missing object does not demonstrate the replica rule.

```sh
patch=$(jq -cn --arg uid "$APP_UID" '[
  {op:"test",path:"/metadata/uid",value:$uid},
  {op:"replace",path:"/spec/replicas",value:0}]')
kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" patch \
  applications.paas.mhmirzaei.ir "$APP_NAME" --type=json --patch "$patch"
```

Use a separate shell for this expected failure if your session exits on errors. Supply the verified variables again. Reread the Application. Its UID, generation and previous positive replica count should be intact. No rollback is needed. If the request unexpectedly succeeds, stop and have the administrator investigate admission before continuing.

## Clean up this Application

Ask the provisioner to remove only this instance. Verify the current binding and confirm the UID still matches your record. Coordinate with other writers before deletion. The following request uses a UID precondition so a replacement with the same name survives.

```sh
: "${APP_UID:?}" "${APP_NAMESPACE:?}" "${APP_NAME:?}" "${PROVISION_CONTEXT:?}"
jq -n --arg uid "$APP_UID" '{apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:$uid}}' |
  kubectl --context "$PROVISION_CONTEXT" delete \
    --raw="/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/$APP_NAMESPACE/applications/$APP_NAME" -f - >/dev/null
```

Check for absence with the provisioner. Use the diagnostic context to verify that the owned Deployment, ReplicaSets, Pods and Service are gone. Check the management context for the original control. Kubernetes collects owned resources and the Operator removes a proven orphan control. Allow time for cleanup and inspect any remaining objects by UID. Do not delete the namespace, the bundle or other workloads. Leave the administrator’s test client alone.

Next, [choose the fields for your own workload](application.md).
