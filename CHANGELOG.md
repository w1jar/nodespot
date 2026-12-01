# nodespot changelog

Release notes are taken from the section of the tag being released
(`## [X.Y.Z]`) when the tag has no annotation.

## [1.0.10] - 2026-12-01

### Changed
- Publish dev build reuses the debs of the commit's passing CI run instead of building and testing again, so it takes a minute or two. Without a CI run (for example a docs-only commit) it builds and tests as before; a failed CI run stops it.
- CI keeps its Go build cache current (a fresh cache per commit, restored from the newest), so builds and tests recompile only what changed instead of more on every run.

## [1.0.9] - 2026-12-01

### Added
- Dev builds on demand: the "Publish dev build" workflow builds any branch and publishes it as a dev build. A tester installs one from Settings > Updates > "Install a dev build" by typing its commit hash (7 or more characters): the page shows the branch, commit, date and notes, and installs the build after a confirmation. Nodes never install dev builds by themselves and no channel follows them. The debs are kept on a rolling "Dev builds" pre-release (the 10 newest builds) and listed in a signed index; the node checks the index signature against the nodespot key and the package checksum before installing. A build that is not newer than the installed version is refused (no downgrades).

### Changed
- Development build versions are now numbered below the next release (`1.0.9~dev.N.g<commit>` after 1.0.8, was `1.0.8+dev.N.g<commit>`), so the next release or beta installs over a dev build as a normal update.

## [1.0.8] - 2026-11-30

### Added
- Incoming ASL links: an "Accept incoming connections" setting for ASL (off by default). While ASL is active and idle, other nodes can link in; otherwise they get a busy answer. "Who can connect" is Anyone, Anyone except a block list, or Only an allow list. Every caller is checked as app_rpt does (user radio, its node number, its registered IP from DNS), behind a call token and rate limits. The ASL card shows whether the node is listening and the last refused caller. The registration announces the listening port, and with firewalld nodespot opens UDP 4569 (service `nodespot-iax`) only while listening. A router needs UDP 4569 forwarded to the device; behind CGNAT incoming links cannot work. A node on the same LAN that dials our public IP (its source is rewritten to a private address by the router) is accepted when it and this node are registered at the same public IP. A second setting, "Allow phone apps and Web Transceiver" (off by default), accepts phone apps and the Web Transceiver as a stock ASL3 node does (user allstar-public with the public password, then confirmation of the caller with AllStarLink's server, which gives the callsign); the lists also take callsigns, and the card shows "Incoming from app: N0CALL".

### Fixed
- A flaky test of the IAX2 retransmit limit (it did not count the first retransmit of the key-up text sent right after the call is answered).

## [1.0.7] - 2026-11-29

### Added
- EchoLink node type setting: "Simplex link (-L)" (the default) or "Repeater (-R)". With an empty EchoLink callsign the login uses the station callsign plus that suffix, and the placeholder in the form follows the choice. Saved configs without the setting keep logging in as -L.
- A warning (not a block) under an EchoLink callsign without -L or -R: "Without -L or -R this is a single-user login; EchoLink expects a radio node to use -L or -R."
- Installation and configuration manual (docs/MANUAL.md) with screenshots, and a PDF of it (docs/nodespot-manual.pdf, rebuilt with make manual).
- The project page (GitHub Pages) links to the manual and its PDF.

### Changed
- The EchoLink callsign and password help explain that CALLSIGN-L and CALLSIGN-R are separate EchoLink registrations with their own passwords, to be validated at echolink.org, not the phone app's callsign.
- When the EchoLink directory refuses the login, the mode shows a clear message with the callsign used and what to check, instead of the raw directory reply. Network errors keep their own message and are still retried.

## [1.0.6] - 2026-11-29

### Added
- SA818 radio board presets: SHARI USB (Pi3/Pi4), SHARI PiHat / Pi Zero and a generic SA818 board, grouped as "SA818 radio board" in the radio interface picker, which also shows the board the node recognized.
- SHARI PiHat / Pi Zero support: the node programs the SA818 over the Raspberry Pi's serial port (`/dev/serial0`, 9600 8N1). With the preset on automatic, a sound chip without a USB serial bridge and an SA818 answering on the Pi's serial port is recognized as a PiHat; the check sends a single connect command, only on a Raspberry Pi and never to a serial port with a login console on it. A guided setup card (three steps, one restart) walks through it: "Prepare serial port" turns the serial port on and the login console off (raspi-config, or the boot files with a backup copy), "Restart" reboots the Pi and the page reconnects by itself, then the radio is programmed. The messages are plain sentences with the action to take. The node service gets access to the serial port (`dialout` group).
- Generic SA818 board preset, with a choice of the SA818's serial port (automatic, USB serial bridge, the Pi's serial port or a device path) and of the carrier polarity in AllStar's wording (`carrierfrom=usb` or `usbinvert`).
- Radio settings show the SA818 serial port in use.
- Carrier light (COS LED): the SHARI USB and SHARI PiHat presets light the board's LED on the sound chip's GPIO4 while the receiver has a carrier, without disturbing PTT, and turn it off when the radio closes.
- A short note on 32-bit boards for the SA818 presets and the PiHat card: the radio can be programmed, but radio audio is not supported there.

