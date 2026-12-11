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

- UTC clock: MERGED to main 2026-12-11 via PR #60 (merge 07bc5a1), in 1.5.2. Timeslot tiles show "UTC HH:MM:SS" after the call timer ("HH:MMZ" on phones) and the Log QSO window shows UTC. Fixed the lost space after "UTC" on the tile; manual screenshots and PDF retaken in the PR, so the manual is current for main.

- QSO sync between two nodes on the same LAN (try/qso-sync, e4d821d then 16ce735 with the owner's answers, pushed 2026-12-11 overnight, not merged; branched from main 63a874b, so it does NOT contain the UTC clock). Owner said "just implement it, we will amend later" and asked not to be prompted: built without a design review. Design: docs/QSO_SYNC.md. Pairing code under Settings > Station > QSO sync; client pulls then pushes every 2 min / within 15 s of a local change / Sync now; uid + seq + tombstones (qso.db migration 2); newer updatedAt wins; same contact merges; every node offers every QSO for export (owner's choice); nodes find each other by UDP broadcast on 8443 while a code shows, and the code card lists the address; clock-skew warning at >=10 s (Date header) pointing to Network time (NTP) under Settings > System > Overview; a backup restore forgets all pairings; https cert pinned on first use. Restore still brings back deleted QSOs (new uid). Docs updated: API.md, MANUAL.md (PDF NOT rebuilt), CHANGELOG 1.5.2 Added. The two branches both touch CHANGELOG 1.5.2 Added: expect a trivial conflict when merging the second. OWNER DOUBTS IT IS WORTH HAVING (few users run two nodes; owner's own case is development). Suggested: do not merge, park the branch; QRZ is the shared log and ADIF export/import covers dev use; nodespot.link-hosted sync judged too big a commitment for log sync alone. Owner has not decided yet. If it is ever merged, main now has the UTC clock: expect a CHANGELOG conflict.

## Parked / on hold

- Nothing.

## Open questions

- QSO sync: only open question left is how QRZ handles the same QSO uploaded from both nodes (owner will test). Owner answered the rest on 2026-12-11 (see above).
