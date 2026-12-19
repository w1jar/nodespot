# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-19.

## Releases

- Latest tag: v1.7.15 (tagged by the owner 2026-12-19 on dcfe4db, https://github.com/w1jar/nodespot/pull/100; release run https://github.com/w1jar/nodespot/actions/runs/50433209125): Tune hold for statics, single-static keyup. Promote is the owner's step. Before: v1.7.14 (2026-12-18, receive tuner, DMR RF BER/loss).
- Next: 1.8.0 = D-Star for MMDVM hats on try/dstar (head 83a7c08f, CI green https://github.com/w1jar/nodespot/actions/runs/50365938397), no PR yet (owner: "Not now"), no hardware to test. Experimental dstar hat mode (receive only) plus a D-Star mode with DExtra (XRF/XLX) and DCS reflector clients, passing frames with no vocoder; no REF/DPlus, no UR link commands, no late entry. Also on the branch: an Experimental modes checkbox under Hat mode in the MMDVM hat settings; a fix for a mode taken off the row that kept running; the YSF and NXDN hat modes' wrong MMDVM command bytes (YSF had 0x10/0x11, NXDN 0x20/0x21). Before its PR: merge main (expect CHANGELOG and PDF conflicts; its [1.8.0] section goes above [1.7.15]), then retake screenshots and the manual (CLAUDE.md rule). Turning on D-Star TX after a receive test is the owner's call.
- Docs gap (owner, 2026-12-18: leave for the next docs pass, i.e. 1.8.0): API.md's SSE event table has no `nodeevent` row and no list of its kinds (log, mode error/text, ID, config, tgif, rfquality "call"; see internal/api/node_watch.go nodeEvent); rfquality is described only in the via: rf paragraph. The `dv` event is also missing from that table.
## In progress

- AMBE hardware vocoders (owner, 2026-12-18): USB stick (DVSI AMBE-3000; one channel is the normal case, 3-channel sticks rare) and AMBEserver, plus a "never install a vocoder, stop suggesting it" setting (saved on the node). Owner has no stick or server: test with a DVSI emulator, ship experimental. Decided so far: on a duplex hat / Split with one channel the vocoder follows the conversation like call hang (first call takes it, held through call hang and the 15-minute tune), UI notice "Vocoder is pinned to TS2" with Release. Software vocoder keeps its two copies. Open: a long net where you only listen outlasts the 15 minutes (proposed: the vocoder pin's timer also restarts on calls heard on that talkgroup). Branch to be try/ambe-hardware, no code yet.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`. New finding (2026-12-17): off a Pi the GPIO 19 reset falls back to gpiochip0 and could pulse an unrelated pin; written up in section 10 "Found since 1.5.2" (docs/K4H818.md, PR #92, merged 2026-12-17), code not fixed.

- Owner's Baofeng DM-32 (arriving): web programming tool and flasher to look at when it arrives: https://donttellmeimcute.github.io/dm32-web-cps-flasher/en/

## Open questions

- Not a bug (2026-12-18): callers on YSF KC-Wide 32453 the owner did not expect (KB1PZS via NXDNLNK, KF0OTF) are on its dashboard; UFB 62148 and KC-Wide were linked at the time (owner confirmed), so KF0OTF ran on through the switch; a BrandMeister caller (VK4SD) on UFB is likely the same bridging. Offered: restart the TX timer on a reflector change (now it runs on when the same caller continues).
- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk". Call hang seen working on DMR+ with a sound-chip radio (Shari, 2026-12-17); a call of only air (no speech) correctly starts none.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
