# Tentative state

Working notes between sessions. Not release notes; nothing here ships.
Long-lived project notes (repo, releasing, apt, design, lasting decisions) are in HANDOVER.md on this branch; read that first in a new session, then this.
Only open work lives here: when a release is tagged, drop its sections (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-10.

## How the owner installs test builds

- Push the branch. CI (ci.yml) builds a zip artifact with all the debs. The owner downloads it from the CI run and installs the arm64 deb on the Pi with apt, by hand. Push finished work without waiting to be told, unless the owner says to hold the push.
- Do NOT run "Publish dev build" (dev-build.yml) unless the owner asks. Claude's job ends at the push: give the commit hash and the CI run link.
- Never re-run failed CI jobs: the run page then hides the build artifact. Fix and push instead.

## Releases

- Latest release: v1.4.10 (2026-12-10). Next release: 1.4.11, ready to tag: PR #44 (try/ysf-listen, 6af8cc1) merged into main as ffbaccf on 2026-12-10.

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## In progress: K4H818 (Kits4Hams' SA818 replacement board)

- Branch try/k4h818, pushed at d7614e7 (driver commit 5150f81 plus a merge of main after PR #38); CI green. Its CHANGELOG entry is under `## [1.4.8]`, which shipped as v1.4.8 without it: move it to the release it ships in (1.4.10 or later) and merge main into the branch first. The owner will get a board for testing; the driver is untested on hardware.
- Built: package internal/native/radio/k4h818 (DTR or GPIO 19 reset via the kernel GPIO v2 interface, handshake with 3 attempts and a final reset, echo-checked commands, read-back after programming, always reset at the end, last programmed values in /etc/nodespot/k4h818.json). Presets k4h818-usb and k4h818-pihat. Programs on save, Program button, and at start only if the settings changed (EEPROM wear). Settings card with an "Untested on hardware" badge and Read from the module. API: GET /api/radio/k4h818, POST /api/radio/k4h818/read, POST /api/radio/program also programs it. Packaging: DeviceAllow=char-gpiochip, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+96/AT+94, firmware update, auto-detection, k4h818.json in backups.
- Docs still to do before it ships: radio picker screenshot and a K4H818 card screenshot, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- The protocol is not SA818-compatible: reset (DTR or GPIO19) → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead while in setup mode. `AT+nn,value` is confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version. 9600 8N1. The only reference is K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- docs/K4H818.md section 8: 24 "Questions for Kits4Hams" (given to the owner 2026-12-09), each with the assumption made and the code it touches. Waiting for the developer's answers and the board.

## Planned: browser Listen/PTT and nodespot.link (design only)

- Design doc docs/SECURE_ACCESS.md, commit 8fa9a0c on branch claude/gifted-bohr-qal8b4 (not merged). Order: Listen over HTTP → HTTPS in the server (self-signed or own cert) → nodespot.link → PTT.
- Owner decisions: no root-certificate install for users; owner owns nodespot.link. Cloudflare free for the zone, Worker + D1 for the service; node names in the delegated subzone n.nodespot.link, served by our own stateless DNS (IP in the name, e.g. 192-168-1-50.a1b2c3.n.nodespot.link, private ranges only, IPv4 only). ns1 on Oracle Always Free, ns2 on Google Cloud e2-micro (owner has both accounts).
- Public Suffix List: do NOT apply. Its rules reject entries made to get around Let's Encrypt rate limits and projects with fewer than 2000 users. For more than 50 new certificates a week, use Let's Encrypt's rate limit override form (takes a few weeks). docs/SECURE_ACCESS.md still says to apply for the PSL: fix it in the next doc commit.

## In progress: Listen in the browser (try/listen)

- Branch try/listen at f82d408 (df523ee, 37493c3, 2373d66, 1cd4430, 5a66b4e, b0e8094, 045cea4, 37cc75a, 6254fc2, 0a65006, 70d87ce, 3a1a99a, 9199a08, 6f70560, f82d408). Icon: volume-x when off; volume-2 with pulsing arcs and a thin level meter when playing; grey card behind the idle talker row. Borderless button, no volume control for now, gated listen AGC (+12 dB cap, -50 dBFS gate), bars follow playback and decay.
- b0e8094: larger speaker (26 px) and meter, "Nothing heard yet" idle row. Light theme looks OK (owner).
- 2026-12-09 owner report: SHARI fine, hat+ASL fine, hat+BrandMeister super choppy (leveling off no change, low CPU). No duplicate publish found. 045cea4 paces hat audio (one frame/20 ms/slot, 60 ms prebuffer), makes MD380 decode timeouts errors (vocoder.ErrTimeout, counts toward backoff), adds debug logs `listen: call` / `listen: decode trouble` / `listen: backlog cut`. Cause unconfirmed: waiting on owner's test + logs.
- Owner logs on 045cea4: heard ≈ call length × 50, failed/timeouts/cut 0, backlogMax 5–7, still choppy and "faster, chipmunky"; browser 2–3 s ahead of the radio (leveler holds until speech). 37cc75a: hat net audio released to listeners per frame written to the modem (rf Endpoint.write → NetSentEvent, drops/silent mirrored), exact slot matching in browser, Listen row hidden (height kept) on disconnected tiles, -debug WAV capture /run/nodespot-node/listen-slot<n>.wav, browser `listen stats:` console line. Choppiness root cause still unknown: next step is owner's WAV + console stats.
- Owner: after 37cc75a UI and WAV play fine; choppy only when a second call runs on the other timeslot. Cause: one md380-emu decoder shared by both slots (stateful AMBE decoder). 6254fc2: the second vocoder copy (nodespot-vocoder2) now runs all the time on a duplex DMR hat, not only in Split; node status `radio.duplex`. CHANGELOG 1.4.10 gained ### Changed. Needs owner confirmation on hardware.
- 0a65006: MANUAL.md "Listen in the browser" section, 4 new Listen screenshots, dashboard/dashboard-phone/brandmeister-timeslots-dark retaken, PDF rebuilt, API.md radio.duplex, MOCK_NOVOC mock switch, manual-screenshots.mjs takes the Listen shots.
- Stale manual images (not retaken, container lacks pngquant): mode-*.png tuner dialogs, mmdvm-hat.png, dialplan-card.png — retake on a machine with pngquant.
- Before release: decide whether to keep the browser `listen stats:` console line (noisy) — suggest debug-only.
- Owner 2026-12-09: DMR audio great after 6254fc2. YSF silent on duplex hat (tagged slot 2 via DMR repack, tile asks 0). 70d87ce: frames tagged by the tile's slot (Engine.listenSlots mirrors duplexSlotTiles/Split), browser want 0 plays all; `listen stats:` only with localStorage.listenDebug. Needs owner check of YSF/NXDN on hardware.
- YSF then garbled (owner WAV too: capture 787 frames vs 415 heard). Confirmed cause: Engine.Step published a silent frame on tag 0 every tick during a hat network call (talker, no PCM), interleaving with the hat meter once tags were unified. 3a1a99a publishes only real audio (net PCM, ID, tone, announcement, guided test); test fails before, passes after. Covers simplex DMR hat and NXDN too. Owner confirmed YSF Listen fixed on hardware 2026-12-09.
- 9199a08: rf/tap.go radioHeardBack/stationHdr now look through ShareAny's *slotView (unshared()) on a duplex hat running YSF/NXDN, so echo detection and original-station talker IDs work. CHANGELOG 1.4.10 ### Fixed. Owner confirmed talker names on hardware; echo check pending.
- 6f70560: hat Listen emphasis, advanced.listenEmphasis (default on, hat only, Settings > Audio > Advanced > Filters), applied once in ListenHub.Publish; Step frames already emphasised (flatAudio) skip it. Owner to test brightness/level. MANUAL PDF and a screenshot of the switch not updated.
- f82d408: Listen never plays radio-side (RF) audio on any radio; parrot/echo-TG returns (YSF 22022, NXDN TG10, DMR 9990) now tapped as Echo and played in Listen (were excluded by netTapped); hat emphasis switch now shown on a hat (was hidden behind radio.present). Last Heard ×2 = RF row + parrot-return row, intended. Known: 9199a08 made radioHeardBack return false for all Reflector calls (NXDN own-ID echo no longer matched; YSF via Reflector never matched since radioCall empty on DMR hat); parrots covered by parrotCall. Owner 2026-12-09: f82d408 checks out on hardware (Last Heard ×2 was the RF + parrot rows; no NXDN parrot to test the NXDN echo check, left as is). cba3562: Parrot mode playback plays in Listen on a hat (netTapped + parrotCall for EchoTest). c2725d6: 1.4.10 date 2026-12-10, PDF rebuilt. PR #43 (try/listen) merged into main as c46ba49 on 2026-12-10; owner tagged v1.4.10 on c46ba49 (2026-12-10). Next release 1.4.11.
- Branch try/ysf-listen (from main c46ba49), 6af8cc1: after v1.4.10 owner heard clicky YSF (and a little BM) in Listen, one YSF station very choppy (radio fine). Confirmed cause: the pacer zeroed leveler-"silent" frames that the radio plays (MMDVM drops only trailing silence); now played as decoded. Debug line gains from, unheard, lost, pushed, discarded, forgot. CHANGELOG 1.4.11 Fixed. Owner 2026-12-10: "perfect now" on hardware. PR #44 merged as ffbaccf (2026-12-10); waiting for the owner to tag v1.4.11. Open: whether in-frame clicks are gone too; call 20 released=0 yet heard (new unheard counter will tell). Stale from before: mode-*.png, mmdvm-hat.png, dialplan-card.png (need pngquant); no screenshot of the hat emphasis switch. try/k4h818 not shipping until the owner says so.
- Square icon button (Log QSO style) at the start of the talker row: headphones when idle, tall live waveform when playing; speaker button for volume while playing; one slot at a time; stops when the slot's mode or target changes. Player: ScriptProcessorNode pull model with ring buffer and streaming resampler (AudioWorklet needs HTTPS). Node mixes sources to one frame per tick per slot (the crackle cause, fixed in 2373d66; owner confirmed on the node 2026-12-09).
- Hat DMR/YSF/NXDN audio comes from the level meter's existing AMBE decode (hatlevel.go), tagged by slot, works with leveling off; own/echo calls decoded only while listening. Everything heard is AGC'd (listen-only AGC). No vocoder: warning on the button (radio.vocoderMissing).
- To do: docs/SECURE_ACCESS.md §3.4 still mentions AudioWorklet (fix on the docs branch). Before release: MANUAL.md + PDF, screenshot of the tile control.
