# Helpers for the native image and historical bundle tests. Run from modules/operator.
verify_bundle() {
  local snapshot=../../scripts/candidates/s02
  python3 ../../scripts/release/verify-s02.py || return 1
  jq -e --arg image "${IMAGE:?}" --arg source "${GIT_COMMIT:?}" --arg version "${VERSION:?}" \
    --arg checksum "${INSTALL_SHA256:?}" --slurpfile selected config/default/candidate.json '
      .sourceCommit == $source and .buildVersion == $version and
      (.imageRepository + "@" + .indexDigest) == $image and .bundle.sha256 == $checksum and
      $selected == [{sourceCommit, imageRepository, indexDigest, buildVersion, workflowRunUrl}]
    ' "$snapshot/candidate.json" >/dev/null || return 1
  cmp "${INSTALL_FILE:?}" "$snapshot/install.yaml" || return 1
  # The legacy snapshot must never be paired with a changed Operator or schema.
  git diff --quiet "$GIT_COMMIT" HEAD -- Dockerfile .dockerignore go.mod go.sum api internal cmd/manager ||
    return 1
  local source
  source=$(jq -er .bundle.sourceCommit "$snapshot/candidate.json") || return 1
  git diff --quiet "$source" HEAD -- config ':(exclude)*.md' || return 1
}

verify_tests() {
  local suite=$1 output expected selected
  output=$(GOTOOLCHAIN=go1.27.5 go test -tags=e2e ./tests/e2e -list "^($suite)$") || return 1
  expected=$(tr '|' '\n' <<<"$suite" | sort)
  selected=$(grep -E "^($suite)$" <<<"$output" | sort)
  if [[ $selected != "$expected" ]]; then
    echo "Missing or duplicate tests for $suite" >&2
    return 1
  fi
}
