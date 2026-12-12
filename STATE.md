# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (after the 1.5.4 promote).

## Releases

- Latest release: v1.5.4 (PR #63, merge 6394593; Beacon room names and talk on the room number, own User-Agent, Tune dialog drag-to-reorder), promoted.
- Next release: 1.6.0 (multiple modes connected at once), on `try/multi-mode`.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- 1.6.0 multi-mode on `try/multi-mode` (main with 1.5.4 merged in at b6a50a4; no PR yet, open it when the owner says). What it does is in CHANGELOG [1.6.0]. Owner-test rounds so far:
  - Background chips: solid green dot; any mode's chip dot pulses red while it transmits (active mode: same rule as its tile's TX), a background one while a call is heard on it (da01e79).
  - Pinned: a pin a background mode is tuned to is highlighted; pin dots pulse red on TX. Node status `background[]` now carries `target` and `slots` (f346968).
  - Uncommitted, being finished: no redial when a pin/favorite/typed target is already linked (active or background, same slot; engine.go selectOnLocked, linkedTo now slot-aware); the "Keep modes running in the background" switch moved to Settings › Station › Radio (Interface card), shown off and disabled in Split; mock background BM on TG 91 so its pin lights in the screenshots; screenshots and PDF retaken.
  - Before the PR: set the CHANGELOG [1.6.0] date to the release day, check CI on the last push.
  - Rollback from 1.6.0 to 1.5.4 on a node: `sudo apt install --allow-downgrades ./<1.5.4 deb>`; if `singleMode: true` was saved, turn the switch back on and Save first (1.5.4's config loader refuses unknown fields).
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
