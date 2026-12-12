# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.2 tagged; 1.6 promote held by the owner; try/asl-scan merged and deleted).

## Releases

- Latest release: v1.6.2 (PR #66, merge 5b25806; AllStar scan links), tagged 2026-12-12 (Release run https://github.com/w1jar/nodespot/actions/runs/48941209475 was still running at the time of writing; check it finished before promoting). Not promoted: the owner is holding the 1.6 promote until later (2026-12-12). The promoted (stable) release is still v1.5.4. When the owner asks, promote v1.6.2 (not 1.6.0 or 1.6.1).
- Next release: 1.6.3.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- BrandMeister last-heard scraping: not started; scope to be agreed with the owner.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
