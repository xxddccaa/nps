# CLI And Windows GUI Releases

## Source And Compatibility

This repository is independently maintained at https://github.com/xxddccaa/nps.
It starts from yisier/nps commit e974cfbff6c2f6731f0b971152dd302c851b570f
(version 0.26.38), itself derived from ehang-io/nps. Original copyright notices
and the GPL-3.0 license remain in place. The initial maintenance release is
v0.26.39. The wire protocol core version remains 0.26.0.

The receive queue now serializes enqueue, dequeue, draining, deadline changes,
and stop state. Empty readers block on notifications. Peer close drains queued
data before EOF; local close wakes blocked readers and releases buffers.
This fixes a race where a reader observed positive length, another goroutine
drained the queue on close, and the reader spun forever in runtime.Gosched.

CLI update commands download from this repository. Linux ARM releases record
GOARM so the updater selects the matching v5, v6, or v7 archive. The npc GUI
(cmd/npc/npc-gui) updates itself from npc-gui-windows-<arch>.zip in the latest
release and checks it against the SHA256SUMS asset, so both names are part of
the release contract.

## Validation

Prerequisites: Linux amd64, Go toolchain download access, gcc for the race
detector, git, bash, tar, sha256sum, and getconf. CLI release builds use
Go 1.24.9.

```bash
bash scripts/test-cli.sh
NPS_SOAK_DURATION=10m go test ./tests -v -count=1 -timeout=15m
```

Tests cover receive queue/window close races, FIFO transfer, stop notifications,
deadline updates, updater URLs and ARM selection. Binary integration uses
temporary configuration and loopback listeners, 10,000 successful TCP round
trips plus abrupt closes, HTTP forwarding, server restart/reconnection, and
idle goroutine/CPU checks. Existing production services are not used.

The inherited mux and pmux test files contain fixed-address Docker experiments,
fixed ports and indefinite waits. scripts/test-cli.sh explicitly selects bounded
automated suites instead of running unfiltered go test ./....

## Build

Building the GUI packages additionally needs the tools below. build.assets.sh
checks them before any build starts and exits with an error naming the missing
one; it never skips the GUI silently.

| Tool | Version | Notes |
| --- | --- | --- |
| Go | go1.25.6 | The GUI module requires Go 1.25+. The script selects it through GOTOOLCHAIN for GUI steps only, so a 1.24.9 or newer local Go is enough; the toolchain is downloaded on first use. |
| node | 22 or newer | CI uses 22; 25 was used locally. |
| yarn | 1.22.22 | Classic yarn from corepack or on PATH; if absent, the script runs `npx --yes yarn@1.22.22`. |
| wails3 | v3.0.0-beta.12 | Must equal the version in cmd/npc/npc-gui/go.mod. A matching wails3 on PATH is used; otherwise the script runs `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.12` into dist/.tools, which needs Go proxy access. |
| zip, unzip, file | any | zip packs the archive; unzip and file are used by scripts/verify-assets.sh. |

```bash
bash build.assets.sh                      # 17 CLI targets (34 packages) + 2 GUI packages
bash build.assets.sh linux_amd64          # One CLI target for development
bash build.assets.sh gui_windows_amd64    # One GUI package (also gui_windows_arm64)
```

A GUI target runs, in order: yarn install --frozen-lockfile, wails3 generate
bindings, yarn build (frontend/dist is embedded by the Go build), wails3 generate
syso (icon, manifest and version resource), then
`GOOS=windows CGO_ENABLED=0 go build -tags production -ldflags "-w -s -H windowsgui"`.
The result is dist/npc-gui-windows-<amd64|arm64>.zip holding npc-gui.exe and
LICENSE. Bindings under frontend/bindings are tracked; if regenerating them
changes the tree, commit the result, otherwise verify-assets.sh fails on
vcs.modified=true.

To check one GUI package by hand after a single-target build, unzip it into an
empty directory and run `go version -m npc-gui.exe` (expect GOOS=windows, the
GOARCH, CGO_ENABLED=0, -tags=production, vcs.revision) and `file npc-gui.exe`
(expect "PE32+ executable (GUI)"). Full verification needs the complete
`bash build.assets.sh` output and `bash scripts/verify-assets.sh`.

At most two target builds run concurrently; each Go build uses two compiler
workers. Proxy settings can be passed through standard HTTPS_PROXY/HTTP_PROXY;
no machine-specific proxy is committed. Set NO_PROXY for localhost testing.

Targets: Linux amd64, 386, arm64, arm v5/v6/v7, mips, mipsle, mips64,
mips64le; Windows amd64/386; macOS amd64/arm64; FreeBSD amd64/386/arm (v7).
MIPS builds use softfloat. All CLI builds disable CGO. The GUI is released for
Windows amd64 and arm64 only (CGO disabled). GUI builds for other systems, APK,
SDK and Docker images are outside this release workflow; their source is retained.

Each dist/<target>_{client,server}.tar.gz includes the executable and LICENSE.
Windows executable names end in .exe. The NPS web interface is embedded; NPS
generates a default configuration on first startup when no configuration exists.
Live credentials, configurations and test profiles are never release assets.
dist/BUILDINFO.txt records version, source commit and compiler, plus gui_compiler,
gui_wails, gui_node and gui_yarn when GUI packages were built; SHA256SUMS covers
all archives (tar.gz and zip) and BUILDINFO.txt. Binary artifacts are ignored by
Git.

## Publish

Commit the source first, build all targets from a clean worktree, then run:

```bash
bash scripts/publish-release.sh
```

The script verifies the complete artifact list, source commit and checksums,
pushes the version tag, creates a draft and uploads all assets, compares remote
SHA-256 digests, then publishes the release as Latest. A release has 38 assets:
34 CLI archives, 2 GUI zips, BUILDINFO.txt and SHA256SUMS; a missing or extra
one fails the run.

scripts/verify-assets.sh, run first by the publish script, fails if any of the
36 archives is missing. For each GUI zip it checks that the zip holds only
npc-gui.exe and LICENSE, and that npc-gui.exe has the expected GOOS/GOARCH, CGO
off, the production tag, the wails version from go.mod, the HEAD commit with an
unmodified tree, and the Windows GUI subsystem (so no console window). It also
requires BUILDINFO.txt to name the same wails version.

GitHub Actions validates the CLI (Validate CLI) and cross-compiles both GUI
packages with the frontend build (Validate GUI, Go 1.25.6, Node 22); neither
publishes. No automatic Docker/GUI/mobile publishing occurs. Docs deploy only
through manual workflow_dispatch.

Linux amd64 is exercised locally. Other architectures are cross-compiled and
their binary metadata/archive contents validated, not claimed as hardware-tested.
The GUI zips are likewise cross-compiled on a non-Windows host; start-up, tray
and self-update on real Windows (amd64 and arm64) must be checked by hand before
announcing a release.
Keep a copy of the current executable and configuration before a later manual
deployment. Replacing/restarting production services is separate from publishing.
