#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C
arch=${1:?expected architecture}
archive=${2:?expected ZIP path}
root=$(cd "$(dirname "$0")/.." && pwd)
fail() { printf '%s: %s\n' "$archive" "$*" >&2; exit 1; }

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
printf '\nChecking %s (%s)\n' "$archive" "$arch"
unzip -Z1 "$archive" > "$dir/entries" || { cat "$dir/entries"; fail 'unzip -Z1 failed'; }
cat "$dir/entries"
sort "$dir/entries" > "$dir/sorted"
diff -u <(printf '%s\n' LICENSE npc-gui.exe) "$dir/sorted" || fail 'unexpected ZIP entries'
for member in LICENSE npc-gui.exe; do
  unzip -p "$archive" "$member" > "$dir/$member" || fail "cannot extract $member (check ZIP CRC)"
done
cmp "$root/LICENSE" "$dir/LICENSE" || fail 'LICENSE differs'

description=$(file -b "$dir/npc-gui.exe") || fail "file failed: $description"
printf 'file: %s\n' "$description"
metadata=$(go version -m "$dir/npc-gui.exe") || fail "go version -m failed: $metadata"
printf 'go version -m:\n%s\n' "$metadata"
[[ $description == 'PE32+ executable '* && $description == *' (GUI)'* ]] || fail 'expected a PE32+ GUI executable'
commit=$(git -C "$root" rev-parse HEAD)
for setting in GOOS=windows "GOARCH=$arch" CGO_ENABLED=0 -tags=production "vcs.revision=$commit" vcs.modified=false; do
  grep -Fxq -- $'\tbuild\t'"$setting" <<< "$metadata" || fail "missing build setting: $setting"
done
module=github.com/wailsapp/wails/v3
wails=$(awk -v module="$module" '$1 == module {print $2; exit}' "$root/cmd/npc/npc-gui/go.mod")
awk -F '\t' -v module="$module" -v want="$wails" '$2 == "dep" && $3 == module && $4 == want {found=1} END {exit !(want && found)}' <<< "$metadata" || fail "wrong or missing Wails dependency: $module $wails"
