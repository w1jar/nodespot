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

- Latest release: v1.4.11 (2026-12-10, promoted to stable). Next release: 1.4.12.

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## In progress: K4H818 (Kits4Hams' SA818 replacement board)

- Branch try/k4h818, pushed at d7614e7 (driver commit 5150f81 plus a merge of main after PR #38); CI green. Its CHANGELOG entry is under `## [1.4.8]`, which shipped as v1.4.8 without it: move it to the release it ships in (1.4.12 or later) and merge main into the branch first. The owner will get a board for testing; the driver is untested on hardware.
- Built: package internal/native/radio/k4h818 (DTR or GPIO 19 reset via the kernel GPIO v2 interface, handshake with 3 attempts and a final reset, echo-checked commands, read-back after programming, always reset at the end, last programmed values in /etc/nodespot/k4h818.json). Presets k4h818-usb and k4h818-pihat. Programs on save, Program button, and at start only if the settings changed (EEPROM wear). Settings card with an "Untested on hardware" badge and Read from the module. API: GET /api/radio/k4h818, POST /api/radio/k4h818/read, POST /api/radio/program also programs it. Packaging: DeviceAllow=char-gpiochip, postinst adds nodespot-node to group gpio.
- Not done: RSSI stream (format unknown), AT+96/AT+94, firmware update, auto-detection, k4h818.json in backups.
- Docs still to do before it ships: radio picker screenshot and a K4H818 card screenshot, manual PDF, docs/NATIVE_NODE.md, docs/BACKUP.md.
- The protocol is not SA818-compatible: reset (DTR or GPIO19) → `K4H818READY` → send `AT+K4H818CONNECT` within ~500 ms → `COMMOK`; RX is dead while in setup mode. `AT+nn,value` is confirmed by echo; `AT+93` reads all settings, `AT+98` the firmware version. 9600 8N1. The only reference is K4H818-prog.py in Kits4Hams/K4H818_utilities (commit 0dbf8df).
- docs/K4H818.md section 8: 24 "Questions for Kits4Hams" (given to the owner 2026-12-09), each with the assumption made and the code it touches. Waiting for the developer's answers and the board.

## Planned: browser Listen/PTT and nodespot.link (design only)

- Owner 2026-12-10: nodespot.link (public HTTPS) is tabled. Next: HTTPS in the server with a self-signed certificate, to unblock PTT (mic capture and AudioWorklet need a secure context). Design doc moves to main with the docs commit on try/docs-1.4.12.
- Owner 2026-12-10: no upload-your-own certificate, ever (self-signed only). HTTPS work on try/https (in progress). Docs commit 045a6c2 on try/docs-1.4.12: stale screenshots retaken (pngquant installs fine with apt in the container), listen-emphasis.png, PDF rebuilt, SECURE_ACCESS.md added. PTT next.
- try/https d9a0b06 pushed (CI https://github.com/w1jar/nodespot/actions/runs/48449806333): HTTPS on 8443 (443 when web is 80, https_listen overrides), self-signed ECDSA cert in <datadir>/tls, Settings > System > Secure page, GET/PUT /api/system/https, firewalld/installer open the port, manual section + https.png + PDF, CHANGELOG 1.4.12 Added. Docs commit 045a6c2 CI green. Not yet tested on hardware.
- MERGED 2026-12-10: PR w1jar/nodespot#45 (try/ptt incl. try/https + try/docs-1.4.12) merged to main as 9a2c61f. Owner tested on hardware (PTT, Parrot, 1/2 keys). Owner tagged v1.4.12 (release run https://github.com/w1jar/nodespot/actions/runs/48471686333, prerelease until promoted). Next release: 1.4.13. try/ptt history: 9fa8ca7 (9fa8ca7: keys 1/2 toggle Listen on TS1/TS2 (single tile: either key); browser mic check now judges vs node leveling target (rxTargetDb, default -22; AGC on: fine from target-12 up, AGC off: ±3; clip warning) instead of fixed -38; Parrot + browser PTT fixed on DMR hat (web audio went to echotest mode which is bypassed when bridged, so it stuck at 'Parrot is talking'; now rf.Parrot.SendAudio encodes and plays back via vocoder); docs/shots/PDF; CI https://github.com/w1jar/nodespot/actions/runs/48470404165. rf.Bridge tap (bridge.go:345) publishes the radio's own audio to Listen in bridged modes per the code, but owner tested ASL on the hat and did NOT hear themselves; owner decided to leave it alone (works fine, don't risk ASL audio). Do not change unless owner asks. 504f308: tighter speaker/mic spacing + talker-row shots; CI https://github.com/w1jar/nodespot/actions/runs/48466578561. d12570d: worklet CSP fix: Vite inlined pttworklet as data: URL, blocked by CSP; now ?url&no-inline + postbuild check; conffile comment for https_listen dropped so manual installs don't get the dpkg conffile prompt; SECURE_ACCESS/DESIGN/NATIVE_NODE/KNOWN_ISSUES/README updated; full screenshot audit; CI https://github.com/w1jar/nodespot/actions/runs/48465327714). Before: 559056d (contains try/https AND try/docs-1.4.12 merged in at 134c760; 8fdf39d browser mic tuning: web PTT leveled like radio audio, Browser mic card on Audio page with per-browser auto-gain/gain/mic check at fixed -38 dBov; 559056d PTT screenshots retaken + PDF; CI https://github.com/w1jar/nodespot/actions/runs/48458102732). PR order: try/ptt alone covers all three branches. Earlier: 3b13a65 ( CI https://github.com/w1jar/nodespot/actions/runs/48454727847). Owner is testing. Owner decisions: network only, never keys the local radio, no CW ID count; talker = station call + "Web"; duplex hat uses the tile's slot/TG; refused while slot busy (net caller or RF). Button greyed until Listen is on for that tile (PTT never starts Listen; mic opens on first press, warm 15 s). Space = hold to talk on the tile whose Listen plays (ignored in inputs/dialogs/repeat; unkeys on keyup/blur/hidden). Switch "Push-to-talk from the browser" in Settings > Station > Station page, own card, OFF by default, enforced by server (setting ptt.web, GET/PUT /api/audio/ptt); when off the button stays visible but greyed with tooltip/popover linking to the switch. Reason order: switch off > needs HTTPS > Listen off. Demo seeds it on. Known limits: hat announcements not held during web TX; now-calling doesn't treat web talker as local TX; no mic-denied retry (reload); Parrot plays browser TX back on radio (by design; needs vocoder on DMR hat).

- Owner decisions: no root-certificate install for users; owner owns nodespot.link. Cloudflare free for the zone, Worker + D1 for the service; node names in the delegated subzone n.nodespot.link, served by our own stateless DNS (IP in the name, e.g. 192-168-1-50.a1b2c3.n.nodespot.link, private ranges only, IPv4 only). ns1 on Oracle Always Free, ns2 on Google Cloud e2-micro (owner has both accounts).
- Public Suffix List: do NOT apply. Its rules reject entries made to get around Let's Encrypt rate limits and projects with fewer than 2000 users. For more than 50 new certificates a week, use Let's Encrypt's rate limit override form (takes a few weeks). SECURE_ACCESS.md on try/ptt is correct (says not an option).

## Listen in the browser: open items (shipped in 1.4.10, fixed in 1.4.11)

- Owner said 1.4.11 "perfect now"; not yet answered whether the in-frame clicks are gone too. Call 20 showed released=0 though heard: the new `unheard` counter will tell if it recurs. Owner may still have the -debug systemd override on (remove with `systemctl revert nodespot-node`).
- Known, accepted: since 9199a08 radioHeardBack returns false for all Reflector calls (NXDN own-ID echo not matched); parrots are covered by parrotCall. Owner has no NXDN parrot to test.
