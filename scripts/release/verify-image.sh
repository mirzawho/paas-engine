#!/usr/bin/env bash
# Verify one immutable image. The publishing job uses --registry-only; the
# normal path deliberately starts with an empty Docker credential directory.
set -euo pipefail

repo=ghcr.io/mirzawho/paas-engine-operator
image= commit= version=dev registry_only=false
while (($#)); do
  case $1 in
    --image) image=$2; shift 2 ;;
    --commit) commit=$2; shift 2 ;;
    --version) version=$2; shift 2 ;;
    --registry-only) registry_only=true; shift ;;
    *) echo "Unexpected option" >&2; exit 2 ;;
  esac
done
[[ $image == "$repo@"* && ${image#*@} =~ ^sha256:[0-9a-f]{64}$ && $commit =~ ^[0-9a-f]{64}$ && $version =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,58}$ ]] ||
  { echo 'Expected the Operator repository, full digest, commit and valid build version' >&2; exit 2; }
cd "$(dirname "$0")/../.."
git merge-base --is-ancestor 91f4be0907a3bc7ed026cd688801a6fcfcf2ef2b1bbe50518a84f7bb48240b18 "$commit"
date=$(TZ=UTC git show -s --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ "$commit")
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
if ! $registry_only; then
  export DOCKER_CONFIG=$tmp/config
  mkdir "$DOCKER_CONFIG"
fi

read_manifest() {
  local digest=$1
  docker buildx imagetools inspect --raw "$repo@$digest" > "$tmp/manifest"
  printf '%s  %s\n' "${digest#sha256:}" "$tmp/manifest" | sha256sum -c - >&2
}

index=${image#*@}
read_manifest "$index"
jq -e '
  .schemaVersion == 2 and .mediaType == "application/vnd.oci.image.index.v1+json" and
  (.manifests | length == 2 and
    (map(.platform.architecture) | sort) == ["amd64","arm64"] and
    (map(.digest) | unique | length) == 2 and
    all(.[]; .platform.os == "linux" and .mediaType == "application/vnd.oci.image.manifest.v1+json"
      and (.digest | test("^sha256:[0-9a-f]{64}$"))))
' "$tmp/manifest" >/dev/null
cp "$tmp/manifest" "$tmp/index"
for arch in amd64 arm64; do
  digest=$(jq -er --arg arch "$arch" '.manifests[] | select(.platform.architecture==$arch) | .digest' "$tmp/index")
  read_manifest "$digest"
  config=$(jq -er '.config.digest | select(test("^sha256:[0-9a-f]{64}$"))' "$tmp/manifest")
  docker buildx imagetools inspect "$repo@$digest" --format '{{json .Image}}' |
    jq -e --arg sha "$commit" --arg version "$version" --arg date "$date" --arg arch "$arch" '
      .architecture == $arch and .os == "linux" and .config.User == "65532:65532" and
      .config.Entrypoint == ["/manager"] and
      (.config.Labels | .["org.opencontainers.image.source"] == "https://github.com/mirzawho/paas-engine" and
        .["org.opencontainers.image.revision"] == $sha and .["org.opencontainers.image.version"] == $version and
        .["org.opencontainers.image.created"] == $date and .["org.opencontainers.image.licenses"] == "Apache-2.0")' >/dev/null
  printf '%s %s %s\n' "$arch" "$digest" "$config"
done

if ! $registry_only; then
  arch=$(docker version -f '{{.Server.Arch}}')
  case $arch in amd64|arm64) ;; *) echo 'Unsupported native architecture' >&2; exit 1 ;; esac
  docker pull --platform "linux/$arch" "$image"
  digest=$(jq -er --arg arch "$arch" '.manifests[] | select(.platform.architecture==$arch) | .digest' "$tmp/index")
  read_manifest "$digest"
  test "$(docker image inspect -f '{{.Id}}' "$image")" = "$(jq -er .config.digest "$tmp/manifest")"
  docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges "$image" --version |
    jq -e --arg sha "$commit" --arg version "$version" --arg date "$date" --arg arch "$arch" '
      .gitCommit == $sha and .version == $version and .buildDate == $date and .arch == $arch and
      .os == "linux" and .goVersion == "go1.27.5"'
  echo "Anonymous pull and native version verified on linux/$arch"
fi
