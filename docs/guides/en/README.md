# PaaS Engine user guide

## Can I install PaaS Engine?

PaaS Engine is still in development. There is no release, installable Application resource or controller. The examples below explain the intended interface. You can read them without a Kubernetes cluster.

## What would I need to run an application?

Start with a container image that already runs your application. Decide how much CPU and memory each copy needs and whether it serves traffic. For example, a web server might listen on port 80.

### Read a web application example

The following example describes Nginx in a namespace called `demo`. It is for illustration only. Applying it today will fail on a cluster without the Application API.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: demo
spec:
  image: nginx:stable
  resources:
    cpu: "100m"
    memory: "128Mi"
  port: 80
```

- **Name and namespace** identify the application. The namespace must already exist.
- **Image** tells Kubernetes what to run. The `stable` tag can change. A digest identifies a specific image.
- **CPU and memory** are per copy. Here, `100m` means one tenth of a CPU and `128Mi` means 128 mebibytes.
- **Port** requests a Service within the cluster. Choose the port the image already listens on. Changing this number will not change the web server's settings.

## How many copies would run?

Omitting `replicas` would request one copy. To run three copies, use this `spec` in the web example above.

```yaml
spec:
  image: nginx:stable
  state: running
  replicas: 3
  resources:
    cpu: "500m"
    memory: "256Mi"
  port: 80
  strategy: rolling
```

Three copies need 1.5 CPUs and 768 MiB of memory. Changing only `replicas` to `4` would add one copy, bringing the total to 2 CPUs and 1 GiB. The initial design requires at least one copy. A request for zero would be rejected.

A rolling image update can need room for a fourth copy while the first three serve traffic. If your application cannot run two versions together, the `replace` strategy would stop the old version first. Expect downtime. Changing the strategy alone would leave a settled workload running. Publishing a new image under the same tag would leave running Pods unchanged. To select a specific image, update the reference to a digest.

See [scaling and resource requirements](../../papers/yellow-paper.md#replicas-and-scaling) and [deployment strategies](../../papers/yellow-paper.md#deployment-and-rollout) for the accepted design.

## How would I stop and start the application?

In the web example, change only `state` to `stopped`. Keep the image, resources, port and any other settings. This excerpt shows the two lifecycle fields.

```yaml
spec:
  state: stopped
  replicas: 3
```

The Operator would ask Kubernetes to stop the Pods. Wait for observed `Stopped` before assuming the workload has drained. The Service would keep its address and have no ready backends after the Pods stop. Temporary files inside Pods may disappear.

To start again, change `state` to `running`. With no other edits, the application would start three copies. You can also change the requested count while stopped. For example, with this excerpt the next start would request four copies using the latest configuration.

```yaml
spec:
  state: running
  replicas: 4
```

Omitting `state` means running. A missing dependency can delay startup. Check the current generation and readiness before sending traffic. See the [lifecycle contract](../../papers/yellow-paper.md#application-lifecycle).

## How would I make it reachable by name?

A domain would request a route to the Service. For example, with a domain allocated by your administrator, you would add `domain: web.example.test` under `spec` alongside `port`. This example name is reserved for documentation. A domain alone does not set up DNS or enable HTTPS.

## What if my application runs in the background?

A worker that reads jobs from a queue may need no incoming traffic. Leave out both `port` and `domain`. The Operator would create neither a Service nor an Ingress. Use your cluster's network policies if you need to restrict traffic.

## Further reading

- [Documentation index](../../README.md) for guides and technical papers.
- [White Paper](../../papers/white-paper.md) for the product design.
- [Yellow Paper](../../papers/yellow-paper.md) for the Application fields and examples.
