#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=go1.24.9
version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
commit=$(git rev-parse HEAD)
grep -qx "version=v$version" dist/BUILDINFO.txt
grep -qx "commit=$commit" dist/BUILDINFO.txt
grep -qx 'selection=all' dist/BUILDINFO.txt
# BUILDINFO must name the wails runtime the GUI module pins, or the CLI/runtime pair was not what we shipped.
wails_version=$(sed -n 's|^[[:space:]]*github.com/wailsapp/wails/v3[[:space:]]\{1,\}\(v[^[:space:]]*\).*|\1|p' cmd/npc/npc-gui/go.mod)
test -n "$wails_version"
grep -qx "gui_wails=$wails_version" dist/BUILDINFO.txt
grep -qx 'gui_cgo=0' dist/BUILDINFO.txt
command -v unzip >/dev/null 2>&1 || { printf 'verify-assets needs unzip / 校验需要 unzip\n' >&2; exit 1; }
targets=(linux_amd64 linux_386 linux_arm_v5 linux_arm_v6 linux_arm_v7 linux_arm64
  linux_mips linux_mipsle linux_mips64 linux_mips64le
  freebsd_amd64 freebsd_386 freebsd_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64)
gui_targets=(windows_amd64 windows_arm64)
verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
count=0
for target in "${targets[@]}"; do
  IFS=_ read -r goos arch variant <<< "$target"
  for role in server client; do
    executable=nps
    [[ $role == client ]] && executable=npc
    [[ $goos == windows ]] && executable+=.exe
    archive="dist/${target}_${role}.tar.gz"
    test "$(tar -tzf "$archive" | sort)" = "$(printf '%s\n' LICENSE "$executable" | sort)"
    tar -xzf "$archive" -C "$verify_dir"
    cmp LICENSE "$verify_dir/LICENSE"
    test -x "$verify_dir/$executable"
    metadata=$(go version -m "$verify_dir/$executable")
    grep -q "GOOS=$goos$" <<< "$metadata"
    grep -q "GOARCH=$arch$" <<< "$metadata"
    grep -q 'CGO_ENABLED=0$' <<< "$metadata"
    grep -q "vcs.revision=$commit$" <<< "$metadata"
    grep -q 'vcs.modified=false$' <<< "$metadata"
    if [[ $variant == v* ]]; then grep -q "GOARM=${variant#v}" <<< "$metadata"; fi
    file "$verify_dir/$executable"
    rm "$verify_dir/$executable"
    ((count+=1))
  done
done
gui_count=0
for target in "${gui_targets[@]}"; do
  IFS=_ read -r goos arch <<< "$target"
  # The GUI updater downloads exactly this name and expects a single npc-gui.exe entry.
  archive="dist/npc-gui-${goos}-${arch}.zip"
  test -f "$archive"
  unzip -tq "$archive"
  test "$(unzip -Z1 "$archive" | sort)" = "$(printf '%s\n' LICENSE npc-gui.exe | sort)"
  gui_extract_dir="$verify_dir/gui_$target"
  mkdir "$gui_extract_dir"
  unzip -q "$archive" -d "$gui_extract_dir"
  cmp LICENSE "$gui_extract_dir/LICENSE"
  metadata=$(go version -m "$gui_extract_dir/npc-gui.exe")
  grep -q "GOOS=$goos$" <<< "$metadata"
  grep -q "GOARCH=$arch$" <<< "$metadata"
  grep -q 'CGO_ENABLED=0$' <<< "$metadata"
  grep -q -- '-tags=production$' <<< "$metadata"
  grep -q "github.com/wailsapp/wails/v3[[:space:]]*$wails_version" <<< "$metadata"
  grep -q "vcs.revision=$commit$" <<< "$metadata"
  grep -q 'vcs.modified=false$' <<< "$metadata"
  # "(GUI)" is the PE subsystem set by -H windowsgui; a console build would flash a terminal window.
  file_description=$(file "$gui_extract_dir/npc-gui.exe")
  printf '%s\n' "$file_description"
  grep -q 'PE32+ executable (GUI)' <<< "$file_description"
  ((gui_count+=1))
done
test "$count" -eq 34
test "$gui_count" -eq 2
test "$(find dist -maxdepth 1 -name '*.tar.gz' | wc -l)" -eq 34
test "$(find dist -maxdepth 1 -name 'npc-gui-*.zip' | wc -l)" -eq 2
test "$(find dist -maxdepth 1 -name '*.zip' | wc -l)" -eq 2
(cd dist && sha256sum -c SHA256SUMS)
printf 'Verified %d CLI archives and %d GUI archives at commit %s\n' "$count" "$gui_count" "$commit"
