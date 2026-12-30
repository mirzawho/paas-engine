#!/usr/bin/env bash
# Build the baseline from the reviewed local sources and the selected candidate.
set -euo pipefail

image= version= output=
while (($#)); do
  [[ $# -ge 2 && -n $2 ]] || { echo 'Missing bundle argument' >&2; exit 2; }
  case $1 in
    --image) image=$2 ;;
    --version) version=$2 ;;
    --output) output=$2 ;;
    *) echo 'Expected --image, --version and --output' >&2; exit 2 ;;
  esac
  shift 2
done
repo=ghcr.io/mirzawho/paas-engine-operator
[[ $image == "$repo@"* && ${image#*@} =~ ^sha256:[0-9a-f]{64}$ &&
   $version =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,58}$ && -n $output ]] ||
  { echo 'Expected a digest-pinned Operator, version and output path' >&2; exit 2; }
[[ ! -L $output && ( ! -e $output || -f $output ) ]] || { echo 'Expected a regular output file' >&2; exit 2; }

root=$(cd "$(dirname "$0")/../.." && pwd)
mod="$root/modules/operator"
record=$mod/config/default/candidate.json
source=$(jq -er '.sourceCommit | select(test("^[0-9a-f]{64}$"))' "$record")
jq -e --arg image "$image" --arg version "$version" '
  (.imageRepository + "@" + .indexDigest) == $image and .buildVersion == $version
' "$record" >/dev/null || { echo 'Image or version differs from the verified candidate' >&2; exit 1; }
git -C "$root" merge-base --is-ancestor 91f4be0907a3bc7ed026cd688801a6fcfcf2ef2b1bbe50518a84f7bb48240b18 "$source"
git -C "$root" merge-base --is-ancestor "$source" HEAD
git -C "$mod" diff --quiet "$source" HEAD -- Dockerfile .dockerignore go.mod go.sum api internal cmd/manager ||
  { echo 'Operator source changed since the verified build' >&2; exit 1; }
[[ -z $(git -C "$mod" status --porcelain --untracked-files=all --ignored=matching -- \
  Dockerfile .dockerignore go.mod go.sum api internal cmd/manager Makefile config) ]] ||
  { echo 'Bundle inputs must match the checkout' >&2; exit 1; }

# Regenerate in isolation. Never repair drift in the source checkout or output.
parent=$(dirname -- "$output")
mkdir -p -- "$parent"
tmp=$(mktemp -d "$parent/.bundle.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
git -C "$root" archive HEAD modules/operator | tar -xf - -C "$tmp"
copy=$tmp/modules/operator
make -s -C "$copy" GIT_COMMIT="$source" COMMIT_DATE=unused SOURCE_DATE_EPOCH=0 generate manifests
for file in api/v1alpha1/zz_generated.deepcopy.go config/crd/bases config/rbac/role.yaml config/rbac/system/role.yaml; do
  diff -qr "$mod/$file" "$copy/$file" || { echo "Generated drift in $file" >&2; exit 1; }
done
make -s -C "$mod" render-bundle > "$tmp/rendered"
python3 - "$tmp/rendered" "$tmp/install.yaml" "$image" "$version" "$source" <<'PY'
import json
import sys
from pathlib import Path

import yaml

raw, output, image, version, source = sys.argv[1:]
ns = 'paas-engine-system'
manager = 'paas-engine-operator'
webhook = 'paas-engine-webhook'
expected = {
    ('Namespace', ns), ('ServiceAccount', manager),
    ('CustomResourceDefinition', 'applications.paas.mhmirzaei.ir'),
    ('CustomResourceDefinition', 'applicationcontrols.paas.mhmirzaei.ir'),
    ('ClusterRole', manager), ('ClusterRole', manager + '-system'),
    ('ClusterRoleBinding', manager), ('RoleBinding', manager + '-system'),
    ('ConfigMap', 'paas-engine-admission'), ('Service', webhook), ('Deployment', manager),
}
objects = list(yaml.safe_load_all(Path(raw).read_text()))
resources = {(obj['kind'], obj['metadata']['name']): obj for obj in objects}
if len(objects) != len(expected) or resources.keys() != expected:
    raise SystemExit('Unexpected or duplicate installation resources')
for (kind, name), obj in resources.items():
    namespace = ns if kind in {'ServiceAccount', 'RoleBinding', 'Deployment', 'Service', 'ConfigMap'} else None
    if obj['metadata'].get('namespace') != namespace:
        raise SystemExit(f'Incorrect namespace for {kind}/{name}')
    if kind in {'RoleBinding', 'ClusterRoleBinding'}:
        if obj['subjects'] != [{'kind': 'ServiceAccount', 'name': manager, 'namespace': ns}] or obj['roleRef']['name'] != name:
            raise SystemExit('Incorrect binding')
    if kind == 'ClusterRole':
        if any('*' in values for rule in obj['rules'] for values in rule.values()):
            raise SystemExit('Wildcard RBAC')
    if kind == 'CustomResourceDefinition' and obj['spec']['scope'] != 'Namespaced':
        raise SystemExit('Expected namespaced CRDs')
    print(f'{kind}/{name}')
deployment = resources['Deployment', manager]
pod = deployment['spec']['template']['spec']
containers = pod['containers']
if deployment['spec']['replicas'] != 1 or pod['serviceAccountName'] != manager or len(containers) != 1 or containers[0]['name'] != 'manager':
    raise SystemExit('Unexpected manager configuration')
containers[0]['image'] = image
deployment['metadata']['annotations'] = {
    'paas.mhmirzaei.ir/image-source': source, 'paas.mhmirzaei.ir/image-version': version,
}
service = resources['Service', webhook]['spec']
policy = json.loads(resources['ConfigMap', 'paas-engine-admission']['data']['registration.json'])
rule, = policy['webhooks']
if not service['publishNotReadyAddresses'] or service['selector'] != deployment['spec']['selector']['matchLabels'] or (
    rule['failurePolicy'] != 'Fail' or rule['clientConfig'] != {
        'service': {'name': webhook, 'namespace': ns, 'port': 443, 'path': '/validate'}
    }
):
    raise SystemExit('Unsafe admission bootstrap')
text = yaml.safe_dump_all(objects, sort_keys=True, explicit_start=True)
if list(yaml.safe_load_all(text)) != objects:
    raise SystemExit('Invalid manifest round trip')
Path(output).write_text('# Installation only. Follow the staged admission procedure. Never delete this file as an uninstall.\n' + text)
print(f'Image {image} source {source} version {version}')
PY
mv -f -- "$tmp/install.yaml" "$output"
printf 'Wrote %s\n' "$output"
