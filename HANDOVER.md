# Handover notes

Read this first in a new session, then `docs/DESIGN.md`, `docs/API.md` and `CHANGELOG.md` (all on `main`). `STATE.md` next to this file on the `claude/state` branch holds the current working notes.

## What nodespot is

All-in-one multi-mode radio node for Raspberry Pi and mini PCs (Debian 12 or 13 / Raspberry Pi OS, arm64/amd64): the native node (`nodespot-node`, one radio, one active mode: AllStar, EchoLink, DMR, YSF, P25, NXDN, M17) and the web control panel. It continues the archived aslcp project (https://github.com/w1jar/aslcp, final release 2.4); nothing is migrated from it and there is no upgrade path (install fresh). See `docs/NATIVE_NODE.md` on `main`.

## Repository (single public repo)

- **`w1jar/nodespot`** holds everything: the source on `main` (README, LICENSE, SECURITY.md, issue forms in `.github/ISSUE_TEMPLATE`, screenshots in `docs/images`), the GitHub releases (created from the `vX.Y.Z` tags) and the signed apt repository on the **`gh-pages`** branch (`pool/`, `dists/`, `latest.json`, `latest-beta.json`, `install.sh`, keyring files, `index.html`). GitHub Pages serves `gh-pages` (root) at https://w1jar.github.io/nodespot, so the apt URL is `APT_URL` in the Makefile and workflows.
- `gh-pages` is written only by the workflows (`release.yml`, `promote.yml`, `apt-remove.yml`) through `packaging/apt-checkout.sh` and `packaging/publish-apt.sh`, using the built-in `github.token` (`permissions: contents: write`); there is no personal access token. Never edit or push `gh-pages` by hand.
- Work goes on `try/<topic>` branches (CI builds debs only for `try/**`, `main` and `release/**`). Push finished work without waiting to be told, unless the owner says to hold it; give the commit hash and the CI run link. The owner downloads the debs zip from the run page and installs the arm64 deb on the Pi by hand. When asked, open a PR and merge it as a merge commit. Never push to `main` directly. Design exploration (logos, mockups) goes on `design/<topic>` branches (owner, 2026-12-13: `design/branding`); CI builds no debs for them.
- Do not run "Publish dev build" (dev-build.yml) unless the owner asks. Never re-run failed CI jobs (the run page then hides the build artifact): fix and push instead. The `claude/state` branch holds `STATE.md` and this file (working notes, not shipped). Check `git remote get-url origin` before any git network command.
- Keep `STATE.md` current without being asked (owner, 2026-12-09: "always update state.md if relevant"): after a merge, a push of notable work, a release decision or a new open question, update it and push to `claude/state`. Keep it short: only open work, open questions, release status and procedures. When a release is tagged, drop its sections and move any lasting decision to "Decisions" below as one line.
- Because the repository is public, never commit secrets or real IPs. Callsigns and DMR IDs are public (sent on the air), so no need to hide them in code or chat, but docs and screenshots use made-up data.

- The home page https://w1jar.net/ is a separate repo, **`w1jar/w1jar.github.io`** (GitHub Pages from `main`, CNAME w1jar.net); releases never change it (its version tag updates itself from `/nodespot/latest.json`). `https://w1jar.net/nodespot/` is the install page from `packaging/publish-apt.sh`. Check both when the hardware or feature list changes.

Setup is done (repository, `APT_SIGNING_KEY` secret, workflow permissions, Pages from `gh-pages` root). The signing key was made fresh for nodespot (uid "nodespot apt repository", RSA 4096); the maintainer keeps a copy, GitHub secrets cannot be read back.

## Releasing

Versions are plain `X.Y.Z`; the first release is 1.0.0. Every tag is first a beta; a release is a separate **promote** step. A repository without tags builds `0.0.0+dev.N.g<sha>` packages (N = commits on HEAD), which sort below 1.0.0.

1. Add a `## [X.Y.Z]` section to `CHANGELOG.md` on the branch being released (the release notes come from it) and merge it to `main` by PR. Tagging before main's CI finishes is fine: release.yml's test job skips the checks and tests when CI's `test` job already passed on the tagged commit (waiting up to 20 min for a CI run still going), else runs `go vet`, the web checks and `go test -race` itself and stops on failure. The debs build in parallel; publish waits for both.
2. The maintainer pushes the tag `vX.Y.Z` (or creates it on https://github.com/w1jar/nodespot/releases/new, target `main`, "pre-release" ticked). Tag pushes from development sessions are blocked; do not work around that (the maintainer chose to keep the final say). Only tags of the form `vX.Y.Z` trigger the build.
3. `.github/workflows/release.yml` (taken from the tagged commit) tests and builds the arm64, amd64 and armhf debs, then `packaging/publish-apt.sh` puts them in `pool/beta`, writes `latest-beta.json`, signs (secret `APT_SIGNING_KEY`) and pushes to the `gh-pages` branch of this repository (built-in token); the debs are attached to a GitHub pre-release. Suite `beta` indexes all of `pool/`, suite `stable` only `pool/main`. `install.sh` is refreshed only when the published version is the newest in the pool. armhf (32-bit, GOARM=6) is published like the other architectures; a promote moves an armhf deb when the release has one (releases made before armhf came back have none). The newest 5 builds per architecture are kept in each pool directory (the version just added is never pruned).
4. After testing on a node (Updates > Beta), the maintainer runs the **Promote** workflow (Actions > Promote > Run workflow, input `version`, e.g. `1.0.0`, no leading v). It moves exactly those debs from `pool/beta` to `pool/main` (no rebuild), regenerates and signs both suites, updates `latest.json`, and marks the GitHub release as a full release (and "latest" if it is the newest stable version). It refuses a version that is not in the beta suite and is safe to run twice. If the release has deb assets they must be identical to the packages in the apt repo.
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
- Release numbers: latest tag patch + 1 unless the owner says otherwise; CHANGELOG entries go straight under `## [X.Y.Z] - date` for that release (never Unreleased), sections Added, Changed, Fixed. Before the owner tags, remind them of stale docs (screenshots, docs/API.md, docs/MANUAL.md and its PDF via `make manual`).
- Design preferences from the maintainer: dark theme default; AllScan-like density (status table at top with red = TX / keyed link, green = local RX, then the connect bar with "Disconnect before Connect" on and "Disconnect before Monitor" off, then a favorites table; network list always open); no PHP; easy install/update; one port with public view + login.

## Decisions (owner)

- QSO log: no LoTW ("we are not logging to lotw period"); all stored and exported times UTC. Band is required to end a QSO because QRZ.com silently drops ADIF records without BAND. COMMENT = "<Network> <TG x|link> - <notes>" (QRZ shows it). Never prefill the station's own call or IDs (Beacon echoes them). Declined: minimize, a draggable QSO window, a grid field in Settings → Station.
- QSO log storage (owner's design, 1.4.8): its own qso.db, a separate backup part; a full restore merges (never replaces) the log with the import's duplicate rule, so a QSO deleted after the backup comes back (accepted). Imported QSOs count as exported.
- BrandMeister statics follow the login type, automatically (owner, 2026-12-09): the node remembers each static's duplex timeslot; a simplex login (simplex hat or Split) moves them to slot 0, back to duplex restores them; a static added while simplex goes to TS2. BM ignores statics on the wrong slot for the login type (tested). Without an API key: warning only.
- hamdb.org: lookup on by default (off only if stored "false"; hamdb.org caches each call 24 h on Cloudflare). QSO lookups respect the switch ("respect the switch"), skip the daily cap and never look up the station's own call. radioid.net has names but no grids; hamdb.org covers only some countries.
- Split timeslots: "Reply follows the call" was dropped ("drop it"). "TS1 reply went to TS2" is not a node bug: the radio's Reply uses the channel's programmed timeslot.
- Listen in the browser (1.4.10): never plays the radio's own RF audio; parrot/echo returns do play; hat Listen emphasis on by default (owner, 2026-12-09).
- Secure access: HTTPS uses a self-signed certificate made on the node; no certificate upload, ever; no root-certificate install for users.
- Browser push-to-talk (1.4.12): network only, never keys the local radio, no CW ID count; talker = station call + "Web"; uses the tile's slot/TG; refused while the slot is busy; button greyed until that tile's Listen is on (PTT never starts Listen); Space holds to talk on the playing tile; switch in Settings > Station, off by default, server-enforced. Parrot plays browser TX back on the radio by design.
- Bridged modes on a DMR hat (ASL/EchoLink/P25/M17): rf.Bridge's Listen tap would publish the radio's own audio per the code, but the owner heard nothing on hardware and chose to leave it alone (2026-12-10). Do not change unless asked.
- Release numbers: after 1.4.17 the owner moved to 1.5.0 (2026-12-10); patch + 1 from there unless told otherwise.
- Dashboard (1.5.0): no Connections page; the mode row is an explicit list edited in the Modes popup; the tile shows no "Your transmissions go to …" or "Connection details" (owner, 2026-12-11); BrandMeister TG 9990 is always a private call.
- Your own transmissions (1.5.1): browser PTT and a keyup on your radio look the same on the tile: blue (RX tone) with your own callsign ("Web · <time> left" / "Radio · sending to <mode>"), never "Local station"; the PTT button stays red. Last heard keeps Log QSO on your own call (owner: leave it, 2026-12-11).
- Don't delete branches from a session: it is blocked (owner, 2026-12-13); leave them.
- Promote only after the tag's Release run has finished: both share the publish-apt concurrency group, and a newer waiting run cancels the older waiting one.
- K4H818 (on main for 1.5.2, experimental, untested on hardware): research and next steps in docs/K4H818.md section 10 "Next round"; full history on branch `try/k4h818` (keep it). COS default is GPIO2 not inverted (as SHARI), CSS off by default, a frequency read-back mismatch is an error. Radio-behavior code (presets, programming, PTT) is main-session work; review line by line.
- Accepted: radioHeardBack returns false for all Reflector calls since 9199a08 (NXDN own-ID echo not matched); parrots are covered by parrotCall. The owner has no NXDN parrot to test.
- DMR timeslots (1.6.7, owner, 2026-12-13; design in docs/DMR_STATICS.md): first call wins per slot; call hang 10 s; a tuned TG mutes the statics; BM Homebrew and DMR+ start with nothing tuned and tunes end 15 min after the last keyup (nodespot timer, countdown on the tile); TGIF tunes never expire; X on a tuned BM static only untunes (never edits the profile); no tune kerchunk to a static on its slot; the tile caller line shows the callsign only (1.7.3). While fixing, do not rebuild the manual; retake it once before the release.
- DMR tile (1.7.3, owner, 2026-12-14): the head is the bare talkgroup number; a small lowercase state line follows the name ("World-wide · receiving", "· hang 10 s", "· hang 15 min" in blue after a connect). The 15-minute timer is a "hang" ("hang N min", node detail too; the web also reads the old "tuned N min"). No "TG" prefix on the tile, in the Connect dialog, caller sheet ("Talkgroup 91"), Now calling bar or Last Heard; no "Node" in ASL Last Heard. Favorite pills still use "TG 3100 · hang 7 s" (hangText).
- Homebrew package field (1.7.4, owner, 2026-12-14): with an MMDVM hat the RPTC package is `MMDVM_<board>` from the modem's version text (MMDVMHost's names), without one `MMDVM_nodespot`; nodespot names itself only in the software field (`YYYYMMDD_nodespot`). BrandMeister shows `MMDVM_MMDVM_HS` as "MMDVM_HS (MMDVM)".
- Name (owner, 2026-12-13): stays lowercase **nodespot**. In documentation prose the product name is bold (**nodespot**), not in headings; commands, package names and paths stay in code style (`nodespot admin`). Logo (owner, 2026-12-13): a hotspot with a stub antenna sending waves (nodespot = node + hotspot, not a place); blue tile for the favicon/app icon, tile-less in the accent colour in the app header, login and setup, with the name in plain text (not two-tone); proposals on `design/branding`.

## Layout cheat sheet

- `cmd/nodespot` (server, `nodespot admin ...` CLI), `cmd/nodespot-helper` (root helper, fixed ops over a unix socket).
- `cmd/nodespot-node` (the native node daemon, `internal/native/...`), `internal/`: `api`, `auth`, `store` (SQLite), `backup`, `updates`, `helper`, `debver`, `diag`, `schedules` (`docs/SCHEDULES.md`), `webui` (embedded UI). `nodespot --demo` runs a simulated node.
- `web/` (Svelte 5 + Vite + Tailwind; `npm run dev:mock` for a mock API), `packaging/` (nfpm, systemd units, postinst, install.sh, publish-apt.sh), `tools/capture-ami.sh`.
- Commands: `make web`, `make build`, `make debs`, `make test`, `make demo`.

## Experiments (try/* branches)

To try an idea on one node without a release: push it to a branch `try/<name>`. CI builds the debs and attaches them to the run as the artifact `debs-try-<name>-<version>` (kept 14 days); nothing goes to the apt repository or GitHub releases. Untagged builds are versioned `X.Y.Z+dev.N.g<sha>` (N commits after the last release tag `vX.Y.Z`), or `0.0.0+dev.N.g<sha>` while there is no tag at all; both sort below the next release, so it installs over them. Install on the node with `sudo apt install ./nodespot_<version>_<arch>.deb`; go back with `sudo apt install --allow-downgrades nodespot=<release>`. If an experiment changes the database or config format, say so: going back may need care. Keep or drop: merge the branch to `main` (it then ships in the next release) or delete it.

Parked and running experiments, with their status and how to resume: `docs/EXPERIMENTS.md`.
