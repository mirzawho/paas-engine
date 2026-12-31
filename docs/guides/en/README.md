# PaaS Engine guides

Run an existing container image on Kubernetes. The [S02 candidate](installation.md) supports workers and internal web applications. A trusted provisioner creates the Application and a separate control that says whether it may run.

- **Cluster administrator** — [Install the Operator](installation.md) on a disposable cluster and verify admission.
- **First deployment** — [Run nginx](quickstart.md) and check the response from inside the cluster.
- **Application developer** — [Choose the image, resources, replicas, port and probes](application.md).
- **Provisioner or administrator** — [Create an instance, stop it and start it again](administration.md).
- **Something went wrong** — [Find the symptom and recover safely](troubleshooting.md).

## How many copies would run?

An Application with `replicas: 3` requests three copies when running. A configuration writer can scale it to four by changing `spec.replicas` to `4`. The fourth copy needs its own CPU and memory reservation. A stopped Application keeps the new count for its next Start. See [running capacity](application.md#choose-the-running-capacity) and [the scaling exercise](quickstart.md#try-a-change).

The candidate is for evaluation. For the broader design, see the [White Paper](../../papers/white-paper.md) and the [Alpha specification](../../papers/yellow-paper.md). The [documentation index](../../README.md) also covers development and contributions.
