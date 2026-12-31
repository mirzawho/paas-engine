# Configure an Application

[Guide index](README.md) · [Documentation home](../../README.md)

Choose an image, set the resources for one replica and decide whether the container needs a Service. A configuration writer can update these settings in an existing Project. A separate [ApplicationControl](administration.md) decides whether the workload runs.

[Image](#choose-an-image) · [Resources and replicas](#choose-the-running-capacity) · [Internal HTTP](#serve-http-inside-the-cluster) · [Updates](#update-a-running-application)

## Choose an image

Use a trusted container image the cluster can pull. Admission checks the reference format. The pull policy determines when Kubernetes checks the registry.

- A digest pins the content. A digest or a tag other than `latest` uses `IfNotPresent`.
- An untagged image or `latest` without a digest uses `Always`. Publishing new bytes under the same tag does not trigger a rollout.

## Start with a worker

For a process that consumes jobs without listening for requests, omit `port`. The Operator creates no Service. The Pod still uses the cluster network.

The [minimal sample](../../../modules/operator/config/samples/application_minimal.yaml) uses nginx to illustrate the required fields. Substitute your trusted worker image for a background job. In the example, omitting `replicas` requests one copy.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: project-demo
spec:
  image: nginx
  resources:
    requests:
      cpu: "100m"
      memory: "64Mi"
    limits:
      cpu: "250m"
      memory: "128Mi"
```

Ask the [provisioner](administration.md#provision-a-new-instance) to create the Application and bind its control to the new UID. For HTTP, use the [web example](quickstart.md).

## Choose the running capacity

Supply CPU and memory requests and limits **for each replica**. Kubernetes uses requests to schedule Pods. Limits constrain what the container can consume. Each limit must cover the corresponding request. Equal values are valid.

| Field | What to supply |
| --- | --- |
| `image` | A valid reference to an existing container image. Admission checks syntax. The nodes must be able to pull it. |
| `requests` | CPU and memory strings per replica. Minimums are `100m` and `64Mi`. |
| `limits` | CPU and memory strings per replica. Each limit must cover its request. Equality is valid. |
| `replicas` | A positive integer from 1 to 2147483647. Omit it for one. Zero is invalid. |
| `port` | An optional TCP port from 1 to 65535. The container must listen on it. |
| `probe` | Optional HTTP startup and readiness paths. A port is required. |

Put `requests` and `limits` under `spec.resources`. All other fields belong directly under `spec`. There are no resource defaults. Use Kubernetes quantity strings. For example, `100m` is a tenth of a CPU and `64Mi` is 64 mebibytes. For the [two-replica sample](../../../modules/operator/config/samples/application-internal.yaml), the totals are below.

| Per replica | Two replicas |
| --- | --- |
| Request · 100m CPU, 64Mi | 200m CPU, 128Mi |
| Limit · 250m CPU, 128Mi | 500m CPU, 256Mi |

For three replicas, use this example configuration. Each replica requests 250m CPU and 128Mi of memory. To request one more replica, change only the count.

```yaml
spec:
  image: nginx:stable
  replicas: 3
  resources:
    requests:
      cpu: "250m"
      memory: "128Mi"
    limits:
      cpu: "500m"
      memory: "256Mi"
  port: 80
```

A rolling update may need room for another Pod while an old one serves or terminates. Changing only `replicas` keeps the Pod template. A stopped workload stores the new count for its next Start.

## Serve HTTP inside the cluster

Declare the port the container listens on. A ClusterIP Service forwards TCP traffic to the container port named `app`. For nginx the [probe sample](../../../modules/operator/config/samples/application_probes.yaml) uses port 80 and the root path. Set the intended namespace when using that file.

```yaml
port: 80
probe:
  startup:
    path: /
  readiness:
    path: /
```

Choose absolute HTTP paths without queries or fragments. Omit unused fields rather than setting them to null.

- **Startup** · Delays readiness probing until startup succeeds. Repeated failure can restart the container.
- **Readiness** · A failed check removes the Pod from ready traffic without restarting it. Without this probe, a ready Pod can still fail an HTTP request.

The Operator supplies [probe timing and rollout defaults](../../papers/yellow-paper.md#probe-and-rollout-defaults). There is no automatic liveness probe or public timing configuration.

## Update a running Application

1. Verify the instance UID, current configuration and authorized change. Use the configuration writer's context in the Project namespace.
2. Change the intended field. For a capacity change, use the [conditional scaling example](quickstart.md#try-a-change). For image or probe changes, guard the patch with the current UID and resource version. On a conflict, reread before retrying.
3. Check whether the API server accepted the change. A rejected write leaves the saved configuration intact. A saved image or probe change can start a rollout. An edit never reverses a protected Stop.

### Try a failed readiness check

Use only the disposable [tutorial sample](quickstart.md) while it is running. The configuration writer can add a readiness probe that asks nginx for a missing page. Use the same verified shell and stop on any concurrent edit. This example requires a sample without a startup probe.

```sh
set_readiness() {
  local live patch
  live=$(kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" \
    get "$app" "$APP_NAME" -o json) || return 1
  patch=$(jq -ce --arg uid "$APP_UID" --arg path "$1" '
    select(.metadata.uid==$uid and .metadata.deletionTimestamp==null and
           .spec.port==80 and .spec.probe.startup==null) |
    [{op:"test",path:"/metadata/uid",value:$uid},
     {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
     {op:"add",path:"/spec/probe",value:{readiness:{path:$path}}}]' <<<"$live") || return 1
  kubectl --context "$OBSERVE_CONTEXT" -n "$APP_NAMESPACE" patch "$app" "$APP_NAME" \
    --type=json --patch "$patch"
}
set_readiness /missing
```

Wait for the new generation to report `Ready=False`. Check [Pod events](troubleshooting.md#inspect-the-workload) for `Unhealthy` on the new replica. The old replicas may still serve. Restore a path nginx serves, then check the new generation.

```sh
set_readiness /
```

## Check the result

Read the Application and the live control with their authorized identities. Compare the Application generation with `status.observedGeneration` and the two conditions' `observedGeneration`. Compare `status.observedControl` with the control UID and generation. The control can change while the Application generation stays the same.

For running intent, expect current `Ready=True` and `Stopped=False`. An older Pod can still serve during a failed rollout. For a web workload, test your own port and path. Use the [sample HTTP check](quickstart.md#check-the-http-response) for nginx or [investigate the new Pods](troubleshooting.md#inspect-the-workload). If you used the tutorial sample, [return to cleanup](quickstart.md#clean-up-this-application).

## What comes later?

The evaluation uses rolling updates and internal Services. The [wider Alpha contract](../../papers/yellow-paper.md#field-table-and-decision-state) covers future features such as `strategy`, `env`, `envFrom`, `registrySecret` and `domain`. Leave those fields out of this candidate. Ingress, application HTTPS, metrics, high availability, Core, Builder and Registry are planned separately.