### Changed
- RX Boost is off by default for the SA818 presets (SHARI USB, SHARI PiHat and generic SA818); a value set by the user is kept.
- The SHARI USB and SHARI PiHat descriptions say which boards use which: the PiHat, PiHat Neo and the Unistorm and 52Pi case versions use PiHat; the SHARI PiXX (Pi3U, Pi3V, Pi4U, Pi4V) use USB.
- Raspberry Pi 5: the SA818 serial port is `/dev/ttyAMA0` (not `serial0`, which is the debug port there), preparing it adds `dtparam=uart0=on`, and a console on the debug port (`ttyAMA10`) counts as a console on the port.
- The SHARI preset is now "SHARI USB (Pi3/Pi4)" (`shari-usb`) in the SA818 radio board family. Saved configs with the old `shari` preset keep working unchanged, and so does the remembered audio tune; the node status and radio info now report the preset as `shari-usb`.
- Docs: the carrier polarity is explained at the sound chip's pin, as AllStarLink's simpleusb reads it (`carrierfrom=usb`: carrier when the pin is low). Behavior is unchanged.

## [1.0.5] - 2026-11-29

### Changed
- Settings: software pre- and de-emphasis and the PL filter moved from Timing and ID to the Audio tab.
- SA818 radios (SHARI and similar): software pre- and de-emphasis is now on by default, as the SHARI manual recommends with the module's own emphasis off. Audio no longer sounds muffled on a fresh install. A saved setting is kept; existing SA818 nodes that never changed it switch to on unless the module's own emphasis is on.

