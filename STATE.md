# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11.

## Releases

- Latest release: v1.5.2 (tagged by the owner 2026-12-11 at 07bc5a1: K4H818 experimental, PiHat rename, UTC clock; PRs #59, #60), promoted.
- Next release: 1.5.3.
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- Auto Listen + Arm PTT, hat Listen backlog flush on a switch (1.5.3): merged to main by PR #62 (merge 788f474), owner-tested on a hat. A header volume control was tried and dropped (owner). Manual screenshots and PDF retaken. Tagged v1.5.3 2026-12-11 (beta; Release run 48864884504). Next: owner tests on a node, then Promote 1.5.3; next release 1.5.4.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the 5 open questions (RX CTCSS 3 tones, channel step, COS/CSS polarity, AT+98 line, firmware update), the first-test checklist and what is not built. Keep branch `try/k4h818`.

## Parked / on hold

- Nothing.

## Open questions

