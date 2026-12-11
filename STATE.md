# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11.

## Releases

- Latest release: v1.5.1 (tagged and promoted 2026-12-11, 7dec2f2: own transmissions blue with your callsign, ModePanel cleanup, README line; PRs #55-#57).
- Next release: 1.5.2 (patch + 1), not tagged. On main and unreleased: K4H818 (Experimental) and the "SHARI PiHat / Pi Zero" -> "SHARI PiHat" rename (PR #59). Before tagging: move the CHANGELOG date to the release day; the general radio-interface/channel screenshots were not regenerated (optional).
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- K4H818 (Experimental) MERGED to main for 1.5.2 (PR #59, merge 63a874b, 2026-12-11), untested on hardware; the owner ships it so Kits4Hams' developer can try it first. Not over: docs/K4H818.md section 10 "Next round" holds the 5 questions pending with Kits4Hams (RX CTCSS 3 tones, channel step, COS/CSS polarity, AT+98 line, firmware update), the decisions and why (COS not inverted as on SHARI, CSS off by default, frequency read-back mismatch is an error), the first-test checklist and what is not built. Keep branch `try/k4h818` (8c4055f, full history); RELEASE DECISION (owner, 2026-12-11): not tagging 1.5.2 for K4H818 alone. Tag early only if the developer reports back soon; otherwise it ships with the next fixes. Other fixes go into the same 1.5.2 CHANGELOG section (Added/Changed/Fixed) and the section date moves to the actual release day when tagging.

- UTC clock (try/qso-utc-clock, 354d7d4, CI pushed 2026-12-11, not merged): current UTC time on timeslot tiles after the call timer ("UTC HH:MM:SS"; "HH:MMZ" on phones, owner likes the Z) and in the Log QSO window. CHANGELOG line under 1.5.2 Added. Waiting for the owner to try the deb and ask for a PR.

## Parked / on hold

- Nothing.

## Open questions

- None.
