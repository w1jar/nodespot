# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.0 tagged).

## Releases

- Latest release: v1.6.0 (PR #64, merge 18424db; multiple modes connected at once), tagged 2026-12-12, not promoted yet. Previous: v1.5.4, promoted.
- Next release: 1.6.1 (background modes off by default on 32-bit boards), merged to main (PR #65, merge ccecf3d); owner to tag v1.6.1. Owner will skip promoting 1.6.0 and promote 1.6.1.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- Next unit of work (owner, 2026-12-12): monitor ASL nodes, and scrape BrandMeister last heard. Not started; scope to be agreed with the owner first.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
