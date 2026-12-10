# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-10.

## Releases

- Latest release: v1.4.17 (tagged 2026-12-10 on 3732316: PR #52 statpost; not yet promoted). Previous: v1.4.16 (PRs #49, #50, #51). Next release: 1.5.0 (owner: done with 1.4.x). Open: README line "An optional scan shows which favorites are active" is stale (scan unused); asked owner whether to remove. Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## try/sse-h2 (for 1.4.16)

- 71491bc, pushed, not merged: owner saw "Reconnecting…" now and then on the secure page with ERR_HTTP2_PROTOCOL_ERROR on /api/events, no restarts in the log. Cause: the SSE handler's 10 s write deadline was never cleared; over HTTP/2 it is a per-stream timer that RSTs the stream after 10 s without a write (pings 15 s, system frames 10 s). Fix clears it after each write; regression test over HTTP/2 TLS. CHANGELOG 1.4.16 Fixed. Owner tried the dev build: no Reconnecting. MERGED as PR #49 on 2026-12-10 (merge commit 76d43a1).  Idea if it persists: log why each SSE stream ends (slow-client drop is silent today).

## try/listen-worklet (for 1.4.16)

- 4dd34bb, PR #50 open: Listen through an AudioWorkletNode on a secure context (Player bundled into listenworklet.ts via ?worker&url), ScriptProcessorNode kept for plain http and as fallback. Tested in Chromium with the mock only. MERGED 2026-12-10.

## On hold: K4H818 (Kits4Hams' SA818 replacement board)

ON HOLD (owner, 2026-12-10). Do not work on it until the owner says so.

- Branch `try/k4h818` at 8c4055f (docs: vendor answers), CI green, untested on hardware (the owner will get a board). Before resuming: merge main into it (main has moved a lot: HTTPS, browser PTT) and move its CHANGELOG entry from `## [1.4.8]` (shipped without it) to the release it ships in.
- Built: package `internal/native/radio/k4h818` (reset by DTR or GPIO 19 via the kernel GPIO v2 interface, handshake with 3 attempts, echo-checked commands, read-back, last values in `/etc/nodespot/k4h818.json`); presets `k4h818-usb` and `k4h818-pihat`; programs on save, on the Program button, and at start only if the settings changed (EEPROM wear); Settings card with an "Untested on hardware" badge and Read from the module; API `GET /api/radio/k4h818`, `POST /api/radio/k4h818/read`, and `POST /api/radio/program` also programs it; packaging `DeviceAllow=char-gpiochip`, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+94 (never AT+96 or expert settings: vendor), firmware update, auto-detection, k4h818.json in backups. Docs before it ships: radio picker and K4H818 card screenshots, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- Protocol (not SA818-compatible): reset → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead in setup mode; `AT+nn,value` confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version; 9600 8N1. Only reference: K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- Kits4Hams answered all 24 questions (2026-12-10); recorded in docs/K4H818.md section 8, with the code changes to make in section 9 (presets: COS on VOLDN, CTCSS on VOLUP; 41-tone RX CTCSS table, 3 tones still to get; TX band check; drop RF drive; no 50 ms gap; firmware >= 1.5.11; detection by reset + K4H818READY). No code changed yet.

## Open questions

- None.

## try/no-txrx-badge (for 1.4.16)

- TX/RX badge removed from the Dashboard tile call row (the tile colour says it). Manual text, screenshots, PDF updated. MERGED as PR #51 on 2026-12-10 (merge commit 6ae32a8).

## try/statpost (for 1.4.17)

- ASL statpost to stats.allstarlink.org (https://stats.allstarlink.org/uhandler, 60 s + key changes, mirrors app_rpt; new package internal/native/statpost), on by default, Advanced settings. Owner tested a dev build: works. MERGED as PR #52 on 2026-12-10 (merge commit 3732316). Gear icon on Dashboard tiles to open mode settings: owner said hold off.
- Owner correction: the favorites "Scan" (favstats) code exists but is unused; nodespot does not scan stats.allstarlink.org.

## try/fix-sse-local-test (PR #53)

- CI on main 3732316 red: TestSSELocalStation stepper goroutine raced test cleanup (nil e.node). Test-only fix, MERGED as PR #53 on 2026-12-10. Locally also saw one TestAuditEndpoint timeout (10 s waiting for the node) under -race load; pre-existing flake, not fixed.
