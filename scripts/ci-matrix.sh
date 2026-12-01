#!/usr/bin/env bash
# Prints the GitHub Actions build matrix as one line of JSON.
#
#   ci-matrix.sh cli|gui
#
# Groups are derived from `build.assets.sh --list`, the single list of release targets, so adding a
# platform there needs no workflow edit. Each group is one job: when it fails only that group is
# re-run (Actions "Re-run failed jobs"), not the whole release build.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
kind=${1:-}
group_size=5

case $kind in
  cli | gui) ;;
  *)
    printf 'usage: ci-matrix.sh cli|gui\n' >&2
    exit 1
    ;;
esac

bash "$root/build.assets.sh" --list | python3 -I -c '
import json, sys

kind, size = sys.argv[1], int(sys.argv[2])
targets = [line.strip() for line in sys.stdin if line.strip()]
wanted = [t for t in targets if t.startswith("gui_") == (kind == "gui")]

if kind == "gui":
    # The two Windows packages share one frontend build and one wails3 install, so splitting them
    # would repeat the slowest steps; one job also keeps the toolchain lines in BUILDINFO identical.
    groups = [wanted]
else:
    groups = [wanted[i:i + size] for i in range(0, len(wanted), size)]

include = [
    {"name": "%s-%d" % (kind, number), "targets": " ".join(group)}
    for number, group in enumerate(groups, start=1)
]
print(json.dumps({"include": include}, separators=(",", ":")))
' "$kind" "$group_size"
