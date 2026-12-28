# PaaS Engine user guide

## Can I install PaaS Engine?

PaaS Engine is still in development. There is no release, installable Application resource or controller. The examples below explain the proposed interface. You can read them without a Kubernetes cluster.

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

## How would I make it reachable by name?

A domain would request a route to the Service. For example, with a domain allocated by your administrator, you would add `domain: web.example.test` under `spec` alongside `port`. This example name is reserved for documentation. A domain alone does not set up DNS or enable HTTPS.

## What if my application runs in the background?

A worker that reads jobs from a queue may need no incoming traffic. Leave out both `port` and `domain`. The Operator would create neither a Service nor an Ingress. Use your cluster's network policies if you need to restrict traffic.

## Further reading

- [Documentation index](../../README.md) for guides and technical papers.
- [White Paper](../../papers/white-paper.md) for the product design.
- [Yellow Paper](../../papers/yellow-paper.md) for the Application fields and examples.
