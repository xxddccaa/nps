#!/usr/bin/env bash
# Test double for `gh`, used by scripts/test-release-scripts.sh. It keeps one release in the
# directory $FAKE_GH_STATE and logs every call to $FAKE_GH_STATE/calls.log.
#
# Failure injection (environment variables):
#   FAKE_GH_CREATE_FAILS=1            `release create` fails
#   FAKE_GH_UPLOAD_FAILS_ON=<name>    `release upload` fails when it reaches this file
#   FAKE_GH_CORRUPT=<name>            the stored copy of this asset differs from what was uploaded
#   FAKE_GH_DIGEST_PREFIX=<prefix>    prefix of the digest column; set to the empty string to
#                                     emulate an API that reports no digest
#   FAKE_GH_API_FAILS=1               `gh api` fails
set -u
state=${FAKE_GH_STATE:?FAKE_GH_STATE must name the fake release directory}
mkdir -p "$state/assets"
printf '%s\n' "$*" >> "$state/calls.log"

if [[ $1 == api ]]; then
  [[ -z ${FAKE_GH_API_FAILS:-} ]] || exit 1
  for file in "$state"/assets/*; do
    [[ -f $file ]] || continue
    digest=$(sha256sum "$file" | cut -d' ' -f1)
    printf '%s\t%s%s\n' "$(basename "$file")" "${FAKE_GH_DIGEST_PREFIX-sha256:}" "$digest"
  done
  exit 0
fi

group=$1
action=$2
shift 2

case "$group $action" in
  "release view")
    if [[ -f $state/fail_next_view ]]; then
      rm "$state/fail_next_view"
      exit 1
    fi
    [[ -f $state/exists ]] || exit 1
    field=""
    previous=""
    for arg in "$@"; do
      [[ $previous == --jq ]] || { [[ $previous == --json ]] && field=$arg; }
      previous=$arg
    done
    case $field in
      isDraft) if [[ -f $state/published ]]; then echo false; else echo true; fi ;;
      apiUrl) echo "https://api.example.test/releases/1" ;;
      *) echo '{}' ;;
    esac
    ;;
  "release create")
    [[ -z ${FAKE_GH_CREATE_FAILS:-} ]] || { echo "release create failed" >&2; exit 1; }
    touch "$state/exists"
    printf '%s\n' "$*" > "$state/create.args"
    ;;
  "release upload")
    clobber=false
    files=()
    for arg in "$@"; do
      case $arg in
        --clobber) clobber=true ;;
        -*) ;;
        *) [[ -f $arg ]] && files+=("$arg") ;;
      esac
    done
    for file in "${files[@]}"; do
      name=$(basename "$file")
      if [[ -n ${FAKE_GH_UPLOAD_FAILS_ON:-} && $name == "$FAKE_GH_UPLOAD_FAILS_ON" ]]; then
        echo "upload of $name failed" >&2
        exit 1
      fi
      if [[ -f $state/assets/$name && $clobber != true ]]; then
        echo "asset $name already exists" >&2
        exit 1
      fi
      cp "$file" "$state/assets/$name"
    done
    if [[ -n ${FAKE_GH_CORRUPT:-} && -f $state/assets/$FAKE_GH_CORRUPT ]]; then
      printf corrupted > "$state/assets/$FAKE_GH_CORRUPT"
    fi
    ;;
  "release edit")
    for arg in "$@"; do
      # An explicit if: `[[ ]] && cmd` leaves status 1 behind when the last argument does not match.
      if [[ $arg == --draft=false ]]; then touch "$state/published"; fi
    done
    ;;
  "release download")
    pattern=""
    dir=""
    while [[ $# -gt 0 ]]; do
      case $1 in
        --pattern) pattern=$2; shift ;;
        --dir) dir=$2; shift ;;
      esac
      shift
    done
    cp "$state/assets/$pattern" "$dir/$pattern"
    ;;
  *)
    echo "fake gh: unsupported call: $group $action $*" >&2
    exit 2
    ;;
esac
exit 0
