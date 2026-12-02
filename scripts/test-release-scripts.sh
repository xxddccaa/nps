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

# stub_go: a `go` that "compiles" by writing a file, so build.assets.sh runs its real job
# scheduling and checksum steps without a toolchain. STUB_FAIL_ARCH makes one GOARCH fail.
stub_go() {
  mkdir -p stubs
  cat > stubs/go <<'EOF'
#!/bin/bash
case $1 in
  version) echo "go version go1.24.9 stub/stub" ;;
  build)
    if [[ -n ${STUB_FAIL_ARCH:-} && $GOARCH == "$STUB_FAIL_ARCH" ]]; then exit 1; fi
    while [[ $# -gt 0 ]]; do
      if [[ $1 == -o ]]; then printf 'stub binary' > "$2"; fi
      shift
    done
    ;;
esac
EOF
  chmod +x stubs/go
}

# /bin/bash is 3.2 on macOS, which aborts on expanding an empty array under `set -u`; the build
# loop empties its job list after every second target, so an even selection used to die before
# BUILDINFO.txt and SHA256SUMS were written.
test_build_finishes_for_even_and_odd_selections() {
  local selection
  make_repo repo
  stub_go
  cp "$root/LICENSE" repo/LICENSE
  for selection in "linux_amd64 linux_386" "linux_amd64 linux_386 linux_arm64" "linux_amd64 linux_386 linux_arm64 linux_mips"; do
    rm -rf repo/dist
    # shellcheck disable=SC2086
    PATH="$PWD/stubs:$PATH" run /bin/bash repo/build.assets.sh $selection
    assert_ok
    grep -qx "selection=${selection// /,}" repo/dist/BUILDINFO.txt || die "BUILDINFO.txt missing for: $selection"
    [[ $(ls repo/dist/*.tar.gz | wc -l) -eq $(($(wc -w <<< "$selection") * 2)) ]] || die "wrong archive count for: $selection"
    (cd repo/dist && sha256sum -c SHA256SUMS >/dev/null) || die "SHA256SUMS missing or wrong for: $selection"
    grep -q BUILDINFO.txt repo/dist/SHA256SUMS || die "BUILDINFO.txt not listed in SHA256SUMS for: $selection"
  done
}

test_build_fails_when_a_background_build_fails() {
  local case_ selection fail_arch
  make_repo repo
  stub_go
  cp "$root/LICENSE" repo/LICENSE
  # The script builds in its own target order (linux_amd64, linux_386, ..., linux_arm64, linux_mips),
  # two at a time: the failing target is the second of a pair in the first case and the lone
  # trailing job, waited for after the loop, in the second.
  for case_ in "386:linux_amd64 linux_386" "mips:linux_amd64 linux_arm64 linux_mips"; do
    fail_arch=${case_%%:*}
    selection=${case_#*:}
    rm -rf repo/dist
    # shellcheck disable=SC2086
    STUB_FAIL_ARCH=$fail_arch PATH="$PWD/stubs:$PATH" run /bin/bash repo/build.assets.sh $selection
    assert_fails
    [[ ! -e repo/dist/BUILDINFO.txt ]] || die "BUILDINFO.txt was written although a build failed: $selection"
  done
}

test_gui_archive_contract() {
  local commit wails_version description metadata setting
  commit=$(git -C "$root" rev-parse HEAD)
  wails_version=$(awk '$1=="github.com/wailsapp/wails/v3" {print $2; exit}' "$root/cmd/npc/npc-gui/go.mod")
  metadata=$(printf '\tdep\tgithub.com/wailsapp/wails/v3\t%s\th1:example\n' "$wails_version"; printf '\tbuild\t%s\n' GOOS=windows GOARCH=amd64 CGO_ENABLED=0 -tags=production "vcs.revision=$commit" vcs.modified=false)
  go() { printf '%s\n' "$GUI_META"; }
  file() { printf '%s\n' "$GUI_DESC"; }
  export -f go file
  export GUI_META="$metadata" GUI_DESC=''
  cp "$root/LICENSE" LICENSE
  printf 'fixture' > npc-gui.exe
  zip -q gui.zip npc-gui.exe LICENSE || die 'cannot make GUI fixture'
  local checker=(bash "$root/scripts/verify-gui-archive.sh" amd64 "$PWD/gui.zip")
  for description in 'PE32+ executable (GUI) x86-64, for MS Windows' 'PE32+ executable for MS Windows 6.01 (GUI), x86-64, 9 sections'; do
    GUI_DESC=$description run "${checker[@]}"
    assert_ok
  done
  for description in 'PE32 executable (GUI) Intel 80386' 'PE32+ executable for MS Windows 6.01 (console), x86-64'; do
    GUI_DESC=$description run "${checker[@]}"
    assert_fails; assert_contains 'expected a PE32+ GUI executable'
  done
  GUI_DESC='PE32+ executable (GUI) x86-64, for MS Windows'
  for setting in GOOS=windows GOARCH=amd64 CGO_ENABLED=0 -tags=production "vcs.revision=$commit" vcs.modified=false; do
    GUI_META=${metadata/"$setting"/"${setting}wrong"} run "${checker[@]}"
    assert_fails; assert_contains "missing build setting: $setting"
  done
  GUI_META=${metadata/"$wails_version"/"${wails_version}0"} run "${checker[@]}"
  assert_fails; assert_contains 'wrong or missing Wails dependency'
  printf 'different' > LICENSE
  rm gui.zip; zip -q gui.zip npc-gui.exe LICENSE
  run "${checker[@]}"; assert_fails; assert_contains 'LICENSE differs'
  cp "$root/LICENSE" LICENSE; touch .hidden
  rm gui.zip; zip -q gui.zip npc-gui.exe LICENSE .hidden
  run "${checker[@]}"; assert_fails; assert_contains 'unexpected ZIP entries'; assert_contains '.hidden'
}

# --- assemble-release.sh -----------------------------------------------------

head_commit() { git -C "$1" rev-parse HEAD; }

# make_group <artifacts> <name> <commit> <targets...>: what one build job uploads, including
# the partial SHA256SUMS and BUILDINFO.txt that build.assets.sh writes for its selection.
make_group() {
  local artifacts=$1 name=$2 commit=$3
  shift 3
  local dir="$artifacts/$name" target gui=false selection
  mkdir -p "$dir"
  for target in "$@"; do
    if [[ $target == gui_* ]]; then
      gui=true
      printf 'zip %s' "$target" > "$dir/npc-gui-$(sed 's/_/-/' <<< "${target#gui_}").zip"
    else
      printf 'client %s' "$target" > "$dir/${target}_client.tar.gz"
      printf 'server %s' "$target" > "$dir/${target}_server.tar.gz"
    fi
  done
  selection=$(IFS=,; printf '%s' "$*")
  {
    printf 'version=v%s\ncommit=%s\ncompiler=go version go1.24.9 linux/amd64\ncgo=0\nselection=%s\n' "$version" "$commit" "$selection"
    if [[ $gui == true ]]; then
      printf 'gui_compiler=go version go1.25.6 linux/amd64\ngui_cgo=0\ngui_wails=v3.0.0-beta.12\ngui_node=v22.1.0\ngui_yarn=1.22.22\n'
    fi
  } > "$dir/BUILDINFO.txt"
  (cd "$dir" && sha256sum -- $(ls | grep -v '^SHA256SUMS$') > SHA256SUMS)
}

# all_groups <repo> <artifacts>: every target built, split the way the CI matrix splits them.
all_groups() {
  local repo=$1 artifacts=$2 commit target
  local cli_a=() cli_b=() gui=() n=0
  commit=$(head_commit "$repo")
  while IFS= read -r target; do
    if [[ $target == gui_* ]]; then
      gui+=("$target")
    elif (( n++ < 5 )); then
      cli_a+=("$target")
    else
      cli_b+=("$target")
    fi
  done < <(bash "$repo/build.assets.sh" --list)
  make_group "$artifacts" cli-one "$commit" "${cli_a[@]}"
  make_group "$artifacts" cli-two "$commit" "${cli_b[@]}"
  make_group "$artifacts" gui "$commit" "${gui[@]}"
}

# retag_group <artifacts> <name>: refresh a group's checksums after a test edited its files, so
# the failure under test is the only one the script can see.
resum_group() {
  (cd "$1/$2" && sha256sum -- $(ls | grep -v '^SHA256SUMS$') > SHA256SUMS)
}

test_assemble_merges_groups_into_one_release() {
  make_repo repo
  all_groups repo artifacts
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_ok
  grep -qx "version=v$version" repo/dist/BUILDINFO.txt || die "version line missing"
  grep -qx "commit=$(head_commit repo)" repo/dist/BUILDINFO.txt || die "commit line missing"
  grep -qx "selection=all" repo/dist/BUILDINFO.txt || die "verify-assets.sh needs selection=all"
  grep -qx "gui_wails=v3.0.0-beta.12" repo/dist/BUILDINFO.txt || die "gui_wails line missing"
  grep -qx "gui_cgo=0" repo/dist/BUILDINFO.txt || die "gui_cgo line missing"
  (cd repo/dist && sha256sum -c SHA256SUMS >/dev/null) || die "SHA256SUMS does not match the archives"
  grep -q "npc-gui-windows-amd64.zip" repo/dist/SHA256SUMS || die "GUI zip missing from SHA256SUMS"
  grep -q "BUILDINFO.txt" repo/dist/SHA256SUMS || die "BUILDINFO.txt missing from SHA256SUMS"
  [[ $(ls repo/dist/*_client.tar.gz | wc -l) -eq 17 ]] || die "expected 17 client archives"
  [[ $(ls repo/dist/*_server.tar.gz | wc -l) -eq 17 ]] || die "expected 17 server archives"
  [[ $(ls repo/dist/npc-gui-*.zip | wc -l) -eq 2 ]] || die "expected 2 GUI archives"
  [[ $(ls repo/dist | wc -l) -eq 38 ]] || die "expected exactly 38 files in dist/"
}

test_assemble_reports_a_group_that_never_arrived() {
  make_repo repo
  all_groups repo artifacts
  rm -rf artifacts/gui
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "gui_windows_amd64"
  assert_contains "not built"
}

test_assemble_rejects_artifacts_from_another_commit() {
  make_repo repo
  all_groups repo artifacts
  sed -i.bak "s/^commit=.*/commit=0000000000000000000000000000000000000000/" artifacts/cli-two/BUILDINFO.txt
  resum_group artifacts cli-two
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "cli-two"
  assert_contains "commit"
}

test_assemble_rejects_artifacts_from_another_version() {
  make_repo repo
  all_groups repo artifacts
  sed -i.bak "s/^version=.*/version=v1.0.0/" artifacts/cli-one/BUILDINFO.txt
  resum_group artifacts cli-one
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "cli-one"
  assert_contains "version"
}

test_assemble_rejects_a_target_built_twice() {
  make_repo repo
  all_groups repo artifacts
  make_group artifacts cli-extra "$(head_commit repo)" linux_amd64
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "linux_amd64"
  assert_contains "more than one"
}

test_assemble_rejects_a_missing_archive() {
  make_repo repo
  all_groups repo artifacts
  rm artifacts/cli-one/linux_amd64_server.tar.gz
  resum_group artifacts cli-one
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "linux_amd64_server.tar.gz"
}

test_assemble_rejects_unexpected_files() {
  make_repo repo
  all_groups repo artifacts
  printf x > artifacts/cli-one/stray.bin
  resum_group artifacts cli-one
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "stray.bin"
}

test_assemble_rejects_mixed_compilers() {
  make_repo repo
  all_groups repo artifacts
  sed -i.bak "s/go1.24.9/go1.23.0/" artifacts/cli-two/BUILDINFO.txt
  resum_group artifacts cli-two
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "compiler"
}

test_assemble_detects_an_archive_corrupted_in_transit() {
  make_repo repo
  all_groups repo artifacts
  printf corrupted > artifacts/cli-one/linux_amd64_client.tar.gz
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "cli-one"
  assert_contains "checksum"
}

test_assemble_requires_a_checksum_for_each_group_file_once() {
  make_repo repo
  all_groups repo artifacts
  local sums=artifacts/cli-one/SHA256SUMS name=linux_amd64_client.tar.gz
  cp "$sums" original.sums
  grep -vF "$name" original.sums > "$sums"
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails; assert_contains 'checksum file list'; assert_contains "$name"
  cp original.sums "$sums"
  grep -F "$name" original.sums >> "$sums"
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails; assert_contains 'checksum file list'; assert_contains "$name"
}

test_assemble_refuses_a_dist_that_already_has_files() {
  make_repo repo
  all_groups repo artifacts
  mkdir repo/dist
  printf old > repo/dist/linux_amd64_client.tar.gz
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  assert_contains "not empty"
}

test_assemble_leaves_dist_empty_when_a_check_fails() {
  make_repo repo
  all_groups repo artifacts
  rm artifacts/cli-one/linux_amd64_server.tar.gz
  resum_group artifacts cli-one
  run bash repo/scripts/assemble-release.sh artifacts repo/dist
  assert_fails
  [[ ! -e repo/dist ]] || [[ -z $(ls repo/dist) ]] || die "a failed assembly left partial files in dist/"
}

# --- check-release-source.sh -------------------------------------------------

# commit_all <repo> <message>: commit whatever the test changed.
commit_all() {
  git -C "$1" add -A
  git -C "$1" -c user.name=t -c user.email=t@example.test commit -q -m "$2"
}

# make_origin_main <repo>: pretend the current commit is what origin/main points at.
make_origin_main() {
  git -C "$1" update-ref refs/remotes/origin/main HEAD
}

test_check_source_accepts_the_matching_tag_on_main() {
  make_repo repo
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_ok
}

test_check_source_without_a_tag_skips_the_main_check() {
  # Build-only runs (pull requests, manual validation) are not releases and may be off main.
  make_repo repo
  printf y > repo/extra.txt
  commit_all repo side
  run bash repo/scripts/check-release-source.sh
  assert_ok
}

test_check_source_rejects_a_tag_that_differs_from_the_code_version() {
  make_repo repo
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "v1.2.3"
  assert_fails
  assert_contains "v1.2.3"
  assert_contains "v$version"
}

test_check_source_rejects_a_tag_without_the_v_prefix() {
  make_repo repo
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "$version"
  assert_fails
}

test_check_source_rejects_stale_release_notes() {
  make_repo repo
  printf '# v0.0.1\n' > repo/RELEASE_NOTES.md
  commit_all repo notes
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_fails
  assert_contains "RELEASE_NOTES.md"
}

test_check_source_rejects_a_commit_that_is_not_on_main() {
  make_repo repo
  make_origin_main repo
  printf y > repo/extra.txt
  commit_all repo side
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_fails
  assert_contains "origin/main"
}

test_check_source_rejects_an_uncommitted_tree() {
  make_repo repo
  make_origin_main repo
  printf y > repo/dirty.txt
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_fails
  assert_contains "uncommitted"
}

test_check_source_rejects_a_tag_that_already_names_another_commit() {
  make_repo repo
  git -C repo tag "v$version"
  printf y > repo/extra.txt
  commit_all repo later
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_fails
  assert_contains "already exists"
}

test_check_source_accepts_a_tag_already_on_this_commit() {
  # A re-run after a partial failure must not be blocked by its own earlier tag.
  make_repo repo
  git -C repo tag "v$version"
  make_origin_main repo
  run bash repo/scripts/check-release-source.sh "v$version"
  assert_ok
}

# --- publish-release.sh --------------------------------------------------------

# make_release_dist <repo>: a complete, internally consistent dist/ (38 files) for the repo's HEAD.
make_release_dist() {
  local repo=$1 artifacts commit target n=0
  local cli_a=() cli_b=() gui=()
  artifacts="$PWD/artifacts-for-$repo"
  rm -rf "$artifacts"
  commit=$(head_commit "$repo")
  while IFS= read -r target; do
    if [[ $target == gui_* ]]; then
      gui+=("$target")
    elif (( n++ < 5 )); then
      cli_a+=("$target")
    else
      cli_b+=("$target")
    fi
  done < <(bash "$repo/build.assets.sh" --list)
  make_group "$artifacts" a "$commit" "${cli_a[@]}"
  make_group "$artifacts" b "$commit" "${cli_b[@]}"
  make_group "$artifacts" g "$commit" "${gui[@]}"
  rm -rf "$repo/dist"
  bash "$repo/scripts/assemble-release.sh" "$artifacts" "$repo/dist" >/dev/null
}

# publish <repo> [args]: run the repo's publish-release.sh with the fake gh and git first on PATH.
publish() {
  local repo=$1
  shift
  # No global identity and no auto-detection: a CI runner has neither, and a developer machine
  # that does would hide a script that silently depends on one.
  REAL_GIT=$(command -v git) FAKE_GH_STATE="$PWD/ghstate" PATH="$PWD/fakebin:$PATH" \
    GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null HOME="$PWD/home" \
    bash "$repo/scripts/publish-release.sh" "$@"
}

prepare_publish() {
  make_repo repo
  mkdir -p fakebin ghstate home
  git -C repo config user.useConfigOnly true
  # The real verify-assets.sh needs real binaries; see scripts/testdata/fake-verify-assets.sh.
  cp "$root/scripts/testdata/fake-verify-assets.sh" repo/scripts/verify-assets.sh
  git -C repo add -A && git -C repo -c user.name=t -c user.email=t@example.test commit -q -m "test verify stub"
  make_origin_main repo
  make_release_dist repo
  cp "$root/scripts/testdata/fake-gh.sh" fakebin/gh
  cp "$root/scripts/testdata/fake-git.sh" fakebin/git
  chmod +x fakebin/gh fakebin/git
}

assets_in_release() { find ghstate/assets -type f 2>/dev/null | wc -l | tr -d ' '; }
calls() { cat ghstate/calls.log 2>/dev/null || true; }

test_publish_creates_a_draft_uploads_everything_then_publishes() {
  prepare_publish
  run publish repo "v$version"
  assert_ok
  [[ $(assets_in_release) -eq 38 ]] || die "expected 38 assets in the release, got $(assets_in_release)"
  [[ -f ghstate/published ]] || die "release was never published"
  grep -q -- "--draft" ghstate/create.args || die "release must be created as a draft first"
  grep -q -- "--verify-tag" ghstate/create.args || die "release must be tied to the pushed tag"
  # `release edit --draft=false` is the only call that makes the release visible; everything that
  # uploads or compares must come before it. A read-only `release view` may follow to print the result.
  edit_line=$(calls | grep -n 'release edit' | head -n 1 | cut -d: -f1)
  [[ -n $edit_line ]] || die "the release was never published"
  last_upload=$(calls | grep -n 'release upload\|^api ' | tail -n 1 | cut -d: -f1)
  [[ $last_upload -lt $edit_line ]] || die "published before the last upload or digest comparison"
  after=$(calls | tail -n +"$((edit_line + 1))" | grep -vc 'release view' || true)
  [[ $after -eq 0 ]] || die "unexpected calls after publishing: $(calls | tail -n +"$((edit_line + 1))")"
}

test_publish_pushes_the_tag_before_creating_the_draft() {
  prepare_publish
  run publish repo "v$version"
  assert_ok
  push_line=$(calls | grep -n '^push' | head -n 1 | cut -d: -f1)
  create_line=$(calls | grep -n 'release create' | head -n 1 | cut -d: -f1)
  [[ -n $push_line && -n $create_line ]] || die "expected both a push and a create: $(calls)"
  [[ $push_line -lt $create_line ]] || die "release create --verify-tag needs the tag on the remote"
}

test_publish_rejects_an_incomplete_dist_before_touching_github() {
  prepare_publish
  rm repo/dist/npc-gui-windows-arm64.zip
  run publish repo "v$version"
  assert_fails
  [[ -z $(calls) ]] || die "GitHub was contacted before the artifacts were verified: $(calls)"
}

test_publish_refuses_a_wrong_tag_before_touching_github() {
  prepare_publish
  run publish repo "v1.2.3"
  assert_fails
  [[ -z $(calls) ]] || die "GitHub was contacted for a tag that does not match the code"
}

test_publish_leaves_the_draft_unpublished_when_an_upload_fails() {
  prepare_publish
  FAKE_GH_UPLOAD_FAILS_ON=darwin_arm64_server.tar.gz run publish repo "v$version"
  assert_fails
  # Without this an early crash (no git identity, missing tool) would satisfy the test by accident.
  calls | grep -q 'release upload' || die "the upload step was never reached: $output"
  [[ ! -f ghstate/published ]] || die "a release with a failed upload was published"
}

test_publish_leaves_the_draft_unpublished_when_a_remote_digest_differs() {
  prepare_publish
  FAKE_GH_CORRUPT=linux_amd64_client.tar.gz run publish repo "v$version"
  assert_fails
  assert_contains "linux_amd64_client.tar.gz"
  assert_contains "differs"
  [[ ! -f ghstate/published ]] || die "a release whose remote digest differs was published"
}

test_publish_checks_content_when_github_reports_no_digest() {
  prepare_publish
  FAKE_GH_DIGEST_PREFIX="" FAKE_GH_CORRUPT=SHA256SUMS run publish repo "v$version"
  assert_fails
  assert_contains "content of SHA256SUMS"
  [[ ! -f ghstate/published ]] || die "published without being able to verify the content"
}

test_publish_can_be_rerun_after_a_failed_upload() {
  prepare_publish
  FAKE_GH_UPLOAD_FAILS_ON=darwin_arm64_server.tar.gz run publish repo "v$version"
  assert_fails
  run publish repo "v$version"
  assert_ok
  [[ $(assets_in_release) -eq 38 ]] || die "rerun left $(assets_in_release) assets"
  [[ -f ghstate/published ]] || die "rerun did not publish"
}

test_publish_refuses_to_touch_an_already_published_release() {
  prepare_publish
  run publish repo "v$version"
  assert_ok
  before=$(sha256sum ghstate/assets/SHA256SUMS)
  : > ghstate/calls.log
  run publish repo "v$version"
  assert_fails
  assert_contains "already published"
  [[ $(sha256sum ghstate/assets/SHA256SUMS) == "$before" ]] || die "a published release was modified"
  if calls | grep -Eq '^push |release upload'; then die "a write was attempted on a published release"; fi
}

test_publish_refuses_a_release_holding_a_stray_asset() {
  # A draft kept from an earlier attempt, or edited by hand, may hold files this build never made.
  prepare_publish
  mkdir -p ghstate/assets
  touch ghstate/exists
  printf leftover > ghstate/assets/leftover-from-another-build.zip
  run publish repo "v$version"
  assert_fails
  assert_contains "39 assets"
  [[ ! -f ghstate/published ]] || die "a release with a stray asset was published"
}

test_publish_rechecks_draft_after_transient_lookup_failure() {
  prepare_publish
  touch ghstate/exists ghstate/published ghstate/fail_next_view
  run publish repo "v$version"
  assert_fails
  assert_contains 'already published'
  if calls | grep -q 'release upload'; then die 'uploaded to a public release'; fi
}

test_publish_does_not_hide_a_failed_tag_push() {
  prepare_publish
  FAKE_PUSH_FAILS=1 run publish repo "v$version"
  assert_fails
  calls | grep -q '^push' || die "the tag push was never attempted: $output"
  if calls | grep -q 'release create'; then die "a release was created although the tag push failed"; fi
}

# --- ci-matrix.sh --------------------------------------------------------------

# matrix_targets <kind>: every target named in the JSON matrix, one per line, in order.
matrix_targets() {
  bash repo/scripts/ci-matrix.sh "$1" | python3 -I -c '
import json, sys
for entry in json.load(sys.stdin)["include"]:
    print("\n".join(entry["targets"].split()))'
}

test_matrix_groups_cover_every_target_exactly_once() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  # sort -u would hide a target built twice, so compare the sorted lists as they are.
  got=$({ matrix_targets cli; matrix_targets gui; } | sort)
  want=$(bash repo/build.assets.sh --list | sort)
  [[ $got == "$want" ]] || die "matrix and --list differ.
matrix: $(tr '\n' ' ' <<< "$got")
list:   $(tr '\n' ' ' <<< "$want")"
}

test_matrix_keeps_gui_and_cli_apart() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  if matrix_targets cli | grep -q '^gui_'; then die "a GUI target is in the CLI matrix"; fi
  if matrix_targets gui | grep -qv '^gui_'; then die "a CLI target is in the GUI matrix"; fi
}

test_matrix_groups_are_small_enough_to_retry_cheaply() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  largest=$(bash repo/scripts/ci-matrix.sh cli | python3 -I -c '
import json, sys
print(max(len(e["targets"].split()) for e in json.load(sys.stdin)["include"]))')
  [[ $largest -le 5 ]] || die "a CLI group builds $largest targets; a retry would redo too much"
}

test_matrix_names_are_unique_and_artifact_safe() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  names=$({ bash repo/scripts/ci-matrix.sh cli; bash repo/scripts/ci-matrix.sh gui; } | python3 -I -c '
import json, sys
text = sys.stdin.read().replace("}{", "}\n{")
for line in text.splitlines():
    for entry in json.loads(line)["include"]:
        print(entry["name"])')
  [[ -n $names ]] || die "no group names"
  [[ $(sort <<< "$names" | uniq -d | wc -l | tr -d ' ') -eq 0 ]] || die "duplicate group names: $names"
  if grep -qE '[^a-z0-9-]' <<< "$names"; then die "group names must be lowercase artifact-safe words: $names"; fi
}

test_matrix_is_one_line_of_json_for_github_outputs() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  run bash repo/scripts/ci-matrix.sh cli
  assert_ok
  [[ $(printf '%s\n' "$output" | wc -l | tr -d ' ') -eq 1 ]] || die "GITHUB_OUTPUT needs a single line: $output"
}

test_matrix_rejects_an_unknown_kind() {
  make_repo repo
  cp "$root/scripts/ci-matrix.sh" repo/scripts/
  run bash repo/scripts/ci-matrix.sh nonsense
  assert_fails
  assert_contains "usage"
}

# --- hard-coded lists must follow build.assets.sh --list ----------------------------

# Adding a platform to build.assets.sh must also update verify-assets.sh and publish-release.sh.
# CI derives its matrix from --list, but these two keep their own copies, and a stale copy would
# only fail at the very end of a release.

# bash_array <name> <file>: the sorted words of `name=(...)`, which may span several lines. awk
# looks for the closing parenthesis on the opening line too; a sed range would not.
bash_array() {
  awk -v name="$1" '
    $0 ~ "^" name "=\\(" { collecting = 1 }
    collecting { print }
    collecting && /\)/ { exit }
  ' "$2" | tr -d '()' | sed "s/^$1=//" | tr -s ' \n' '\n\n' | grep -v '^$' | sort | tr '\n' ' '
}

