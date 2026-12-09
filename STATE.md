# Tentative state

Working notes between sessions. Not release notes; nothing here ships.
Long-lived project notes (repo, releasing, apt, design) are in HANDOVER.md on this branch (no longer on main); read that first in a new session, then this.

Updated 2026-12-09.

## How the owner installs test builds

- Push the branch. CI (ci.yml) builds a zip artifact with all the debs. The owner downloads it from the CI run and installs the arm64 deb on the Pi with apt, by hand.
- Do NOT run "Publish dev build" (dev-build.yml) unless the owner asks. Claude's job ends at the push: give the commit hash and the CI run link.
- Never re-run failed CI jobs: the run page then hides the build artifact. Fix and push instead.

## Releases

- Latest release: v1.4.7, tagged 2026-12-09 at d57a491 (the QSO log, its docs and screenshots; PR #37 and #38).
- Previous: v1.4.6 (docs: API.md backup fields and errors, the manual's backup screenshot (PDF rebuilt); fix: duplex-hat freeze, a self-deadlock on Engine.mu: `hatSampleBlocker` held mu, then `hatCallFor` → `splitOn()` locked it again once the radio had keyed; came in with 2e99fa9, v1.4.4. `hatCallFor` now takes `split bool`; regression test `TestHatSampleBlockerDuplexRadioKeyedNoDeadlock`).
- Next release is 1.4.8.
- CLAUDE.md rule (since 1.4.6): when a PR is ready, before the owner tags, remind the owner of docs that are out of date or missing (screenshots, API.md, MANUAL.md and its PDF, other docs, CHANGELOG section order).

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## Split timeslots (shipped in 1.3.0)

- Still open from the on-air tests:
  - `bmapi.SimplexSlot = 0` is unverified (which slot SelfCare records for a simplex static).
  - Unknown whether BM still delivers a TS1 static set in Duplex to a node in Split. If not, consider a warning on the Talkgroups list; don't move statics automatically without asking.
- "TS1 reply went to TS2" is not a node bug: the radio's Reply button uses the channel's programmed timeslot. Workaround: answer from a channel on the right slot.
- Dropped (owner: "drop it"): "Reply follows the call" (route an RF call to the other slot's mode when its TG or ID was heard there in the last ~15 s). Reference only.

## Open items (offered, not requested)

- Rate-limit backup-password guesses on restore.
- Beacon Unlink in QSO One works as QSO One defines it; no change planned.

## QSO log (shipped in 1.4.7)

- Log QSO on the Dashboard tile, the Now Calling sheet and next to the call in Last heard. A centered window (locked dialog; Esc opens the dismiss confirmation) runs until End (TIME_OFF) or Dismiss. One QSO at a time, kept on the node. All times UTC. No LoTW (owner: "we are not logging to lotw period").
- Prefill: call, name and DMR ID where the mode carries them; never the station's own call or IDs (Beacon echoes them back). AllStar: empty call, node and description go in the link.
- Band is required to end a QSO: QRZ silently drops records without BAND. Band and frequency come from the radio or MMDVM, else the last QSO.
- ADIF 3.1.5: MODE FM for AllStar/EchoLink, DIGITALVOICE with submode DMR/C4FM/DSTAR/M17 (P25 and NXDN have none), PROP_MODE=INTERNET. COMMENT = "<Network> <TG x|link> - <notes>" (shown by QRZ; the window previews it live). NOTES = the notes. The owner verified that QRZ imports the export, FM and DIGITALVOICE/DMR included.
- Grids from HamDB (both sides), else the last QSO. No grid field in Settings → Station (owner: "Leave it").
- Export ADIF or CSV by time (since last export, today, 7/30 days, all, custom UTC), marks exported, warns about duplicates.
- Declined by the owner: minimize, a draggable window.

## In progress for 1.4.8: QSO log follow-ups

- Branch try/qso-lookup-localtime, commit 7b1289a (CHANGELOG `## [1.4.8]`). Waiting for the owner to test.
- Name lookup when the Call field loses focus: `GET /api/qso/lookup` (radioid.net user list, then the hamdb.org cache only, no new hamdb requests); fills Name and Grid only when empty; ignores the own call. A call not yet in the hamdb cache gets no name on the first blur.
- Fix: Add on the QSO log page failed with `Unknown mode ""`. Add now opens an "Add QSO" dialog with a mode selector and logs a finished QSO (it no longer starts a QSO in progress; check the owner is OK with that).
- The QSO log page shows local times by default with a Local/UTC switch (localStorage `nodespot-qso-tz`); the date filter and the Add/Edit times follow it. Storage, API and export stay UTC.
- Docs out of date: screenshots qso-log.png, qso-window.png, qso-export.png, no Add dialog shot, manual PDF.

## In progress: K4H818 (Kits4Hams' SA818 replacement board)

- Branch try/k4h818, pushed at d7614e7 (driver commit 5150f81 plus a merge of main after PR #38); CI green. Not for 1.4.7: its CHANGELOG entry is under `## [1.4.8]`. The owner will get a board for testing; the driver is untested on hardware.
- Built: package internal/native/radio/k4h818 (DTR or GPIO 19 reset via the kernel GPIO v2 interface, handshake with 3 attempts and a final reset, echo-checked commands, read-back after programming, always reset at the end, last programmed values in /etc/nodespot/k4h818.json). Presets k4h818-usb and k4h818-pihat. Programs on save, Program button, and at start only if the settings changed (EEPROM wear). Settings card with an "Untested on hardware" badge and Read from the module. API: GET /api/radio/k4h818, POST /api/radio/k4h818/read, POST /api/radio/program also programs it. Packaging: DeviceAllow=char-gpiochip, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+96/AT+94, firmware update, auto-detection, k4h818.json in backups.
- Docs still to do before it ships: radio picker screenshot and a K4H818 card screenshot, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- The protocol is not SA818-compatible: reset (DTR or GPIO19) → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead while in setup mode. `AT+nn,value` is confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version. 9600 8N1. The only reference is K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- docs/K4H818.md section 8: 24 "Questions for Kits4Hams" (given to the owner 2026-12-09), each with the assumption made and the code it touches. Waiting for the developer's answers and the board.
