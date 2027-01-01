# Operator candidate images

The corrected S02 image and bundle are verified. Installer verification and human acceptance are pending. Keep the earlier image, installer and snapshot available by their original identities. The [published image run](https://github.com/mirzawho/paas-engine/actions/runs/52782599394) and [bundle installation run](https://github.com/mirzawho/paas-engine/actions/runs/52799095340) record separate steps for the earlier candidate.

[Operator image](../../../.github/workflows/operator-image.yml) tests pull requests with read-only repository access. [Publish Operator candidate](../../../.github/workflows/operator-publish.yml) calls the same tests and requires an explicit dispatch on protected main with the full current commit. Both check the exact checkout. Publication also requires current main and ancestry from the [lifecycle implementation](https://github.com/mirzawho/paas-engine/commit/91f4be0907a3bc7ed026cd688801a6fcfcf2ef2b1bbe50518a84f7bb48240b18). The repository maintainers review and pin action upgrades in a pull request before they reach that workflow.

Keep repository write access limited to trusted maintainers and accept untrusted contributions from forks with read-only tokens. A writer can change workflows on a branch and request token permissions. The default read setting alone cannot restrict a hostile repository writer. Keep fork write tokens disabled.

The publication job uses the run's short-lived GitHub token with package write access. The destination is `ghcr.io/mirzawho/paas-engine-operator`. Check that the package is linked to `mirzawho/paas-engine` and that the repository can write it. A new package can be private. The owner must explicitly decide any permanent change to public visibility. Public installation requires an anonymous pull on both native platforms.

## Native S02 evaluation candidate

The [protected main runtime](https://github.com/mirzawho/paas-engine/commit/6cc7d2790b524b373ab0c3d5899eb5e0711135edf877c9e5b6fb5bb99712afc6) built the `dev` image in [publication attempt 1](https://github.com/mirzawho/paas-engine/actions/runs/53196124133/attempts/1). The two native builds passed the workload suite. The publisher matched the OCI index and both platform configurations to the tested builds. Separate jobs pulled the public digest anonymously and checked the embedded revision, build time, version and architecture before exercising the published image.

```text
ghcr.io/mirzawho/paas-engine-operator@sha256:6d3f5fd847eb910a6dfaed144abe30a737c7e976e9699ff874801f00c95520dd
```

| Linux platform | Manifest digest | Configuration digest |
| --- | --- | --- |
| amd64 | `sha256:aad3dfad76d2b80dd66c84efa5f187f93baff2262950b2c781a003aeb8e47ffc` | `sha256:461a506b90b28bcb17c9f774efd08d607e66763f406abcc320bf5629452988b3` |
| arm64 | `sha256:c35ee18b57f33e0cd4c9c1f97deeb9d8bb3f26bb82bb95d3f8b02b1c14a36641` | `sha256:197e3be1375c57ad67bf010610b6beeae50bfaaeabc57eb081346db1b5cdc38b` |

The [bundle source](https://github.com/mirzawho/paas-engine/commit/b409fa3d8cdb35a8d0e7bdde89a7fc1688f4134056e5aac9ac34df4bc3b550f7) selected that image. [Bundle attempt 1](https://github.com/mirzawho/paas-engine/actions/runs/53203326267/attempts/1) rendered the installation twice with identical bytes. The ten objects include one Application CRD with status and scale, the namespace, service account, access rules, manager, Service and inactive admission template. The installer supplies the serving credentials and enables fail-closed admission after checking trust.

The [immutable snapshot](https://github.com/mirzawho/paas-engine/commit/2549affc9afd22c4b756d52df3277d499acd0ad0ef8d19383bca636f1b159087) contains both reviewed files. Verify the SHA-256 values against these independent pins before use.

- [install.yaml](https://raw.githubusercontent.com/mirzawho/paas-engine/2549affc9afd22c4b756d52df3277d499acd0ad0ef8d19383bca636f1b159087/scripts/candidates/s02-native/install.yaml) · `c55847ed1c27d9a3a548a9aea3865ec755dfc8a4041cde88b435e4ee2f78b414`
- [candidate.json](https://raw.githubusercontent.com/mirzawho/paas-engine/2549affc9afd22c4b756d52df3277d499acd0ad0ef8d19383bca636f1b159087/scripts/candidates/s02-native/candidate.json) · `b25be546d0a167cc91b31423898057ddef1acc9092b515c41815d1a6b9d00905`

Both published-image jobs and both exact-bundle jobs used fresh kind 1.37.0 clusters. Each passed 21 tests and two subtests, including native scale through 2, 3, 0 and 1, endpoint drain, retained Service identity, HTTP recovery, fail-closed admission, ownership and RBAC. The original local image runs and the historical snapshot have separate evidence. The actual manager image IDs for the published image and the bundle are recorded in the snapshot metadata.

The installer switch is pending under [#159](https://github.com/mirzawho/paas-engine/issues/159). The [human acceptance checkpoint](https://github.com/mirzawho/paas-engine/issues/3) remains open.

## Fixed evaluation snapshot

**Historical evidence.** These identities cover the earlier two-CRD evaluation only. The protected lifecycle and mandatory writer groups were superseded by the [S02 correction](../yellow-paper.md#application-lifecycle).

The [reviewed evaluation installer](https://raw.githubusercontent.com/mirzawho/paas-engine/c0771e9dceb370fd9ab86d411f93c2f76a259a89c2d5b98646b780dadb128ec3/scripts/install.sh) comes from [the merged installer revision](https://github.com/mirzawho/paas-engine/commit/c0771e9dceb370fd9ab86d411f93c2f76a259a89c2d5b98646b780dadb128ec3). Verify the SHA-256 values against a trusted copy of this record before execution. The [installation guide at the evidence revision](https://github.com/mirzawho/paas-engine/blob/dab50685b751a02926def0c9a1fc71be88e78d32d86921aef83a54fd25298030/docs/guides/en/installation.md#get-the-bundle) includes both downloads.

- `scripts/install.sh` · `d55e6c196591207a0440ad6ec122bac38d04d91e01845f835251b448a021f2ef`
- `modules/operator/config/samples/application_minimal.yaml` · `8db49accfeb4028e01b840ad14306c9aada8c353d030754a7df0583b0816fb19`

The script verifies the bundle and metadata independently of these two outer checks. The immutable links identify the reviewed historical bytes. The original [image metadata artifact](https://github.com/mirzawho/paas-engine/actions/runs/52782599394/artifacts/18255334127) and [bundle artifact](https://github.com/mirzawho/paas-engine/actions/runs/52799095340/artifacts/18259119679) are historical CI evidence and can expire.

The [generated bundle](https://raw.githubusercontent.com/mirzawho/paas-engine/4f4007e0d03f5a6330bdfaa8d79acb2f1b08f7707b18f12ae0a57d1bf4e479e3/scripts/candidates/s02/install.yaml) and [provenance](https://raw.githubusercontent.com/mirzawho/paas-engine/4f4007e0d03f5a6330bdfaa8d79acb2f1b08f7707b18f12ae0a57d1bf4e479e3/scripts/candidates/s02/candidate.json) preserve the reviewed evaluation candidate beyond the lifetime of the Actions artifacts. The snapshot is a distribution copy. The [bundle generator](https://github.com/mirzawho/paas-engine/blob/038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9/scripts/release/build-bundle.sh) and [selected image](https://github.com/mirzawho/paas-engine/blob/038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9/modules/operator/config/default/candidate.json) at the source revision define that bundle.

The bundle came from [source 038cb1a](https://github.com/mirzawho/paas-engine/commit/038cb1a70a9587f49d6cbd0513fdde480d3db8225d5d22bdf2b3f2a533968ef9). Both independent renders matched the extracted artifact byte for byte. The SHA-256 of `install.yaml` is `b70f13c64574e3bc521439e534bce4abe84016878459fcf45938012a5553d667`. The bundle contains the inactive policy template and no serving Secret or live registration. The earlier guide describes the admission and access checks for that snapshot.

The SHA-256 of `candidate.json` is `940dc4413c5e0ab295f85d84d8b2a0e37e8dceedf0f20daa03b6ca2a98d0d985`. Use the full reviewed snapshot commit for both downloads. The source link above identifies the generator revision. The [snapshot check](../../../scripts/release/verify-s02.py) compares both files to fixed independent hashes during `make check`. A checksum served with an untrusted download cannot authenticate its publisher. The [evaluation decision](adr/0004-evaluation-installer.md) describes separate verification of the executable. Future bundles can evolve independently. The [release assets](https://github.com/mirzawho/paas-engine/issues/68) and [release installer](https://github.com/mirzawho/paas-engine/issues/69) will replace this evaluation path.

## Identity and evidence

For the historical evaluation, the public provenance record binds the `dev` build to `b389d3d5203b94748758db5dfb1c67d8f9bdf37736c26a63886a2ef631ee86f6`. Check the Pod image against this exact reference.

```text
ghcr.io/mirzawho/paas-engine-operator@sha256:0be5cb0baf0d26daa2e8721d0ea7c58d1328ffb66c31a40c44aaee425a7f0774
```

Compare the runtime image ID with the index or the corresponding `platformDigests` or `configDigests` entry for the node's architecture in the verified provenance. The following workflow details describe maintainer verification for a candidate.

The [Operator Makefile](../../../modules/operator/Makefile) validates the source, version and UTC commit timestamp. The default `dev` build uses `sha-<fullsha>`. A named build uses `<buildVersion>-sha-<fullsha>`. Use a tag-compatible version of up to 59 characters starting with a letter or digit. A change to the embedded version requires a separate identity.

The workflow requires product validation and both native Linux image and workload jobs. The Docker, OCI archive and registry exporters normalize file timestamps to the commit timestamp. The archive must agree with the tested image configuration IDs for both architectures before the writer starts. It uploads content by digest, compares registry bytes with the tested OCI index and native image configuration IDs, then checks the tag. A different digest or an ambiguous lookup fails. It verifies the tag again after creation. Runs for the same commit are serialized. Consumers must pin the verified index digest because registry tags can be changed outside this workflow.

Download `image-metadata.json` from the exact successful run's `operator-image-<sha>-<attempt>` artifact. Check the source, build version, index, platform descriptors, job results and run URL. The artifact records build and registry evidence. Confirm the separate published-image jobs also passed before using the candidate. They pull anonymously and exercise the real image in fresh disposable clusters. No release is created.

From a full checkout, use the downloaded metadata and a disposable native Linux Docker environment with Bash, jq, sha256sum and Buildx.

```bash
metadata=./image-metadata.json
scripts/release/verify-image.sh \
  --image "$(jq -er '.imageRepository + "@" + .indexDigest' "$metadata")" \
  --commit "$(jq -er .sourceCommit "$metadata")" \
  --version "$(jq -er .buildVersion "$metadata")"
```

## Recover an interrupted run

1. Inspect the failed job and the registry readback in the run summary. A pushed digest alone does not establish a successful candidate.
2. If the tag exists, compare its raw index digest, platform descriptors, source and version with the recorded result. Stop on a mismatch. For access errors, check package linkage, Actions permissions and visibility first.
3. For the same protected main commit and version, dispatch the full workflow again. It checks the existing tag before reuse and reconstructs the metadata. A missing test record or artifact cannot be substituted with a guessed value. If main advanced, review the new source as a separate candidate.
4. To exercise interrupted publication, use the same validated inputs with `simulateUploadFailure` set to true. Expect a failed run after readback and before upload. Repeat with false and verify reuse, the new artifact and both published-image jobs.
