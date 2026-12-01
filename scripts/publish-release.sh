#!/usr/bin/env bash
# Publishes the assembled dist/ as a GitHub release.
#
#   publish-release.sh <tag>
#
# Safe to re-run after any failure: nothing becomes public until every asset is uploaded and every
# remote digest matches, and a release that is already public is never modified.
#
# Order matters:
#   1. verify the source and the local artifacts          (nothing remote has been touched yet)
#   2. push the tag                                       (create --verify-tag needs it on the remote)
#   3. create the release as a draft, upload with --clobber so a re-run replaces partial uploads
#   4. compare every remote asset with the local file
#   5. publish; this is the only step that makes the release visible
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
repo=${GITHUB_REPOSITORY:-xxddccaa/nps}
tag=${1:?usage: publish-release.sh <tag>}

fail() {
  printf 'publish-release: %s\n' "$*" >&2
  exit 1
}

bash scripts/check-release-source.sh "$tag"
bash scripts/verify-assets.sh

# 34 CLI archives + 2 GUI zips + BUILDINFO.txt + SHA256SUMS. The GUI updater downloads the zip and
# checks it against SHA256SUMS, so both names are part of the release contract.
expected_assets=38

require_draft() {
  local draft
  draft=$(gh release view "$tag" --repo "$repo" --json isDraft --jq .isDraft) || fail "cannot confirm $tag is a draft"
  [[ $draft == true ]] ||
    fail "release $tag is already published; refusing to modify it. Publish a new version instead"
}

if gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  require_draft
fi

if ! git rev-parse --verify --quiet "refs/tags/$tag" >/dev/null; then
  # An annotated tag records a tagger. Setting it here, per command, keeps the script working on a
  # runner or a machine with no git identity without touching anyone's configuration.
  git -c user.name="${GIT_TAGGER_NAME:-github-actions[bot]}" \
    -c user.email="${GIT_TAGGER_EMAIL:-41898282+github-actions[bot]@users.noreply.github.com}" \
    tag -a "$tag" -m "NPS/NPC $tag"
fi
git push origin "refs/tags/$tag"

if ! gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  gh release create "$tag" --repo "$repo" --verify-tag --draft --title "NPS/NPC $tag" --notes-file RELEASE_NOTES.md
fi

require_draft
gh release upload "$tag" --repo "$repo" dist/*_client.tar.gz dist/*_server.tar.gz dist/npc-gui-*.zip dist/BUILDINFO.txt dist/SHA256SUMS --clobber

verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
# The tag endpoint does not expose draft releases; use the resolved API URL.
release_api_url=$(gh release view "$tag" --repo "$repo" --json apiUrl --jq .apiUrl)
gh api "$release_api_url" --jq '.assets[] | [.name, (.digest // "")] | @tsv' > "$verify_dir/remote.tsv"

[[ $(wc -l < "$verify_dir/remote.tsv" | tr -d ' ') -eq $expected_assets ]] ||
  fail "the release has $(wc -l < "$verify_dir/remote.tsv" | tr -d ' ') assets, expected $expected_assets"
for required in npc-gui-windows-amd64.zip npc-gui-windows-arm64.zip SHA256SUMS; do
  cut -f1 "$verify_dir/remote.tsv" | grep -qx "$required" || fail "the release has no $required"
done

while IFS=$'\t' read -r name digest; do
  [[ -f dist/$name ]] || fail "the release has $name, which is not in dist/"
  expected=$(sha256sum "dist/$name")
  expected=${expected%% *}
  if [[ $digest == sha256:* ]]; then
    [[ $digest == "sha256:$expected" ]] || fail "digest of $name on GitHub differs from the local file"
  else
    # Older API responses carry no digest, so compare the downloaded bytes instead.
    gh release download "$tag" --repo "$repo" --pattern "$name" --dir "$verify_dir"
    actual=$(sha256sum "$verify_dir/$name")
    [[ ${actual%% *} == "$expected" ]] || fail "content of $name on GitHub differs from the local file"
  fi
done < "$verify_dir/remote.tsv"

gh release edit "$tag" --repo "$repo" --draft=false --latest
gh release view "$tag" --repo "$repo" --json url,tagName,isDraft,assets --jq '{url,tagName,isDraft,assets: (.assets|length)}'
