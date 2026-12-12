# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (try/asl-scan merged to main as PR #66, ready for the owner to tag 1.6.2).

## Releases

- Latest release: v1.6.1 (PR #65, merge ccecf3d; background modes off by default on 32-bit boards), tagged 2026-12-12, not promoted. The owner may hold off promoting it for now; 1.6.0 will not be promoted. The promoted (stable) release is still v1.5.4.
- Next release: 1.6.2. PR #66 (try/asl-scan) merged 2026-12-12 (merge 5b25806), CI green; docs done (screenshots, PDF, CHANGELOG order). Waiting for the owner to tag v1.6.2.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- `try/asl-scan`, MERGED as PR #66 (commits 66b501c, 286f7bb, 14fea45, d7e1a6e, b52de47, 0004dcf, 7ed47e9, 82ec418, 8d7a6d3, 15b78e1, 8fc1a20, b3f0e18, 6faf8b2, 26227f2, bdc66b4; CI green through bdc66b4; b3f0e18 CI failed on a flaky TestScanTakenKeyedHandsBackKeyed, fixed by 26227f2), for 1.6.2, no PR yet:
  - ASL scan links: live monitor-style links to AllStar favorites (all while ASL is active, pinned only in the background, none when ASL is off; audio thrown away). Node status `scan`, control op `scan`.
  - Dots on every ASL favorite (favorites table, Pinned row, Tune dialog): green linked, pulsing red keyed, pale green scanned and idle, grey not scanned.
  - The stats.allstarlink.org favorites scan (favstats) is removed completely (owner: "clunky and inaccurate").
  - Fixed: statpost and registration only while ASL runs. Found because the owner's Shari (1.5.4, ASL configured but off, same node number) overwrote the main node's stats page with "no links", and could take its incoming links. Link post now goes out 200 ms after a link change, as app_rpt does.
  - Owner agreed: register only while ASL runs; separate node numbers per machine are the right setup.
  - Owner chose: a node that ends a scan link itself (e.g. parrot 55553) is not scanned again until ASL restarts or its favorite is added/edited (state `ended`, grey dot).
  - Scan links were reported to AllStarLink as `R` links (14fea45); the owner had it rolled back in b52de47 ("looks wrong"). Only the real link is reported.
  - ASL setting "Never scan these nodes" (`scan_skip`, node numbers, empty by default): those favorites get no scan link. Auto-skip of nodes that end a scan link is kept (owner).
  - Dashboard Last heard: switch "Active mode" (default; Split: both slots' modes) / "All modes", remembered in localStorage `lastHeardAll`; heard log fetched with limit 200 (0004dcf). Owner: "too much for many active modes in the background".
  - Faster switches (7ed47e9): BM stop-drops run in the background, both slots at once, BM start waits for them (bmStopDrops); ASL registration alert only on lastError (no flash while registering); one Homebrew login timeout keeps LoginPending, second in a row is LoginFailed.
  - Favorite back to scan after disconnect (82ec418): cause was the far node hanging up the instant redial (cause 16) -> scanRedial 10 min. Now ScanSettle 3 s after our link to the node ends, and that first dial's failure retries on RetryMin. Scan dot says "Connecting (last try: err)". Owner added 55553 to Never scan. On 82ec418 ECR (27339) still hung up both redials -> 8d7a6d3: Disconnect/Connect-elsewhere keeps the dialed call and hands it to the scan link (handOver, like ASL3 transceive->monitor); not when the call is from the fixed IAX port (inbound off) or incoming. Owner verified on 8d7a6d3: disconnect works, but connecting to ECR then failed (cause 16): 15b78e1 makes Connect take over the scan link's call (takeScan). Owner to verify.
  - Hat air view: the same AllStar talker keying again during one hat transmission now resumes the aired call (fixes the tile losing its talker a minute into a long ASL transmission). Owner will report if it recurs.
  - 8fc1a20: switching favorites mid-call: takeScan reads key state after the scan link stops (lost keyup -> "Someone" on a hat); handed-over call starts keyed; hat air view: another AllStar talker takes over an aired call, nameless air call claimed by the AllStar talker; linked favorite dot pulses in tile row and Tune list. b3f0e18: a call taken over mid-transmission is handed back keyed (pump starts with the key state). 6faf8b2: handovers read RxKeyed from the iax2 call, log keyed+tracked. Owner confirmed on 6faf8b2: the favorite left mid-transmission keeps pulsing red (earlier report was an older build). 26227f2: Connect/Disconnect hold rescans (a concurrent rescan hung up the handed-back call and redialed it idle); adopted scan links start in their state with the call registered. bdc66b4: on a hat, switching from a talking node to an idle one showed the old node's callsign/TX on the new one (and pulsed its dot) while the hat played the old call out; the air view now ends the old node's calls when the ASL target changes (retarget, cut calls keep their transmission for a new node's talker to take over). Owner confirmed bdc66b4 works. Possible next: raise scan link drop/redial logs from Debug to Info (offered, not asked); a one-off grey 674980 on a pre-6faf8b2 build was not explained.
  - f89dcd0: ASL tile title shows the node number ("ASL 1999"); manual screenshots asl-scan-dots, asl-never-scan, last-heard; mock ASL nodes renumbered to 1997-2002; all screenshots and PDF retaken. Scan-link Debug->Info logging idea dropped by owner.
- BrandMeister last-heard scraping: not started; scope to be agreed with the owner.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
