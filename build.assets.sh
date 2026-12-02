#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export GOTOOLCHAIN=go1.24.9
export GOMAXPROCS=2
version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
commit=$(git rev-parse HEAD)
selections=("$@")
(( ${#selections[@]} > 0 )) || selections=(all)
gui_dir=cmd/npc/npc-gui
# The GUI module needs Go >= 1.25 (wails v3), which the CLI toolchain pin cannot build.
gui_toolchain=go1.25.6
yarn_version=1.22.22
targets=(linux_amd64 linux_386 linux_arm_v5 linux_arm_v6 linux_arm_v7 linux_arm64
  linux_mips linux_mipsle linux_mips64 linux_mips64le
  freebsd_amd64 freebsd_386 freebsd_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64
  gui_windows_amd64 gui_windows_arm64)
if [[ ${selections[0]} == --list ]]; then
  printf '%s\n' "${targets[@]}"
  exit 0
fi

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

is_selected() {
  local wanted
  for wanted in "${selections[@]}"; do
    [[ $wanted == all || $wanted == "$1" ]] && return 0
  done
  return 1
}

# Checked up front so a typo in the last argument cannot waste a long build of the others.
for wanted in "${selections[@]}"; do
  [[ $wanted == all ]] && continue
  known=false
  for target in "${targets[@]}"; do [[ $target == "$wanted" ]] && known=true; done
  [[ $known == true ]] || fail "Unknown target: $wanted"
done
mkdir -p dist

wails3_matches() {
  [[ -x $1 ]] && grep -Fxq "$wails_version" <<< "$("$1" version 2>&1)"
}

# Runs once in the parent shell so a missing tool fails before any long CLI build starts.
prepare_gui() {
  local tool
  for tool in node zip; do
    command -v "$tool" >/dev/null 2>&1 ||
      fail "GUI build needs '$tool' on PATH / GUI 构建需要在 PATH 中提供 ${tool}"
  done
  if command -v yarn >/dev/null 2>&1 && [[ $(cd "$gui_dir/frontend" && yarn --version 2>/dev/null) == 1.* ]]; then
    yarn_cmd=(yarn)
  elif command -v npx >/dev/null 2>&1; then
    yarn_cmd=(npx --yes "yarn@$yarn_version")
  else
    fail "GUI build needs yarn 1.x (corepack) or npx / GUI 构建需要 yarn 1.x（corepack）或 npx"
  fi
  gui_yarn=$(cd "$gui_dir/frontend" && "${yarn_cmd[@]}" --version 2>/dev/null) ||
    fail "cannot run yarn ($yarn_version) via ${yarn_cmd[*]} / 无法运行 yarn"
  gui_node=$(node --version)

  # The CLI must match the runtime version pinned in the GUI module or generated bindings drift.
  wails_version=$(sed -n 's|^[[:space:]]*github.com/wailsapp/wails/v3[[:space:]]\{1,\}\(v[^[:space:]]*\).*|\1|p' "$gui_dir/go.mod")
  [[ -n $wails_version ]] || fail "cannot read the wails v3 version from $gui_dir/go.mod"
  # go run would inherit GOOS=windows below and build the tool for the wrong OS, so install a host binary.
  if command -v wails3 >/dev/null 2>&1 && wails3_matches "$(command -v wails3)"; then
    wails3_bin=$(command -v wails3)
  else
    wails3_bin=$PWD/dist/.tools/wails3
    if ! wails3_matches "$wails3_bin"; then
      printf 'Installing wails3 %s\n' "$wails_version"
      GOTOOLCHAIN=$gui_toolchain GOBIN=$PWD/dist/.tools go install "github.com/wailsapp/wails/v3/cmd/wails3@$wails_version" ||
        fail "cannot install wails3 $wails_version (network or Go proxy?); install it manually: go install github.com/wailsapp/wails/v3/cmd/wails3@$wails_version / 无法安装 wails3 ${wails_version}，请手动安装"
    fi
  fi
  gui_compiler=$(GOTOOLCHAIN=$gui_toolchain go version)

  printf 'Building GUI frontend\n'
  (cd "$gui_dir/frontend" && "${yarn_cmd[@]}" install --frozen-lockfile --non-interactive)
  # Bindings are tracked; a stale copy surfaces as vcs.modified=true in verify-assets.sh.
  (
    cd "$gui_dir"
    export GOTOOLCHAIN=$gui_toolchain GOOS=windows CGO_ENABLED=0
    "$wails3_bin" generate bindings -f '-tags production' -clean=true -time-type=Date
  )
  (cd "$gui_dir/frontend" && PRODUCTION=true "${yarn_cmd[@]}" build)
}

build_gui_target() {
  local target=$1 goos arch staging root=$PWD archive
  IFS=_ read -r goos arch <<< "$target"
  archive="dist/npc-gui-${goos}-${arch}.zip"
  staging=$(mktemp -d "dist/.gui_${target}.XXXXXX")
  # Go links a .syso only from the package directory; it is generated per build and ignored by Git.
  trap "rm -f '$root/$gui_dir/wails_${goos}_${arch}.syso'" EXIT
  printf 'Building gui %s\n' "$target"
  (
    cd "$gui_dir/build"
    "$wails3_bin" generate syso -arch "$arch" -icon windows/icon.ico -manifest windows/wails.exe.manifest \
      -info windows/info.json -out "../wails_${goos}_${arch}.syso"
  )
  (
    cd "$gui_dir"
    export GOTOOLCHAIN=$gui_toolchain
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$arch" \
      go build -p 2 -buildvcs=true -trimpath -tags production \
      -ldflags "-w -s -H windowsgui" \
      -o "$root/$staging/npc-gui.exe" .
  )
  cp LICENSE "$staging/LICENSE"
  # zip updates an existing archive in place instead of replacing it.
  rm -f "$archive"
  (cd "$staging" && zip -X -q "$root/$archive" npc-gui.exe LICENSE)
  rm "$staging/npc-gui.exe" "$staging/LICENSE"
  rmdir "$staging"
}

build_target() {
  local target=$1 goos arch variant arm=7 executable role staging
  if [[ $target == gui_* ]]; then
    build_gui_target "${target#gui_}"
    return
  fi
  IFS=_ read -r goos arch variant <<< "$target"
  if [[ $variant == v* ]]; then arm=${variant#v}; fi
  staging=$(mktemp -d "dist/.${target}.XXXXXX")
  for role in server client; do
    executable=nps
    [[ $role == client ]] && executable=npc
    local source="./cmd/$executable"
    [[ $goos == windows ]] && executable+=.exe
    printf 'Building %s %s\n' "$target" "$role"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$arch" GOARM="$arm" GOMIPS=softfloat GOMIPS64=softfloat \
      go build -p 2 -buildvcs=true -trimpath -ldflags "-s -w -X ehang.io/nps/lib/version.BuildGOARM=$arm -X ehang.io/nps/lib/version.Commit=$commit" \
      -o "$staging/$executable" "$source"
    cp LICENSE "$staging/LICENSE"
    tar -czf "dist/${target}_${role}.tar.gz" -C "$staging" "$executable" LICENSE
    rm "$staging/$executable"
  done
  rm "$staging/LICENSE"
  rmdir "$staging"
}

gui_selected=false
for target in "${targets[@]}"; do
  if [[ $target == gui_* ]] && is_selected "$target"; then gui_selected=true; fi
done
if [[ $gui_selected == true ]]; then prepare_gui; fi

pids=()
for target in "${targets[@]}"; do
  if ! is_selected "$target"; then continue; fi
  build_target "$target" &
  pids+=("$!")
  if (( ${#pids[@]} == 2 )); then
    failed=false
    for pid in "${pids[@]}"; do if ! wait "$pid"; then failed=true; fi; done
    if [[ $failed == true ]]; then exit 1; fi
    pids=()
  fi
done
failed=false
# bash < 4.4 (macOS /bin/bash 3.2) treats expanding an empty array as an unbound variable under set -u.
if (( ${#pids[@]} > 0 )); then
  for pid in "${pids[@]}"; do if ! wait "$pid"; then failed=true; fi; done
fi
if [[ $failed == true ]]; then exit 1; fi
{
  printf 'version=v%s\ncommit=%s\ncompiler=%s\ncgo=0\nselection=%s\n' \
    "$version" "$commit" "$(go version)" "$(IFS=,; printf '%s' "${selections[*]}")"
  if [[ $gui_selected == true ]]; then
    printf 'gui_compiler=%s\ngui_cgo=0\ngui_wails=%s\ngui_node=%s\ngui_yarn=%s\n' \
      "$gui_compiler" "$wails_version" "$gui_node" "$gui_yarn"
  fi
} > dist/BUILDINFO.txt
(
  cd dist
  # A partial selection leaves some archive kinds absent; an unmatched glob must not abort.
  shopt -s nullglob
  sha256sum -- *_client.tar.gz *_server.tar.gz npc-gui-*.zip BUILDINFO.txt > SHA256SUMS
)
