#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export GOTOOLCHAIN=go1.24.9
export GOMAXPROCS=2
version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' lib/version/version.go)
commit=$(git rev-parse HEAD)
selection=${1:-all}
targets=(linux_amd64 linux_386 linux_arm_v5 linux_arm_v6 linux_arm_v7 linux_arm64
  linux_mips linux_mipsle linux_mips64 linux_mips64le
  freebsd_amd64 freebsd_386 freebsd_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64)
mkdir -p dist

build_target() {
  local target=$1 goos arch variant arm=7 executable role staging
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

found=false
pids=()
for target in "${targets[@]}"; do
  if [[ $selection != all && $selection != "$target" ]]; then continue; fi
  found=true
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
for pid in "${pids[@]}"; do if ! wait "$pid"; then failed=true; fi; done
if [[ $failed == true ]]; then exit 1; fi
if [[ $found != true ]]; then printf 'Unknown target: %s\n' "$selection" >&2; exit 1; fi
printf 'version=v%s\ncommit=%s\ncompiler=%s\ncgo=0\nselection=%s\n' \
  "$version" "$commit" "$(go version)" "$selection" > dist/BUILDINFO.txt
(
  cd dist
  sha256sum -- *_client.tar.gz *_server.tar.gz BUILDINFO.txt > SHA256SUMS
)
