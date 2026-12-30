#!/usr/bin/env bash
# The write job runs this only after checking the registry content by digest.
# A lookup failure other than a missing manifest is not permission to tag.
set -euo pipefail

repo=ghcr.io/mirzawho/paas-engine-operator
commit=${GIT_COMMIT:?}
version=${VERSION:?}
digest=${INDEX_DIGEST:?}
[[ $commit =~ ^[0-9a-f]{64}$ && $version =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,58}$ && $digest =~ ^sha256:[0-9a-f]{64}$ ]]
tag=sha-$commit
if [[ $version != dev ]]; then tag=$version-$tag; fi
ref=$repo:$tag
image=$repo@$digest
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

scripts/release/verify-image.sh --image "$image" --commit "$commit" --version "$version" --registry-only > "$tmp/platforms"
while read -r arch manifest config; do
  expected=$(cat "$RUNNER_TEMP/native-$arch/config")
  if [[ $config != "$expected" ]]; then
    echo "Registry linux/$arch configuration $config differs from tested $expected" >&2
    exit 1
  fi
done < "$tmp/platforms"
expected=$(cat "$RUNNER_TEMP/native-amd64/index")
if [[ $digest != "$expected" ]]; then
  echo "Registry index $digest differs from tested $expected" >&2
  exit 1
fi

check_tag() {
  test "sha256:$(sha256sum "$tmp/tag" | cut -d' ' -f1)" = "$digest" ||
    { echo "Conflicting registry content at $ref" >&2; exit 1; }
}
if docker buildx imagetools inspect --raw "$ref" > "$tmp/tag" 2>"$tmp/error"; then
  check_tag
  echo "Reusing verified $ref"
else
  grep -Eiq 'manifest unknown|: not found$' "$tmp/error" ||
    { echo "Unable to establish absence of $ref" >&2; exit 1; }
  docker buildx imagetools create --prefer-index=false --tag "$ref" "$image"
  docker buildx imagetools inspect --raw "$ref" > "$tmp/tag"
  check_tag
fi
printf 'Registry readback verified for %s at %s\n' "$ref" "$image" | tee -a "$GITHUB_STEP_SUMMARY"
printf 'image=%s\n' "$image" >> "$GITHUB_OUTPUT"
run=$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT
jq -n --arg repo "$repo" --arg commit "$commit" --arg version "$version" --arg tag "$tag" \
  --arg digest "$digest" --arg run "$run" --rawfile platforms "$tmp/platforms" '
  ($platforms | split("\n") | map(select(length>0) | split(" "))) as $p |
  {schema:"paas-engine-image/v1",repositoryId:1514228696,sourceCommit:$commit,
   workflowRunUrl:$run,imageRepository:$repo,buildVersion:$version,tag:$tag,indexDigest:$digest,
   platformDigests:($p | map({key:("linux/"+.[0]),value:.[1]}) | from_entries),
   configDigests:($p | map({key:("linux/"+.[0]),value:.[2]}) | from_entries),
   tests:([{suite:"Product validation",result:"passed",runUrl:$run}] +
     ($p | map({suite:"Native image and workload tests",result:"passed",platform:("linux/"+.[0]),kubernetesVersion:"1.37.0",runUrl:$run})))}' \
  > "$RUNNER_TEMP/image-metadata.json"
