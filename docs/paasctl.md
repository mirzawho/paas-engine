# paasctl: Operator release installation

`bash paasctl.sh help` and `bash paasctl.sh COMMAND --help` work without clients
or cluster access. Only Operator lifecycle operations are exposed.

```sh
bash paasctl.sh install --plan --version operator-v0.1.0 --output json
bash paasctl.sh status --output json
bash paasctl.sh uninstall --plan --output json
```

Plans and status are read-only: they neither download releases nor mutate the
cluster. A plan is not evidence that a version is published, compatible, ready,
or usable. Read-only discovery resolves the current context once and pins it on
subsequent Kubernetes requests. Status and uninstall need no IngressClass.

## Inputs and release selection

Execution requires confirmation (`--yes` in automation), an explicit version,
and an unambiguous IngressClass. In a human terminal, omitting the version fetches
`https://api.github.com/repos/mirzawho/paas-engine/releases` using curl, filters
strict `operator-vMAJOR.MINOR.PATCH` published tags, sorts numeric components,
and offers numbered choices. There is no default or guessed latest version.
Human terminal output retains the static PaaS Engine logo and its font
attribution. Fresh interactive installation asks sequentially for network mode,
then any unresolved HTTPS identifiers, and finally confirmation. Blank network
selection means HTTP; identifier defaults are displayed. Explicit choices are
not prompted again, and `--yes` suppresses these optional human questions.
Redirected execution never prompts and must supply `--version`. A failed or
empty release list is a clear error, not permission to guess.

One IngressClass is selected automatically; multiple classes require an explicit
choice. `--yes` confirms execution, not unresolved choices. Options accept
`--name=value` or `--name value`. `--timeout` is a positive number of seconds,
default 120 per request/wait. `--output json` emits one result object without
progress or ANSI text; human output is plain. `--no-color` is accepted.

The current context must be the separately authorized installation destination.
The tool does not select, create or change kubeconfig contexts.

## Actual release assets and prerequisites

Execution downloads exactly these fixed URLs for the chosen version:

```text
https://github.com/mirzawho/paas-engine/releases/download/<version>/install.yaml
https://github.com/mirzawho/paas-engine/releases/download/<version>/operator-image.tar
https://github.com/mirzawho/paas-engine/releases/download/<version>/metadata.txt
https://github.com/mirzawho/paas-engine/releases/download/<version>/SHA256SUMS
```

It checks all three ordered checksum records, metadata version/source/image
identity, Docker-save archive reference and config ID/revision/platform, and the
original manifest's staged workloads, image references, namespace scope and
bootstrap arguments **before mutation**. The Job keeps `--bootstrap-only` as a
boolean flag, never a positional subcommand. Kubernetes YAML decoding uses
kubectl client dry-run; private decoded working data is not a release asset.
Downloaded metadata is never sourced or evaluated as shell code.

Dependencies: Bash, jq, kubectl, curl, tar, OpenSSL, a SHA-256 utility
(`sha256sum` or `shasum`), and standard shell utilities. Downloads use HTTPS-only
redirects and finite timeouts, with nonempty-file bounds of 8 MiB for YAML,
512 MiB for the image archive, 64 KiB for metadata and 4 KiB for checksums.
Temporary files are private and removed on exit.

Eligible nodes must be Linux arm64. The exact archive image must **already be
available on every eligible node**: `imagePullPolicy: Never` is preserved.
The tool cannot verify prior node image availability and does not choose or
implement an image import mechanism. There is no public registry image to probe
or publish. Image distribution and additional platform support remain owner
decisions, not inferred capabilities. A missing image causes readiness failure,
not a successful installation claim.

`operator-v0.1.0` is consumable, but installs the older restricted HTTP product.
It does not provide today's all-namespace reconciliation or HTTPS capabilities.
Publishing a newer release and choosing its number are separate decisions.

## Network settings

Install defaults are HTTP, entrypoints `web`/`websecure`, resolver `letsencrypt`.
Supported options are `--network-mode http|traefik-https`, `--ingress-class`,
`--traefik-http-entrypoint`, `--traefik-https-entrypoint`, and
`--traefik-certificate-resolver`. Traefik identifiers are 1..63 ASCII characters,
start alphanumeric and then allow alphanumeric, `_` and `-`; entrypoints differ.
Nondefault Traefik values require HTTPS. HTTPS also requires a Traefik
`spec.controller` and an established Middleware API.

Only flags exposed by the downloaded manifest are rebound. A package that lacks
network flags can support its original HTTP defaults, but requested unsupported
network settings fail clearly before mutation. The tool never adds a capability
to an older binary. Resolver selection is not proof of resolver configuration,
certificate issuance or live HTTPS. Update preserves unspecified settings and
refuses live configuration drift rather than silently resetting it.

## Execution, ownership and incomplete operations

After read-only identity and permission checks, installation creates the system
namespace only if absent, persists `paas-system/paasctl-installation`, applies
the actual bootstrap resources, waits for Job completion, then applies runtime
resources. It waits for the CRD and current Deployment, inspects admission and
issues a nonpersistent server-side Application dry-run. Only then is the installed
version recorded. The probe's CPU and memory values meet the admission minimums
(`100m` and `64Mi`). The offline `TestAdmissionProbeMatchesRealValidator` test
checks the CLI's actual request body against the real Operator validator. This is
not end-to-end routing validation.

The receipt stores effective configuration, package identity, operation progress
and observed resource UIDs/resourceVersions. Existing unrecorded resources are
not adopted. A retained engine-owned CRD can be reused only with the same
normalized specification; CRD replacement is not performed. Writes to an
existing receipt or component check its observed identity and concurrency value.

An incomplete operation retains completed changes and reports `failedStage`,
`completedStages` and recovery guidance. No destructive automatic rollback occurs.
An interrupted fresh install requires its exact recorded target for resumption;
interrupted updates/uninstalls require explicit recovery rather than blind retry.

Update requires an installed receipt. It verifies the actual target package,
CRD and recorded identities before mutation, stops the existing runtime with
resourceVersion protection, waits for old Pods to disappear, reruns bootstrap,
and applies the target runtime. Downgrades and foreign replacements are refused.
The release contract contains no predecessor field; none is invented here.
Install never silently becomes update.

## Uninstall and retention

Default uninstall removes receipt-recorded bootstrap Jobs, admission webhook and
Secret, runtime resources, RBAC, accounts and the receipt. Each deletion checks
the recorded UID and uses the live resourceVersion in DeleteOptions. Foreign
replacement is refused. Applications, application workloads, shared sources,
the CRD and all namespaces are preserved; reconciliation is unavailable until
reinstallation.

Job deletion uses foreground propagation but does not separately wait for its
Pods. A still-running bootstrap Pod can recreate admission objects after cleanup;
this existing window is not fixed by this change.

Application removal requires both `--remove-applications` and repeated exact
`--application NAMESPACE/NAME` selections. Only the selected live Application
UIDs are deleted; unrelated objects and namespaces remain untouched.

## Output and verification limits

JSON contains `schemaVersion:1`, `command`, `mode`, `status`, `context`, `data`, `missing`, `changes`,
`completedStages`, `failedStage`, and `message`. Exit codes: 0 success;
2 usage/unresolved inputs; 3 prerequisites/discovery/download;
4 ownership/identity/unsupported settings; 5 operation/readiness; 130 interruption.
Client errors are summarized without copying raw logs or confidential configuration.

The offline contract suites consume the real Makefile rendering and metadata
recipe with test-only image transport and external clients. They are not a live
installation, image distribution, public publication or HTTP/HTTPS acceptance
check. Real execution requires separate target authorization.
