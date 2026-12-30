# PaaS Engine user guide

## Can I install PaaS Engine?

PaaS Engine is still in development. The manager runs the requested positive replica count with an explicit running control. The [internal web example](../../../modules/operator/config/samples/application-internal.yaml) declares port 80 for nginx. A provisioner must also create its protected control. The Service uses the named container port and is reachable inside the cluster. An application must actually listen on its declared port. The baseline reports readiness for the current Application and control revisions after the Deployment and required Service converge. The manager confirms a stop after observing a full drain. A later start prepares the latest template at zero before restoring capacity. The [candidate installation guide](installation.md) is for an authorized disposable environment. There is no final release. The examples below explain the intended interface. You can read them without a Kubernetes cluster.

## What would I need to run an application?

Start with a container image that already runs your application. Decide how much CPU and memory each copy needs and whether it serves traffic. For example, a web server might listen on port 80.

### Read a web application example

The following example describes Nginx in a Project namespace called `project-demo`. It is for illustration only. Applying it today will fail on a cluster without the Application API.

```yaml
apiVersion: paas.mhmirzaei.ir/v1alpha1
kind: Application
metadata:
  name: web
  namespace: project-demo
spec:
  image: nginx:stable
  resources:
    requests:
      cpu: "100m"
      memory: "64Mi"
    limits:
      cpu: "250m"
      memory: "128Mi"
  port: 80
```

- **Name and namespace** identify the application. The platform provisions one namespace per Project. Several Applications can share it. A trusted administrator supplies the protected lifecycle control separately.
- **Image** tells Kubernetes what to run. The `stable` tag can change. A digest identifies a specific image.
- **CPU and memory** are per copy. Requests reserve scheduling capacity. Limits constrain use. Specify all four quantities. Requests must be at least `100m` CPU and `64Mi` memory. Each limit must be at least its request. Here, `100m` means one tenth of a CPU and `128Mi` means 128 mebibytes.
- **Port** requests a Service within the cluster. Choose the port the image already listens on. Changing this number will not change the web server's settings.

### Check current readiness

Set `TEST_CONTEXT` to your authorized disposable context. For the probe sample in `project-demo`, compare the Application generation with both observed generation fields and the current protected control revision.

```sh
kubectl --context "$TEST_CONTEXT" get application nginx-probes -n project-demo -w -o jsonpath='{.metadata.generation}{" / "}{.status.observedGeneration}{" Ready="}{.status.conditions[?(@.type=="Ready")].status}{" ReadyGeneration="}{.status.conditions[?(@.type=="Ready")].observedGeneration}{" Control="}{.status.observedControl.uid}{"/"}{.status.observedControl.generation}{"\n"}'
```

`Ready=True` is current only when `status.observedGeneration` and the Ready condition's `observedGeneration` match `metadata.generation`, and `status.observedControl` matches the live control UID and generation. If the Application has no readiness probe, Pod readiness does not establish HTTP application health.

For the [probe sample](../../../modules/operator/config/samples/application_probes.yaml), a successful readiness change can use a path the image serves, such as `/index.html` for nginx. A path such as `/does-not-exist` produces a failed target. During that failed generation, Ready must be False even if an older Pod remains available. Restore `/` and watch the current generation become Ready after Kubernetes reports the new rollout available. Keep the Deployment and Pod identities in view with `kubectl --context "$TEST_CONTEXT" get deployment,replicaset,pod -n project-demo -o wide`.

## How many copies would run?

Omitting `replicas` requests one copy. To request three copies when running, use this `spec` in the web example above.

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

Three copies request 750m CPU and 384 MiB of memory. Their combined limits are 1.5 CPUs and 768 MiB. Four copies request 1 CPU and 512 MiB with limits of 2 CPUs and 1 GiB. The minimum is one copy. Use the protected control to stop the workload.

A rolling image update can need room for a fourth copy while the first three serve traffic. If your application cannot run two versions together, the `replace` strategy would stop the old version first. Expect downtime. Changing the strategy alone would leave a settled workload running. Publishing a new image under the same tag would leave running Pods unchanged. To select a specific image, update the reference to a digest.

See [scaling and resource requirements](../../papers/yellow-paper.md#replicas-and-scaling) and [deployment strategies](../../papers/yellow-paper.md#deployment-and-rollout) for the accepted design.

## Where do I put configuration?

Use inline `env` for ordinary values such as a log level. For credentials, reference an existing Project Secret through `envFrom.secretRef`. Never put sensitive data in the manifest. See the [complete example](../../papers/yellow-paper.md#examples) and [migration note](../../papers/yellow-paper.md#compatibility-and-migration).

## What happens if an administrator stops my application?

The manifest still describes the capacity needed when running. You can change the image or request four copies while stopped. Saving or reapplying those settings leaves the workload stopped. An authorized start uses the latest configuration. Temporary Pod files may disappear.

See the separate [administrative procedure](administration.md) for access requirements and status checks.

## How would I make it reachable by name?

A domain would request a route to the Service. For example, with a domain allocated by your administrator, you would add `domain: web.example.test` under `spec` alongside `port`. This example name is reserved for documentation. A domain alone does not set up DNS or enable HTTPS.

## What if my application runs in the background?

A worker that reads jobs from a queue may need no incoming traffic. Leave out both `port` and `domain`. The Operator would create neither a Service nor an Ingress. The platform manages network policy. A worker without a port cannot use HTTP probes.

## Further reading

- [Documentation index](../../README.md) for guides and technical papers.
- [White Paper](../../papers/white-paper.md) for the product design.
- [Yellow Paper](../../papers/yellow-paper.md) for the Application fields and examples.
