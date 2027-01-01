# Verify that every named native test is present exactly once.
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
