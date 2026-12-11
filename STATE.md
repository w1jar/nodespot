# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11.

## Releases

- Latest release: v1.5.1 (tagged and promoted 2026-12-11, 7dec2f2: own transmissions blue with your callsign, ModePanel cleanup, README line; PRs #55-#57).
- Next release: 1.5.2 (patch + 1).
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- K4H818 OFF HOLD (owner, 2026-12-11): release as "K4H818 (Experimental)" in 1.5.2. New branch `try/k4h818-1.5.2` from main with the old branch squashed in (one commit); picker group "K4H818 (Experimental)" with "USB (SHARI RevK PiX)" / "PiHat (SHARI RevK PiHat)"; "SHARI PiHat / Pi Zero" renamed "SHARI PiHat"; K4H818.md section 9 applied except auto-detect; 5 vendor questions pending, not blockers (3 RX CTCSS tones, kHz step, COS/CSS polarity at CM108, AT+98 line, firmware-update link) with assumptions documented. Branch at 9179538 (one commit, pushed, no PR yet). Owner will ship it untested on hardware (no board before release; Kits4Hams' developer gets the first go). Main-session review fixes: COS default changed to GPIO2 NOT inverted (as SHARI: the module's pins go low on a signal like the SA818 SQ, which SHARI reads as usbinvert = cosActiveLow false; the earlier active-low default would have read a constant carrier) and CTCSS pin none by default (CSS level with no RX tone unknown; set GPIO1 not inverted by hand); a TX/RX frequency read-back mismatch is now an error (ErrFrequencyReadBack, Programmed cleared); res.Warnings logged; station PUT timeout 45 s (save can program); 'Pi Zero' dropped from the SHARI PiHat description too. Awaiting owner OK for PR/merge.

## Parked / on hold



## On hold: K4H818 (Kits4Hams' SA818 replacement board)

Taken off hold 2026-12-11 (see In progress).

- Branch `try/k4h818` at 8c4055f (docs: vendor answers), CI green, untested on hardware (the owner will get a board). Before resuming: merge main into it (main has moved a lot: HTTPS, browser PTT) and move its CHANGELOG entry from `## [1.4.8]` (shipped without it) to the release it ships in.
- Built: package `internal/native/radio/k4h818` (reset by DTR or GPIO 19 via the kernel GPIO v2 interface, handshake with 3 attempts, echo-checked commands, read-back, last values in `/etc/nodespot/k4h818.json`); presets `k4h818-usb` and `k4h818-pihat`; programs on save, on the Program button, and at start only if the settings changed (EEPROM wear); Settings card with an "Untested on hardware" badge and Read from the module; API `GET /api/radio/k4h818`, `POST /api/radio/k4h818/read`, and `POST /api/radio/program` also programs it; packaging `DeviceAllow=char-gpiochip`, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+94 (never AT+96 or expert settings: vendor), firmware update, auto-detection, k4h818.json in backups. Docs before it ships: radio picker and K4H818 card screenshots, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- Protocol (not SA818-compatible): reset → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead in setup mode; `AT+nn,value` confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version; 9600 8N1. Only reference: K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- Kits4Hams answered all 24 questions (2026-12-10); recorded in docs/K4H818.md section 8, with the code changes to make in section 9 (presets: COS on VOLDN, CTCSS on VOLUP; 41-tone RX CTCSS table, 3 tones still to get; TX band check; drop RF drive; no 50 ms gap; firmware >= 1.5.11; detection by reset + K4H818READY). No code changed yet.

## Open questions

- None.
