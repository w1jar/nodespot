# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.6 promoted; branches cleaned up: remote has main, gh-pages, claude/state, parked/qso-sync, try/k4h818).

## Releases

- Latest release: v1.6.6 (tagged 2026-12-12 on fdd771a, PR #70; promoted to stable by the owner). Next release: 1.6.7.

## In progress

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

- Timeslot arbitration (planned for 1.6.7, branch try/ts-first-call; owner decisions 2026-12-12). Homebrew client on DMR+, TGIF and BrandMeister-Homebrew (not Beacon, not Rewind). Per timeslot: first call wins (holds the slot until terminator or rx timeout; no other stream meanwhile, as MMDVMHost). States: Open (statics play, first call wins); Hang (after a call on TG X ends, only X plays for H s, a new X call restarts it; a keyup, analog too, goes to X); Tuned (keyup or tap on pin/favorite/Tune dialog row; only that TG plays; ends 15 min after last keyup or tune, static or dynamic alike, or on TG 4000 / X; ending a tuned static only untunes it). Private calls pass Hang and Tuned. H: a field in each of those modes, default 10 s, 0 = off. Tune dialog static rows get a tune action. Analog keyup in Open: refused, "Tune a talkgroup to talk".

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
