# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (1.6.0 merged, waiting for the tag).

## Releases

- Latest release: v1.5.4 (PR #63, merge 6394593; Beacon room names and talk on the room number, own User-Agent, Tune dialog drag-to-reorder), promoted.
- Next release: 1.6.0 (multiple modes connected at once), merged to main (PR #64, merge 18424db); owner to tag v1.6.0.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- 1.6.0: merged (PR #64). Rollback to 1.5.4 on a node: `sudo apt install --allow-downgrades ./<1.5.4 deb>`; if `singleMode: true` was saved, turn the switch back on and Save first (1.5.4's config loader refuses unknown fields). Move this to HANDOVER as a lasting line if it should outlive the release notes.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
