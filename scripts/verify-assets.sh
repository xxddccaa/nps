#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=go1.24.9
version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
commit=$(git rev-parse HEAD)
grep -qx "version=v$version" dist/BUILDINFO.txt
grep -qx "commit=$commit" dist/BUILDINFO.txt
grep -qx 'selection=all' dist/BUILDINFO.txt
targets=(linux_amd64 linux_386 linux_arm_v5 linux_arm_v6 linux_arm_v7 linux_arm64
  linux_mips linux_mipsle linux_mips64 linux_mips64le
  freebsd_amd64 freebsd_386 freebsd_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64)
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
test "$count" -eq 34
test "$(find dist -maxdepth 1 -name '*.tar.gz' | wc -l)" -eq 34
(cd dist && sha256sum -c SHA256SUMS)
printf 'Verified %d archives at commit %s\n' "$count" "$commit"
