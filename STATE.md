# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11 (after the 1.5.3 promote).

## Releases

- Latest release: v1.5.3 (tagged by the owner 2026-12-11 at 788f474: Auto Listen, Arm PTT, hat Listen backlog flush; PR #62), promoted.
- Next release: 1.6.0 (owner: multiple modes connected at once).
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- Multiple modes connected at once (1.6.0), owner's design 2026-12-11, pushed on `try/multi-mode` (4dd2774 + 13362b7 gofmt + 7f0a9ba + 1fc4cdb owner-test fixes  (background call: pulsing red dot, no chip border, 0161718) + 96bc977 Settings switch "Keep modes running in the background" (station singleMode; off = one mode at a time as before; settings-station screenshot still to retake): pale green main dot for background chips, chip lights on a background call, no redial when switching back to a background mode's own target; no PR yet; screenshots and manual PDF still to do when the owner says): every mode that has been switched to stays connected and tuned in the background until stopped with the tile's power button (remembered; after the upgrade only the active mode is on). Only the active mode transmits and uses vocoders; background audio is dropped undecoded. A switch flushes the vocoder queues and plays the call in progress at once (the hat gets the call header replayed; leveling holds as needed). A call on a background mode lights its chip; background calls go to Last heard. Parrot stops when left; Beacon stays on. No cap. Restart reconnects every running mode. Split unchanged (no background modes). Accepted as is: two modes on one network with one hotspot ID, BM dynamic TG expiry, inbound links to a background mode.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the 5 open questions (RX CTCSS 3 tones, channel step, COS/CSS polarity, AT+98 line, firmware update), the first-test checklist and what is not built. Keep branch `try/k4h818`.

## Parked / on hold

- Nothing.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- 1.5.4 merged to main (PR #63, merge 6394593; tagged v1.5.4 by owner) from `try/beacon-154` (841ecee + 4ea30be docs/screenshots/PDF + 9b322a7 Tune dialog drag-to-reorder favorites + f3504a5 manual Beacon-rooms line fix, saved on drop, Re-order button removed (dashboard Pinned row keeps its Re-order); from main 788f474; CHANGELOG [1.5.4] written): Beacon talks on the room number (QSO1 dev: TG 9 switch no longer needed; Talk on setting removed, talk_tg a legacy key), our own User-Agent with the project link on all requests (register.go keeps the Asterisk UA), Beacon room names scraped from qso1.net/guides/beacon-rooms with the dev's OK: only while a Beacon connection is added, first fetch when it is added, then once a day at a random per-node time, hard block on any fetch within 24 h of the last attempt.
- Open (multi-mode, owner 2026-12-12: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red. Kept so red always means on the radio; could show red at once on a switch.
