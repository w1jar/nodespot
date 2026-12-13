# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-13 (v1.6.8 promoted; choppy caller VU2EHB analysis).

## Releases

- Latest release: v1.6.8 (tagged 2026-12-13 on a525d84, PR #72; promoted to stable by the owner). Next release: 1.6.9.

## In progress

- 1.6.11 work on branch try/tune-close-x (no PR yet; head f08dcf4): Tune X button sat in the middle on single-timeslot modes (d9af9e7); DMR mode settings in one field order (DMR ID, server, password, Timeslots, Call hang; Advanced: Callsign, Timeslot), TGIF master server out of Advanced, Tune width = mode settings (max-w-4xl) (c60d2bf); Timeslots + Call hang share a row in all DMR modes (71f0a48); Call hang starts its own row when Timeslots is hidden (f08dcf4). Manual screenshots of mode settings may need a rebuild.
- 1.6.10 work MERGED to main via PR #74 (merge 5b2b7be; owner tested; push CI green on 30f6b1a). Owner tagged v1.6.10; not yet promoted: Tune statics and favorite talkgroups share one free drag order (mergeRows tgOrder, saved in statics.order); bug found in 1.6.9 (statics stuck above favorites). Tile favorite buttons follow the order too (orderFavorites). Manual + PDF rebuilt.
- 1.6.9 work MERGED to main via PR #73 (merge fee39fe; branch try/call-hang-ptt, push CI green on 2fbba5e). Owner tagged v1.6.9 (release run 49142068846); not yet promoted: 21ac238 browser PTT during the call hang goes to the hang TG and tunes it (was refused "Tune a talkgroup to talk"); mode/slot status carries `hang {tg, slot, until}`; tile shows "Listening · TG 91 hang 7 s" countdown and the hang TG's favorite pill pulses blue. 09a9177 hides the hang while a call plays; b6e12c9 spacing. 7d3ba9b static talkgroups re-orderable in Tune (drag/arrow keys), node setting `statics.order`, PUT /api/settings/static-order, tile statics title follows it. 4446a54: on a hat the hang starts at the air end (node air view -> dv CallAired -> homebrew HangAired; sound-chip/no radio still time it from the network end); a call with <0.2 s speech (kerchunk/silence) starts no hang; tile line says "TG 91 · receiving" then "TG 91 · hang 10 s" instead of Listening. CHANGELOG [1.6.9], DMR_STATICS.md, API.md, MANUAL.md updated. 2fbba5e: Tune row-name tap no longer connects (Connect button only). 412e8a9: manual screenshots+PDF rebuilt, Arm PTT manual line fixed. Go + web tests pass.
- Docs stale after 1.6.8 (fix for 1.6.9): docs/MANUAL.md line ~240 still says Arm PTT "appears while Auto Listen is on" (now always shown, disabled until Auto Listen); manual screenshots/PDF not retaken for the statics title and header, nor for the 1.6.9 hang countdown and static drag handles.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.


## Open questions

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Analog keyup on an Open timeslot (nothing tuned, no call hang) is refused with "Tune a talkgroup to talk"; a UI to choose where it goes is not designed.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
