# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-10.

## Releases

- Latest release: v1.4.15 (tagged 2026-12-10 by the owner, 7922962; beta until promoted). Previous: v1.4.14 (promoted). Next release: 1.4.16. Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## try/ptt-hidden (for 1.4.15)

- c951382, pushed, not merged: PTT mic hidden while the setting is off; one-time "Listening, PTT is not enabled in Settings" notice on Listen; mic permission asked when PTT is switched on (page follows the permission, no reload); per-browser "Hold to talk on touch screens" switch. Screenshots and manual PDF retaken. Then 7644e8e: Listen keeps playing across pages (ListenKeeper, lib/tiles.ts), Listen buttons in the Now calling bar, tap to resume after reload, Browser mic links scroll to the card. Then d5a3ef6: BM state read on load and tab return only (no 15 s poll). Then 9bfddb2: node keeps accepted static changes on top of BrandMeister's lagging answers (2 min or until BM agrees), owner saw quick lock clicks undo each other; owner confirmed all of it on the real node (2026-12-10). Then ecea541: the Now calling bar's Listen speaker moved to the left, replacing the dot (and the idle clock), to match the tiles; novocoder popover opens rightwards; manual screenshots and PDF retaken. Then 3523517: tighter bar spacing (manual screenshots not retaken, owner OK). MERGED as PR #48 on 2026-12-10 (merge commit 7922962), tagged v1.4.15.

## On hold: K4H818 (Kits4Hams' SA818 replacement board)

ON HOLD (owner, 2026-12-10). Do not work on it until the owner says so.

- Branch `try/k4h818` at 8c4055f (docs: vendor answers), CI green, untested on hardware (the owner will get a board). Before resuming: merge main into it (main has moved a lot: HTTPS, browser PTT) and move its CHANGELOG entry from `## [1.4.8]` (shipped without it) to the release it ships in.
- Built: package `internal/native/radio/k4h818` (reset by DTR or GPIO 19 via the kernel GPIO v2 interface, handshake with 3 attempts, echo-checked commands, read-back, last values in `/etc/nodespot/k4h818.json`); presets `k4h818-usb` and `k4h818-pihat`; programs on save, on the Program button, and at start only if the settings changed (EEPROM wear); Settings card with an "Untested on hardware" badge and Read from the module; API `GET /api/radio/k4h818`, `POST /api/radio/k4h818/read`, and `POST /api/radio/program` also programs it; packaging `DeviceAllow=char-gpiochip`, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+94 (never AT+96 or expert settings: vendor), firmware update, auto-detection, k4h818.json in backups. Docs before it ships: radio picker and K4H818 card screenshots, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- Protocol (not SA818-compatible): reset → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead in setup mode; `AT+nn,value` confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version; 9600 8N1. Only reference: K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- Kits4Hams answered all 24 questions (2026-12-10); recorded in docs/K4H818.md section 8, with the code changes to make in section 9 (presets: COS on VOLDN, CTCSS on VOLUP; 41-tone RX CTCSS table, 3 tones still to get; TX band check; drop RF drive; no 50 ms gap; firmware >= 1.5.11; detection by reset + K4H818READY). No code changed yet.

## Open questions

- None.