test_verify_assets_lists_the_same_targets_as_the_build() {
  list=$(bash "$root/build.assets.sh" --list)
  cli_want=$(grep -v '^gui_' <<< "$list" | sort | tr '\n' ' ')
  gui_want=$(grep '^gui_' <<< "$list" | sed 's/^gui_//' | sort | tr '\n' ' ')
  # Both arrays are written as `name=(a b c` ... `)`, possibly over several lines.
  cli_got=$(bash_array targets "$root/scripts/verify-assets.sh")
  gui_got=$(bash_array gui_targets "$root/scripts/verify-assets.sh")
  [[ $cli_got == "$cli_want" ]] || die "verify-assets.sh CLI targets differ from build.assets.sh --list.
verify: $cli_got
build:  $cli_want"
  [[ $gui_got == "$gui_want" ]] || die "verify-assets.sh GUI targets differ from build.assets.sh --list.
verify: $gui_got
build:  $gui_want"
}

test_verify_assets_counts_match_the_target_list() {
  list=$(bash "$root/build.assets.sh" --list)
  cli=$(grep -vc '^gui_' <<< "$list")
  gui=$(grep -c '^gui_' <<< "$list")
  grep -q "test \"\$count\" -eq $((cli * 2))" "$root/scripts/verify-assets.sh" ||
    die "verify-assets.sh must expect $((cli * 2)) CLI archives"
  grep -q "test \"\$gui_count\" -eq $gui" "$root/scripts/verify-assets.sh" ||
    die "verify-assets.sh must expect $gui GUI archives"
}

