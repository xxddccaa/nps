#!/usr/bin/env bash
# Tests for the release shell scripts. They use a fake `gh` and synthetic archives, so they
# finish in seconds and never touch the network or the real dist/ directory.
set -uo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp_root=$(mktemp -d)
trap 'rm -rf "$tmp_root"' EXIT
failures=0
total=0

die() {
  printf '    %s\n' "$*" >&2
  exit 1
}

# run <cmd...>: capture combined output and the exit status for the assertions below.
run() {
  output=$("$@" 2>&1)
  status=$?
}

assert_ok() { [[ $status -eq 0 ]] || die "expected success, got exit $status: $output"; }
assert_fails() { [[ $status -ne 0 ]] || die "expected a failure, but it succeeded: $output"; }
assert_contains() { grep -qF -- "$1" <<< "$output" || die "output lacks \"$1\": $output"; }

# Each test runs in its own subshell and directory so one failure cannot leak into the next.
run_test() {
  local name=$1
  total=$((total + 1))
  local dir="$tmp_root/$name"
  mkdir -p "$dir"
  if (cd "$dir" && "$name"); then
    printf 'ok   %s\n' "$name"
  else
    printf 'FAIL %s\n' "$name" >&2
    failures=$((failures + 1))
  fi
}

# --- build.assets.sh ---------------------------------------------------------

test_build_rejects_unknown_target_before_building() {
  run bash "$root/build.assets.sh" linux_amd64 no_such_target
  assert_fails
  assert_contains "Unknown target: no_such_target"
  # A typo in the last argument must not cost a long build of the earlier ones.
  [[ -z $(find "$root/dist" -maxdepth 1 -name '*.tar.gz' -newer "$tmp_root" 2>/dev/null) ]] ||
    die "archives were built before the target list was validated"
}

# --- runner ------------------------------------------------------------------

tests=$(declare -F | awk '{print $3}' | grep '^test_' || true)
for name in $tests; do
  run_test "$name"
done

printf '\n%d tests, %d failed\n' "$total" "$failures"
[[ $failures -eq 0 ]]
