# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.5 tagged; 1.6.6 candidate try/scrap-remote-dots: ASL scan links removed, BM last heard parked).

## Releases

- Latest release: v1.6.5 (tagged by the owner 2026-12-12 on 63b0d48; release run 49037830801). Next release: 1.6.6.
- Latest release: v1.6.4 (tagged by the owner 2026-12-12; release run 49 succeeded, pre-release, promote is the owner's step). Next release: 1.6.5.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- RELEASED in v1.6.3. BrandMeister last-heard dot: branch `try/bm-lastheard` (merged), last commit 8ec225f. Owner's scope: every BM favorite and pin always has a dot like ASL scan: grey not followed, pale green followed, solid green linked, pulsing red someone talking on that TG anywhere on BM (SSE bmactive {followed, tgs}); dot only, no callsign; server side; while BM runs, active (or a Split slot) or in the background (owner, 2026-12-12). Feed: Socket.IO at wss://api.brandmeister.network/lh/ (EIO=4), join one room `dst_<TG>` per favorite (the brandmeister.network/#/lh filter does the same; `everything` is the whole network, ~15 KB/s); events mqtt/LH Session-Start/-Update (every 2-3 s)/-Stop, 15 s expiry. TG 8, 9, 4000, 9990 not followed. Same commit fixes Split tile last heard per mode (BM TS1 caller showed on a DMR master's TS1 tile) and the mode chip dot (b89a3b1: chipTx now reads live Now calling, not the stale mode list; it never lit in Split and could flash red after a switch; next commit drops radio PTT from it: the hat plays the old mode's call out of its buffer after a switch). Owner: chip lights for traffic on the tuned target, not on favorites; that is OK. Manual screenshots and PDF regenerated in fa79ff4 (make manual). Open: owner saw a BM X on TS1 (91 dynamic, Duplex) not unlink after a restart with a new build; only Drop dynamics stopped it; a retest worked. 7abd906 logs the unlink path and reason (TG 4000 + why, or nothing sent); waiting for it to recur. Owner tested 7abd906 at 13:01: X on TS1 dropped through the API. Node logs are in `journalctl -u nodespot-node` (not `-u nodespot`, which is the web panel). A tile can show the in-flight over for a few seconds after X (silent); it also played on the radio. 8ec225f (homebrew rxtx.go goneTG): unlink ends the call on air and drops that TG on that slot (DMR mode only, not TGIF) until retune or new login; a new stream on it logs once "TG N still arriving on TSn after it was unlinked". Owner tested 8ec225f: X on TS1 and TS2 via API, tile and radio stayed quiet. PR https://github.com/w1jar/nodespot/pull/67 merged into main as merge commit 130ea96 (2026-12-12). Released as v1.6.3.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.
- 1.6.4 MERGED to main: PR https://github.com/w1jar/nodespot/pull/68, merge commit 36861b4 (from try/release-1.6.4, which merged try/dmr-rx-wanted, try/static-dots and try/tune-dialog-rows). CI green. Owner tagged v1.6.4; release workflow (run 49) succeeded: GitHub pre-release with 3 debs + apt repo; promoting is the owner's step (promote.yml). The owner was testing on the Pi when they asked to merge; no result reported yet. Owner: a non-tuned, non-static favorite pulsing red comes from the BM feed, keep as is.
- 1.6.5 MERGED to main: PR https://github.com/w1jar/nodespot/pull/69, merge commit 63b0d48 (try/release-1.6.5 = try/asl-keep-registration 4a2dd7c + try/flaky-tune-guided bcc4dd9, 55fc94e). CI green (run 49021881651). Tagged v1.6.5. Contents: ASL "Keep ASL registration active even when the mode is turned off" (register_always, default on); Dashboard alert refusedOut for links refused within 10 min of registering; test flake fixes (TestRadioTuneGuided, TestStatLinksConnecting, TestScanAfterDroppedSettlesAndRetries: failOnce).
- TGIF last heard: DROPPED by the owner (2026-12-12). Research kept on try/tgif-lastheard (49216d2), not pursued.
- 1.6.6 candidate: try/scrap-remote-dots b5df0f5 (one commit, pushed; CI run 49037641758). Owner decision: ASL scan links REMOVED (private node owners would pay bandwidth for monitor audio nobody hears; no return to stats.allstarlink.org polling either), BrandMeister last-heard feed PARKED. Docs: docs/REMOVED-asl-scan.md, docs/PARKED-bm-lastheard.md. New dot rule for every favorite and pin in every mode, our node only: grey not connected, green connected (DMR statics of a running mode count), red call coming through our node. scan_skip is a Legacy key (ignored, dropped on save). Disconnect hangs up again. CHANGELOG 1.6.6 (Changed, Removed), MANUAL/API/NATIVE_NODE/DV, screenshots and PDF regenerated (new favorite-dots.png). Not merged; no PR yet.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