test_publish_expects_the_asset_count_the_build_produces() {
  list=$(bash "$root/build.assets.sh" --list)
  cli=$(grep -vc '^gui_' <<< "$list")
  gui=$(grep -c '^gui_' <<< "$list")
  # every archive plus BUILDINFO.txt and SHA256SUMS
  want=$((cli * 2 + gui + 2))
  got=$(sed -n 's/^expected_assets=\([0-9]*\).*/\1/p' "$root/scripts/publish-release.sh")
  [[ $got -eq $want ]] || die "publish-release.sh expects $got assets but the build produces $want"
}

# --- release workflow gates ----------------------------------------------------

# job_needs <workflow> <job>: the dependencies of one top-level job, written either inline
# (`needs: [a, b]`) or as a block list.
job_needs() {
  awk -v job="$2" '
    $0 ~ "^  " job ":[ ]*$" { in_job = 1; next }
    in_job && /^  [A-Za-z0-9_-]+:/ { exit }
    in_job && /^    needs:/ {
      rest = $0
      sub(/^    needs:[ ]*/, "", rest)
      gsub(/[][,]/, " ", rest)
      if (rest ~ /[^ ]/) { print rest; exit }
      in_list = 1
      next
    }
    in_list && /^      - / { sub(/^      - /, ""); print; next }
    in_list { exit }
  ' "$1"
}

