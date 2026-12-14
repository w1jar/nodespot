# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-14 (v1.7.3 promoted).

## Releases

- Latest release: v1.7.3 (tagged on c35cd73b, PR #82; promoted to stable by the owner 2026-12-14). Next release: 1.7.4 unless the owner says otherwise.
- v1.7.3 timing, tag to Pages deployed: ~6:00 (build 0:59, test 2:57 of which go test -race 2:20, publish 0:57, Pages 1:23). The faster Release workflow (#80) is proven.

## In progress

- try/sys-updates-skip-nodespot (d24649f, for 1.7.4): System packages no longer lists/counts nodespot (filtered at read in internal/updates/os.go); install dialog's restart warning follows the nodespot card's upgradable flag. All three try/ branches add a [1.7.4] CHANGELOG section: merge them into one.
- try/bm-hardware-name (df2904c, for 1.7.4): with a hat the RPTC package is MMDVM_<board> from GET_VERSION (MMDVMHost's pre-2026 names; asked per login via NetConfig.Package, plain MMDVM until the modem answers; no hat keeps MMDVM_nodespot). BM accepts any package starting MMDVM (owner observed). DMR+ no-hat BM warning now says BM refuses a login with no frequencies; docs cite wiki.brandmeister.network Homebrew_repeater_protocol (Homebrew reserved for RF devices). How BM detects no-RF beyond zero freqs: unknown. BM dashboard sample (2026-12-14): package MMDVM_SkyBridge listed as type "MMDVM Host", hardware "MMDVM SkyBridge" (so ours likely shows "MMDVM MMDVM_HS"); an openSPOT4 Pro is listed as "Homebrew Repeater" with a non-MMDVM package, so non-MMDVM packages are a separate accepted class, not refused outright. Owner's theory (speculation, unverified): BM vets certain manufacturers' RF hardware (frame relays, no on-board vocoding) for Homebrew. Docs left as is.
- try/bm-login-diag (for 1.7.4): DMR login errors say "login failed: no answer from the master" (was "login refused: login timeout"); Homebrew keeps one UDP port across unanswered logins (new port after an answered session); "logged out" / "session ended, logging in again" log lines. Owner asked for it 2026-12-14 after BM 3104 went silent for a while (their glitch, not ours).
- PR #83 (try/release-skip-tests, b13004d5) MERGED as 6e53c4a5: the Release test job skips the checks and tests when CI's `test` job already passed on the tagged commit (waits up to 20 min for a CI run still going; no run, failed or cancelled: tests run). Expected ~4 min tag to Pages. Proven only by the next tag: check the Release run log says "CI run ... passed the tests" and the timings.
- Docs name styling (owner decided option 2, see HANDOVER Decisions): bold **nodespot** in prose across docs/*.md, README and the manual; not started, not yet asked to do.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
