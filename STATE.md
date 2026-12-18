# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-18.

## Releases

- Latest release: v1.7.13 (7ca9dc7b, https://github.com/w1jar/nodespot/pull/96).
- 1.7.14 (owner chose 1.7.14, not 1.8.0, for the tuner and BER): PR https://github.com/w1jar/nodespot/pull/97 from try/ber-tuner (head 94970f30, main merged in), merged; the owner tags v1.7.14 (tag pushes are blocked for sessions). Contents: receive tuner in the web app (-500..+500 Hz around 0, 50 Hz steps, 21 offsets, ~50 s of one key-up, no talking; owner: "50 sweep worked well", consistently picks a stable offset), DMR RF BER and loss like Pi-Star (live at the right of the tile's call row, where Log QSO goes, also on your own key-up; Last heard; node log; modem card lastRxCall), offset field placeholders 0 instead of 100. CHANGELOG [1.7.14], API/MANUAL/MMDVM docs, new shots mmdvm-rxtune and mmdvm-ber, all screenshots and the PDF retaken.
- Next: 1.8.0 = D-Star for MMDVM hats on try/dstar (head 83a7c08f, CI green https://github.com/w1jar/nodespot/actions/runs/50365938397), no PR yet (owner: "Not now"), no hardware to test. Experimental dstar hat mode (receive only) plus a D-Star mode with DExtra (XRF/XLX) and DCS reflector clients, passing frames with no vocoder; no REF/DPlus, no UR link commands, no late entry. Also on the branch: an Experimental modes checkbox under Hat mode in the MMDVM hat settings; a fix for a mode taken off the row that kept running; the YSF and NXDN hat modes' wrong MMDVM command bytes (YSF had 0x10/0x11, NXDN 0x20/0x21). Before its PR: merge main (expect CHANGELOG and PDF conflicts; its [1.8.0] section goes above [1.7.14]), then retake screenshots and the manual (CLAUDE.md rule). Turning on D-Star TX after a receive test is the owner's call.
- Docs gap: API.md has no general section on node events (nodeevent kinds); rfquality is described only in the via: rf paragraph.
## In progress

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`. New finding (2026-12-17): off a Pi the GPIO 19 reset falls back to gpiochip0 and could pulse an unrelated pin; written up in section 10 "Found since 1.5.2" (docs/K4H818.md, PR #92, merged 2026-12-17), code not fixed.

- Owner's Baofeng DM-32 (arriving): web programming tool and flasher to look at when it arrives: https://donttellmeimcute.github.io/dm32-web-cps-flasher/en/

## Open questions

- Not a bug (2026-12-18): callers on YSF KC-Wide 32453 the owner did not expect (KB1PZS via NXDNLNK, KF0OTF) are on its dashboard; UFB 62148 and KC-Wide were linked at the time (owner confirmed), so KF0OTF ran on through the switch; a BrandMeister caller (VK4SD) on UFB is likely the same bridging. Offered: restart the TX timer on a reflector change (now it runs on when the same caller continues).
- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk". Call hang seen working on DMR+ with a sound-chip radio (Shari, 2026-12-17); a call of only air (no speech) correctly starts none.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
