# Operator release operations — local proposal

This is a maintainer proposal, not an approved publication policy or an executed
release. No public release, chosen version, hosting/trigger/image policy approval,
or cluster walkthrough is claimed. The release tool is implemented and tested
locally with synthetic packages and a local HTTP API fixture. Workflow wiring is
covered by local structural tests, not an executed Actions release.
Publishing, triggering Actions, and cluster execution each require deliberate
authorization; this document grants none.

## Proposed publication boundary

- Use the separate **Operator release** workflow (`operator-release.yml`), with
  its manual `workflow_dispatch` path from
  `main`, with an explicit required version named `operator-vMAJOR.MINOR.PATCH`
  (numeric components without leading zeroes, no prerelease or build suffix). A maintainer must approve
  the actual version and publication choices before any run.
- Normal pull-request and push validation remains read-only and never publishes.
  Restrict the GitHub Actions token's `contents: write` permission to the
  authorized publisher job; keep validation/package jobs at `contents: read`.
  Do not infer repository settings, environments, or an approval mechanism from
  this proposal.
- The release workflow calls the existing **Operator** validation/package workflow
  (`operator.yml`) in the **same run** and gates publication on its success.
  Reuse that successful artifact, not a rebuild or a package from another run.
  Preserve the archive and manifest bytes while adding release metadata and
  checksums. The coordinated package remains Linux/ARM64 with archive loading
  into each eligible node, `imagePullPolicy: Never`, system namespace
  `paas-system`, target namespaces
  `phase1-acceptance,phase1-secondary,operator-example`, and class `traefik`.
  This is not a proposal to publish a registry image or support other platforms.

## Locally tested release-tool contract

From `modules/operator/`, the implemented CLI is
`go run ./tools/release --mode prepare|verify|publish --package-dir ... --version ... --source-revision ...`.
The modes below are separate invocations, not a literal pipe expression.
The following development placeholders must be replaced with deliberately
selected values before use; these commands do not announce a version or prove
that a public release exists:

```sh
go run ./tools/release --mode prepare \
  --package-dir '<PACKAGE_DIR>' --version '<RELEASE_VERSION>' \
  --source-revision '<FULL_SOURCE_REVISION>'
go run ./tools/release --mode verify \
  --package-dir '<PACKAGE_DIR>' --version '<RELEASE_VERSION>' \
  --source-revision '<FULL_SOURCE_REVISION>'
```

`prepare` validates the Docker image archive, staged manifest, and original
metadata as one package: image reference/ID/platform, explicit source revision,
bootstrap/runtime consistency, and the fixed scope/class must agree. The source
must be a full lowercase Git commit object ID: 40 hex characters for SHA-1 or
64 for SHA-256. It is preserved exactly, without truncation or hash conversion,
in metadata, image references, image revision labels, and publication requests.
The image reference must be `paas-engine/operator:<SOURCE_REVISION>`.
It preserves original identity and tool
metadata, adds `release_version`, `target_namespaces`, and `ingress_class`, and
prepares `SHA256SUMS` for exactly `install.yaml`, `operator-image.tar`, and
`metadata.txt` in that order. Only those three regular, nonempty input files
are accepted; existing release outputs, symlinks, and extra files are rejected.
`verify` checks the complete four-file prepared package, hashes, and semantic identities
without publishing. Neither mode requires a GitHub token or authorizes cluster
access.

Only after separate publication authorization, the publisher invocation
is:

```sh
go run ./tools/release --mode publish \
  --package-dir '<PACKAGE_DIR>' --version '<RELEASE_VERSION>' \
  --source-revision '<FULL_SOURCE_REVISION>'
```

Provide credentials through `GITHUB_TOKEN` in the environment, never command-line
arguments or logs. `GITHUB_REPOSITORY` supplies the approved `owner/repo` target.
The CLI uses fixed GitHub API endpoints
(`https://api.github.com` and GitHub's `https://uploads.github.com` asset endpoint),
not a caller-selected API host.

Before mutation, `publish` must verify the prepared package and reject an
existing tag **or** release for the selected version rather than overwrite it.
Authenticated release-list pagination includes draft collisions; a failed or
indeterminate lookup refuses publication. After those absence checks, the client
atomically reserves a lightweight version tag with `POST /git/refs`, requiring
HTTP `201` and the exact ref, commit object type, and full source ID. A concurrent
tag collision or any invalid/failed creation response aborts; existing tags are
never adopted, overwritten, or deleted, even when they match the source.
The actual Git ref is read back before creating the draft, again after verifying
all asset bytes immediately before publication, and after publication before
reporting success. A release's `target_commitish` alone is not tag-target proof.
Create a draft targeting the explicit source revision, upload all four assets
(`install.yaml`, `operator-image.tar`, `metadata.txt`, `SHA256SUMS`), and verify
their uploaded bytes before changing `draft` to `false`. An upload or verification
failure after reservation may leave a tag and/or draft for authorized inspection.
Do not overwrite, delete, or retry blindly; inspect actual remote state and
obtain a recovery decision. No automatic retry, tag cleanup, or draft-cleanup
authority is implied.

Concurrency is serialized by selected version without cancellation. This does
not replace collision checks or grant publication approval. Only the publisher
job has `contents: write`, and only its publication step explicitly exports the
token to the release CLI.
No repository settings, environments, or review protections are created here.
If a request fails or its outcome is ambiguous (including the final publication
request), inspect the actual release/tag/assets before any retry. A lost final
response cannot prove that the release stayed private; the tool never reports
success from such a response and never automatically deletes or replaces it.
Ref reservation is atomic, but the multi-request release sequence is not atomic
across GitHub services. These checks cannot prevent an authorized external
administrator from moving a tag between or after requests; a failed postpublication
check may occur after a release became public. No immutable-ref repository setting
or protection against arbitrary subsequent administrative changes is claimed.

## Evidence required after authorized publication

1. Download all four assets anonymously from the actual pinned, version-specific
   GitHub release entrypoints into a fresh directory and check their hashes.
   Automatic signed asset redirects are acceptable; retain the stable GitHub
   entrypoints rather than expiring redirect URLs.
2. With separate cluster authorization, walk through the
   [user guide](operator.md) on a fresh approved cluster using those exact
   manifest/archive bytes: ARM64 node import, bootstrap then runtime, admission,
   and the nginx lifecycle with current-generation readiness and HTTP `200`
   through its Service/Ingress, including the default welcome page.
3. Only after successful evidence, insert and verify the actual pinned download
   addresses in the user guide and remove only warnings whose prerequisites
   have truly been satisfied. Record version/revision, asset hashes, commands,
   results, time, and remaining limitations outside the user guide.

Local preparation, successful CI, or a published draft alone does not satisfy
public-delivery acceptance. The current user-guide public-availability and
unvalidated-installation warnings must remain until their respective checks
actually pass.
