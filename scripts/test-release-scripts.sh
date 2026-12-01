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

# --- fixtures ----------------------------------------------------------------

version=9.9.9

# make_repo <dir>: a git repo holding only what the release scripts read, so tests never
# touch the real working tree or its dist/.
make_repo() {
  local dir=$1 script
  mkdir -p "$dir/lib/version" "$dir/scripts"
  printf 'package version\n\nconst VERSION = "%s"\n' "$version" > "$dir/lib/version/version.go"
  printf '# v%s\n\nnotes\n' "$version" > "$dir/RELEASE_NOTES.md"
  printf '/dist/\n' > "$dir/.gitignore"
  cp "$root/build.assets.sh" "$dir/"
  for script in assemble-release.sh check-release-source.sh publish-release.sh; do
    if [[ -f $root/scripts/$script ]]; then cp "$root/scripts/$script" "$dir/scripts/"; fi
  done
  (cd "$dir" && git init -q -b main && git add -A &&
    git -c user.name=t -c user.email=t@example.test commit -q -m init)
}

# --- build.assets.sh ---------------------------------------------------------

test_build_lists_every_target() {
  make_repo repo
  run bash repo/build.assets.sh --list
  assert_ok
  assert_contains "linux_amd64"
  assert_contains "darwin_arm64"
  assert_contains "gui_windows_amd64"
  assert_contains "gui_windows_arm64"
  [[ $(printf '%s\n' "$output" | wc -l) -eq 19 ]] || die "expected 19 targets, got: $output"
  [[ ! -e repo/dist ]] || die "--list must not create dist/"
}

test_build_rejects_unknown_target_before_building() {
  make_repo repo
  run bash repo/build.assets.sh linux_amd64 no_such_target
  assert_fails
  assert_contains "Unknown target: no_such_target"
  # A typo in the last argument must not cost a long build of the earlier ones.
  [[ ! -e repo/dist ]] || die "dist/ was created before the target list was validated"
}

# --- runner ------------------------------------------------------------------

tests=$(declare -F | awk '{print $3}' | grep '^test_' || true)
for name in $tests; do
  run_test "$name"
done

printf '\n%d tests, %d failed\n' "$total" "$failures"
[[ $failures -eq 0 ]]