### Fixed
- Software pre- and de-emphasis now use the two-way radio curve (6 dB per octave across the voice band, as in AllStarLink's simpleusb) instead of the 75 µs broadcast curve, which changed the sound too little to hear. The setting is renamed "Software pre- and de-emphasis", and it warns when the SA818's emphasis is on too.
- Modes page: after connecting to another target in the same mode and then disconnecting, "Last" showed the earlier target. The page now refreshes the modes when the link changes, and a disconnect keeps the last target for "Last" and Reconnect without reconnecting to it automatically.

## [1.0.4] - 2026-11-29

### Fixed
- Install: on slow boards such as the Pi Zero W, the installer now waits up to a minute for the first start and prints the one-time setup link, instead of giving up after a few seconds and asking for `sudo nodespot admin setup-code`.

### Added
- 32-bit armhf packages (ARMv6 hard-float, built with GOARM=6, so they run on the Raspberry Pi Zero W and on other 32-bit boards). They are for hotspot and network use only: digital modes and networks work, the software AMBE vocoder (cross-mode) is not supported, and analog radio interfaces (USB sound cards, SA818 audio, ASL or EchoLink voice through a local radio) are not supported on 32-bit boards. The installer accepts armhf and prints this note, the radio interface picker warns on 32-bit boards, and the apt repository publishes, promotes and prunes armhf like arm64 and amd64.

## [1.0.3] - 2026-11-29

### Changed
- Modes: the DMR networks are listed BrandMeister, TGIF, DMR.

### Fixed
- DMR+ and TGIF callers now show their callsign from the radioid.net list instead of only the DMR ID. These networks send the DMR ID as the source text, which was taken for a callsign and kept the list from filling in the real one. BrandMeister, which sends a real callsign, is unchanged.

## [1.0.2] - 2026-11-27

### Fixed
- Modes page and Dashboard: the talker line was missing the spaces around "·" between the callsign, name and place.
- Settings > Station > Radio: the "Program the SA818" button was hidden unless a serial port had been typed in, so on a normal install (port found automatically) the module could not be programmed from the page. It now shows whenever the interface has an SA818.
- The CTCSS (tone) input's "None" option said "squelch is not read"; it now says "None (no tone input)".
- Settings > Station showed the callsign, frequency, tone, squelch and narrow fields a second time next to the Radio page's Channel card, and "Identify the station" a second time next to Timing and ID. The Station card now has the callsign and the DMR and NXDN IDs only; the channel is on the Radio page's Channel card (without the callsign) and the ID switch is in Timing and ID. The first-run setup page is unchanged.

### Changed
- Modes page: the node, reflector and talkgroup picker now has its own card above the favorites, and the connection status is a slim strip, so the status no longer looks like the place to choose.
- All of the SA818's values are in the Channel card: frequency, tone and squelch as before, plus volume (1 to 8, default 8), tail tone (leave as is, open or closed) and the three filters, which moved there from Timing and ID > Advanced. The card shows what the module was last programmed with, or "Unknown until programmed". Saving reprograms the module when any of these values changed, and so does a restart, not only when the channel changed.
- The AMBE vocoder is now called the software AMBE vocoder everywhere in the web UI, the installer and the docs.
- Web UI names: AllStar is now ASL, System Fusion is now YSF and the echo test is now Parrot (mode buttons, titles, messages and the Parrot's callsign in Last heard). Mode IDs, API fields and URLs are unchanged.

### Added
- The install page has an "AMBE vocoder" option that adds `NODESPOT_VOCODER=1` to the install command, and lists `NODESPOT_VOCODER=1` with the other installer options.

## [1.0.1] - 2026-11-27

### Fixed
- Host lists: on a fresh install the DMR, YSF, P25, NXDN and M17 lists stayed empty until Refresh was pressed, so connects failed. A list that is not on disk yet is now downloaded at startup instead of after a minute, and while any list is missing a failed download is tried again after 30 s, then 1, 2, 4 and 8 minutes, at most 10 minutes apart. Lists already on disk keep the daily check.
- AllStar node list: while it is empty, a failed download is tried again with the same quick backoff instead of an hour later.
- Connecting YSF, P25, NXDN or M17 while that list has not downloaded yet now says "The YSF list hasn't downloaded yet; trying now. Try again in a moment." (`409 hostlist_empty`) and starts the download, instead of failing with a plain connect error. A typed `host:port` still works without the list.
- Last heard: linked to an AllStar hub, every transmission showed twice, once as the bare node number and once with the node list's callsign and description. AllStar rows now always use the node list's callsign and description (a node not in the list keeps its number), the Dashboard matches the two copies of one transmission by mode, target and start time, and consecutive rows from the same station and target collapse into one row with the latest time and a count ("×12").
- Updates page: the release notes of a version tagged without an annotation showed the merge commit's message. `latest.json` now takes the notes from the CHANGELOG unless the tag is annotated.

### Changed
- AMBE vocoder install: while it runs, admins see a banner on the Modes page (above the selected mode) and on the Dashboard: "Installing the AMBE vocoder. This can take a few minutes; BrandMeister, TGIF, DMR, YSF and NXDN have no voice until it finishes.", with the elapsed time and the current step (waiting for other system updates to finish, downloading, installing). A failed install shows its error there with Install to try again and Dismiss. `GET /api/vocoder` has `jobStarted`.
- The mode buttons on the Modes page show "Needs vocoder", or "Installing vocoder…" while the install runs, on every mode that needs the AMBE vocoder; the settings header shows the same.
- Connecting a mode that needs the AMBE vocoder while it is missing or still installing says "Connected, but no voice until the AMBE vocoder is installed."

### Added
- Install the AMBE vocoder with nodespot: `curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_VOCODER=1 sh`. It uses the same install as the Modes page (`nodespot-helper vocoder-install --wait`) and shows its progress. If it fails or the system is not supported, nodespot is still installed and the installer says the vocoder can be installed later from the Modes page.

### Removed
- The public status page for visitors who are not logged in, its settings and `/api/public/*`. A visitor who is not logged in gets the login page. The embed route is gone and the web UI can no longer be framed. Old public page settings are ignored, and backups that contain them still restore.

## [1.0.0] - 2026-11-27

First release of nodespot.

### Changed
- Modes: a mode that is not set up shows a grey dot and a muted "Set up" instead of a yellow warning. Yellow and red are kept for real problems.
- Now calling: while someone talks, the Now calling box on the Modes page and the talker row of the Dashboard's mode card get a red border, a light red tint and a gently pulsing mic (the pulse stops with reduced motion); while the local station sends, the same in the accent color.
- The browser tab title shows the station callsign: "N0CALL · Settings", "N0CALL · Modes", and just "N0CALL" on the dashboard. It follows the callsign when it is saved. Signed out, or with no callsign set, it stays "nodespot" ("nodespot · Settings"); the public page keeps its own title.
- Audio tuning, step 1: the instantaneous verdict and the live numbers are replaced by a live bar and a held "Last transmission" card with one plain sentence (Sounds good / Too quiet / Distorting) and a collapsed Details. The node now publishes `radio.lastRx` (also on `GET /api/radio/input`) per transmission, measured after the static gain and before the AGC; kerchunks under 0.5 s of speech do not replace it.
- The radio level sliders move in the sound chip's own steps and show dB when the chip has a dB table. `rxVolume` and `txVolume` fractions snap to that step grid, so values read back exactly.
- BrandMeister: with the node's `-debug` flag the log shows the login result, each subscription sent (session type and number), `tx start`/`tx end` and `rx start`/`rx end` of every call (session type, source, destination, packets) and, at most once a minute per type, server failure codes, reports, a close and packet types the client does not handle.
- TGIF now requires the hotspot password, as BrandMeister does: without one the mode shows "Not set up" and cannot be made active. A stored password counts, so saving other fields never asks for it again.
- Modes > settings: a saved password has a Clear button (with a confirm) that deletes only that password. `PUT /api/modes/{mode}` accepts `"clear": ["password"]` for it; unknown or non-password keys are refused with `409 node_refused`.
- Modes > settings: "Clear settings" is always shown (disabled while nothing is saved) and asks for a confirm first. It works on the active mode too: the node drops the mode, then forgets its settings and remembered target.
- BrandMeister and DMR (other master): the "Master server" field is a type-to-search field over the masters in the downloaded DMR host list. Typing filters by name, host or country, arrow keys and Enter pick, and any other text (`host` or `host:port`) is kept as typed; a line under the field says whether the value is from the list. BrandMeister masters (`BM_<id>_<Country>`) read "3104 – United States" and sort by id. A DMR pick fills in the address and port, and the list's password when the password field is empty and none is saved. The saved value is the same as before. Without a downloaded list the field stays plain text with a note. BrandMeister uses port 54006 unless you type `host:port`; the list's port is never used. TGIF still uses `tgif.network` port 62031 when no address is saved: the node cannot read the host list.
- `POST /api/hostlists/refresh` now also refreshes the AllStar node list and answers with the status of every list. A refusal (too soon, busy) is still `409`; a download that fails is `200` with the error in that list's status instead of `409`.
- Mode fields can carry `hostList` (`"bm"` or `"dmr-other"`), which makes the Modes page draw the list picker.
- Modes > Echo test: the Codec picker is now in the echo test card, with readable names (Plain, AMBE, IMBE, Codec 2, GSM, µ-law). It saves at once and the next recording uses it. With AMBE picked and no software AMBE vocoder, the card says so and links to the DMR settings, where the vocoder is installed. The echo test has no settings section any more; the playback delay stays at its saved value (default 1000 ms) and `playback_delay_ms` is still accepted by the API.
- Settings > Modes is gone. `/settings/modes` redirects to `/modes`, `/settings/modes/<mode>` to `/modes?mode=<mode>` and `/settings/modes/lookup` to Settings > Station > Caller lookup. Station, Radio and the other settings stay.
- The project is renamed from aslcp to nodespot (new repository https://github.com/w1jar/nodespot; the old one, https://github.com/w1jar/aslcp, is archived at 2.4). Packages, services, users, paths (`/etc/nodespot`, `/var/lib/nodespot`, `/run/nodespot-node`), environment variables (`NODESPOT_*`), the apt repository (https://w1jar.github.io/nodespot) and its signing key are all new. There is no upgrade path from aslcp: install nodespot fresh. This is the first nodespot release.
- The first-run setup asks only for the station, the radio interface and the optional DMR and NXDN IDs. Modes are set up later on the Modes page.
- nodespot is now a standalone AllStar node. It needs no Asterisk and no ASL3: flash a fresh OS, install nodespot, fill in one setup screen and you are on the air. This is a fresh-install release, not an upgrade over an ASL3 node.
- AllStar, EchoLink, BrandMeister, DMR (TGIF and the other masters), YSF, P25, NXDN and M17 are equal modes. One is active at a time, and its audio goes out to the radio.
- When the far AllStar node disconnects you or hangs up, the link stays down: the node does not redial, and the link is not restored at boot.
- Changing the radio wiring (PTT pin, PTT or COS polarity, SA818 port) restarts the node service so the change takes effect at once.
- Settings > Station > Radio is split into two tabs. **Radio** keeps the RF settings: the interface, the SA818 channel, the timers and delays, the station ID, and a collapsed Advanced section with the PL filter, the SA818 filters and the mic boost. The new **Audio** tab (`#/settings/station/audio`; the old `#/tune` link now opens it) has a tuning wizard, the AGC and a collapsed Advanced section with the static gain, the AGC's maximum gain and the sound chip's counters. Each tab saves only its own settings.
- Audio tuning is a two-step wizard. Step 1: key up a handheld and talk; a live receive meter with a green target band says Good, Too low or Too high, and the slider is the sound chip's capture level (or Receive gain when the chip has none). Step 2: send a test tone and set the playback level (or Transmit gain) so it is clear and as loud as other stations, by ear or with the echo test.
- AGC: both directions are now on by default ("Radio → network" was off), and each has its own target: `advanced.rxAgcTargetDb` and `advanced.txAgcTargetDb` (-40 to -6 dBFS, default -22). The old shared `advanced.agcTargetDb` is copied to both when the config is read.
- One switch, "Radio audio is flat (data port or discriminator)" (`advanced.flatAudio`), replaces the separate software pre-emphasis and de-emphasis switches. It turns both on. A config with `preEmphasis` or `deEmphasis` on is migrated to `flatAudio: true`.
- SA818 filters: with nothing stored, the defaults are now emphasis off, high-pass on and low-pass on (`AT+SETFILTER=1,0,0`). In Radio > Advanced they are the "SA818 filters" group: "Pre/de-emphasis", "High-pass (removes PL tone)" and "Low-pass".
- EchoLink: the station info is always sent, when calling a station and again when it answers. With the "Station info" field empty it is the callsign, name and location.
- The node now checks the station settings it ignored before: AGC targets must be -40 to -6 dBFS and maximum gain 0 to 30 dB (the AGC always clamped them, a save now says so), ID tail window and final-ID quiet time at most 600 s, CW pitch 200 to 2000 Hz and CW level -60 to 0 dBFS.
- `nodespot-node.service` is enabled and started on install and runs as its own user, `nodespot-node`.
- The web server runs on the native node only, over its control socket (`[node] socket` in `nodespot.conf`, default `/run/nodespot-node/control.sock`). It no longer talks to Asterisk. The API now covers the node status, the modes and their settings (passwords are write-only: reading only says whether one is set, and saving an empty password keeps the stored one), selecting a mode and target, disconnecting, favorites per mode, Last heard and Now calling across all modes, the radio tune page (levels and SA818 programming), and the status and restart of `nodespot-node.service`. Schedules pick a mode and target.
- Backups use format 2: the nodespot database, `nodespot.conf`, the node config and the SA818 settings. Mode passwords are only included when asked for. A restore fills a blank password from the node's current config and lists the modes that still need one (`missingSecrets`), which are left out. Backups made by aslcp 2.x (format 1, an Asterisk node) are refused with a message.
- Diagnostics collect the node config (passwords removed) and the `nodespot-node` journal instead of the Asterisk files.
- The installer no longer installs AllStarLink 3. `NODESPOT_DV` is still accepted and does nothing (digital modes are built in).
- Schedules, favorites, Now Calling, Last heard and the public page use modes and targets. A schedule's overlap check ignores the mode, because the node has one radio and one active mode.

### Fixed
- EchoLink: the connect box searched the AllStar node list. It now searches the EchoLink directory (`GET /api/echolink/search`) and shows callsign, node number, Online or Busy, location and kind; a pick fills in the callsign. Before EchoLink has logged in, it says the directory is not loaded.
- The talker showed only "ID 1234567" when the network sent just a DMR ID. The server now fills in the callsign, name and place from the radioid.net list (by ID, then callsign) and the hamdb.org cache, in the node status (`GET /api/node`, the `node` event) and the last-heard list (`GET /api/heard`). It never waits, keeps what the network sent and leaves AllStar and the echo test alone.
- Last heard: the place dropped the state and country. Rows now read "City, ST" for US callers and "City, Country" otherwise, like the Now calling banner, with the location as the fallback; the public page's place is "City, State, Country" (no country for the US).
- BrandMeister: the Parrot (9990) never played your transmission back. The playback is a private call from 9990 to your DMR ID, and the master routes a private call only to a terminal subscribed for private voice to that ID, but the mode subscribed `{group, 9990}`. The Parrot and other private targets now subscribe `{private (5), your DMR ID}`; talkgroups still subscribe `{group (7), TG}`. The voice header's Full LC now also carries its RS(12,9) parity (with the voice header mask) instead of zeros.
- SA818: the filter flags were sent inverted. The module's `AT+SETFILTER=<emphasis>,<highpass>,<lowpass>` takes 1 to bypass a filter and 0 to turn it on, and the node sent 1 for on. The flags still mean "on" in the settings and the API; the node now writes the inverse. A module programmed by an earlier build is programmed again at boot (the state file's version changed, so its old record reads as unknown).
- EchoLink: a playback that arrived faster than real time (the echo test parrot in bursts, or Wi-Fi bunching packets) came back on the radio with much of it missing, and no counter showed it. The mode's receive queue held one second and dropped its oldest frames when full without counting them. The queues now hold five seconds in the connection and thirty in the mode, and their drops count as `dropped` on the Modes card.
- EchoLink: the first word of a received transmission (the echo test's "Welcome") was cut. The node played network audio in the same 20 ms step it keyed PTT, before the transmitter was up. Network audio now waits for the key-up delay (`advanced.txOnDelayMs`, default 500 ms) after PTT; nothing is dropped. 500 ms covers an SA818 keying up plus a handheld decoding CTCSS before recordings that start with speech, like the EchoLink test server's greeting.
- EchoLink: the echo test's greeting could lose its first word, or all of it, behind a home router. The echo test starts its greeting as soon as our connect packet reaches it, but the node sent nothing from its audio port until the station answered, and nothing at all when the station info was empty. A router lets a station's audio in only after we have sent from that port, so it dropped the greeting's first packets. The node now sends its station info from the audio port before the connect packet, again with each connect retry, and once more when the station answers.
- EchoLink: a station's audio right after our own transmission starts a new sequence stream, so a playback numbered just below what the station sent before is never dropped as late, even within the talk hang.
- Dashboard and Modes card: "Local station · sending to <mode>" rarely appeared. The web server updated `radio.rxActive` only on full status reads, which a carrier change did not trigger; the node now publishes an `rx` event when it changes.
- EchoLink: after the echo test's greeting, the playback of your own transmission never came back on the radio, and nothing was logged. The connection dropped any audio packet whose RTP sequence number was a repeat of, or up to 999 behind, the last one received, for the whole connection, and the playback is numbered below the greeting. Each received transmission now starts sequence tracking afresh, and within one only a duplicate or a packet up to 15 behind is dropped, counted as late.
- Settings > Station > Radio, Levels: the receive and transmit volume sliders showed 0% and could not be moved. The node reports and accepts levels as fractions (0 to 1) and the page treated them as percent. The sliders now show 0 to 100% and convert both ways; "n/a" still means the sound chip has no such control.
- Modes page: EchoLink favorites accept a callsign as well as a node number (such as `N1CALL-L`).
- The Modes page no longer says "not set up yet. Add its login in Settings" for every mode. A mode is ready when its own settings or the station fallbacks (callsign, DMR ID, NXDN ID) cover what it needs, and the echo test is always ready. When something is missing the message names it, such as "Set your DMR ID in Settings > Station or on this mode's page." or "EchoLink needs its password."
- YSF and M17 had no settings. Each now has a callsign field, and so do P25, NXDN and EchoLink (the station callsign is the default, and EchoLink adds -L). Settings that fall back to the station show its value as the placeholder with a hint such as "from station: N0CALL".
- AllStar: a link that connected but carried no audio. The node dropped any full frame whose subclass byte it could not decode (such as 0xff, which Asterisk accepts) before counting it in the IAX2 sequence. Its receive sequence number then never passed that frame, the far node retransmitted it and everything behind it (the link list, `!NEWKEY1!` and the voice) forever, and the node answered every copy with a VNAK. Every well-formed full frame for the call is now counted and acknowledged, even when its content is ignored.
- AllStar: gap handling is like Asterisk's. An old or duplicate frame is acknowledged again with its own timestamp and never VNAKed. A frame ahead of a gap earns one VNAK per gap (at most one per 100 ms while the gap stays open), and a peer that VNAKs repeatedly gets one retransmission per 100 ms.
- AllStar: "peer hung up" and "rejected" errors now carry the far node's cause text and code, such as "peer hung up: Normal clearing (cause code 16)".

### Added
- Hide modes: an admin can hide modes nobody uses, with "Hide this mode" in a mode's settings or "Edit" on the Modes row (checkboxes). Hidden modes leave the Modes row and the favorite and schedule pickers; a "+N hidden" chip at the end of the row lists them with "Show". An active hidden mode still shows, existing favorites and schedules keep theirs, and settings are never deleted. Saved on the server (`hiddenModes` in `GET /api/settings`, `PUT /api/settings/hidden-modes`, SSE `settings`); a fresh install shows every mode.
- "Tune your audio" reminder: until the node's audio has been tuned, admins see "Your radio audio hasn't been tuned yet." on the dashboard with "Tune now" (opens Settings > Station > Audio with Auto-set highlighted) and "Dismiss". The node remembers it in `station.audioTuned` (time, and the radio interface and USB id it was tuned for) and sets it when Auto-set succeeds, the receive level is set by hand or the reminder is dismissed (`POST /api/radio/tuning/dismiss`, admin). An existing config with a stored audio level counts as tuned; a different interface or sound chip makes the node untuned again. The node status has `radio.needsTuning`.
- Auto-set for the receive level (`GET`/`POST`/`DELETE /api/radio/autoset`, admin): measures raw capture while you talk and sets the lowest capture step that reaches the AGC target without clipping, using the chip's dB per step (TLV, 1 dB per step when unknown). Plain failures for no carrier, too little speech and too quiet. Transmit has no Auto-set.
- The radio levels report `captureSteps`, `captureStep`, `captureDb`, `playbackSteps`, `playbackStep` and `playbackDb`.
- Test tone: Settings > Station > Audio, tuning step 2, "Send test tone" keys the transmitter with a 1 kHz tone for 5 seconds at the level network speech reaches the radio, with a Stop button. It waits for the key-up delay, is refused while the channel is busy, and gives way when anyone starts talking. New `POST /api/radio/tone` (`{seconds?}`, 1 to 10) and `DELETE /api/radio/tone` (admin); the node status has `radio.testTone` while it plays.
- EchoLink link counters on the Modes card, like AllStar's: packets received and sent, plus late, dropped, bad and send errors when any occur (status `link`, `proto: "echolink"`).
- EchoLink logging: `echolink: sending` and `echolink: sent N packets` for each transmission to the station, and with `nodespot-node -debug` a summary at the start and end of each talk spurt each way (sequence numbers and counts, never audio). A failed audio send is logged once per transmission.
- Dashboard and Modes card: "Local station · sending to <mode>" while the radio's carrier is going to the active mode, in every mode (node status `radio.rxActive`).
- Settings > Station > Host lists: one row per downloaded list (AllStar nodes, DMR, YSF, P25, NXDN, M17) with its entry count, last update and last error, and an admin Refresh button that downloads all of them (host lists at most once every 10 minutes; a refusal shows the server's message). New `GET /api/hostlists/status` (operator).
- Host lists: a failed download (no network or an unset clock at boot, the server down) is tried again after 10 minutes instead of a day later, and a manual refresh that downloaded nothing does not block the next one.
- Modes page: when the YSF, P25, NXDN or M17 list has not downloaded yet, the search says so and points to Settings > Station > Host lists instead of showing nothing.
- Audio: static gain each way (`advanced.rxGainDb` radio to network, `advanced.txGainDb` network to radio, -20 to +20 dB, default 0), applied before the AGC and soft-limited so peaks never wrap.
- Emphasis. SA818 radios: the module's filter flags are `radio.sa818Filter.{emphasis,highPass,lowPass}`, saved in the config and sent to the radio only when Program is pressed (or another explicit programming path runs), never automatically. Settings shows what the state file says was programmed, or "unknown until programmed". Radios with flat audio: software 75 microsecond pre-emphasis on transmit and de-emphasis on receive (`advanced.flatAudio`, off by default, 0 dB at 1 kHz).
- PL filter: `advanced.plFilter`, a 300 Hz high-pass (4th-order Butterworth) on received audio. Unset means automatic: on unless the radio is an SA818. Settings shows the effective value.
- Receive boost: `radio.rxBoost` sets the sound chip's microphone boost through the ALSA mixer. The switch appears next to the receive volume only when the chip has the control.
- Delays: `advanced.rxOnDelayMs` (0 to 1000, a carrier must last this long before it counts as a receive) and `advanced.txOffDelayMs` (0 to 2000, extra time the transmitter stays keyed after the hang time). Both default to 0.
- Key-up delay: `advanced.txOnDelayMs` (0 to 1000 ms, default 500, 0 turns it off), how long network audio waits after the node keys PTT. In Settings > Station > Radio, under Timers.
- EchoLink logs `echolink: received N packets (late L, dropped D)` at the end of each received transmission.
- Link counters: "not played N" on the Modes card (node status `radio.netDropped`) counts network frames thrown away because a local station had the receiver or the transmit timeout had locked the network out.
- Settings > Station > Radio has an "Audio and timers" card for settings that had no UI: the AGC in each direction (both on by default) with a target each (-40 to -6 dBFS, default -22) and maximum gain (1 to 30 dB, default 18), the transmitter hang time and transmit timeout (both ways), and the station ID's on/off, interval, tail window, final-ID quiet time, CW speed, pitch and level, and optional voice file. Defaults show as placeholders, empty uses the default, changes apply at once without a restart, and the card has an unsaved marker and a Revert button.
- The Modes page is rebuilt on the model of the old DV page. A button row covers every mode (AllStar, EchoLink, BrandMeister, TGIF, DMR, YSF, P25, NXDN, M17 and the echo test); the active one is highlighted and not-ready ones are marked. The selected mode shows its status (linked target, who is calling, the AllStar counters line), connect and disconnect with host-list or node search, the last tune, per-mode favorites (add, rename, remove, move earlier or later, connect, pin to the dashboard) and its settings in a collapsible section (station fallback placeholders, save, clear, the Install button for the software AMBE vocoder for AMBE modes, the not-ready message). Activating a mode is an explicit "Make active" action and shows a "Not confirmed" notice if the node has not confirmed the switch after 5 seconds. It works at phone width.
- The dashboard Pinned strip connects a pinned favorite with one tap and switches the mode if needed. The mode card has a Disconnect button.
- Each mode remembers its last tune (`tune.json` next to `node.json`) and reconnects to it when the mode becomes active, including at startup, until you disconnect on purpose. A drop or a failed connect keeps it. The "default reflector" and "default talkgroup" fields of P25, NXDN and M17 are gone; an old value seeds the remembered tune once, and old configs still load.
- Station DMR ID and NXDN ID (optional), on the setup screen and in Settings > Station. BrandMeister, TGIF, DMR and P25 use the station DMR ID, and NXDN the station NXDN ID, when the mode does not set its own.
- Install the software AMBE vocoder from the Modes page. When a mode that carries AMBE voice (BrandMeister, TGIF, DMR, YSF, NXDN or the echo test with the AMBE codec) is picked and the vocoder is missing or not running, an admin sees "Needs the software AMBE vocoder" with an Install button. The helper adds the package repository for it with a pinned key, installs the package, keeps the service local-only and starts it. `install.sh` still does not install it. New admin API: `GET /api/vocoder` and `POST /api/vocoder/install`.
- The native node (`nodespot-node`, `nodespot-node.service`): one radio (the SHARI) and exactly one active mode, which is AllStar, EchoLink, BrandMeister, TGIF, another DMR Homebrew master, YSF, P25, NXDN, M17 or the echo test. The radio is separate from the networks. Whatever mode is active, its audio goes out to the radio and the radio's audio goes out to it. Selecting another mode drops the old one first, and networks are never bridged to each other. AllStar keeps its registration current in the background whenever it is configured. EchoLink logs in to the directory only while it is the active mode.
- Echo test mode (`echotest`) for setting levels: it records what the radio receives (up to 60 seconds, after the receive AGC), waits about a second and plays it back on the radio. A new transmission stops the playback and records again. The `codec` setting (plain, AMBE, IMBE, Codec2, GSM or ulaw) runs each frame through encode and decode, and only AMBE needs the vocoder. Each recording gets a level report (peak, voiced RMS, clipped samples, duration, and "clipping" or "too quiet" warnings) in the mode status, the node status and the app. The Radio tune page has a live input meter with a -20 to -6 dBFS target band (`GET /api/radio/input`), an Echo test card and a button to switch to the mode. It replaces the old DV loopback echo test.
- AllStar link diagnostics. With `nodespot-node -debug` every IAX2 full frame in and out is logged with its fields, and every dropped frame with the reason. The AllStar status carries link counters (voice frames received as full and mini frames, voice sent, VNAKs sent and received, retransmits, parse errors, dropped frames, gaps), shown in one compact line on the Modes page while linked.
- When an AllStar link attempt ends in a hangup or rejection within about 10 minutes of the node registering, the message says so ("registered 3 min ago; other nodes may refuse calls for up to ~10 min until their node lists update").
- A short playout buffer at the start of each received transmission, so network jitter does not cause gaps on the air.
- If unkeying the transmitter fails, the node keeps retrying and the status says so.
- The node handles the radio side itself:
  - the simplex logic: COS, PTT while the mode talks, a 500 ms hang, and a 3 minute transmit timeout both ways. The radio is not keyed after a local transmission ends;
  - AGC on the network's audio (on by default) and on the radio's audio (off by default);
  - the station ID. It goes out on the radio only, never to a network, and only after activity: within 10 minutes of the first transmission and once more when activity ends. Where it can, it rides the tail of a transmission instead of keying up again.
- The node config is `/etc/nodespot/node.json` (mode 0600). It holds the station (callsign, radio channel and levels, ID, the active mode and target restored at boot, advanced settings) and each mode's settings. Errors are reported in plain words, and the file reloads on SIGHUP or when it changes. Without the file the node runs idle.
- Control API on `/run/nodespot-node/control.sock` (JSON lines, no TCP listener). Ops: `status`, `modes` (never returns passwords), `save_station`, `save_mode`, `delete_mode`, `select`, `connect`, `disconnect`, `last_heard`, `now_calling`, `radio_levels`, `radio_tune`, `radio_program`, `reload` and `subscribe`.
- A udev rule (`60-nodespot-node.rules`) gives the node's user the CM108 HID interface and the CH340 serial port of the SA818.
- USB radio interface support with presets: the radio side is one driver for the CM108, CM108AH, CM108B, CM109, CM119 and CM119A sound chips (the ones chan_simpleusb supports). Pick a preset (SHARI, a generic USB interface on an external radio such as a URI-style board, or none for a radioless node) and override the PTT pin, COS and CTCSS input pins and their polarity if needed; the SA818 frequency and tone fields show only when the interface has an SA818. The detected chip and USB id show in the node status, the setup screen and the Radio tune page. A config with no preset keeps the SHARI behavior when a SHARI is detected.
- The web UI is rebuilt around modes. A first-run Node setup (shown when the node reports it needs one) asks for the station callsign, the radio frequency and CTCSS/DCS (hidden on a radioless node), the station ID on or off (the licensee is responsible for IDing), and collapsible sections for AllStar, EchoLink, BrandMeister and the other DMR masters, YSF, P25, NXDN and M17. Detected hardware is shown read-only, and saved passwords show "set" and stay empty unless changed.
- A Modes view with the modes as equal choices: pick a mode, pick a target (favorites, recent or typed), connect or disconnect. One mode is active at a time, and the audio goes to the radio whatever the mode.
- The Dashboard shows the station card, the active mode and target, who is talking, and one Last heard list across all modes.
- Settings pages per mode, a Station page, a Radio tune page for the native levels and the SA818 (with a Program button), a Caller lookup page, and a Node service page (status and restart).
- The demo and mock modes (`npm run dev:mock`, `nodespot -demo`) render every page, with `MOCK_STATION_SETUP=1`, `MOCK_NO_RADIO=1` and `MOCK_HOTSPOT=1` to try the first-run setup, a radioless node and the hotspot case.

### Removed (compared with aslcp 2.4)
- The digital voice engine `aslcp-dv`, its service and its Asterisk USRP bridge (`internal/dv/bridge`, `internal/dv/usrp`). The native node replaces them.
- Everything that needed Asterisk or ASL3: the AMI client, the Asterisk config editor and its history, the SimpleUSB tune page, the bridge and private node handling, the Asterisk service control and the ASL3 package checks, the `[ami]` section of `aslcp.conf` (an old file with it still loads), the `asl3` package recommendation, and the installer options `ASLCP_ASL3` and `ASLCP_ASL_TELEMETRY`.
- The aslcp user is no longer added to group `asterisk`.
- Not supported by the native node: incoming calls (it only calls out and listens on no public port), DTMF commands, hub features, autopatch, stats posting, and bridging networks to each other.
- The web UI pages for Asterisk, AllStarLink services, the node list, favorite statistics, the digital modes bridge and the private node.

