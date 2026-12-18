# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-18.

## Releases

- Latest release: v1.7.11 (tagged 2026-12-18 on 21ce329f, a prerelease until the owner promotes it to stable; v1.7.10 is the current stable). Next release: 1.7.12 unless the owner says otherwise: merged to main 2026-12-18 via https://github.com/w1jar/nodespot/pull/95 (merge commit c4775d52), ready for the owner to tag v1.7.12 (not tested on a node): the tile shows the caller's country again after city and region, live and last heard (the flag stays). 1.8.0: automatic receive (BER) tuner in the web app, pushed on try/ber-tuner (commit 9f7896fc, CI https://github.com/w1jar/nodespot/actions/runs/50218868131), no PR yet, not tested on a hat: Start restarts the node into receive-only tuning mode (marker <StateDir>/rxtune), sweeps the RX offset while a handheld is keyed, Save writes rxOffsetHz. CHANGELOG [1.8.0] Added, MANUAL/MMDVM/API docs and manual PDF updated; no manual screenshot of the tuner yet. 1.7.11 (https://github.com/w1jar/nodespot/pull/94): a background mode's call in progress lights the tile after switching to it on a sound-chip radio; a call carried across a relink to a linked reflector takes the new reflector (its button goes red). CHANGELOG 1.7.11 Fixed. Both tested OK on the Shari (owner, 2026-12-18).

## In progress

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`. New finding (2026-12-17): off a Pi the GPIO 19 reset falls back to gpiochip0 and could pulse an unrelated pin; written up in section 10 "Found since 1.5.2" (docs/K4H818.md, PR #92, merged 2026-12-17), code not fixed.

## Open questions

- Not a bug (2026-12-18): callers on YSF KC-Wide 32453 the owner did not expect (KB1PZS via NXDNLNK, KF0OTF) are on its dashboard; UFB 62148 and KC-Wide were linked at the time (owner confirmed), so KF0OTF ran on through the switch; a BrandMeister caller (VK4SD) on UFB is likely the same bridging. Offered: restart the TX timer on a reflector change (now it runs on when the same caller continues).
- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk". Call hang seen working on DMR+ with a sound-chip radio (Shari, 2026-12-17); a call of only air (no speech) correctly starts none.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
