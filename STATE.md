# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-13 (v1.6.11 promoted; branding proposals).

## Releases

- Latest release: v1.6.11 (tagged on 6ccde11, PR #75; promoted to stable by the owner; it includes 1.6.9 and 1.6.10, never promoted on their own). Next release: 1.7.0 (owner). The mistyped tag v.1.6.11 (same commit) can be deleted by the owner.

## In progress

- 1.7.0 (owner chose 1.7.0) PR #76 on try/new-logo MERGED 2026-12-13 as 8b51824 (head e362947), owner tested all OK; owner tagged v1.7.0, then deleted the tag/release to refresh docs. PR #77 (try/docs-1.7.0, 8f1311e, CI ok): manual screenshots + PDF rebuilt, Parrot picture = tile with Codec, MANUAL version line 1.4.0 -> 1.7.0. #77 merged as 0cb30b6. v1.7.0 tagged by owner.
- 1.7.1: PR #78 (try/connect-button, tile's Tune button renamed Connect with plug icon, docs/screenshots/PDF updated) merged as 06b974b9. Tagged `v1.7.1` on 06b974b9 and released (promoted, not a prerelease) 2026-12-13.
- 1.7.2: PR #79 (try/bundled-fonts: Inter + JetBrains Mono bundled via @fontsource-variable, header name/page name on one baseline instead of a 2 px nudge, screenshots/PDF retaken, MANUAL line 3 = 1.7.2) merged as 3c3cd894. Tagged `v1.7.2` and released (promoted) 2026-12-14. The owner disliked Inter on Windows (too condensed) and also rejected Open Sans.
- 1.7.3: PR #81 (try/roboto-fonts: no bundled fonts, 1.7.1 system stacks back, header baseline fix kept) merged as be68e961. Before the owner tags: docs screenshots/PDF were taken with Inter (1.7.2) and MANUAL line 3 still says 1.7.2. v1.7.3 is the first tag through the faster Release workflow (#80).
- PR #80 (try/faster-release: Release restores CI Go cache + parallel test/build jobs; blob:none checkouts, 22 s -> 2 s) merged as 87cf8c74. The Release part is first proven by the v1.7.3 tag.
- Docs name styling (owner decided option 2, see HANDOVER Decisions): bold **nodespot** in prose across docs/*.md, README and the manual; not started, not yet asked to do.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.

- 1.7.3 docs branch try/docs-1.7.3: 762beb56 (manual says 1.7.3), 19507ff5 (tile caller line shows the target only when ambiguous, "TG" only on talkgroup modes), d1375bbf (owner chose HANG: node detail and tile badge say "hang N min" instead of "tuned N min"; web accepts both; manual/DMR_STATICS/API/CHANGELOG updated). 2b6fe885 (tile state line under the talkgroup: "World-wide · receiving / hang 10 s / hang 15 min" (blue), statics-only shows "Static 91, 93" alone; caller line callsign only; "TG" prefix removed in Connect dialog, caller sheet, Now calling bar, Last Heard; "Node" removed in ASL Last Heard; small doc edits included). Owner is testing 2b6fe885; redo docs after the test. Still to do before the tag: full `make manual` (screenshots + PDF), then PR and merge on the owner's word.
