# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11.

## Releases

- Latest release: v1.5.0 (tagged and promoted 2026-12-11, aad7842: Connections folded into the Dashboard, PR #54).
- Next release: 1.5.1 (patch + 1).
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- `try/modepanel-cleanup` (5c1b98c, from main after 1.5.0): ModePanel's unused card view removed (the Tune popup was its only user, always tuneOnly) with its modes.ts helpers and tests; no visible change, so no CHANGELOG entry. CI green; PR w1jar/nodespot#55 open (owner: not releasing off it until later).

## Parked / on hold

- BM Parrot (2026-12-11): 1.5.0 sends 9990 as a correct private call over Homebrew (tcpdump decoded: DMRD flags private + TS2, voice LC header and terminator FLCO 3, dst 9990), from the radio and from browser PTT. BrandMeister sent no reply at all (no inbound DMRD), so the missing Parrot playback is BrandMeister's side. If it recurs, idea: log silent RX drops in homebrew/rxtx.go (traceDropLocked is Beacon-only) and dv.go busy/one-slot drops.

- Stale README line "An optional scan shows which favorites are active" (the favstats scan is unused): asked the owner whether to remove it, no answer yet.
- Flaky test: TestAuditEndpoint once timed out (10 s waiting for the fake node) in a local `go test -race ./internal/api/` run under load; not seen in CI; not fixed.
- Idea if "Reconnecting…" ever comes back on https: log why each SSE stream ends (the hub drops a client with a full 64-message buffer silently).

## On hold: K4H818 (Kits4Hams' SA818 replacement board)

ON HOLD (owner, 2026-12-10). Do not work on it until the owner says so.

- Branch `try/k4h818` at 8c4055f (docs: vendor answers), CI green, untested on hardware (the owner will get a board). Before resuming: merge main into it (main has moved a lot: HTTPS, browser PTT) and move its CHANGELOG entry from `## [1.4.8]` (shipped without it) to the release it ships in.
- Built: package `internal/native/radio/k4h818` (reset by DTR or GPIO 19 via the kernel GPIO v2 interface, handshake with 3 attempts, echo-checked commands, read-back, last values in `/etc/nodespot/k4h818.json`); presets `k4h818-usb` and `k4h818-pihat`; programs on save, on the Program button, and at start only if the settings changed (EEPROM wear); Settings card with an "Untested on hardware" badge and Read from the module; API `GET /api/radio/k4h818`, `POST /api/radio/k4h818/read`, and `POST /api/radio/program` also programs it; packaging `DeviceAllow=char-gpiochip`, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+94 (never AT+96 or expert settings: vendor), firmware update, auto-detection, k4h818.json in backups. Docs before it ships: radio picker and K4H818 card screenshots, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- Protocol (not SA818-compatible): reset → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead in setup mode; `AT+nn,value` confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version; 9600 8N1. Only reference: K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- Kits4Hams answered all 24 questions (2026-12-10); recorded in docs/K4H818.md section 8, with the code changes to make in section 9 (presets: COS on VOLDN, CTCSS on VOLUP; 41-tone RX CTCSS table, 3 tones still to get; TX band check; drop RF drive; no 50 ms gap; firmware >= 1.5.11; detection by reset + K4H818READY). No code changed yet.

## Open questions

- None.
