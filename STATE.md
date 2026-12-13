# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-13 (v1.6.7 tagged; try/1.6.7, try/ts-first-call and try/ui-calling-dot are merged and can be deleted when the owner says so).

## Releases

- Latest release: v1.6.7 (tagged 2026-12-13 on f128e3d, PR #71; pre-release until the owner promotes it, after the Release run). Next release: 1.6.8.

## In progress

- Open tasks for 1.6.8 (owner, 2026-12-13):
  - Statics tile title: "Static TG 3125, TG 3181 +1" repeats "TG"; drop "TG" there entirely and list up to 4 before any "+N": "Static 3125, 3181, 3100, 3127" (staticsText in web/src/lib/tglist.ts, today max 2 with "TG" on each). No wrapping (owner): the title stays on one line, so a narrow tile (phone) lists as many as fit and puts the rest in "+N" (e.g. "Static 3125, 3181 +2").
  - Tile call row: when auto-listen starts, the push-to-talk (arm) mic button appears and shifts everything in the row. Show it always instead, disabled until it can be used, so nothing moves.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.


## Open questions

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign not kept. Likely: that caller's packets arrive bunched (jittery path); the hat's buffer evens them out, the browser Listen path does not hold enough. Check the Listen jitter buffer against bursty arrival. To find out: does it happen on the radio too or only on the web; which mode/TG; that caller's station (hotspot, network path, jitter); frame timing of that stream (gaps, late or lost packets) vs the other caller; there is no per-frame trace for BM/TGIF yet (Homebrew trace logs Beacon only), so a debug option may be needed.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Analog keyup on an Open timeslot (nothing tuned, no call hang) is refused with "Tune a talkgroup to talk"; a UI to choose where it goes is not designed.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
