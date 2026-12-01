#!/usr/bin/env bash
# Refuses to build or publish a release from a source tree that is not releasable.
#
#   check-release-source.sh [<tag>]
#
# Without <tag> (pull requests, manual validation builds) only the tree itself is checked. With
# <tag> the run is a release, so the tag must equal v<VERSION> from lib/version/version.go, the
# notes must be for that version, and the commit must be on origin/main. All of that is cheap, and
# finding it out after a 10-minute multi-platform build is expensive.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
tag=${1:-}

fail() {
  printf 'check-release-source: %s\n' "$*" >&2
  exit 1
}

if [[ -n $(git status --porcelain) ]]; then
  fail "the working tree has uncommitted changes; commit them first"
fi

[[ -n $tag ]] || exit 0

version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
[[ -n $version ]] || fail "cannot read VERSION from lib/version/version.go"

[[ $tag == "v$version" ]] ||
  fail "tag $tag does not match lib/version/version.go (v$version); bump the version in code and push that commit first"

# Notes are the release body; a stale file would publish last release's text under this tag.
[[ -f RELEASE_NOTES.md ]] || fail "RELEASE_NOTES.md is missing"
[[ $(head -n 1 RELEASE_NOTES.md) == "# v$version" ]] ||
  fail "RELEASE_NOTES.md must start with '# v$version'; update it for this release"

commit=$(git rev-parse HEAD)
if existing=$(git rev-parse --verify --quiet "refs/tags/$tag^{commit}"); then
  [[ $existing == "$commit" ]] ||
    fail "tag $tag already exists on $existing, not on $commit; pick a new version instead of moving a published tag"
fi

git rev-parse --verify --quiet refs/remotes/origin/main >/dev/null ||
  fail "origin/main is not available; fetch it (checkout needs fetch-depth: 0)"
git merge-base --is-ancestor "$commit" refs/remotes/origin/main ||
  fail "$commit is not on origin/main; merge it before releasing"

printf 'Release source ok: %s at %s\n' "$tag" "$commit"
