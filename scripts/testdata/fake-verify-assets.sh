#!/usr/bin/env bash
# Stand-in for scripts/verify-assets.sh in publish tests. The real script inspects binary metadata,
# which the synthetic archives used there cannot satisfy; it is exercised against real builds
# instead. This stub checks the one thing the publish tests rely on: all 38 files are present.
#   FAKE_VERIFY_FAILS=1   behave like a failed verification
set -euo pipefail
cd "$(dirname "$0")/.."
[[ -z ${FAKE_VERIFY_FAILS:-} ]] || { echo "verify-assets: forced failure" >&2; exit 1; }
[[ $(find dist -maxdepth 1 -type f | wc -l | tr -d ' ') -eq 38 ]] || {
  echo "verify-assets: dist/ is not complete" >&2
  exit 1
}
for name in npc-gui-windows-amd64.zip npc-gui-windows-arm64.zip BUILDINFO.txt SHA256SUMS; do
  [[ -f dist/$name ]] || { echo "verify-assets: $name is missing" >&2; exit 1; }
done
