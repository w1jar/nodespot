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

- Latest release: v1.4.7 (2026-12-09). Next release: 1.4.8.

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## Split timeslots (shipped in 1.3.0): open questions

- `bmapi.SimplexSlot = 0` is unverified (which slot SelfCare records for a simplex static).
- Unknown whether BM still delivers a TS1 static set in Duplex to a node in Split. If not, consider a warning on the Talkgroups list; don't move statics automatically without asking.

## Open items (offered, not requested)

- Rate-limit backup-password guesses on restore.
- Beacon Unlink in QSO One works as QSO One defines it; no change planned.

## In progress for 1.4.8: QSO log follow-ups

- Branch try/qso-lookup-localtime, commits 7b1289a, 52a3254 and 30d4f1b (CHANGELOG `## [1.4.8]`). Waiting for the owner to test.
- Name lookup when the Call field loses focus: `GET /api/qso/lookup` (radioid.net user list, then hamdb.org: cache, else a live request with a 4 s timeout via `hamdb.LookupLive`, which skips the daily cap). Full names, like Now Calling. Fills Name and Grid only when empty; ignores the own call. Respects the "Look up callsigns on hamdb.org" switch (off by default): owner, 2026-12-09: "respect the switch".
- hamdb.org daily cap raised from 100 to 500 (caller lookups); QSO lookups don't count against it as a limit.
- The Add QSO dialog has no DMR ID field (Edit keeps it).
- The hamdb.org lookup is now on by default (30d4f1b): on unless `hamdb.enabled` is stored as "false", so nodes that never touched the switch turn it on after updating. Owner's reason: hamdb.org caches each call for 24 h on Cloudflare.
- Fix: Add on the QSO log page failed with `Unknown mode ""`. Add now opens an "Add QSO" dialog with a mode selector and logs a finished QSO (it no longer starts a QSO in progress; check the owner is OK with that).
- The QSO log page shows local times by default with a Local/UTC switch (localStorage `nodespot-qso-tz`); the date filter and the Add/Edit times follow it. Storage, API and export stay UTC.
- Docs out of date: screenshots qso-log.png, qso-window.png, qso-export.png, no Add dialog shot, manual PDF.

## In progress for 1.4.8: stale "Reboot needed"

- Branch try/reboot-needed, commit 1be0a10. The reboot flag was persisted with the last OS check and the header read only that copy, so it survived a reboot until the Updates page refreshed it. OSManager now reads the live marker at start and every minute (`refreshReboot`), persists changes and notifies via OnChange (SSE "updates"). Waiting for the owner to test.
- Merged into try/qso-lookup-localtime at e4784a4 (CHANGELOG sections combined), so that branch's build has both. The owner confirmed no /var/run/reboot-required on the node while the badge showed after a deb install: the stale-flag case.

## In progress: K4H818 (Kits4Hams' SA818 replacement board)

- Branch try/k4h818, pushed at d7614e7 (driver commit 5150f81 plus a merge of main after PR #38); CI green. Its CHANGELOG entry is under `## [1.4.8]`; move it to whichever release it ships in. The owner will get a board for testing; the driver is untested on hardware.
- Built: package internal/native/radio/k4h818 (DTR or GPIO 19 reset via the kernel GPIO v2 interface, handshake with 3 attempts and a final reset, echo-checked commands, read-back after programming, always reset at the end, last programmed values in /etc/nodespot/k4h818.json). Presets k4h818-usb and k4h818-pihat. Programs on save, Program button, and at start only if the settings changed (EEPROM wear). Settings card with an "Untested on hardware" badge and Read from the module. API: GET /api/radio/k4h818, POST /api/radio/k4h818/read, POST /api/radio/program also programs it. Packaging: DeviceAllow=char-gpiochip, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+96/AT+94, firmware update, auto-detection, k4h818.json in backups.
- Docs still to do before it ships: radio picker screenshot and a K4H818 card screenshot, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- The protocol is not SA818-compatible: reset (DTR or GPIO19) → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead while in setup mode. `AT+nn,value` is confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version. 9600 8N1. The only reference is K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- docs/K4H818.md section 8: 24 "Questions for Kits4Hams" (given to the owner 2026-12-09), each with the assumption made and the code it touches. Waiting for the developer's answers and the board.
