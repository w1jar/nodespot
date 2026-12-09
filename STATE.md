# Tentative state

Working notes between sessions. Not release notes; nothing here ships.
Long-lived project notes (repo, releasing, apt, design, lasting decisions) are in HANDOVER.md on this branch; read that first in a new session, then this.
Only open work lives here: when a release is tagged, drop its sections (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-09.

## How the owner installs test builds

- Push the branch. CI (ci.yml) builds a zip artifact with all the debs. The owner downloads it from the CI run and installs the arm64 deb on the Pi with apt, by hand.
- Do NOT run "Publish dev build" (dev-build.yml) unless the owner asks. Claude's job ends at the push: give the commit hash and the CI run link.
- Never re-run failed CI jobs: the run page then hides the build artifact. Fix and push instead.

## Releases

- Latest release: v1.4.7 (2026-12-09). Next release: 1.4.8, merged to main at f6ff39b (PR #40: QSO call lookup with live hamdb.org, local/UTC switch, Add QSO dialog, hamdb on by default and 500/day, Reboot needed fix; screenshots and PDF done). Not tagged yet: ADIF import and the separate qso.db (try/qso-import) go into 1.4.8 first.

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## Split timeslots (shipped in 1.3.0): open questions

- `bmapi.SimplexSlot = 0` is unverified (which slot SelfCare records for a simplex static).
- Unknown whether BM still delivers a TS1 static set in Duplex to a node in Split. If not, consider a warning on the Talkgroups list; don't move statics automatically without asking.

## Open items (offered, not requested)

- Rate-limit backup-password guesses on restore.
- Beacon Unlink in QSO One works as QSO One defines it; no change planned.

## In progress for 1.4.8: QSO ADIF import and separate QSO database

- Branch try/qso-import (from main f6ff39b), commit ca1eaa1 pushed; all checks pass locally. Waiting for the owner's OK to open the PR and merge. Done:
  - ADIF import on the QSO log page (`POST /api/qso/import`), duplicates skipped by call + start minute + band + mode, imported QSOs marked exported; lossless round trip with our export.
  - The QSO log moves to its own /var/lib/nodespot/qso.db (owner's design). 1.4.7 nodes: QSOs moved out of nodespot.db on first start, once, safe if interrupted.
  - Backups include qso.db as a separate part; a full restore merges the backup's QSOs into the live log with the import's duplicate rule, never replaces it (1.4.7 backups: merged from their nodespot.db). Accepted trade-off: a QSO deleted after the backup comes back.

## In progress: K4H818 (Kits4Hams' SA818 replacement board)

- Branch try/k4h818, pushed at d7614e7 (driver commit 5150f81 plus a merge of main after PR #38); CI green. Its CHANGELOG entry is under `## [1.4.8]`, which is now taken by PR #40: move it to the release it ships in (1.4.9 or later) and merge main into the branch first. The owner will get a board for testing; the driver is untested on hardware.
- Built: package internal/native/radio/k4h818 (DTR or GPIO 19 reset via the kernel GPIO v2 interface, handshake with 3 attempts and a final reset, echo-checked commands, read-back after programming, always reset at the end, last programmed values in /etc/nodespot/k4h818.json). Presets k4h818-usb and k4h818-pihat. Programs on save, Program button, and at start only if the settings changed (EEPROM wear). Settings card with an "Untested on hardware" badge and Read from the module. API: GET /api/radio/k4h818, POST /api/radio/k4h818/read, POST /api/radio/program also programs it. Packaging: DeviceAllow=char-gpiochip, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+96/AT+94, firmware update, auto-detection, k4h818.json in backups.
- Docs still to do before it ships: radio picker screenshot and a K4H818 card screenshot, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- The protocol is not SA818-compatible: reset (DTR or GPIO19) → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead while in setup mode. `AT+nn,value` is confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version. 9600 8N1. The only reference is K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- docs/K4H818.md section 8: 24 "Questions for Kits4Hams" (given to the owner 2026-12-09), each with the assumption made and the code it touches. Waiting for the developer's answers and the board.
