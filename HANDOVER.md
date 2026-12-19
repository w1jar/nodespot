# Handover notes

Read this first in a new session, then `docs/DESIGN.md`, `docs/API.md` and `CHANGELOG.md` (all on `main`). `STATE.md` next to this file on the `claude/state` branch holds the current working notes.

## What nodespot is

All-in-one multi-mode radio node for Raspberry Pi and mini PCs (Debian 12 or 13 / Raspberry Pi OS, arm64/amd64): the native node (`nodespot-node`, one radio, one active mode: AllStar, EchoLink, DMR, YSF, P25, NXDN, M17) and the web control panel. It continues the archived aslcp project (https://github.com/w1jar/aslcp, final release 2.4); nothing is migrated from it and there is no upgrade path (install fresh). See `docs/NATIVE_NODE.md` on `main`.

## Repository (single public repo)

- **`w1jar/nodespot`** holds everything: the source on `main` (README, LICENSE, SECURITY.md, issue forms in `.github/ISSUE_TEMPLATE`, screenshots in `docs/images`), the GitHub releases (created from the `vX.Y.Z` tags) and the signed apt repository on the **`gh-pages`** branch (`pool/`, `dists/`, `latest.json`, `latest-beta.json`, `install.sh`, keyring files, `index.html`). GitHub Pages serves `gh-pages` (root) at https://w1jar.github.io/nodespot, so the apt URL is `APT_URL` in the Makefile and workflows.
- `gh-pages` is written only by the workflows (`release.yml`, `promote.yml`, `apt-remove.yml`) through `packaging/apt-checkout.sh` and `packaging/publish-apt.sh`, using the built-in `github.token` (`permissions: contents: write`); there is no personal access token. Never edit or push `gh-pages` by hand.
- Work goes on `try/<topic>` branches, never on the `claude/<name>` branch a session is started on (owner, 2026-12-18: the session's own branch instruction does not override this; this includes docs-only work) (CI builds debs only for `try/**`, `main` and `release/**`). Push finished work without waiting to be told, unless the owner says to hold it; give the commit hash and the CI run link. A session's push may not start CI (the first push of a new branch did not on 2026-12-18, a later one did): if no run for the commit shows up within a minute, start it yourself (`gh api -X POST repos/w1jar/nodespot/actions/workflows/ci.yml/dispatches -f ref=<branch>`), then find the run by commit (`actions/runs?head_sha=<sha>`) (owner, 2026-12-18). The owner downloads the debs zip from the run page and installs the arm64 deb on the Pi by hand. When asked, open a PR and merge it as a merge commit. Never push to `main` directly. Don't delete branches from a session: it is blocked (owner, 2026-12-13); leave them. Design exploration (logos, mockups) goes on `design/<topic>` branches (owner, 2026-12-13: `design/branding`); CI builds no debs for them.
- Do not run "Publish dev build" (dev-build.yml) unless the owner asks. Never re-run failed CI jobs (the run page then hides the build artifact): fix and push instead. The `claude/state` branch holds `STATE.md` and this file (working notes, not shipped). Check `git remote get-url origin` before any git network command.
- Keep `STATE.md` current without being asked (owner, 2026-12-09: "always update state.md if relevant"): after a merge, a push of notable work, a release decision or a new open question, update it and push to `claude/state`. Keep it short: only open work, open questions, release status and procedures. When a release is tagged, drop its sections and move any lasting decision to "Decisions" below as one line.
- Because the repository is public, never commit secrets or real IPs. Callsigns and DMR IDs are public (sent on the air), so no need to hide them in code or chat, but docs and screenshots use made-up data.

- The home page https://w1jar.github.io/ is a separate repo, **`w1jar/w1jar.github.io`** (GitHub Pages from `main`, no custom domain); releases never change it (its version tag updates itself from `/nodespot/latest.json`). `https://w1jar.github.io/nodespot/` is the install page from `packaging/publish-apt.sh`. Check both when the hardware or feature list changes. Never use w1jar.net anywhere (owner, 2026-12-18: the custom domain was a mistake and is being removed; use only github.io addresses).

Setup is done (repository, `APT_SIGNING_KEY` secret, workflow permissions, Pages from `gh-pages` root). The signing key was made fresh for nodespot (uid "nodespot apt repository", RSA 4096); the maintainer keeps a copy, GitHub secrets cannot be read back.

## Releasing

Versions are plain `X.Y.Z`; the first release is 1.0.0. Every tag is first a beta; a release is a separate **promote** step. A repository without tags builds `0.0.0+dev.N.g<sha>` packages (N = commits on HEAD), which sort below 1.0.0.

1. Add a `## [X.Y.Z]` section to `CHANGELOG.md` on the branch being released (the release notes come from it) and merge it to `main` by PR. Tagging before main's CI finishes is fine: release.yml's test job skips the checks and tests when CI's `test` job already passed on the tagged commit (waiting up to 20 min for a CI run still going), else runs `go vet`, the web checks and `go test -race` itself and stops on failure. The debs build in parallel; publish waits for both.
2. The maintainer pushes the tag `vX.Y.Z`. Tag pushes from development sessions are blocked; do not work around that (the maintainer chose to keep the final say). Only tags of the form `vX.Y.Z` trigger the build.
3. `.github/workflows/release.yml` (taken from the tagged commit) tests and builds the arm64, amd64 and armhf debs, then `packaging/publish-apt.sh` puts them in `pool/beta`, writes `latest-beta.json`, signs (secret `APT_SIGNING_KEY`) and pushes to the `gh-pages` branch of this repository (built-in token); the debs are attached to a GitHub pre-release. Suite `beta` indexes all of `pool/`, suite `stable` only `pool/main`. `install.sh` is refreshed only when the published version is the newest in the pool. armhf (32-bit, GOARM=6) is published like the other architectures; a promote moves an armhf deb when the release has one (releases made before armhf came back have none). The newest 5 builds per architecture are kept in each pool directory (the version just added is never pruned).
4. After testing on a node (Updates > Beta), the maintainer runs the **Promote** workflow (Actions > Promote > Run workflow, input `version`, e.g. `1.0.0`, no leading v). It moves exactly those debs from `pool/beta` to `pool/main` (no rebuild), regenerates and signs both suites, updates `latest.json`, and marks the GitHub release as a full release (and "latest" if it is the newest stable version). It refuses a version that is not in the beta suite and is safe to run twice. Run it only after the tag's Release run has finished: both share the publish-apt concurrency group, and a newer waiting run cancels the older waiting one. If the release has deb assets they must be identical to the packages in the apt repo.
5. Nodes update from the Updates tab or `apt upgrade`; the channel (Release/Beta on the Updates tab) is the suite word in `/etc/apt/sources.list.d/nodespot.list`, switched by the helper ops `update-channel-stable|beta`.
6. **Remove from beta** (`.github/workflows/apt-remove.yml`, runs `publish-apt.sh --remove`): deletes apt packages from the beta pool only, by Debian version glob (never the stable pool, never GitHub releases); dry run unless `apply` is ticked; refuses if `keep_version` would be gone. Use it to pull a bad tag build that will never be promoted (so Beta nodes stop being offered it), or to clear versions that were never promoted (glob `1.*` clears every beta-only package; Debian versions have no `v`, so `v*` matches nothing). Without it they drop out on their own (newest 5 per architecture and pool). Its defaults (`2.0.0~beta*`, keep `1.1.16`) are left over from the old `~beta` cleanup: always type both.
7. **Delete releases** (`.github/workflows/release-delete.yml`): deletes GitHub pre-releases (the page and its attached debs) by tag glob, never full releases; with `delete_tags` also the matching tags, except a full release's tag; dry run unless `apply` is ticked. It does not touch the apt repository. To clear all old pre-releases, run it with glob `v1.*` (it refuses `*` and `v*`) right after a promote has finished, when no newer tag is waiting in beta (the glob would delete that one too); it does not match the `dev-builds` pre-release that "Publish dev build" uses, so that stays. Its default glob (`v2.0.0-beta.*`) is a leftover.

## Current state

- See `STATE.md` (latest release, work in progress, open questions).

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## Working agreements

- `CLAUDE.md`: subagents with the cheapest adequate model: Haiku for mechanical work (searches, tests, builds, screenshots, wording sweeps), Sonnet for well-defined coding and most UI/docs; the main session does design, judgment calls, radio/protocol/safety code and merge conflicts, and reviews subagent diffs (the diff, not the summary). Don't edit `web/src` while `make manual` runs: the dev server reloads and the screenshot pass fails.
- The repository is public. Bug reports go to its issues; security reports via GitHub private vulnerability reporting.
- Never commit real secrets or IPs. Docs, screenshots and the mock use placeholders (N0CALL, node numbers 1997 to 2002, 192.0.2.x).
- Before starting a task, ask "Is that it, or do you have more for this commit?" and put everything listed into one commit (CLAUDE.md).
- Screenshots and manual (CLAUDE.md): don't update them while a feature is being worked on or tested; when a PR is ready and they are pending, refuse once to merge it without them.
- Release numbers: latest tag patch + 1 unless the owner says otherwise; CHANGELOG entries go straight under `## [X.Y.Z] - date` for that release (never Unreleased), sections Added, Changed, Fixed. Before the owner tags, remind them of stale docs (screenshots, docs/API.md, docs/MANUAL.md and its PDF via `make manual`).

## Decisions (owner)

- K4H818 (on main for 1.5.2, experimental, untested on hardware): research and next steps in docs/K4H818.md section 10 "Next round"; full history on branch `try/k4h818` (keep it). COS default is GPIO2 not inverted (as SHARI), CSS off by default, a frequency read-back mismatch is an error. Radio-behavior code (presets, programming, PTT) is main-session work; review line by line.

- DMR Homebrew tunes (1.7.15, owner 2026-12-19): a tuned static on BrandMeister Homebrew and DMR+ is held by voice (Tune hold, default 15 min, restarts on calls with speech, not kerchunks; then the statics play again, nothing sent); dynamics end 15 min after the last keyup; TGIF tunes are not timed (until another tune, TG 4000 or the X); with exactly one static an untuned keyup goes to it.

## Layout cheat sheet

- `cmd/nodespot` (server, `nodespot admin ...` CLI), `cmd/nodespot-helper` (root helper, fixed ops over a unix socket).
- `cmd/nodespot-node` (the native node daemon, `internal/native/...`), `internal/`: `api`, `auth`, `store` (SQLite), `backup`, `updates`, `helper`, `debver`, `diag`, `schedules` (`docs/SCHEDULES.md`), `webui` (embedded UI). `nodespot --demo` runs a simulated node.
- `web/` (Svelte 5 + Vite + Tailwind; `npm run dev:mock` for a mock API), `packaging/` (nfpm, systemd units, postinst, install.sh, publish-apt.sh), `tools/capture-ami.sh`.
- Commands: `make web`, `make build`, `make debs`, `make test`, `make demo`.

## Experiments (try/* branches)

To try an idea on one node without a release: push it to a branch `try/<name>`. CI builds the debs and attaches them to the run as the artifact `debs-try-<name>-<version>` (kept 14 days); nothing goes to the apt repository or GitHub releases. Untagged builds are versioned `X.Y.Z+dev.N.g<sha>` (N commits after the last release tag `vX.Y.Z`), or `0.0.0+dev.N.g<sha>` while there is no tag at all; both sort below the next release, so it installs over them. Install on the node with `sudo apt install ./nodespot_<version>_<arch>.deb`; go back with `sudo apt install --allow-downgrades nodespot=<release>`. If an experiment changes the database or config format, say so: going back may need care. To keep it, merge the branch to `main` (it then ships in the next release).

Parked and running experiments, with their status and how to resume: `docs/EXPERIMENTS.md`.
