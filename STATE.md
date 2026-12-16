# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-16.

## Releases

- Latest release: v1.7.7 (tagged and promoted to stable 2026-12-15). Next release: 1.7.8 unless the owner says otherwise.
- Clean-up after the 1.7.4 promote (2026-12-14): Delete releases (glob v1.*) removed the 18 old v1.x pre-releases (their tags kept); Remove from beta (glob 1.*) emptied the beta pool (1.6.5, 1.6.9, 1.6.10, 1.7.0). Left: GitHub pre-release dev-builds only; apt holds 1.6.11, 1.7.1-1.7.4 in stable.

## In progress

- try/flag-flicker (c244a81, CHANGELOG 1.7.8 Fixed): the caller flag blinked on a flaky transmission (tile swaps live caller / last heard, each Flag remount reloaded the SVG); flag URLs now cached in web/src/lib/flags.ts. Pushed, not merged; waiting for the owner to try it.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Owner's MMDVM node hotspot01 (Pi 3B, 1.7.6) hung hard 2026-12-15 (no ping): constant under-voltage (throttled 0x50005, also without the hat); cleaning the micro-USB socket fixed it. No log survived (volatile journal); suggested persistent journal. Offered a dashboard under-voltage warning; owner has not decided.

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
