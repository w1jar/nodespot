# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.4 tagged; 1.6.5 on try/release-1.6.5; TGIF last-heard research started).

## Releases

- Latest release: v1.6.2 (PR #66, merge 5b25806; AllStar scan links), tagged 2026-12-12 (Release run https://github.com/w1jar/nodespot/actions/runs/48941209475 was still running at the time of writing; check it finished before promoting). Not promoted: the owner is holding the 1.6 promote until later (2026-12-12). The promoted (stable) release is still v1.5.4. When the owner asks, promote v1.6.2 (not 1.6.0 or 1.6.1).
- Latest release: v1.6.4 (tagged by the owner 2026-12-12; release run 49 succeeded, pre-release, promote is the owner's step). Next release: 1.6.5.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- RELEASED in v1.6.3. BrandMeister last-heard dot: branch `try/bm-lastheard` (merged), last commit 8ec225f. Owner's scope: every BM favorite and pin always has a dot like ASL scan: grey not followed, pale green followed, solid green linked, pulsing red someone talking on that TG anywhere on BM (SSE bmactive {followed, tgs}); dot only, no callsign; server side; while BM runs, active (or a Split slot) or in the background (owner, 2026-12-12). Feed: Socket.IO at wss://api.brandmeister.network/lh/ (EIO=4), join one room `dst_<TG>` per favorite (the brandmeister.network/#/lh filter does the same; `everything` is the whole network, ~15 KB/s); events mqtt/LH Session-Start/-Update (every 2-3 s)/-Stop, 15 s expiry. TG 8, 9, 4000, 9990 not followed. Same commit fixes Split tile last heard per mode (BM TS1 caller showed on a DMR master's TS1 tile) and the mode chip dot (b89a3b1: chipTx now reads live Now calling, not the stale mode list; it never lit in Split and could flash red after a switch; next commit drops radio PTT from it: the hat plays the old mode's call out of its buffer after a switch). Owner: chip lights for traffic on the tuned target, not on favorites; that is OK. Manual screenshots and PDF regenerated in fa79ff4 (make manual). Open: owner saw a BM X on TS1 (91 dynamic, Duplex) not unlink after a restart with a new build; only Drop dynamics stopped it; a retest worked. 7abd906 logs the unlink path and reason (TG 4000 + why, or nothing sent); waiting for it to recur. Owner tested 7abd906 at 13:01: X on TS1 dropped through the API. Node logs are in `journalctl -u nodespot-node` (not `-u nodespot`, which is the web panel). A tile can show the in-flight over for a few seconds after X (silent); it also played on the radio. 8ec225f (homebrew rxtx.go goneTG): unlink ends the call on air and drops that TG on that slot (DMR mode only, not TGIF) until retune or new login; a new stream on it logs once "TG N still arriving on TSn after it was unlinked". Owner tested 8ec225f: X on TS1 and TS2 via API, tile and radio stayed quiet. PR https://github.com/w1jar/nodespot/pull/67 merged into main as merge commit 130ea96 (2026-12-12). Released as v1.6.3.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.
- 1.6.4 MERGED to main: PR https://github.com/w1jar/nodespot/pull/68, merge commit 36861b4 (from try/release-1.6.4, which merged try/dmr-rx-wanted, try/static-dots and try/tune-dialog-rows). CI green. Owner tagged v1.6.4; release workflow (run 49) succeeded: GitHub pre-release with 3 debs + apt repo; promoting is the owner's step (promote.yml). The owner was testing on the Pi when they asked to merge; no result reported yet. Owner: a non-tuned, non-static favorite pulsing red comes from the BM feed, keep as is.
- 1.6.5 candidate: branch `try/release-1.6.5` (merge of try/asl-keep-registration 4a2dd7c + try/flaky-tune-guided bcc4dd9), pushed, CI https://github.com/w1jar/nodespot/actions/runs/49021242643. No PR yet: the owner does a once-over first.
  - try/asl-keep-registration (4a2dd7c): ASL setting "Keep ASL registration active even when the mode is turned off" (register_always, default on, visible) restores pre-1.6.2 behaviour (owner hit cause code 0 refusals after stopping all modes for an update: registration lapsed, other nodes refuse up to ~10 min). Plus a Dashboard alert (status field refusedOut) when a node refuses/hangs up on our link within 10 min of registering (reboot/update). CHANGELOG 1.6.5, docs, manual retaken.
  - try/flaky-tune-guided (bcc4dd9): test-only fixes for TestRadioTuneGuided (poll limit 5 s -> 30 s) and TestStatLinksConnecting (regBG). No CHANGELOG entry.
- TGIF last heard (owner 2026-12-12): nodespot has none today; owner wants to build it, like the BM feed. Research first (is there an API/socket better than scraping), on branch try/tgif-lastheard; no code until the owner picks an approach.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
