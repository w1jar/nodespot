# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11.

## Releases

- Latest release: v1.5.2 (tagged by the owner 2026-12-11 at 07bc5a1: K4H818 experimental, PiHat rename, UTC clock; PRs #59, #60), promoted.
- Next release: 1.5.3.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- Auto Listen + Arm PTT (1.5.3): on branch `try/auto-listen` (994a8d8 + 133b47e: hat Listen backlog flush on mode/target switch, browser flush under Auto Listen, header colours; fb40f39: header Listen volume, desktop only), not merged; owner tested on a hat 2026-12-11: works. Design (owner, 2026-12-11): header switches, per page load only; Auto Listen stays on the heard tile until it is unlinked/gone, then the only listenable tile or the first with a call; Arm PTT gates PTT while Auto Listen is on and stays on across hops; without Auto Listen, Listen on a tile arms its PTT as before. No mute (slider 10-100%); manual screenshots and PDF retaken in 1a73bbc.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the 5 open questions (RX CTCSS 3 tones, channel step, COS/CSS polarity, AT+98 line, firmware update), the first-test checklist and what is not built. Keep branch `try/k4h818`.

## Parked / on hold

- Nothing.

## Open questions

