# Configure an Application

An Application describes one container in an existing Project namespace. A configuration writer can change its image or capacity. The separate [ApplicationControl](administration.md) decides whether it runs. An edit cannot undo an administrative stop.

## Start with a worker

This [minimal sample](../../../modules/operator/config/samples/application_minimal.yaml) requests one replica. It uses nginx to illustrate the minimum fields. Replace the image with a trusted worker image to run a background process. Without a port the Operator creates no Service. Omitting a port does not isolate the Pod from the network.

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

A trusted provisioner must create the Application and bind the protected control to its UID. Use [the quickstart](quickstart.md) for a working Service.

## Choose the running capacity

| Field under `spec` | What to supply |
| --- | --- |
| `image` | A valid reference to an existing container image. Admission checks syntax. The nodes must be able to pull it. |
| `resources.requests` | CPU and memory strings per replica. Minimums are `100m` and `64Mi`. |
| `resources.limits` | CPU and memory strings per replica. Each limit must cover its request. Equality is valid. |
| `replicas` | A positive integer from 1 to 2147483647. Omit it for one. Zero is invalid. |
| `port` | An optional TCP port from 1 to 65535. The container must listen on it. |
| `probe` | Optional HTTP startup and readiness paths. A port is required. |

Supply all four resource quantities. There are no implicit resource defaults. Requests reserve scheduling capacity. Limits cap use. For example, the [nginx sample](../../../modules/operator/config/samples/application-internal.yaml) requests two replicas. Together they request 200m CPU and 128Mi memory and have limits of 500m and 256Mi. A rolling update may need space for another replica while an old Pod is still serving or terminating.

For a larger web workload, this `spec` requests three replicas. Each replica reserves 250m CPU and 128Mi memory. A configuration writer can change `replicas` to `4` to request one more copy without changing the Pod template.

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

A digest pins an image. The Operator uses `IfNotPresent` for digest references, including references with both a tag and digest, and for explicit tags other than `latest`. It uses `Always` for untagged images and `latest` without a digest. This affects container starts. Publishing new bytes under the same tag does not trigger a rollout.

## Serve HTTP inside the cluster

The [internal web sample](../../../modules/operator/config/samples/application-internal.yaml) adds `port: 80`. The ClusterIP Service sends TCP traffic to the container port named `app`. It does not expose a public address.

Use the [probe sample](../../../modules/operator/config/samples/application_probes.yaml) to check HTTP paths. Set the intended namespace explicitly when creating that sample. For nginx, both probes can use `/` on port 80.

```yaml
port: 80
probe:
  startup:
    path: /
  readiness:
    path: /
```

Use absolute HTTP paths without query strings or fragments. You can omit either probe. A configured startup probe delays readiness checks until startup succeeds. Repeated startup failures can restart the container. Readiness failures remove the Pod from ready traffic without restarting it. The Operator supplies the [timing defaults](../../papers/yellow-paper.md#probe-and-rollout-defaults). The baseline has no automatic liveness probe or user timing fields. Omit unused optional fields rather than setting them to null.

## Check the result

The Ready column is a starting point. Compare the current Application generation with `status.observedGeneration` and both conditions’ `observedGeneration`. Compare `status.observedControl` with the live control UID and generation. A lifecycle change can leave the Application generation unchanged.

For running intent, look for current `Ready=True` and `Stopped=False`. The Operator checks the target rollout and any required Service. An old Pod may still be serving during a failed rollout. Without a readiness probe, even a current Ready condition does not prove that HTTP works. [Test the Service](quickstart.md#check-the-http-response) directly.

## What comes later?

The baseline uses rolling updates. It does not accept `strategy`, `env`, `envFrom`, `registrySecret` or `domain`. Environment configuration, registry credentials, selectable strategies, Ingress and application HTTPS belong to the wider [Alpha contract](../../papers/yellow-paper.md#field-table-and-decision-state). Metrics, high availability, Core, Builder and Registry are also outside this candidate.