# Without the GUI suites (Go and Vitest) as a dependency of publish, a wrong GUI version stamp or
# a frontend regression can ship, because no other job runs them.
test_publish_waits_for_the_gui_tests() {
  local workflows=$root/.github/workflows needs
  needs=$(job_needs "$workflows/release.yml" publish)
  grep -qw gui-test <<< "$needs" || die "release.yml: publish must need gui-test (needs: $needs)"
  grep -qw test <<< "$needs" || die "release.yml: publish must need test (needs: $needs)"
  grep -qw assemble <<< "$needs" || die "release.yml: publish must need assemble (needs: $needs)"
  awk '/^  gui-test:/ { in_job = 1; next } in_job && /^  [A-Za-z0-9_-]+:/ { exit } in_job && /uses: .\/.github\/workflows\/gui-test.yml/ { found = 1 } END { exit !found }' \
    "$workflows/release.yml" || die "release.yml: gui-test must call .github/workflows/gui-test.yml"
  grep -q 'uses: ./.github/workflows/gui-test.yml' "$workflows/validate-gui.yml" ||
    die "validate-gui.yml must run the GUI tests too, so pull requests see them"
  grep -q 'go test -race -count=1 ./\.\.\.' "$workflows/gui-test.yml" || die "gui-test.yml does not run the GUI Go tests"
  grep -q 'vitest run' "$workflows/gui-test.yml" || die "gui-test.yml does not run the frontend tests"
}

# --- runner ------------------------------------------------------------------

tests=$(declare -F | awk '{print $3}' | grep '^test_' || true)
for name in $tests; do
  run_test "$name"
done

printf '\n%d tests, %d failed\n' "$total" "$failures"
[[ $failures -eq 0 ]]
