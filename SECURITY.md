# Security

For a suspected vulnerability, follow the [private reporting instructions](.github/SECURITY.md). Keep the details out of public issues and pull requests.

## Who can run code?

Choosing an image gives a writer the ability to run code in the Project namespace. Grant Application creation only to trusted provisioners and configuration changes only to administrator-authorized project writers using namespace-scoped Kubernetes get and patch permissions and the corresponding fail-closed admission groups. Kubernetes namespace membership alone does not authorize access. Future Secret references can expose project data to selected code; writers must be trusted with the resources they can cause workloads to consume. Keep privileged credentials outside project namespaces. This profile does not isolate hostile tenants.

Keep lifecycle permissions separate. Only a trusted provisioner creates an Application and its control. Give the management identity get and patch access only to the authorized control names. Admission limits changes to intent. Do not give configuration writers access to controls, status writes or direct workload mutations. Protect the webhook and verify fail-closed admission before enabling writers.

## Workload and manager privileges

The Operator disables automatic workload ServiceAccount token mounting and fixes privileged mode and privilege escalation off with runtime-default seccomp. It exposes no host access or ServiceAccount selection. Application images may run as root with the runtime's default capabilities and writable filesystem; cluster admission can impose stricter restrictions. The Operator manager has a separate non-root profile. See the [accepted trust profile](docs/papers/yellow-paper.md#routing-tls-and-trust) for prerequisites and validation limits.

Registry credentials, shared Secret resolution and domain authorization are future capabilities. Their implementations must enforce this policy and add authorization tests before shipping; the current baseline does not provide those checks.
