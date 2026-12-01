#!/usr/bin/env bash
# Test double for `git` placed first on PATH by scripts/test-release-scripts.sh. `git push` is
# recorded and never reaches a remote; everything else runs the real git.
#   FAKE_PUSH_FAILS=1   `git push` fails, like a rejected or unreachable remote
if [[ ${1:-} == push ]]; then
  printf 'push %s\n' "$*" >> "${FAKE_GH_STATE:?}/calls.log"
  [[ -z ${FAKE_PUSH_FAILS:-} ]] || { echo "push rejected" >&2; exit 1; }
  exit 0
fi
exec "${REAL_GIT:?}" "$@"
