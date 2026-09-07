#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
repo=xxddccaa/nps
version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
tag="v$version"
commit=$(git rev-parse HEAD)
if [[ -n $(git status --porcelain) ]]; then printf 'Commit all source changes before publishing.\n' >&2; exit 1; fi
bash scripts/verify-assets.sh
if git rev-parse "$tag" >/dev/null 2>&1; then
  test "$(git rev-parse "$tag^{commit}")" = "$commit"
else
  git tag -a "$tag" -m "NPS/NPC $tag: fix receive queue close race"
fi
git push origin "$tag"
if gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  test "$(gh release view "$tag" --repo "$repo" --json isDraft --jq .isDraft)" = true
else
  gh release create "$tag" --repo "$repo" --verify-tag --draft --title "NPS/NPC $tag" --notes-file RELEASE_NOTES.md
fi
gh release upload "$tag" --repo "$repo" dist/*_client.tar.gz dist/*_server.tar.gz dist/BUILDINFO.txt dist/SHA256SUMS --clobber
verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
# The tag endpoint does not expose draft releases; use the resolved API URL.
release_api_url=$(gh release view "$tag" --repo "$repo" --json apiUrl --jq .apiUrl)
gh api "$release_api_url" --jq '.assets[] | [.name, (.digest // "")] | @tsv' > "$verify_dir/remote.tsv"
test "$(wc -l < "$verify_dir/remote.tsv")" -eq 36
while IFS=$'\t' read -r name digest; do
  test -f "dist/$name"
  expected=$(sha256sum "dist/$name")
  expected=${expected%% *}
  if [[ $digest == sha256:* ]]; then
    test "$digest" = "sha256:$expected"
  else
    gh release download "$tag" --repo "$repo" --pattern "$name" --dir "$verify_dir"
    actual=$(sha256sum "$verify_dir/$name")
    test "${actual%% *}" = "$expected"
  fi
done < "$verify_dir/remote.tsv"
gh release edit "$tag" --repo "$repo" --draft=false --latest
gh release view "$tag" --repo "$repo" --json url,tagName,isDraft,assets --jq '{url,tagName,isDraft,assets: (.assets|length)}'
