# CLI Releases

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
GOARM so the updater selects the matching v5, v6, or v7 archive.

## Validation

Prerequisites: Linux amd64, Go toolchain download access, gcc for the race
detector, git, bash, tar, sha256sum, and getconf. Release builds use Go 1.24.9.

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

```bash
bash build.assets.sh                 # All 17 targets, 34 packages
bash build.assets.sh linux_amd64     # One target for development
```

At most two target builds run concurrently; each Go build uses two compiler
workers. Proxy settings can be passed through standard HTTPS_PROXY/HTTP_PROXY;
no machine-specific proxy is committed. Set NO_PROXY for localhost testing.

Targets: Linux amd64, 386, arm64, arm v5/v6/v7, mips, mipsle, mips64,
mips64le; Windows amd64/386; macOS amd64/arm64; FreeBSD amd64/386/arm (v7).
MIPS builds use softfloat. All CLI builds disable CGO. GUI, APK, SDK and Docker
images are outside this release workflow; their source is retained.

Each dist/<target>_{client,server}.tar.gz includes the executable and LICENSE.
Windows executable names end in .exe. The NPS web interface is embedded; NPS
generates a default configuration on first startup when no configuration exists.
Live credentials, configurations and test profiles are never release assets.
dist/BUILDINFO.txt records version, source commit and compiler; SHA256SUMS covers
all archives and BUILDINFO.txt. Binary artifacts are ignored by Git.

## Publish

Commit the source first, build all targets from a clean worktree, then run:

```bash
bash scripts/publish-release.sh
```

The script verifies the complete artifact list, source commit and checksums,
pushes the version tag, creates a draft and uploads all assets, compares remote
SHA-256 digests, then publishes the release as Latest. GitHub Actions only
validates the CLI; no automatic Docker/GUI/mobile publishing occurs. Docs deploy
only through manual workflow_dispatch.

Linux amd64 is exercised locally. Other architectures are cross-compiled and
their binary metadata/archive contents validated, not claimed as hardware-tested.
Keep a copy of the current executable and configuration before a later manual
deployment. Replacing/restarting production services is separate from publishing.
