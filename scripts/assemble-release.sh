#!/usr/bin/env bash
# Merges the artifacts of the per-platform build jobs into one release directory.
#
#   assemble-release.sh <artifacts-dir> <dist-dir>
#
# <artifacts-dir> holds one sub-directory per build job, each with the archives, BUILDINFO.txt and
# SHA256SUMS that `build.assets.sh <targets>` wrote. Everything is checked before anything is copied,
# so a failure leaves <dist-dir> untouched and the step can simply be re-run.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
artifacts=${1:?usage: assemble-release.sh <artifacts-dir> <dist-dir>}
dist=${2:?usage: assemble-release.sh <artifacts-dir> <dist-dir>}

fail() {
  printf 'assemble-release: %s\n' "$*" >&2
  exit 1
}

version=$(sed -n 's/^const VERSION = "\([^"]*\)"/\1/p' "$root/lib/version/version.go")
[[ -n $version ]] || fail "cannot read VERSION from lib/version/version.go"
commit=$(git -C "$root" rev-parse HEAD)

if [[ -d $dist && -n $(ls -A "$dist") ]]; then
  fail "$dist is not empty; refusing to mix files from different builds"
fi

# The authoritative target list lives in build.assets.sh, so a group added to or dropped from the
# CI matrix without a matching change there is caught here instead of shipping an incomplete release.
expected_targets=$(bash "$root/build.assets.sh" --list)

# info <group-dir> <key>: the value of one BUILDINFO.txt line, empty when absent.
info() {
  sed -n "s/^$2=//p" "$1/BUILDINFO.txt" | head -n 1
}

# files_for <target>: the archive names build.assets.sh produces for it.
files_for() {
  local target=$1 platform
  if [[ $target == gui_* ]]; then
    platform=${target#gui_}
    printf 'npc-gui-%s.zip\n' "${platform//_/-}"
  else
    printf '%s_client.tar.gz\n%s_server.tar.gz\n' "$target" "$target"
  fi
}

seen_targets=""
compiler=""
gui_keys="gui_compiler gui_cgo gui_wails gui_node gui_yarn"
gui_values=""
groups=0

for group_dir in "$artifacts"/*/; do
  [[ -d $group_dir ]] || continue
  group_dir=${group_dir%/}
  group=$(basename "$group_dir")
  groups=$((groups + 1))

  [[ -f $group_dir/BUILDINFO.txt ]] || fail "$group: BUILDINFO.txt is missing"
  [[ -f $group_dir/SHA256SUMS ]] || fail "$group: SHA256SUMS is missing"

  # Metadata first: the checksum file also covers BUILDINFO.txt, so checking it first would hide
  # which field is actually wrong.
  [[ $(info "$group_dir" version) == "v$version" ]] ||
    fail "$group: version is '$(info "$group_dir" version)', expected v$version"
  [[ $(info "$group_dir" commit) == "$commit" ]] ||
    fail "$group: commit is '$(info "$group_dir" commit)', expected $commit"
  [[ $(info "$group_dir" cgo) == 0 ]] || fail "$group: cgo is not 0"
  group_compiler=$(info "$group_dir" compiler)
  if [[ -z $compiler ]]; then
    compiler=$group_compiler
  elif [[ $group_compiler != "$compiler" ]]; then
    fail "$group: compiler is '$group_compiler', other groups used '$compiler'"
  fi
  for key in $gui_keys; do
    value=$(info "$group_dir" "$key")
    [[ -n $value ]] || continue
    previous=$(sed -n "s/^$key=//p" <<< "$gui_values" | head -n 1)
    if [[ -n $previous && $previous != "$value" ]]; then
      fail "$group: $key is '$value', another group reported '$previous'"
    fi
    [[ -n $previous ]] || gui_values+="$key=$value"$'\n'
  done

  selection=$(info "$group_dir" selection)
  [[ -n $selection && $selection != all ]] || fail "$group: BUILDINFO.txt has no explicit target selection"

  allowed="BUILDINFO.txt"$'\n'"SHA256SUMS"
  for target in ${selection//,/ }; do
    grep -qxF "$target" <<< "$expected_targets" || fail "$group: unknown target '$target'"
    if grep -qxF "$target" <<< "$seen_targets"; then
      fail "$target was built by more than one group (again in $group)"
    fi
    seen_targets+="$target"$'\n'
    for name in $(files_for "$target"); do
      [[ -f $group_dir/$name ]] || fail "$group: $name is missing"
      allowed+=$'\n'"$name"
    done
  done

  for name in $(ls "$group_dir"); do
    grep -qxF "$name" <<< "$allowed" || fail "$group: unexpected file $name"
  done

  expected_names=$(grep -vxF SHA256SUMS <<< "$allowed" | LC_ALL=C sort)
  actual_names=$(cut -c67- "$group_dir/SHA256SUMS" | LC_ALL=C sort)
  diff -u <(printf '%s\n' "$expected_names") <(printf '%s\n' "$actual_names") || fail "$group: checksum file list differs from selection"
  (cd "$group_dir" && sha256sum -c SHA256SUMS >/dev/null 2>&1) ||
    fail "$group: checksum mismatch, an archive changed after it was built"
done

(( groups > 0 )) || fail "no build groups found in $artifacts"

missing=""
for target in $expected_targets; do
  grep -qxF "$target" <<< "$seen_targets" || missing+=" $target"
done
[[ -z $missing ]] || fail "not built:$missing"

mkdir -p "$dist"
for group_dir in "$artifacts"/*/; do
  group_dir=${group_dir%/}
  for name in $(ls "$group_dir"); do
    case $name in
      *.tar.gz | *.zip) cp "$group_dir/$name" "$dist/$name" ;;
    esac
  done
done

# verify-assets.sh requires exactly this shape: selection=all plus the GUI toolchain lines.
{
  printf 'version=v%s\ncommit=%s\ncompiler=%s\ncgo=0\nselection=all\n' "$version" "$commit" "$compiler"
  printf '%s' "$gui_values"
} > "$dist/BUILDINFO.txt"

(
  cd "$dist"
  sha256sum -- *_client.tar.gz *_server.tar.gz npc-gui-*.zip BUILDINFO.txt > SHA256SUMS
)

printf 'Assembled %s groups into %s (%s files)\n' "$groups" "$dist" "$(ls "$dist" | wc -l | tr -d ' ')"
