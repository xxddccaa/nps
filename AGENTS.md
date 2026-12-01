# AGENTS.md

Rules for agents working in this repository. Release steps are in "Releasing"; follow them in order.

## Repository

- Fork of yisier/nps (baseline `e974cfb`, 0.26.38), maintained at https://github.com/xxddccaa/nps. Default branch `main`.
- Do not change the npc↔nps wire protocol (core version 0.26.0), so the clients stay compatible with upstream 0.26.x.
- One commit does one thing. Write the failing test first, then the fix, in the same commit. Commit messages are in Chinese, one line describing the behaviour change.
- Never push, tag or publish unless the user asked for it in the current conversation.

## Testing

| What | Command |
| --- | --- |
| Everything a CI run does | `bash scripts/test-cli.sh` (Linux amd64; Go 1.24.9 via `GOTOOLCHAIN`) |
| Same on macOS | `NPS_ROUND_TRIPS=500 NPS_SOAK_DURATION=1s bash scripts/test-cli.sh` |
| Release scripts | `bash scripts/test-release-scripts.sh` (seconds, offline, no real `gh` or `git push`) |
| GUI | `cd cmd/npc/npc-gui && go test -race -count=1 ./...`, and `cd frontend && npx vitest run` |
| GUI builds for Windows | `GOOS=windows CGO_ENABLED=0 go vet ./...` and `go build -tags production` |

- `go build ./cmd/nps/nps.go ./cmd/npc/npc.go` fails ("named files must all be in one directory"); build them one at a time.
- Never run `lib/nps_mux/mux_test.go` or `lib/pmux/pmux_test.go` unfiltered; they use fixed ports and wait forever. `test-cli.sh` selects the safe subsets.
- macOS has 16384 ephemeral ports. The default 10000 round trips of `tests/` exhaust them and fail with `can't assign requested address`; that is the host, not a regression. Use `NPS_ROUND_TRIPS=500` there, and run the full version on Linux (a container works: cross-compile the test binary with `go test -c`, run it in Ubuntu).
- The macOS `/bin/bash` is 3.2. Scripts under `scripts/` must work there (no `mapfile`, no `${var,,}`).
- The release-script tests must keep failing when a check is removed. After adding or changing a check, delete it temporarily and confirm a test goes red.

## Releasing

A release is a **version bump commit on `main`**, then a **rehearsal**, then the **real run**. Both runs are the `Release` workflow, started by hand.

### 1. Prepare (local)

1. Pick the next version and change `const VERSION` in `lib/version/version.go`. Also update the GUI metadata that must match it: `cmd/npc/npc-gui/build/` (`config.yml`, `windows/info.json`, `windows/wails.exe.manifest`, the NSIS, MSIX, nfpm and plist files); `go test ./...` in `cmd/npc/npc-gui` fails if one is missed.
2. Rewrite `RELEASE_NOTES.md`. Its first line must be exactly `# v<VERSION>`; the notes become the release body.
3. Run `bash scripts/test-cli.sh` and `bash scripts/test-release-scripts.sh`. Commit. Push to `main` (only when the user asked).

The tag is **created by the publish step**, not by hand. Never create or move a tag yourself: `check-release-source.sh` refuses a tag that already points at a different commit, and a published tag must not move.

### 2. Rehearse

```bash
gh workflow run release.yml -f tag=v<VERSION>
gh run watch
```

Without `publish=true` the workflow runs: source check → tests → build (one job per platform group) → assemble → `verify-assets.sh`. It publishes nothing and creates no tag. The assembled files stay as the `release-dist` artifact for 14 days.

### 3. Publish

Only after a green rehearsal on the same commit, and only when the user asked to publish:

```bash
gh workflow run release.yml -f tag=v<VERSION> -f publish=true
```

The publish job pushes the tag, creates a **draft** release, uploads all 38 assets, compares every remote SHA-256 with the local file, and only then makes it public. A release that is already public is never modified; a mistake means a new version.

### 4. When something fails

Do not start the whole workflow again. Open the run and use **Re-run failed jobs**:

| Failed job | What a re-run repeats | Notes |
| --- | --- | --- |
| `prepare` (source check) | Just that job | Fix the source (version, notes, not on `main`), push, start a new run. |
| `Build cli-N` / `Build gui-N` | Only that platform group | Other groups keep their artifacts (`fail-fast` is off). |
| `test` | Only the tests | Does not block the build, only the publish. |
| `assemble` | Assemble and verify | Needs all builds green. |
| `publish` | Only publishing | Resumes the existing draft; `--clobber` replaces partial uploads. Nothing is rebuilt. |

Artifacts expire after 14 days. If they are gone, start a new run.

### 5. After publishing

- Check https://github.com/xxddccaa/nps/releases: 38 assets, the release is **Latest**, the notes are right.
- Tell the user the GUI was only cross-compiled. Tray, single instance, autostart, hidden start and self-update on real Windows (amd64 and arm64) are **not verified by CI**. Give them the checklist from the previous release notes and do not claim it works.
- Do not touch deployed services. Publishing and deploying are separate.

### What is checked, and where

| Check | Script | Runs |
| --- | --- | --- |
| Tag equals `v<VERSION>`, notes match, commit on `origin/main`, tree clean, tag not moved | `scripts/check-release-source.sh` | `prepare` and `publish` |
| Every target built exactly once, same commit/version/compiler, no stray or corrupted file | `scripts/assemble-release.sh` | `assemble` |
| Binary metadata: GOOS/GOARCH, CGO off, commit, tree unmodified, GUI subsystem, wails version | `scripts/verify-assets.sh` | `assemble` and `publish` |
| Asset count and remote digests, then publish | `scripts/publish-release.sh` | `publish` |

### Adding a platform

Edit only the `targets` array in `build.assets.sh`, plus `targets` / `gui_targets` and the counts in `scripts/verify-assets.sh` and `expected_assets` in `scripts/publish-release.sh`. CI groups come from `build.assets.sh --list`. `scripts/test-release-scripts.sh` fails until the three agree.

### Locally building the assets (no GitHub)

```bash
bash build.assets.sh                 # all targets, or name some: bash build.assets.sh linux_amd64 windows_386
bash scripts/verify-assets.sh        # needs a full build
```

Run this in a normal clone, not a `git worktree`: Go does not stamp VCS data there and `verify-assets.sh` fails on it. The GUI targets need node, `zip`, yarn 1.x (or `npx`) and wails3 `v3.0.0-beta.12`; see `RELEASE.md`. If `proxy.golang.org` is unreachable, set `GOPROXY` in the environment for that run; never commit a proxy.

## Known limits

- CI could only be linted (`actionlint`) and its scripts exercised locally. A workflow's first real run is the first time GitHub-side behaviour (artifact names, permissions, `workflow_call`) is tested; treat the first rehearsal as that test.
- Linux full integration (10000 round trips, CPU and goroutine checks) passes in an Ubuntu container on arm64; GitHub's amd64 runner is not locally reproduced.
- Not covered by tests: `bridge_type=kcp`, `tls_enable=true` bridges, real Windows GUI behaviour.
