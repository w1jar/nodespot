# Replacing ASL3 with a native nodespot node

Research notes, 2026-11-26. Sizes and times are estimates, not measured from a prototype.

## Goal

> **Update:** the design is now *modes*. AllStar, EchoLink, BrandMeister, DMR (other Homebrew masters), YSF, P25, NXDN and M17 are equal modes, exactly one active at a time. The radio (an SA818 radio board such as the SHARI, or a fake radio on a radioless node) is the one fixed local end: the active mode's audio goes out to the radio and the radio's audio goes out to it. Networks are never bridged. There is no ASL3 import and no rollback to Asterisk: **nodespot** is a fresh install. Where the notes below say otherwise (USRP, a DV bridge, ASL3 upgrades, running beside Asterisk), the modes design wins.

Register on AllStarLink, get a node number, install **nodespot**, enter a few numbers and passwords, and be on AllStar and EchoLink. DV setup stays as it is today.

| Field | From |
| --- | --- |
| Callsign | License |
| AllStar node number and node password | AllStarLink portal |
| EchoLink callsign for the node (CALLSIGN-L or CALLSIGN-R, validated at echolink.org) and its password | EchoLink account |
| Radio frequency and CTCSS/DCS | Written to the SA818; skipped for a radioless node |

**One screen, no wizards.** Those fields are the whole setup: fill them in, save, and the node registers and is on the air. Nothing else is asked.

- **Detected, not asked:** the SA818 radio board (SHARI USB or SHARI PiHat), its CM108-family sound chip and its PTT and COS pins, and the SA818's serial port. No sound card choice; only the generic SA818 board offers a "usbinvert" choice.
- **Levels:** our AGC handles receive and network audio. At most a single TX deviation slider, set once.
- **Gone:** rpt.conf, iax.conf, extensions.conf, simpleusb.conf and the wizards that write them, plus Asterisk restarts after a change. Settings apply live.
- **Upgrades from ASL3:** a one-time import reads the existing config and fills in the same screen. New installs never see it.

**Outbound by default.** Out of the box the node makes connections; it does not take them. AllStar out needs no port forwarding: our node starts the IAX2 call, the router keeps the reply path open, and the far node's IP check matches because registration and the call leave from the same public IP. EchoLink out works behind most home routers the same way: before its first connect packet on the control port, the node sends its station info from the audio port, so the router already lets the station's audio in when the station starts sending (the echo test greets as soon as the connect packet arrives). The info is resent with each connect retry and once the station answers; with the "Station info" field empty it is the callsign, name and location. Incoming IAX2 calls are refused, so there is no public port to secure, unless the owner turns on "Accept incoming connections" for ASL (see Incoming ASL connections below).

**Later, only if problems show up:** UPnP or NAT-PMP port opening, EchoLink proxy or relay fallback for strict NAT, and hints for -L/-R callsigns.

## Summary

Replacing ASL3 entirely is a large project: about 12k–21k lines of Go plus 5k–8k lines of tests for the end-user scope (outbound, with optional incoming links, one link, EchoLink, SHARI, DV, no DTMF or hub features). For one developer that is roughly 6–10 months, or 3–5 months for a first usable node (IAX2 linking, registration and the SHARI radio, simplex). These are estimates, not measured from a prototype.

- **Biggest code piece:** IAX2 linking that interoperates with every app\_rpt node, about 3k–5k lines (client only).
- **Biggest non-code risks:** undocumented app\_rpt link frames and EchoLink details, and AllStarLink's position on non-app\_rpt nodes. Third-party clients already register in node mode, which suggests it is allowed.
- **Registration pitfall:** a node that only registers when it starts can be refused by other nodes for up to 15 minutes. A node registered continuously, as ASL3 does, is not.

**Recommendation:** keep Asterisk for IAX2 linking first and move the radio side (SimpleUSB, EchoLink) into Go over USRP, about 4k–6.5k lines. Build native registration and IAX2 on a test node in parallel, and cut over only after a long soak with Asterisk kept as the rollback.

## What nodespot uses from ASL3 today

**nodespot** touches many files but does little with them: about 4 AMI actions, 10 CLI strings, 1 event family, 9 config files, 2 systemd units and one UDP bridge. About 3,500 lines of **nodespot** Go exist only to talk to or configure Asterisk. All radio, linking, audio and EchoLink behavior lives in Asterisk.

| Area | What **nodespot** uses | Where |
| --- | --- | --- |
| AMI transport | Login, `Command` action, `Events: call` filter, credentials from manager.conf | `internal/ami/` |
| Status | `RptLocalNodes`, `RptStatus` (RptStat, XStat, SawStat, NodeStat), `RPT_*` events | `internal/rpt/client.go`, `events.go`, `monitor.go` |
| Control | `rpt cmd <local> ilink <code> <target>` only (codes 1, 2, 3, 6, 8, 11, 12, 13, 18) | `internal/rpt/client.go` |
| Lifecycle | `core show uptime`, `core show version`, `core restart gracefully`, per-file module reloads | `internal/rpt/`, `internal/configsvc/reload.go` |
| Config files | rpt.conf, simpleusb.conf, usbradio.conf (record only), iax.conf, echolink.conf, extensions.conf, modules.conf, manager.conf, rpt\_http\_registrations.conf | `internal/astconf/`, `internal/configsvc/` |
| Services | `asterisk` restart and journal; allmon3, apache2, cockpit only switched off | `internal/helper/` |
| Audio tuning | chan\_simpleusb's tune menu over the CLI (`susb tune menu-support`, `susb tune save`) | `internal/susb/` |
| DV bridge node | chan\_usrp over loopback UDP, a rpt.conf stanza, a permanent `ilink 13` link | `internal/dv/usrp/`, `internal/astconf/bridge.go` |
| Node list | Node directory download; never registration, extnodes or astdb | `internal/nodelist/` |

**nodespot** never sends `rpt fun`, `rpt macro`, playback or DTMF commands. It only reads status and issues ilink, which keeps the control surface a replacement must offer very narrow. The DV bridge already sits behind a small USRP interface, so it is the easiest piece to move.

## Replacement pieces

IAX2 linking is the largest and riskiest piece; the radio side is bounded and well documented. The DV engine gives scaffolding only: the 20 ms pacer, call state machine, AGC and meters, UDP client patterns and test fakes. It has no resampler, jitter buffer, G.711, GSM, IAX2, RTP, HID or ALSA code.

| Piece | Size | Go lines | Main risk |
| --- | --- | --- | --- |
| IAX2 client, outgoing only (call token, MD5 auth, ulaw, jitter buffer, keepalives) | XL | 3,000–5,000 | Interop with every app\_rpt node; no public port to secure |
| app\_rpt link text conventions (link lists, keyup) | M | 600–1,200 | Undocumented; needs packet captures and the app\_rpt source |
| Simplex node logic (COS/PTT, timeout, hang, ID; no DTMF) | M | 1,500–2,500 | Matching app\_rpt behavior people expect |
| Radio interface for SHARI (USB sound chip audio, HID PTT/COS, resampling, AGC and levels, SA818 programming) | M–L | 2,000–3,000 | Clock drift and audio quality |
| EchoLink, required (directory login, UDP 5198/5199, GSM) | M–L | 1,800–2,800 | Directory strings and timers not documented |
| Registration and node lookup (stats posting later, opt-in) | S–M | 500–900 | Low; stats posting is opt-in and comes later |
| Radioless node and link mixer | S | 300–500 | Low: one link at a time, no hub mixing |
| DV bridge integration | S | 200–400 | Low |
| **nodespot** migration (new state source, config, backup) | L | 2,500–5,000 changed, 3,500 deleted | UI and API mostly kept |
| Tests, fakes, captures, soak | L | 6,000–9,000 | Realistically the larger half of the work |

Left out on purpose: remote base and autopatch. Lost unless rebuilt: the app\_rpt web transceiver, Allmon3 and Supermon compatibility (they read AMI; not needed, **nodespot** replaces them), and community troubleshooting knowledge.

## Middle paths

Keeping Asterisk for IAX2 linking and moving the radio side into Go is much easier, at about 4,000–6,500 lines.

- **A. Keep Asterisk for linking (recommended first).** Go owns SimpleUSB, EchoLink and the DV engine, and talks to Asterisk over USRP, the pattern the DV bridge already uses. ID, telemetry and timers stay in app\_rpt, so the Go side must send keyup and DTMF through USRP. Asterisk, AMI and the reload code stay.
- **B. The reverse (not recommended).** Replacing IAX2 but keeping the channel drivers fails because app\_rpt couples link logic with keying, mixing and ID. The Go stack would end up as another bridge node.
- **C. A sidecar IAX2 endpoint (not recommended).** It carries the full IAX2 and registration risk for little gain.

Path A also builds pieces a later IAX2 slice needs: the audio device, resampler, GSM codec, mixer, and tone and ID generation.

## Minimum native node

**nodespot** needs a small part of what Asterisk and app\_rpt offer: AllStar linking, EchoLink, one radio and the DV bridge. It is an end-user node with one link at a time, not a hub. Everything else stays out.

**Must have**

1. **IAX2 subset.** Call setup, call token, MD5 auth, ulaw audio, keepalives and hangup. Outgoing calls, plus one optional incoming link at a time (off by default; see Incoming ASL connections). No SIP, dialplan or codec translation.
2. **app\_rpt link text.** Link lists and keyup messages, so other nodes and dashboards see who is linked and talking. Links work without them, but we would look like an empty node.
3. **Registration and lookup.** The HTTPS registration in Registration spec, plus the SRV/A lookup of the nodes we link to.
4. **EchoLink (required).** Directory login, UDP 5198/5199 and GSM. It is a mode of its own next to AllStar and DV, not an optional extra.
5. **Mixer.** One AllStar link at a time (a hub we link to still arrives as one stream), EchoLink, the radio and the DV bridge in one mix, never echoing a source back to itself. Jitter buffer, timeout timer, hang time.
6. **Radio.** The SHARI interface (see Radio hardware below); a radioless node skips it.
7. **ID, on RF only.** The rule (Part 97.119 in the US) covers radio transmissions, so the ID goes into the local transmit path after the mixer and never to the AllStar, EchoLink or DV legs; each far-end RF station IDs itself. It plays only after activity: if the radio keyed up (for any source, local or net audio) since the last ID, the node IDs within 10 minutes and once at the end. An idle node stays silent. The ID rides the tail of a transmission already in progress where possible, as fast, low-level CW (voice ID optional). On by default; the operator can turn it off, with a note that the licensee is responsible for IDing.
8. **DV bridge.** Audio goes straight into the mixer instead of through Asterisk over USRP.

**One audio path we own.** With every source in our own process, the same AGC, levels and meters the DV module uses apply to every leg: radio to network, network to radio, EchoLink and DV. No more tuning levels in chan\_simpleusb and again in the DV engine.

**Left out on purpose:** dialplan, SIP, voicemail, CDR, AMI, autopatch, remote base, macros, the scheduler, DTMF commands (none are used today; maybe later) and most telemetry voice files apart from the ID. Stats posting comes later as an opt-in setting.

**Radio hardware (SA818 radio boards).** The SHARI USB pairs the SA818 radio module with two USB chips (the PiHat boards program the SA818 over the Pi's serial port instead of the USB serial chip):

| Part | Job | Native node |
| --- | --- | --- |
| SA818 | The radio: transmit, receive, squelch, CTCSS/DCS | Nothing at run time; it just keys and opens squelch |
| USB sound chip (CM108B on our SHARI) | Audio both ways; its GPIO pins key PTT and read COS (the SA818's squelch line) | Our audio and HID code, replacing chan\_simpleusb, with our AGC |
| USB serial (usually CH340), or the Pi's serial port on PiHat boards | Programs the SA818: frequency, tones, squelch, volume, filters | An SA818 settings page, replacing `sa818-menu` |

The SA818 cannot report its settings back, so we keep our own copy, as `/etc/sa818.conf` does today.

**EchoLink login.** A node always has a radio, so it is a sysop node and logs in as `CALLSIGN-L` (simplex link, the default) or `CALLSIGN-R` (repeater); the "Node type" setting (`nodetype`: `Simplex link (-L)` or `Repeater (-R)`) picks the suffix used when the EchoLink callsign is empty. A callsign typed in the field is used as typed; without -L or -R the form warns that it is a single-user login, but does not block it. `CALLSIGN`, `CALLSIGN-L` and `CALLSIGN-R` are separate EchoLink accounts, each validated at echolink.org with its own password, so the phone app's registration does not cover the node. When the directory refuses the login (wrong password, not validated or unknown callsign), the mode shows "EchoLink refused the login for N0CALL-L. ..." with the callsign used; a network error keeps its own message and is retried. Saved configs without `nodetype` use `-L`.

**Ready, station fallbacks and remembered tunes.** A mode is *ready* when every required value is set on the mode or comes from the station: the callsign (EchoLink adds `-L`, or `-R` when the node type is Repeater), the DMR ID or the NXDN ID. An empty field uses the station value, and the UI shows it as the placeholder ("from station: N0CALL"). The echo test needs nothing and is always ready. `modes` lists each mode's `configured` (ready), `missing` (keys of the required values still absent), `saved` and `last` (the last target, shown with Reconnect, also after an explicit disconnect). There is no "default reflector" or "default talkgroup" setting: each mode remembers its last tune in `tune.json` next to `node.json` (`{"version":1,"modes":{"p25":{"target":{...}},"ysf":{"target":{...},"unlinked":true}}}`, mode 0600) and reconnects to it whenever the mode becomes active, including at startup. An explicit disconnect keeps the target (for `last` and Reconnect) but sets `unlinked`, so the mode is not reconnected when it becomes active or at startup; the next connect clears it. A far-end drop or a failed connect changes nothing. Files with only `unlinked` or only `target` still load. A DMR mode that holds a talkgroup on each slot of a duplex hat (docs/MMDVM.md "One talkgroup per slot") also keeps the other slot's talkgroup in `slots` (`{"target":{"id":"91","slot":1},"slots":[{"id":"3100","slot":2}]}`), given in `modes` as `lastSlots`, and brings both back; disconnecting one slot keeps the other remembered. Entries without an id or with a slot other than 1 or 2 are dropped on load, and files without `slots` load as before. An old `address` setting (and `station.active.target`) seeds the remembered target once when no tune is stored, then is ignored; the old keys still parse.

**USB radio interfaces and presets.** The radio side is one USB driver with presets, not a SHARI special case. Any C-Media CM108, CM108AH, CM108B, CM109, CM119, CM119A or CM119B sound chip (USB vendor `0d8c`, the products chan\_simpleusb accepts, plus the 0x6a00 to 0x6aff range some small makers use) is detected from sysfs, with its hidraw node and ALSA card. A preset fills in the settings, and each can be overridden in the station's radio settings (`/etc/nodespot/node.json`, `station.radio`):

| Preset | PTT | COS (carrier) | CTCSS input | SA818 |
| --- | --- | --- | --- | --- |
| `shari-usb` (SHARI USB, Pi3/Pi4; the old `shari`; the SHARI PiXX boards Pi3U, Pi3V, Pi4U and Pi4V) | GPIO3, not inverted | GPIO2 (volume down), present when high (`carrierfrom=usbinvert`) | none (`ctcssfrom=no`); carrier light (COS LED) on GPIO4 | programmed by the node over the board's CH340 USB serial bridge |
| `shari-pihat` (SHARI PiHat; the SHARI PiHat Neo and the Unistorm and 52Pi case versions) | GPIO3, not inverted | GPIO2, present when high (`carrierfrom=usbinvert`) | none; carrier light (COS LED) on GPIO4 | programmed by the node over the Pi's serial port (`/dev/serial0`) |
| `k4h818-usb` (USB (SHARI RevK PiX), K4H818 Experimental) | GPIO3, not inverted | GPIO2 (volume down), read as on the SHARI, not inverted (flip with Invert COS) | none (the module's CSS is on GPIO1, volume up; set it by hand) | no; the K4H818 is programmed over USB serial (DTR reset) |
| `k4h818-pihat` (PiHat (SHARI RevK PiHat), K4H818 Experimental, untested on hardware) | GPIO3, not inverted | GPIO2, not inverted | none (CSS on GPIO1) | no; the K4H818 is programmed over the Pi's serial port (GPIO 19 reset) |
| `sa818` (generic SA818 board) | GPIO3, not inverted | GPIO2, present when high by default; the picker offers `carrierfrom=usb` or `usbinvert` | none | programmed by the node; the serial port is a choice (automatic by default) |
| `uri` (generic CM108/CM119 board on an external radio, URI-style or RA-style) | GPIO3, not inverted | GPIO2 (volume down), present when low (`carrierfrom=usb`) | none | no: set frequency and tone on the radio |
| `none` | no PTT | none | none | no (radioless: the fake radio, no audio) |

The `mmdvm` preset is not a USB sound chip: it is an MMDVM hat on the Pi's UART, set in `station.radio.mmdvm` (`device`, default `/dev/serial0`; `baud`, default 115200; `duplex`, default on; `rxFreqHz`, `txFreqHz`, the receive offset of each hat mode (`dmrRxOffsetHz`, `ysfRxOffsetHz`, `nxdnRxOffsetHz`, `p25RxOffsetHz`, `dstarRxOffsetHz`; unset is 0), `rfPower`, `colorCode` (default 1), `txHold` (default off, set on restore: the hat listens only until the radio settings are saved), `txInvert`, `rxLevel`, `txLevel` and the optional `resetGpio`). The pin overrides do not apply to it. With a receive frequency set, the node sets the hat up in simplex (transmit power 0) and passes DMR calls heard from a handheld on slot 2 to the active BrandMeister, TGIF or DMR network, shown as "via RF" in Now calling and Last heard. It never transmits on RF until the callsign, DMR ID and frequencies are set, with RF power 0 (listen only) or after a restore (until the radio settings are saved). Once it can, calls from the network on slot 2 are sent over the hat (RF power defaults to 100, so set it low and test into a dummy load first), and a duplex hat is set up in duplex; a duplex hat hears nothing from a handheld until it transmits, so while it does not transmit it listens in simplex. Transmit is built but not yet tested on air. Without a receive frequency it only detects the hat and polls its status. See [MMDVM.md](MMDVM.md). To tune the receive offset against a handheld, run `sudo nodespot-node calibrate` (manual, or `-sweep`; it stops the node service while it runs and starts it again); on a Pi with no node installed, use the standalone form `sudo nodespot-node calibrate -rxfreq 433500000` (no config is read and nothing is saved; it prints the offset to enter in Settings > Radio > Channel); see "Calibrate" in MMDVM.md.

The pins are the chip's four GPIOs, which the HID input byte reports as volume up (GPIO1), volume down (GPIO2), mute playback (GPIO3) and mute record (GPIO4). COS can also be `none` (never a carrier) or `always` (squelch held open). When a CTCSS input is set, the carrier needs both COS and the tone input, as simpleusb does with `ctcssfrom`. The "active low" settings are simpleusb's `invertptt` and `carrierfrom=usb`. SA818 programming, the frequency, the tone and the squelch level apply only when the interface has an SA818; otherwise they are hidden because they are set on the external radio. A config with no preset is automatic: the board the node recognizes (see SA818 radio boards below), otherwise none. VOX squelch is not implemented.

**SA818 radio boards.** The picker groups the boards that pair a CM108-family sound chip with an SA818 module as "SA818 radio board". They share the sound chip wiring and differ in how the SA818 is programmed:

| Board | Preset | SA818 serial port | Detected as |
| --- | --- | --- | --- |
| SHARI USB (Pi3/Pi4) | `shari-usb` | `usb`: the CH340 USB serial bridge on the board | a CM108-family chip with a CH340 beside it, or a CM108B on its own (as before 1.0.6) |
| SHARI PiHat | `shari-pihat` | `uart`: the Pi's own serial port on the GPIO header (`/dev/serial0`, else `/dev/ttyAMA0`, else `/dev/ttyS0`; on a Raspberry Pi 5 `/dev/ttyAMA0` only, because `serial0` points to the debug port there), 9600 8N1 | a CM108-family chip, no CH340, and an SA818 answering on the Pi's serial port |
| Generic SA818 board (other makers) | `sa818` | `auto` (the USB bridge when one is plugged in, else the Pi's serial port), `usb`, `uart` or a `/dev` path | never guessed: pick it |

`station.radio.sa818Port` overrides the preset's port with `auto`, `usb`, `uart` or a device path such as `/dev/ttyUSB1`; empty (or `auto` on a preset with its own port) keeps the preset's. In the web page the port is set in Settings, Radio, Interface under "SA818 serial port" for every SA818 board; pick "Other device…" to type a path. Configs saved with `"preset": "shari"` and audio tunes remembered as `shari:<USB id>` keep working: the node reads them as `shari-usb` and does not rewrite the file, so an older **nodespot** can still read it. The node status and the radio info now report the preset as `shari-usb`.

**Setting up a SHARI PiHat.** On the PiHat the radio module is connected to the Pi's own serial port. The Pi uses that port for a text login screen by default, so **nodespot** needs to switch it over once. It takes one restart. In the web page (Settings, Radio, Interface, or the first-run setup) pick SHARI PiHat. A card titled "Set up your SHARI PiHat" then shows three steps, each marked done, current or to do:

1. **Turn on the Pi's serial port.** Press **Prepare serial port**.
2. **Restart the Pi.** Press **Restart** and confirm. It takes about a minute, and the page reconnects by itself.
3. **Program the radio.** Press **Program the radio** (in the first-run setup, **Finish setup** does it when it saves your channel).

When all three are done the card shrinks to "Your SHARI PiHat is set up". If a step fails, the card says what to do, for example to check that the PiHat is seated firmly on the Pi's pins and press **Check again**. A computer that is not a Raspberry Pi gets "The PiHat needs a Raspberry Pi. This computer is not one." The technical details follow.

The PiHat check at startup is careful with the serial port, because a Pi's serial port can be a login console or another device. The node sends one `AT+DMOCONNECT` with a 300 ms timeout, and nothing else, only when all of these hold: the preset is automatic, the board is a Raspberry Pi (from the device tree's model), a CM108-family chip was found, no CH340 is plugged in, the serial port device exists and the running kernel has no console on it. The radio info's `uart` reports what it saw (`device`, `target`, `exists`, `console`, `probed`, `answered`, `reason`). The node never programs the SA818 over a serial port with a console on it. A PiHat whose serial port is not prepared yet (console still on) is guessed as `shari-usb` when its chip is a CM108B, as before 1.0.6; pick SHARI PiHat and prepare the port. The PiHat presets are for the SHARI PiHat, the SHARI PiHat Neo and the Unistorm and 52Pi case versions. The SHARI PiXX boards (Pi3U, Pi3V, Pi4U and Pi4V) are USB boards: use SHARI USB for them.

**Carrier light (COS LED).** Both SHARI presets (`shari-usb` and `shari-pihat`) light the board's carrier LED, wired to the sound chip's GPIO4 (preset field `cosLed`, 0 means none), while the receiver has a carrier. The node writes only when the carrier changes, keeps the PTT bit (GPIO3) as it is, and turns the light off when the radio closes. The generic SA818 and URI presets have no LED.

**RX Boost.** The CM108 family's microphone boost (12 or 22 dB on a CM108B) shows in ALSA as the switch "Auto Gain Control"; it is a fixed gain, not an AGC, and AllStarLink's `rxboost` is the same switch. The chips seen so far start with it on. A station set up for the first time on an SA818 or K4H818 board saves `radio.rxBoost` as false, except on a CM119B, where it stays on as in AllStarLink. The versions before 1.7.28 and 1.8.6 did not know the switch and left it on, so a station without `rxBoost` keeps it as it is: its levels may be tuned with it on. A value set by the user, or by Auto-set (which switches it off when the lowest receive step is still too loud), is always kept.

**32-bit boards.** On a 32-bit board **nodespot** can program the SA818 but does not support radio audio. The radio card shows: "This Pi runs the 32-bit system. **nodespot** can program the radio but doesn't support radio audio on 32-bit boards. Use a Raspberry Pi Zero 2 W or newer with the 64-bit Raspberry Pi OS." Nothing is blocked.

**Preparing the Pi's serial port (PiHat).** Raspberry Pi OS ships the serial port off or with a login console on it. In the web UI, pick SHARI PiHat; the radio card then shows the port's state and a **Prepare serial port** button when it is not ready. The helper (`sa818-serial-prepare`) runs `raspi-config nonint do_serial_hw 0` and `raspi-config nonint do_serial_cons 1` when raspi-config is installed, and in any case makes sure `config.txt` has `enable_uart=1` (on a Raspberry Pi 5, `dtparam=uart0=on` instead) and `cmdline.txt` has no `console=serial0` (or `ttyAMA0`/`ttyAMA10`/`ttyS0`) argument, keeping the original next to each file it edits as `<file>.nodespot-orig` (`/boot/firmware`, else `/boot`). **A reboot is needed** afterward. By hand it is the same: `sudo raspi-config` → Interface Options → Serial Port → login shell *No*, hardware *Yes*, then reboot. On boards that put Bluetooth on the PL011, `serial0` is the mini UART (`ttyS0`); at the SA818's 9600 baud that is fine, so Bluetooth does not need to be turned off. **Raspberry Pi 5.** `serial0` points to the 3-pin debug UART (`ttyAMA10`), not to the header. The header pins 8 and 10 are UART0, `/dev/ttyAMA0`, which is off until `dtparam=uart0=on` is in `config.txt` (`enable_uart=1` does not turn it on). The node detects a Pi 5 from the device tree model, uses `ttyAMA0`, and treats a console on any `ttyAMA*` (including `ttyAMA10`) as a console on the port, so it never probes or programs a port with a console on it. This is from Raspberry Pi's UART documentation and raspi-config; whether a console on the debug port is stripped is the conservative choice, not something the sources require. The node service runs with the `dialout` group and its unit allows `/dev/ttyAMA*` (which covers `ttyAMA0` and `ttyAMA10`) and `/dev/ttyS0` (`DeviceAllow`); the package adds `nodespot-node` to `dialout`. `sa818-serial-check` (`GET /api/radio/sa818/serial`) reports the state: device and target, enabled, console configured and running, whether the node can open it, and with `?probe=1` whether the SA818 answers.

**Carrier polarity (`carrierfrom`).** chan\_simpleusb computes `keyed = !(hid_input & cos_bit)`: with `carrierfrom=usb` a carrier is present when the chip's input pin reads **low**, and with `carrierfrom=usbinvert` when it reads **high**. **nodespot** uses the same pin-level meaning: "Invert COS (low is carrier)" (`cosActiveLow`) is `carrierfrom=usb`. The SHARI boards (from Kits 4 Hams) use `usbinvert`: their pin reads high while a carrier is present. Some documents call `usb` "active high": that describes the radio's COS line before the interface's inverting input stage, not the pin the chip reads, so both statements agree. If a generic board reports a carrier only when the channel is quiet, switch the polarity.

## Lessons from QSO One

A node that registers only when it starts can be refused by other nodes for 5–15 minutes; a continuously registered ASL3 node connects at once. QSO One in Node Mode shows exactly this: some nodes refuse it for 5–10 minutes after login, while its Web Transceiver mode and a normal ASL3 node work right away. QSO One itself says a new registration can take up to 15 minutes to reach every node.

**How a node checks an incoming link (app\_rpt source).**

- `rpt_exec()` in `apps/app_rpt.c` calls `node_lookup()`, then checks the caller's IP against the registered IP for its node number.
- Lookup order: the local `[nodes]` stanza, then DNS (`_iax._udp.<node>.nodes.allstarlink.org` SRV, then the A record), then the downloaded `rpt_extnodes` file (`apps/app_rpt/rpt_config.c`).
- A refusal logs `Node N IP x does not match link IP y!!` or `Reported node N cannot be found!!`.
- Web Transceiver calls arrive in `[allstar-public]`, are checked by token against AllStarLink's API, then run `Rpt(N,X)`. The `X` option skips the IP check, so WT is never delayed.

**Timing.**

| Source of the delay | Duration |
| --- | --- |
| Positive DNS record cache (Route 53) | 60 s |
| Negative cache of "not found" (Route 53 SOA record TTL; zone minimum is 86400) | up to 900 s (15 min) |
| ASL3 node list file refresh | 3–5 min |
| ASL2 node list refresh | about 10 min |
| HamVOIP (its own DNS) | misses reportedly cached indefinitely |

**What we observed.** While QSO One was logged in, an `asl-node-lookup` of its node number on our SHARI node found no SRV, A or TXT record and no local entry; the link was refused. The `nodes.allstarlink.org` zone is served by Amazon Route 53. Not yet measured: how long after login the record appears on the authoritative server.

**Why ASL3 has no delay.** It registers over HTTPS every minute, around the clock, from the same IP, so its DNS record always exists and always matches. Starting ASL3 creates nothing new for other nodes to learn.

## Registration design for our native node

Our node registers the way ASL3 does, continuously (by default also while ASL is off; the `register_always` setting limits it to while ASL runs), so no other node ever caches it as unknown. HTTP registration is small (a few hundred lines of Go) and easy to test, because the DNS record either appears or it does not.

- **Registered whenever configured (default).** Register over HTTPS from startup, also while ASL is off, and refresh every 60 s (ASL3's default; its shipped config uses 180 s), even with no links up. With `register_always` off, register only while ASL runs, active or in the background (the 1.6.2 to 1.6.4 behaviour). AllStarLink sends incoming links to the machine that registered the node number last, so two machines or instances that register need a node number each. Switching to ASL may take a few seconds to register; a link waits for the registration, up to the link wait. Mirror `res/res_rpt_http_registrations.c` in ASL3; the wire format is in Registration spec below.
- **One IP for everything.** Registration and IAX2 run in one process and leave from the same public address. Re-register at once when the public IP changes.
- **No links before DNS.** At startup, query our own SRV record on the authoritative Route 53 server. Until it shows our current IP, the UI shows "registering…" and outgoing links wait, so no node caches "not found" for us.
- **Keep the existing node number.** Replacing ASL3 on the same node number and IP means the record already exists and matches, so cutover adds no delay.
- **Clean handover.** Asterisk and our node cannot both register and listen on the same node number and port. Cutover stops Asterisk's registration before ours starts; rollback does the reverse.
- **Plan for change.** ASL3 is moving toward key-based authentication, which would replace the IP check.

## Registration spec

ASL3 registers with one HTTPS POST per node to `https://register.allstarlink.org/`, repeated every 60 s by default (180 s in the shipped config); the server takes our IP from the connection. Taken from `res/res_rpt_http_registrations.c` at app\_rpt commit `d881a6b`; items marked unknown are server-side and cannot be read from the client.

**Config** (`/etc/asterisk/rpt_http_registrations.conf`)

| Setting | Section | Default | Notes |
| --- | --- | --- | --- |
| `register_interval` | `[general]` | 60 s | Shipped config sets 180. Invalid value keeps 60. |
| `register => node:password@host[:port]` | `[registrations]` | none | One line per node. The optional port is the registrar's HTTPS port, not the IAX port. A password with `:` or `@` cannot be written. |

**Request**

- `POST https://<host>/` (or `https://<host>:<port>/`); path always `/`, HTTPS only, redirects not followed.
- Headers: `Content-Type: application/json`; User-Agent is Asterisk's libcurl agent string (believed `asterisk-libcurl-agent/1.0`, not verified). No auth header.
- Body, one node per request:

```json
{"port":4569,"data":{"nodes":{"1999":{"node":"1999","passwd":"secret","remote":0}}}}
```

| Field | Type | Meaning |
| --- | --- | --- |
| `port` | int, optional | IAX `bindport` from iax.conf; omitted if unknown |
| `data.nodes.<n>.node` | string | Node number |
| `data.nodes.<n>.passwd` | string | Node password, plaintext inside TLS |
| `data.nodes.<n>.remote` | int | Always 0; meaning unknown |

**Response**

- JSON with `ipaddr` (the IP the server sees), `port`, `refresh` and `data`.
- Success = the re-serialized `data` contains the substring `successfully registered`. A 2xx reply without it sets "Not Registered".
- Non-2xx, transport errors and non-JSON bodies leave the state unchanged, so ASL3 can show "Registered" after failures. We should track the last success time ourselves.

**Timing**

- Registers at startup, then every interval + 1 s measured from the start of each cycle.
- 15 s connect and total timeouts; no retry, backoff or jitter; the server's `refresh` is ignored for scheduling.
- A reload re-registers at once. Shutdown sends no unregister; the registration lapses on the server.

**IP and DNS**

- The client never sends an IP; the server uses the HTTPS source address (docs: hotspot proxies register the proxy's IP). The module does not force IPv4. Our Go client should dial `tcp4` until IPv6 is confirmed, since DNS publishes only A records.
- Docs: registrations reach `nodes.allstarlink.org` DNS "within 60 seconds"; SRV TTL 30 s, A TTL 60 s. The legacy node list is CDN cached for 300 s.
- Records stay for an unknown time after a node stops registering. ASL3's health check flags "not registered in last 10 minutes".
- Register by one method only, HTTP or IAX, never both.

**Status to mirror in our UI.** `rpt show registrations` prints Host, Username, Perceived (ip:port or `<Unregistered>`), Refresh and State. We add last attempt, last success, last error and HTTP status.

**Security.** TLS verification on, system CA store. The password sits in plaintext in the conf file and ASL3 logs it at debug level 2; we never log the body.

**Unknown (server side)**

- [ ] Exact success and failure `data` strings, and error codes for a bad password or unknown node
- [ ] Source IP only, or `X-Forwarded-For` too; IPv6 policy
- [ ] Meaning of `remote`
- [ ] Whether one request may carry several nodes
- [ ] Rate limits for intervals under 60 s or repeated bad passwords
- [ ] Registration expiry and how long DNS records persist
- [ ] Whether the server probes the IAX port

**Go sketch** (wire format only, not production code)

```go
type nodeEntry struct {
	Node   string `json:"node"`
	Passwd string `json:"passwd"`
	Remote int    `json:"remote"` // always 0
}
type regBody struct {
	Port int `json:"port,omitempty"` // IAX bindport
	Data struct {
		Nodes map[string]nodeEntry `json:"nodes"`
	} `json:"data"`
}
type regReply struct {
	IPAddr  string          `json:"ipaddr"`
	Port    int             `json:"port"`
	Refresh int             `json:"refresh"`
	Data    json.RawMessage `json:"data"`
}

// ok = bytes.Contains(reply.Data, []byte("successfully registered"))
// POST with a 15 s timeout, no redirects, tcp4 dialer; loop every interval+1 s.
```

Source: [res\_rpt\_http\_registrations.c](https://github.com/AllStarLink/app_rpt/blob/d881a6bf2e825efbb0d122985d1606892eb7fb55/res/res_rpt_http_registrations.c), [rpt\_http\_registrations.conf](https://github.com/AllStarLink/app_rpt/blob/d881a6bf2e825efbb0d122985d1606892eb7fb55/configs/rpt/rpt_http_registrations.conf), and the ASL3 manual pages on HTTP registration, IAX registration, DNS servers and the API.

## Order of work and open questions

Start with feasibility and the radio side; the native IAX2 node runs on a test node number until it has soaked for weeks.

1. **Feasibility (1–2 weeks, no node code).** Ask AllStarLink about non-app\_rpt registration and stats posting. Capture IAX2 between two ASL3 test nodes and an EchoLink session as test vectors. ~~Write the registration spec from the ASL3 source.~~ Done, see Registration spec.
2. **Path A: radio side in Go.** The SHARI radio interface and EchoLink as Go components talking USRP to Asterisk, with the DV module's AGC on every leg. Port the tune page to the native device and add SA818 programming.
3. **Native registration.** The continuous HTTPS registration and DNS check from the section above, on a test node number.
4. **IAX2 link, radioless node.** Framing, call token, MD5, ulaw, jitter buffer, keyup, link lists; the DV bridge attached through the existing USRP interface. Run beside Asterisk.
5. **Simplex node logic.** COS/PTT, timeout, hang, ID and announcements. DTMF control later, if ever needed.
6. **Parity and cutover.** Opt-in stats posting, config migration, backup and restore, rollback to Asterisk, a security review (no inbound ports unless incoming ASL connections are turned on; that listener's review is in Incoming ASL connections), a soak of several weeks.

Keep the API and UI behind a `Node` interface backed today by `internal/rpt`, so each step ships without a UI rewrite.

**Status (branch try/native-node).** Built: the `nodespot-node` daemon (`internal/native/...`) with the radio (CM108 HID PTT/COS, ALSA audio, SA818 programming, a fake radio), the node engine (one active mode, simplex logic, hang, transmit timeouts, AGCs, ID on RF only after activity, playout prebuffer), the modes (AllStar over native IAX2 with background registration, EchoLink with GSM and the directory, and the DV networks on the existing protocol and vocoder code), the control socket, the web app and UI rebuilt around modes, the first-run setup, backups and packaging without ASL3. The echo test mode (`echotest`) with level reports and a live input meter on the Radio tune page is built. Unit tests use loopback fakes and fake clocks only.

**EchoLink receive and diagnostics.** A received talk spurt may restart its RTP sequence numbers at any value: the echo test plays a recording back with sequence numbers below those of its greeting, and other clients renumber per transmission. The connection starts sequence tracking afresh with each spurt (after the 400 ms talk hang) and when we start transmitting to the station (the playback after it is a new stream even if it comes within the talk hang), and, within a spurt, drops only a duplicate or a packet up to 15 behind the last one, as late. Before this, a duplicate or a packet up to 999 behind was dropped as bad for the whole connection, so the echo test's playback never reached the radio and nothing was logged. The receive queues hold five seconds in the connection and thirty in the mode, so a station that sends faster than real time (a parrot playing back in bursts, or Wi-Fi bunching packets) is queued and played at the radio's pace. Before, the mode's queue held one second and silently dropped its oldest frames when full, so a fast playback came back with most of it missing and no counter showing it. Every place audio can be lost on the way to the radio is counted: the Modes card shows the link counters (`rx N pkts · tx N pkts`, plus late, dropped, bad, send errors and not played when non-zero; status `link` with `proto: "echolink"`). `dropped` counts frames lost because a receive queue was full, in the connection or the mode; `not played` (node status `radio.netDropped`, for every mode, restarting when the mode changes) counts network frames thrown away because a local station had the receiver or the transmit timeout had locked the network out. The log has `echolink: sending` and `echolink: sent N packets` for each local transmission, `echolink: received N packets (late L, dropped D)` at the end of each received one (D includes the mode queue's drops), and with `-debug` a summary line at the start and end of each spurt each way (addresses, sequence numbers, counts; never audio; a received spurt's start line has `since_call`, the time since we called the station). While the radio's carrier is passed to the active mode, the node status has `radio.rxActive` and the Dashboard tile shows your callsign (blue, with "Radio · sending to <mode>"), for every mode. The node publishes an `rx` event when it changes; before, the web server took `rxActive` only from full status reads, which a carrier change did not trigger, so "Local station" rarely appeared. `internal/native/node/echolink_e2e_test.go` runs the node with the fake radio against a fake directory and parrot over localhost UDP (skipped with `-short`): a ten-second transmission played back in real time and four times faster, a pause mid-playback, a transmission right after a greeting numbered above the playback, a short carrier drop and the default key-up delay; each checks that the parrot got all we sent, that all of its playback came out of the radio, the talker and the counters. `TestEchoLinkGreetingStart` has the parrot greet as soon as our connect packet arrives, answering at once or late, with and without a simulated router that drops audio until we have sent from our audio port, and checks that the greeting's louder first half second comes out of the radio whole.

**BrandMeister Parrot and diagnostics.** The BrandMeister mode (`internal/dv/network/bm`, Rewind as an Open DMR Terminal on port 54006) tunes a talkgroup with an empty CANCELLING and a SUBSCRIPTION `{7, TG}` (group voice). The Parrot (9990) and other private targets subscribe `{5, own DMR ID}` (private voice) instead: the Parrot's playback is a private call from 9990 to your DMR ID, and the master delivers a private call only to a terminal subscribed for its destination ID. Before 1.0.0 the Parrot was subscribed as `{7, 9990}` and never answered. A transmission is three voice headers (Full LC: FLCO 0x03 for a private call, 0x00 for a group, destination, source and the masked RS(12,9) parity), 27 byte audio packets of three AMBE+2 frames, and a terminator, all with the real-time flag 1; no super header is sent. With the node's `-debug` flag the log has `bm: logged in` (or `bm: login failed` with the reason), `bm: subscription sent` (session, type, number, target), `bm: tx start` and `bm: tx end` (session, dst, src, audio packets), `bm: rx start` and `bm: rx end` (session, src, dst, packets, frames, why it ended), `bm: master closed the session`, and `bm: unexpected packet from the master` (type, length, the text of a report or failure code; at most once a minute per type). For a Parrot test the lines should read `subscription sent session=private type=5 number=<your ID> target=9990`, `tx start session=private dst=9990`, `tx end ... packets=N` with N > 0, then a second or so later `rx start session=private src=9990 dst=<your ID>` and its `rx end`. No `rx start` after a `tx end` means the master sent nothing back; a failure code line says why when it sends one.

Untested on real hardware or networks: registration against AllStarLink and the DNS check; IAX2 calls to real app\_rpt nodes (call token, MD5, keying, link lists, disconnect and hangup handling); EchoLink directory login and QSOs behind a home router; each DV network's login and audio (and the software AMBE vocoder); the echo test on a real radio (levels and the warning thresholds); CM108 PTT/COS on a real SHARI, ALSA timing and levels, SA818 programming; the ID on air; the self-restart after a radio wiring change; the .deb install on a fresh OS.

**Morning test.**

1. Flash a fresh OS on the node.
2. Install the test .deb from the CI run page.
3. Open the app: the setup opens.
4. Fill in the station (callsign, frequency and CTCSS/DCS, ID) and one mode, then save.
5. Connect to a target in that mode and check you hear it on the radio.
6. Key the radio and check the far side hears you.
7. Watch the ID: it should go out on RF after the activity, not before.
8. Switch to another mode: the first one drops, the new one connects.
9. Echo test for levels: on Settings > Radio tune, press "Switch to echo test", key the radio and talk for a few seconds. About a second after you unkey the node plays the recording back. Check the live meter and the Echo test card: peaks should sit in the shaded band (-20 to -6 dBFS) with no warnings. "clipping" means a peak above -0.5 dBFS or any full-scale sample; "too quiet" means voiced RMS under -30 dBFS or no voiced audio (frames below -50 dBFS are ignored). Pick a Codec in the Echo test card in the Tune popup (next to Start echo test) to hear how a network codec sounds; it is saved at once and the next recording uses it.

**Open questions**

- [x] Answered: no DTMF functions or macros are used from RF. DTMF control can come later.
- [x] Answered: public maps and stats are optional, an opt-in setting (off by default).
- [x] Answered: either works. The protocol is the same; the callsign, with or without -L, is just a setting.
- [x] Answered: one. This is an end-user node, not a hub.
- [x] Answered: our SHARI's sound chip is a CM108B (USB ID 0d8c:0012, already on chan\_simpleusb's supported list). Pins are stock: COS from the chip's inverted input (carrierfrom = usbinvert), CTCSS input off, PTT not inverted.
- [x] Answered: no. **nodespot** does not use them at run time; it only switches Allmon3 off, can back up its config, and can import favorites from an AllScan or Supermon install.

## Incoming ASL connections

An opt-in setting lets other ASL nodes link to ours for an ad-hoc QSO, and a second one lets phone apps and the Web Transceiver connect too. It is off by default; with it off nothing listens and nothing below applies.

**Behavior.**

- **Settings (ASL mode).** "Accept incoming connections" (`inbound`, default off). "Who can connect" (`inbound_who`): "Anyone" (default), "Anyone except the block list" or "Only the allow list". "Allow list" and "Block list" (`inbound_allow`, `inbound_block`): node numbers (4 to 7 digits) or callsigns (3 to 12 letters, digits or slashes, at least one letter; saved in upper case) separated by commas or new lines, at most 1000. Node numbers are for node links, callsigns for app and Web Transceiver logins (the help text says so). "Only the allow list" with an empty allow list is refused when saving.
- **Apps (ASL mode).** "Allow phone apps and Web Transceiver" (`inbound_apps`, default off), shown only while "Accept incoming connections" is on. Each app connection is confirmed with AllStarLink's server (Call setup for apps, below), which also gives the caller's callsign. With it off, an app caller is refused with `phone apps are not allowed`.
- **When.** The node listens on UDP 4569 (or the "Local IAX2 port" when set) only while the setting is on and ASL is the active mode. It accepts a call only while ASL is idle: no link up and no outgoing link being set up or retried. Otherwise the caller gets REJECT with cause "Busy" (cause code 17). One link at a time, no hub mixing.
- **Test calls from the linked node.** One exception to busy: while a link we placed is up, a call from that same node is answered, also when "Only the allow list" does not name it. A parrot such as 55553 seems to call back to see whether the node can be reached, and says it cannot when it gets busy (**unverified**: its source was not read). The caller must still pass the IP check, and a node on the block list is still refused. The call never becomes the link: it carries no audio, does not show in the status, and ends when the caller hangs up, after 10 s or with the link. It is logged as `allstar: test call from the linked node`. A call that arrives while ours is still being set up gets busy, so two nodes that dial each other at once do not both take the other's call for a test.
- **The link.** An incoming link is a normal link: audio, keying (!NEWKEY1!), the link list, the talker, the counters and the status. The ASL card shows "Incoming from node 1999 (N0CALL)" (the calling name, when the caller sent one) with the usual Disconnect; an app shows "Incoming from app: N0CALL" (the callsign AllStarLink confirmed). A connect from the UI replaces it, as it replaces any link. When the caller hangs up the mode is ready again; an incoming link is never redialed or remembered as the last target.
- **Status.** The card shows "Accepting incoming connections on UDP 4569" or "Not accepting: <reason>" (ASL is not the active mode; the port is in use by another program), and the last refused or busy attempt (node, or "app" and its callsign once known; time; rule).
- **Outgoing links with the setting on** leave from a free port, because the listener holds the local port. app\_rpt compares only the caller's IP, so this changes nothing for the far node.
- **Registration.** With the setting on, the registration body names the listening port (4569 or the local IAX2 port), so other nodes' DNS records send calls there.
- **Router and firewall.** Behind a home router, UDP 4569 must be forwarded to the device (README). Behind CGNAT incoming links cannot work. With firewalld, **nodespot** enables the packaged `nodespot-iax` service (UDP 4569) while the node listens on 4569 and disables it otherwise: the web process watches the node status and calls the helper's fixed `iax-firewall-open` and `iax-firewall-close` operations (no arguments). A different local IAX2 port is the user's to open. Without firewalld nothing is changed. Removing the package removes the rule.

**Call setup (the answering side of app\_rpt).** A stock ASL3 node dials `radio@<our ip>:<port>/<our node>`:

1. NEW (with an empty CALLTOKEN element) → we answer CALLTOKEN with a token, from source call 1, as Asterisk's apathetic replies do.
2. NEW with the token → we check it, then the call's elements, the list, and the caller's IP (below).
3. No AUTHREQ: the stock `[radio]` user sends calls to `radio-secure` without a secret, and Rpt() relies on the IP check. We do the same.
4. ACCEPT (ulaw) → ANSWER → both sides send `!NEWKEY1!`; then voice, RADIO\_UNKEY, `L` link lists, `!!DISCONNECT!!` or HANGUP, exactly as on an outgoing link (the same session code, `internal/native/iax2/session.go`).

**Call setup for apps.** Phone apps and the Web Transceiver dial a stock ASL3 node as `allstar-public@<ip>:<port>`. The stock `[allstar-public]` user has the public MD5 secret `allstar`, and the dialplan asks AllStarLink's App Authentication service whether the caller is a logged-in user before it connects the call to the node (the older `authwebphone.pl` check is being retired by AllStarLink: legacy tokens stop on 2027-06-03, and nodes that do not use the new service stop accepting apps on 2027-12-06). Apps must be kept up to date. We answer as the standard node dialplan does:

1. NEW with an empty CALLTOKEN, then NEW with the token, as for a node.
2. USERNAME `allstar-public`: if "Allow phone apps and Web Transceiver" is off, REJECT (`phone apps are not allowed`). CALLING NUMBER must be our node (`app call for node X, not this node`), the caller must offer ulaw, and the CALLING NAME is the app's session token, `TOKEN/CALLSIGN` from an updated app (a 64-character SHA-256 digest, used once) or a legacy token alone: it must be present, at most 128 bytes, printable ASCII without spaces. The token is never logged or shown. Then the global busy check.
3. AUTHREQ (AUTHMETHODS = MD5, a CHALLENGE of 9 or 10 random digits, USERNAME echoed) from a new call number. The caller answers with AUTHREP (MD5\_RESULT = MD5 of the challenge and `allstar`), compared in constant time; a wrong or missing answer, or no answer within 10 s, is refused (`bad app password`, `no answer to the app password challenge`).
4. HTTPS GET of `https://api.allstarlink.org/v1/appauth/validate?t=<token>&u=<CALLSIGN>` (5 s timeout, at most 1 KiB of answer read). The name is split at slashes as the dialplan's `CUT` does: the token is the text before the first slash, the callsign (upper case) the text up to the next one, empty for a legacy token (`u=`). Only `OHYES` followed by a callsign (3 to 12 letters, digits or slashes) confirms the caller, and it must equal the callsign the app gave (an app that gave none takes the confirmed one); anything else is refused (`AllStarLink did not confirm the app caller`), and a network error or non-200 status is refused with `app check failed: ...` (the URL, which holds the token, is never part of the message).
5. The callsign is checked against the lists (case-insensitive), the busy check runs again, then ACCEPT (ulaw) → ANSWER and the same link session as a node link.

How phone apps such as DVSwitch Mobile use a stock ASL3 node (IAXRpt logins, `rpt()` modes, DTMF commands), and which of that our node supports: [IAX2.md](IAX2.md).

The password is the public default, so it proves nothing on its own; the real check is AllStarLink's confirmation. **Privacy:** each app connection sends the app's token and callsign to AllStarLink's server, exactly as a stock ASL3 node does; nothing else about our node goes with it.

**Security review.** The listener is a public UDP port, so it is built to cost little and say nothing to anyone who has not proven its address:

- **Call token first.** A NEW without a valid token gets no state at all. The token is `<unix seconds>?<HMAC-SHA256 (80 bits), hex>` over the caller's IP and port and the time, with a random key made at start: stateless, valid 10 s (Asterisk's limit), bound to the source address and port. A NEW without the CALLTOKEN element, or with a forged or foreign token, gets no answer. An expired but authentic token gets a fresh challenge. The challenge is never larger than the NEW it answers (a NEW too small for that is dropped), so the port cannot amplify a spoofed request.
- **Caller check, as app\_rpt.** After the token: USERNAME must be `radio`, CALLED NUMBER our node, CALLING NUMBER a node number, and the caller must offer ulaw. Then the list. Then the calling node is looked up with the same resolver the outgoing links use (SRV `_iax._udp.<node>.nodes.allstarlink.org`, then the A record) and the call's source IP must equal the registered IP (the port is not compared, as in app\_rpt). **Same-network exception:** a node on our own LAN that dials our public IP reaches us through the router's NAT loopback, which rewrites the source to the router's LAN address. So when the source is private (RFC 1918, IPv6 ULA), loopback or link-local and does not equal the registered IP, we also look up our own node and accept when both are registered at the same address (the same public IP, so the same router). This is safe because a private source cannot arrive directly from the internet, and the caller must still be registered at our own public IP, which a stranger cannot arrange; a different or missing registration for either node is refused (`caller check: call from private address B, but node X is registered at A and this node at C`). The extra lookup runs only for private sources, within the same 5 s bound, and the log says `accepted incoming link from the same network`. A failed check is a plain REJECT with no reason; the log and the card name the rule (`node 2001 is on the block list`, `callsign N0CALL is not on the allow list`, `caller check: node N is registered at A, not B`, `node not found in DNS`).
- **Rate limits.** NEW frames are limited per source IP (6, then 1 per second) and globally (40, then 10 per second) before anything else; over the limit they are dropped unanswered. The per-IP table holds at most 4096 entries and drops idle ones. At most 4 DNS lookups run at a time, each bounded to 5 s, and only one call can be set up or up at a time.
- **POKE.** A POKE ("are you there?") is answered with a PONG, as Asterisk does, so a far node's reachability test passes. It makes no call and keeps no state, the reply is 12 bytes and never larger than the POKE, and it counts against the rate limits above. It is the one answer an unproven address gets besides the call token challenge. An outgoing call's own port answers a POKE only from the far node's address.
- **No answer to junk.** Datagrams over 1500 bytes, undecodable frames, NEW frames with malformed elements and frames for unknown calls are dropped without an answer; the log names what was ignored, each kind at most once every 5 s. Every length in the frame and element parser is bounded (`Decode`, `ParseIEs`), and the calling name kept for the UI is cut to 32 printable ASCII characters. `go test -fuzz` targets cover the parser (`FuzzDecode`) and the listener's datagram handling (`FuzzServerHandle`, which also checks that no datagram creates a call or is answered with more bytes than it carried).
- **Apps.** The app path costs no more than a node call: it starts only after a valid call token, the AUTHREQ is never larger than the NEW it answers, a retransmitted NEW or AUTHREP repeats the stored reply instead of creating a second call, a call waiting for its AUTHREP is dropped after 10 s, and only one call is set up at a time. The HTTPS check shares the limit of 4 caller checks at a time with the DNS lookups (over it: busy, `too many caller checks at once`).
- **Lists.** The allow list is the strongest setting: only those nodes (and the node we are linked to ourselves, for a test call without audio) get past the list, and each must still pass the IP check. The block list stops known nodes. Both are checked before the DNS lookup, so a refused node costs no lookup.
- **Process boundary.** The listener runs in `nodespot-node` (user `nodespot-node`, no helper access). Only the web process (user `nodespot`) may call the helper, and the two firewall operations take no arguments.
- **What remains.** A caller that controls the source IP a node is registered at (or spoofs it and sees our replies) can link in, as with app\_rpt. Turning the setting off closes the port.

## Status reports (statpost)

The ASL mode reports its status to AllStarLink the way stock app_rpt does (its `statpost_url` and `statpost_time`), so stats.allstarlink.org shows the node online instead of "Node is not reporting statistical data or is offline".

- **What.** An HTTP GET to the Status report URL (default `https://stats.allstarlink.org/uhandler`) with `node`, `time` (Unix seconds) and `seqno` (1, 2, 3, ... per process), plus pairs. The link post carries `nodes` (the adjacent link as `T<node>` when up or `C<node>` while dialing or retrying; empty when idle), `apprptvers` (**nodespot**'s own version), `apprptuptime`, `totalkerchunks`, `totalkeyups`, `totaltxtime`, `timeouts`, `totalexecdcommands`, `keyed` and `keytime`. The kerchunk, timeout and command counters are always 0. The node password is never sent.
- **When.** A link post right at start, about 200 ms after a link changes (as app_rpt does) and then every Status report interval (default 60 s, limited to 30 to 600 s). Every key-up and un-key of the local node (the radio or the Web Transceiver sending to the link) also sends a short post with `keyed` and `keytime` (0 at that moment). The reply body is ignored; a non-2xx answer or a transport error is a failure.
- **Behavior.** In the background, one request at a time (a tick that finds one still running is skipped), 10 s timeout, User-Agent `nodespot/<version> (+https://w1jar.github.io/nodespot)`, through the system proxy settings. The first failure of a streak is logged as a warning, and one info line when reports work again.
- **On by default.** Turn it off with "Report status to AllStarLink" in the ASL mode's Advanced settings (`statpost` false). It runs only while ASL runs (active or in the background) with an ASL node number set, also without a node password. With ASL configured but off nothing is sent, so the node does not overwrite the reports of another machine with the same node number.

## Scan links (removed)

The ASL scan links to favorites (1.6.2 to 1.6.5) were removed in 1.6.6: see [REMOVED-asl-scan.md](REMOVED-asl-scan.md). A saved `scan_skip` setting is ignored and dropped at the next save.

## Mode settings

Each mode's settings are in its settings popup on the Dashboard (the gear on the mode's tile or in the Modes popup). Passwords are write-only: `GET /api/modes` never returns them, only `secretsSet` (`{"password": true}`).

- **Ready.** A mode is ready when every Required field has a value of its own, a default or a station fallback. A stored password counts for a Required password field. BrandMeister and TGIF both require the hotspot password, so TGIF shows "Not set up" until one is saved.
- **Saving.** `PUT /api/modes/{mode}` replaces the mode's values; a password left empty or absent keeps the stored one, so other fields can be saved without retyping it.
- **Clear password.** A saved password has a small Clear button next to "Saved. Leave empty to keep it." After a confirm it sends `PUT /api/modes/{mode}` with `{"clear": ["password"]}`, which deletes only that stored secret. The other settings and anything typed but not yet saved stay. The mode then reports its missing password (TGIF becomes "Not set up"). An unknown key, a field that is not a password, or a key that is also given a new value is refused (`409 node_refused`) and nothing is saved.
- **Clear settings.** Always shown with the settings; disabled (with a tooltip) while nothing is saved for the mode or while a request runs. After a confirm it calls `DELETE /api/modes/{mode}`. If the mode is active the node drops it first (the radio goes idle), then removes the saved settings, passwords and the remembered target (`tune.json` entry) of that mode. The confirm text says so for an active mode.

- **Not set up.** A mode that is not configured shows a grey dot and a muted "Set up" in the mode row and its settings header. Yellow and red are kept for real problems (connecting, not registered, an error).
- **Added modes.** The Dashboard's mode row is a list of the modes you added (the app setting `addedModes`, `PUT /api/settings/added-modes`, docs/API.md): **Edit modes** opens a Modes popup to re-order, open a mode's settings, remove a mode (Remove keeps its settings; Remove and clear settings resets them) and Add mode. Modes that are not in the row are also left out of the favorite and schedule mode pickers. A running mode that is not in the row still shows; removing a running mode stops it, and a mode that runs in the background stops when it leaves the row (turning off the active mode makes the first background mode in the row active). Pinned favorites of modes that are not in the row are hidden, and return when the mode is added again. Taking a mode off the row never touches settings. A fresh install starts with an empty row; a node from before 1.5.0 shows every mode that was not hidden (the legacy `hiddenModes`, read only for that).
- **EchoLink target search.** The EchoLink connect box searches the EchoLink directory (`GET /api/echolink/search`), not the AllStar list: each result shows the callsign, the node number, Online or Busy and the location and kind (link, repeater, conference, user). A pick fills in the callsign, which the mode resolves through the directory. The directory exists only while EchoLink is the active mode and logged in; before that the box says "EchoLink directory not loaded: log in to EchoLink first (make it the active mode)." and a typed callsign or node number still connects.
- **Now calling.** While someone talks on the network the Now calling banner and the talker row of the Dashboard's mode card get a danger border, a light danger tint and a gently pulsing mic; while the local station sends, the same in the accent color. The pulse stops with `prefers-reduced-motion`. Idle looks as before. The talker's callsign, name and place are filled in by the server when the network sent only a DMR ID (docs/API.md "Talker and last-heard lookup"). On a hat or a sound-chip radio a network call shows while it is on the air (from the first burst on the air until the hat's buffer has drained, or while the transmitter is keyed), not while the network sends it, and a call waiting on a slot behind another shows once the first has finished. A call with no speech is listed in Last heard with a "no audio" badge. On a hat the end of a call comes from the hat's own report that the slot's buffer is empty, plus the radio delay (`radioDelayMs`, default 500 ms), with the node's estimate as a fallback, and a call waiting behind another goes on the air after a gap (`callGapMs`, default 300 ms); both are under Advanced timing on the hat settings (docs/MMDVM.md "Pacing and order"). Another test readout, on the Dashboard's station card, shows each slot's overall lag and its 10-minute peak ("TS1: audio 3.2 s behind network · peak 8.6 s (test)", `radio.airLag`).

## Host lists and master pickers

**nodespot** (the web app, not the node) downloads the host files once a day (about every 24 hours, plus or minus an hour, the first check 60 seconds after the start; a failed check, for example with no network or an unset clock at boot, is tried again after 10 minutes): `DMR_Hosts.txt`, `YSF_Hosts.txt`, `P25_Hosts.txt`, `NXDN_Hosts.txt` and `M17_Hosts.txt` from `https://www.pistar.uk/downloads/` (the setting `hostlists.base_url` overrides the base). They are kept in `<datadir>/hostlists` with conditional requests. The AllStar node list (`internal/nodelist`) is downloaded separately, from `[nodelist] url`.

- **Settings > Station > Host lists** shows one row per list (AllStar nodes, DMR, YSF, P25, NXDN, M17) with its entry count, the time it was last replaced and the last error. The Refresh button downloads all of them now, host lists first, then the node list. The host lists allow a manual refresh once every 10 minutes (one that downloaded nothing does not count); a refused refresh (too soon, or one already running) shows the server's message and fetches nothing. A list that fails to download keeps its last good copy and shows its error in the row. `GET /api/hostlists/status` (operator) and `POST /api/hostlists/refresh` (admin) are in docs/API.md.
- **BrandMeister master.** The setting is a type-to-search field over the BrandMeister masters in the DMR list (entries named `BM_<id>_<Country>`, shown as "3104 – United States", sorted by id; `GET /api/hostlists?mode=bm`). Typing filters the list by name, host or country (every word must match), arrow keys and Enter pick, Escape closes it, and any other text (`host` or `host:port`) is kept as typed. A line under the field says "From the list: <name>" when the value is a list entry and "Not in the list: used as typed." otherwise. A pick saves the bare host name, exactly as the former dropdown did. The list's port is the Homebrew port and is never used: the native BrandMeister client (`internal/dv/network/bm`) dials the address it is given and uses port 54006 when the address has none, so only a typed `host:port` changes the port. With no list downloaded the field is plain text with a note.
- **DMR (other master).** Same picker over `GET /api/hostlists?mode=dmr-other` (the DMR list without BrandMeister and TGIF entries and without the IPSC3 servers). An IPSC3 connection's picker is over `GET /api/hostlists?mode=ipsc3-masters` instead: the IPSC3 servers, built in, one per server at its default address; another address of the server (an IP, or the other port) is shown as that server. A pick saves `host:port` from the list and, when the password field is empty and none is saved, fills in the list's password (a shared public value such as `passw0rd`). Typed text that is not a list entry is kept as `host` or `host:port`; the Homebrew client uses port 62031 when there is none.
- **TGIF.** There is no picker. With no saved address the Homebrew client connects to `tgif.network` port 62031 (`ctl.TGIFAddress`, `ctl.TGIFPort`). Following the DMR list's first TGIF entry is not done: the node is a separate process under another user (`nodespot-node`) with no access to the web app's data directory, so it cannot read the list, and handing it the address would need a new control-socket call or a shared directory. `hostlists.TGIFFromFile` and `hostlists.TGIFMaster` are kept for that. The TGIF password is never taken from a list.
- **Generic fields.** A text field with `hostList: "bm"`, `"dmr-other"` or `"ipsc3-masters"` in `GET /api/modes` (`mode.Field.HostList`) is drawn as the searchable picker by the mode settings popup; the saved value stays plain text, so API clients that set the field directly are unaffected.
- **Talkgroup names (BrandMeister, TGIF).** Two more lists come with the host lists, from the networks' own public JSON APIs (no key): `https://api.brandmeister.network/v2/talkgroup` (an object `{"91":"World-wide",...}`) and `https://api.tgif.network/dmr/talkgroups/json` (an array of `{"id":"101","name":"Tac-101",...}`). They are kept as served in `<datadir>/hostlists` (`BM_Talkgroups.json`, `TGIF_Talkgroups.json`), downloaded with the other lists (once a day, 4 MiB cap, 30 s timeout, last good copy kept on any failure) and shown as two more rows in Settings > Station > Host lists. They are optional: a failure is shown in the row, never fails the refresh and never speeds up the retry. They are not downloaded when `hostlists.base_url` is overridden (a mirror or test server has no such files). The parser accepts both shapes (and an array or object wrapped under `talkgroups`, `data`, `items` or `result`; `id`/`Id`/`talkgroup` and `name`/`Name`). `hostlists.Manager.TGName(network, tg)` (the web app) and `hostlists.NewTGFiles(dir).Name(network, tg)` (the node, which reads the file and re-reads it when it changes, at most once a minute) name a talkgroup; `network` is `bm` or `tgif`. Where they show: the connect box of BrandMeister and TGIF suggests talkgroups as you type digits or words ("91 World-wide"; a bare number not in the list is still accepted), the mode's status line ("TG 91 World-wide", then " · TS1" with both slots, ), Now calling and Last heard (a favorite's label wins over the list), the BrandMeister card's static groups, and the default label of a new favorite.
- **Empty lists.** When a mode's reflector or talkgroup list is empty (not downloaded yet), the tuner says "The YSF reflector list hasn't downloaded yet. See Settings > Station > Host lists." under the search.

## AMBE vocoder

BrandMeister, TGIF, other DMR masters, YSF and NXDN carry AMBE voice, D-Star carries another AMBE rate, and the echo test uses AMBE when its codec is set to it (the other codecs need nothing extra; with the vocoder down the echo test still works and plays back as recorded, with an error shown). P25 and M17 are computed in Go and need nothing extra, and D-Star has its own software codec for when no AMBE-3000 chip does it.

- **AMBE server.** The node codes AMBE over UDP with an AMBE server, by default the one of its own machine: the service `nodespot-ambe` (`cmd/nodespot-ambe`), which offers software vocoders and USB sticks (a DVstick 33 has three channels), each encoder on its own UDP port from 2460, to any address with no login. Its settings are `/var/lib/nodespot-ambe/settings.json`; the node reads them to find its encoders. Settings > AMBE > Vocoders edits them and picks the node's encoders, or another machine's server (`station.advanced`, docs/API.md "AMBE vocoder").
- **Only an AMBE server.** A computer with `/etc/nodespot/ambe-only` runs no node: `nodespot-node.service` does not start. The web app, the installer (`NODESPOT_AMBE_ONLY`) or `sudo /usr/libexec/nodespot/nodespot-helper ambe-only on` sets it (`off` brings the node back).
- **Software vocoder.** `install.sh` does not install it by default; `NODESPOT_VOCODER=1` makes it do so at the end of the install, by running the same install synchronously (`nodespot-helper vocoder-install --wait`, which exits non-zero with a message on an unsupported platform or a failed job; the installer then only warns and still exits 0). An admin installs it from Settings > AMBE > Vocoders or from the settings popup of a mode that needs it ("Needs a vocoder", with an Install button). The helper then adds the package repository and its pinned signing key, installs the package (plus `qemu-user-static`; refused on 32-bit armhf boards), leaves the package's own service off and starts `nodespot-ambe`, which runs the emulator itself. It is safe to press again. The API is `GET /api/vocoder` and `POST /api/vocoder/install` (admin only).

The hat leveler (docs/MMDVM.md) needs the vocoder too: the node checks for it at startup, at every settings change and every minute while it is missing, and without it the leveler is off (`hat.vocoderMissing`), the switch on the Levels page is disabled with "Needs a vocoder.", and network calls reach the hat untouched.

### Lost packets

DMR (all networks), YSF and D-Star packets are numbered. The node's own decoder makes up sound for a missing one (`audio.Concealer`: the last pitch period goes on and fades over 60 ms), so the voice keeps its place. For D-Star the network client also puts a silent frame in the place of a lost one, for a D-Star radio (`VoiceFrame.Fill`); the decoder does not play it. A hat radio in its own mode gets the frames as they came.

At the end of each network call an analog node logs one line, `network call audio`: `frames` received and `played`; `late`, the 20 ms steps with nothing to play in the middle of the call; `underruns` of the sound chip; and for the numbered modes `lost_packets`, `filled` (frames made up), `out_of_order` (late or repeated packets), `voice_jumps` (voice lost before it reached the network that sent it to us) and `bit_errors`.

## Sources

Code references point into the **nodespot** repository; size estimates are rough and not measured from a prototype.

- [AllStarLink/app\_rpt](https://github.com/AllStarLink/app_rpt) — `apps/app_rpt.c`, `apps/app_rpt/rpt_config.c`, `res/res_rpt_http_registrations.c`, `configs/rpt/extensions.conf`
- [asl3-update-nodelist](https://github.com/AllStarLink/asl3-update-nodelist)
- [ASL docs: DNS servers](https://allstarlink.github.io/adv-topics/dns-servers)
- [ASL docs: node resolution](https://allstarlink.github.io/adv-topics/noderesolution)
- [QSO One is much more stable now](https://community.allstarlink.org/t/qso-one-is-much-more-stable-now-still-looking-for-more-beta-testers-to-get-all-the-edge-cases/24651)
- [QSO One: looking for beta testers](https://community.allstarlink.org/t/looking-for-beta-testers/24526)
- [Can't create server to get started as a new user](https://community.allstarlink.org/t/cant-create-server-to-get-started-as-a-new-user/24926)
- [IP address check and reject on attempt to connect](https://community.allstarlink.org/t/ip-address-check-and-reject-on-attempt-to-connect/16985)
- [IP address does not match, stale DNS entry](https://community.allstarlink.org/t/ip-address-does-not-match-stale-dns-entry/22231)
- [Unable to connect to certain nodes](https://community.allstarlink.org/t/unable-to-connect-to-certain-nodes/17662)
- [Registration issues](https://community.allstarlink.org/t/registration-issues/10648)
- [Can't connect to HamVOIP node](https://community.allstarlink.org/t/cant-connect-to-hamvoip-node/24494)
- [ASL3 software update 2025-11-14](https://community.allstarlink.org/t/allstarlink-v3-software-update-release-2025-11-14/23960)
- [nodes.allstarlink.org DNS service update](https://community.allstarlink.org/t/nodes-allstarlink-org-dns-service-update/21879)

### Push-to-talk from the browser (webtx)

The web app can transmit to the network of a tile's mode (docs/API.md "Push-to-talk from the browser"; the server's switch `ptt.web` is off by default). The web server relays the browser's messages to the node's audio socket (`audio.sock`), which now carries both ways: type `0x01` RX (node to server), `0x02` TX (20 ms of 8 kHz PCM), `0x03` KEY and `0x04` UNKEY (server to node, no payload) and `0x05` STATE (node to server, the JSON state), and for 48 kHz audio ([OPUS.md](OPUS.md)) `0x06` to `0x08`, each with a slot byte and a uint16 little-endian length. Each audio connection is one possible talker (`node.WebOwner`); the node's side is `internal/native/node/webtx.go`.

- **Network only.** The audio goes to the mode's `Send` (on a DMR network, `dv.Mode.SendSlot`, which uses the tile's slot talkgroup and never cuts into an RF call). It never reaches the radio's audio, PTT, Listen or the station ID timer. The talker is the station callsign with `Via: "web"`.
- **Leveling.** Each transmission has its own AGC (`audio.AGC`, fresh at the key). While the radio to network AGC is on (`advanced.radioAgc`), every audio frame goes through it before it reaches the mode, to the target of the mode's path and codec (`agcFor`), the same as the radio's audio before the network. With the AGC off the frames pass as they are (the browser's own mic gain and auto-gain still apply). Silence frames inserted while the queue refills are not leveled.
- **Target.** In Split, slot 1's tile goes to the mode on TS1 and every other tile to the active mode; a bridged mode on a DMR hat counts (its own `Send`).
- **Parrot.** The Parrot records the browser's transmission and plays it back after its delay, like a radio call: on an analog radio through the mode's own audio path (to the radio and Listen); on an MMDVM hat through `rf.Parrot` (`Parrot.SendAudio`/`EndAudio`: the audio is coded for the radio, with the AMBE vocoder or on P25 the built-in IMBE coder, and played back as a call of the hat's mode to the echo talkgroup on the tile's slot, from the station's own ID or callsign, which the RF endpoint gives the radio and Listen). The mode's own audio path is not used on a hat: nothing plays it there, so a playback in it would never finish and would keep the Parrot "talking". The key is refused only while the Parrot plays back (or records the radio). On a DMR, YSF or NXDN hat it needs the vocoder; on a P25 hat it does not; on a D-Star hat the browser cannot use it.
- **Refusals.** One browser at a time; busy while a network caller talks on that slot, the radio receives (carrier, or an RF call on the hat), or a test tone, guided test, auto-set or hat sample runs; denied without a linked mode, while a DV mode's network has not taken the target it shows (a tune under way, or one that failed and may have left the network on the old link: `dv.Mode.TuneReady`, `mode`), or with the AMBE vocoder missing on a DMR, YSF or NXDN mode.
- **Ends, always.** `Step` runs `stepWeb` every 20 ms: it ends the transmission on a mode change (`webEndForLocked` also runs at a select, a removed mode and `Close`), a retune or an unlink of the D-Star, NXDN or P25 link it keyed up on (the mode's `LinkSession`, taken at the key-up, before any frame, with the target it keyed up on: its buffered audio goes nowhere, and its frames go to the mode with `SendSlotInTo`, so the mode drops any that arrive after the link changed, or after the mode moved to another target, reflector address included, even if that retune failed and left the old link up), a destination change on a DMR, YSF or M17 mode (`webKeyLocked` keeps the talkgroup, slot and private flag it keyed up on in `webTx.dest`, and `webSend` hands each frame to `dv.Mode.SendSlotTo`, which refuses it once that slot's target (or call hang) is something else, so the queued frames are dropped with `ended`/`mode` instead of reaching the new talkgroup), a mode whose AMBE vocoder stopped answering (`VocoderDown`, never D-Star; `ended`/`vocoder`), a local station on the radio (it pre-empts), the transmit timeout (`advanced.txTimeoutS`; locked until an UNKEY) and 1 s without a frame (dead-man). The audio connection closing releases it (`WebRelease`), and `Run` returning ends it. A 3-frame prebuffer rides out the browser's jitter; a gap shorter than the dead-man is sent as silence. The mode hears `EndTx` (or `EndSlotTx`) at the end if it got audio.
- **Demo.** The demo node has no step loop; `nodetest.Options.StepWeb` steps the browser transmission alone (`Engine.StepWeb`).

### Radio and sound settings (Settings > Radio and Settings > Sound)

The RF side is in **Settings > Radio**: `#/settings/radio/interface` (the board, the SA818 serial port, pins and polarity), `#/settings/radio/channel` (the SA818 module: channel, volume, tail tone, filters and Program), `#/settings/radio/timing` (the timers and delays, the station ID) and `#/settings/radio/dial-plan`. **Settings > Sound > Levels** (`#/settings/sound/levels`; the old `#/tune`, `#/settings/audio-levels` and `#/settings/station/audio` links redirect here) holds the levels: a two-step tuning wizard, the AGC each way, a Filters card with "Software pre- and de-emphasis" and the PL filter, and a collapsed Advanced section with the static gain, the AGC's maximum gain and the sound chip's counters. Each page saves only its own `advanced` keys over the station as saved now, so a change on one page never undoes another.

Tuning, step 1 (receive): "Key up a handheld and talk." A live bar of `GET /api/radio/input` shows that sound is arriving (the old live numbers are gone). After each transmission of at least 0.5 s of speech a "Last transmission" card gives one plain sentence and one action: "Sounds good. Nothing to change.", "Too quiet: move the slider right a little, then talk again." or "Distorting: move the slider left a little, then talk again." (With the slider at the bottom it says to turn the mic boost off, or, with that off, to lower the radio's own volume.) The numbers (speech and peak level, AGC gain, level out, clipped samples) sit in a collapsed "Details". The card comes from `radio.lastRx`: the speech level is the RMS of the gated speech frames, measured after the static receive gain and before the AGC, so the AGC cannot hide a quiet input; "too quiet" means the AGC was at its maximum gain for most of the speech, "distorting" means clipped samples or a peak at or above -1 dBFS. Kerchunks under 0.5 s do not replace the previous result. The slider is the sound chip's capture level in its own steps, labeled in dB when the chip reports a dB table (TLV, read with `SNDRV_CTL_IOCTL_TLV_READ`), else "step N of M"; chips without steps get a percent slider. Else the slider is Receive gain (`advanced.rxGainDb`, saved when released). **Auto-set** (admin, chips with receive steps) measures raw capture before any gain while you talk for a few seconds, then sets the lowest step whose speech level reaches the AGC target minus its maximum gain plus 6 dB, with the peak at or below -3 dBFS (no clipping wins if both cannot hold). Without a dB table it assumes 1 dB per step and the result is marked estimated. It fails with a plain message when there is no carrier within 15 s, too little speech, or the signal is too quiet even at the highest step ("check the radio's volume"). There is no Auto-set for transmit because the node cannot hear what it sends. Step 2 (transmit): "Send test tone" keys the transmitter with a 1 kHz tone for 5 seconds (`POST /api/radio/tone`), with Stop (`DELETE /api/radio/tone`), and a shortcut to the echo test. The slider is the playback mixer level in steps (dB when known), else Transmit gain (`advanced.txGainDb`). The Station group is admin only; the controls are read-only for anyone else.

"Tune your audio" reminder: the node remembers whether the receive audio was tuned in `station.audioTuned` = `{at, interface, dismissed?}` (`at` RFC 3339; `interface` is `<preset>:<USB id>` of the radio in use, from `HardwareID`). `Engine.Tune` with a receive level sets it, so Auto-set (which applies its step through `Tune`) and the slider (`PUT /api/radio`) both do; so does a changed `radio.rxVolume` in `SaveStation`. `Engine.DismissTuning` (control op `radio_tuning_dismiss`, client `RadioTuningDismiss`, `POST /api/radio/tuning/dismiss`) sets it with `dismissed: true` and no level. `SaveStation` always keeps the stored record. `migrate` (run at Start) records a legacy config that has no record but a stored audio level (`rxVolume`, `txVolume`, `rxBoost`, `advanced.rxGainDb`/`txGainDb`, `rxAgcTargetDb`/`txAgcTargetDb`, `agcMaxDb`) as tuned for the hardware in use, so it never reminds an existing station; a fresh config has no record. `Status.Radio.NeedsTuning` (`radio.needsTuning`) is true when a radio is present, the chip has capture steps and `Station.Tuned(HardwareID)` is false; a different recorded interface or chip counts as untuned, a dismissal included. The dashboard shows the banner to admins only, with "Tune now" (`#/settings/sound/levels?tune=1`: step 1 opens and Auto-set is scrolled to and highlighted for a few seconds) and "Dismiss"; Auto-set and the slider refresh the node status, so the banner goes at once.

Spoken mode name: with "Announce mode changes" on (the default; the same setting as the DMR dial plan card, shown in Settings > Radio > Dial plan), a sound-chip radio plays a short clip naming the new mode after a switch from the radio by DTMF (see below) or by a schedule, not after a tap on the mode in the row in the web app. The node waits for a quiet channel (up to 5 seconds, then skips it with a log line), keys PTT, waits for the key-up delay and plays the clip as loud and as bright as a call from the network (see "Audio processing order"). It never cuts into a call, stops if a local station or the network starts talking, and counts as a transmission for the station ID. After a link or unlink from the radio (a DTMF dial or unlink) or by a schedule, it also plays where it linked ("linked to node 1 9 9 7", "linked to talkgroup 9 1", "linked to reflector 1 2 3 4 5", "linked to reflector M17 X X X module B", "unlinked"), built from word clips (`internal/native/prompts/words/`, `prompts.Compose`; the sentences are `LinkWords` in `internal/native/node/announce_link.go`), once the link is up (waiting up to 10 seconds). After a mode switch the mode name and the link are one clip. Nothing is played at startup, after Connect in the web app, or when the mode did not change. Under the same setting it says "Not linked, transmission was not sent" after a local transmission of a second or more that went nowhere because nothing is linked, at most three times in a row (`internal/native/node/notlinked.go`); the Dashboard's tile flashes meanwhile (`radio.rxNotLinked` in the node status). To use your own clips, put raw s16le, 8000 Hz, mono files in `/etc/nodespot/prompts/` named like the built-in ones (`internal/native/prompts/README.md`); the words are replaced in `/etc/nodespot/prompts/words/`.

### Switching modes and dialing by DTMF

A sound-chip (analog) radio can switch modes and tune targets from its keypad, with no setup beyond the dial plan. Key up and press `*`, then the digits, then `#` or let go of the key. The digits are matched in this order (`dtmfParse` in `internal/native/node/dtmfcmd.go`): a mode's code from the dial plan (ASL is `*9008#`, YSF `*9004#`; the codes are in Settings > Radio > Dial plan) switches to that mode, which connects to the target it remembers as a tap on the mode in the row does, and says its name on the air; the unlink code (4000) unlinks the active mode; a number tunes the active mode with the DMR hat's numbers, with no prefix (`mode.DialTarget`, `DialM17`, and the reflector lists: ASL and EchoLink up to 6 digits, YSF, NXDN and P25 up to 5, M17 3 and a 2-digit module), and on BrandMeister, TGIF and DMR+ a talkgroup (`*91#` is TG 91). The unlink code is checked before a number, so `*4000#` always unlinks. A dial is confirmed by "linked to ..." and an unlink by "unlinked" when "Announce mode changes" is on. A wrong code, a number the mode does not dial, a letter key or a command that was never finished does nothing; it is logged. A new `*` starts over, and the digits are cleared when the radio unkeys. A mode that is already active is left as it is.

- **Setting.** It is the dial plan's: "Switch modes from the radio" (`dialPlan.modeSwitch`, on by default) turns it on and off, and the codes are the dial plan's `codes`. A sound-chip node shows only the switch, the code table and "Announce mode changes" in that card; the DMR-only fields stay hidden. To turn it off, clear the toggle and Save.
- **No ID.** Analog radio carries no caller ID, so anyone who can key the receiver can switch modes. There is no PIN. Turn the setting off on a node whose frequency is not private.
- **Muting.** Once the `*` is detected, the radio's audio is not sent to the active mode (so not to the network or the linked node) until `#` or the unkey. The first 20 to 40 ms of the `*` tone are already on their way and may be heard at the far end. A `*` pressed without a code mutes the rest of that transmission.
- **Detector.** `internal/native/dtmf`, a Goertzel filter on the eight keypad tones, run on each 20 ms frame as it comes from the sound chip, before the filters. A digit needs both tones at about -47 dBFS or more, each at least 6 dB above the others of its group, within 8 dB of twist either way, at least 60% of the frame's energy (so voice and noise fail), and a second harmonic below -10 dB. It is reported once the tones have lasted 40 ms, and not again until they have been gone for 40 ms. A key pressed for less than about 60 ms may be missed.

Test tone: the node keys PTT, waits for the key-up delay, then plays a 1 kHz sine for the asked time (1 to 10 s, default 5) at the level network speech reaches the radio: the network to radio AGC target when that AGC is on, else -22 dBFS plus the transmit gain (RMS; the peak is 3 dB higher, at most -1 dBFS). It is refused (`409 node_refused` with the reason) when there is no radio, the node is already transmitting, the receiver has a carrier, or the active mode is talking or has audio queued. It stops early when a local station or the network starts talking, and counts as a transmission for the station ID. The node status has `radio.testTone: true` while it plays; the node publishes a `tone` event when it starts and ends.

The tabs edit `station.advanced`, `station.id` and the `station.radio` module values (`sa818Filter`, `sa818Volume`, `sa818Tail`). A save is validated by `Config.Validate`, written, and applied to the running engine at once (`paramsFor` is rebuilt on every commit); no restart is needed. Only radio wiring changes restart the node. Empty or 0 means the default; the form shows it as a placeholder and does not accept 0. The key-up delay is the exception: empty is its default and 0 turns it off.

| Setting | Key | Range | Default |
|---|---|---|---|
| Receive gain, radio to network | `advanced.rxGainDb` | -20 to 20 dB | 0 |
| Transmit gain, network to radio | `advanced.txGainDb` | -20 to 20 dB | 0 |
| Software pre-emphasis (transmit) and de-emphasis (receive) | `advanced.flatAudio` | on/off; unset is automatic | on for an SA818 whose own emphasis is off, otherwise off. With a K4H818 the setting is not used: on only while the module's own emphasis is off |
| Brighter Listen audio on an MMDVM hat or with no radio (pre-emphasis of the browser audio only) | `advanced.listenEmphasis` | on/off | on (ignored on an analog radio) |
| PL filter (receive) | `advanced.plFilter` | on/off; unset is automatic | on, off for an SA818. With a K4H818 the setting is not used: always on |
| No radio behind this USB sound device (`uri` preset without an SA818): 48 kHz audio, PTT line never keyed, the two filters off ([OPUS.md](OPUS.md)) | `advanced.wideAudio` | on/off | off |
| SA818 filters | `radio.sa818Filter.{emphasis,highPass,lowPass}` | on/off each | emphasis off, high-pass and low-pass on |
| SA818 volume | `radio.sa818Volume` | 1 to 8 | 8 |
| SA818 tail tone | `radio.sa818Tail` | open, closed or leave as is | leave as is (nothing sent) |
| Receive boost | `radio.rxBoost` | on/off, only if the chip has the control | chip default |
| Receive-on delay | `advanced.rxOnDelayMs` | 0 to 1000 ms | 0 |
| Key-up delay | `advanced.txOnDelayMs` | 0 to 1000 ms; 0 is off | 500 |
| Transmit-off delay | `advanced.txOffDelayMs` | 0 to 2000 ms | 0 |
| AGC, network to radio | `advanced.modeAgc` | on/off | on |
| AGC, radio to network | `advanced.radioAgc` | on/off | on |
| AGC target, radio to network | `advanced.rxAgcTargetDb` | -40 to -6 dBFS | -22 |
| AGC target, network to radio | `advanced.txAgcTargetDb` | -40 to -6 dBFS | -22 |
| AGC maximum gain (both directions) | `advanced.agcMaxDb` | 1 to 30 dB (0 = default) | 18 |
| Hang time | `advanced.hangMs` | 1 to 10000 ms | 500 |
| Transmit timeout, both ways | `advanced.txTimeoutS` | 1 to 1800 s | 180 |
| Station ID | `id.enabled` | on/off | on |
| ID interval | `id.intervalS` | 1 to 600 s | 600 |
| Tail window | `id.tailWindowS` | 1 to 600 s | 60 |
| Final ID after quiet | `id.endQuietS` | 1 to 600 s | 60 |
| CW speed | `id.wpm` | 5 to 60 | 25 |
| CW pitch | `id.pitchHz` | 200 to 2000 Hz | 800 |
| CW level | `id.levelDb` | -60 to -1 dBFS | -24 |
| Voice file | `id.voiceFile` | absolute path of an 8 kHz mono WAV, else CW | CW |

Retired keys are migrated when the config is read: `agcTargetDb` becomes both `rxAgcTargetDb` and `txAgcTargetDb` (unless they are set), and `preEmphasis` or `deEmphasis` set to true becomes `flatAudio: true` (both false becomes `flatAudio: false`; neither applies when `flatAudio` is set); the old keys are dropped on the next save.

Where the sliders are. **Settings > Sound > Levels** has all of them. **Radio levels**, in the Dashboard's status line, has the most used ones for the mode that is on, by direction: the level offset (`advanced.rxLevelDb`, `advanced.txLevelDb`) and the AGC switch, and on an MMDVM hat the Radio volume, the leveler with its target loudness and the outgoing level. With the AGC of a direction off there is no target to move, so both pages show the static gain (`rxGainDb`, `txGainDb`) in the offset's place. The sheet writes the same settings as the Levels page. The live RX and TX levels of an analog radio (`GET /api/radio`) are in it too.

When the AGC is used. AGC works on audio. It is used for every call through an analog radio (SHARI or a USB interface), in any mode, including DMR, YSF and the other digital modes decoded by the software AMBE vocoder. Radio to network evens out your transmissions; network to radio evens out the stations you hear. On an MMDVM hat in DMR mode it is used for the calls the hat bridges through the software AMBE vocoder (ASL, EchoLink, P25 and M17; `rf.Bridge`): the network to radio AGC and static transmit gain level the mode's audio before it is encoded for the radio, and the radio to network AGC and static receive gain level the radio's decoded audio before it goes to the mode (the static gain first, then the AGC, as on the analog path), live. It is not used for DMR network calls, which pass as digital frames: use the DMR receive level for those (Settings > Sound > Levels). On a node with the MMDVM hat the Levels page shows the DMR receive level instead of the tuning wizard, and in DMR hat mode the AGC card and the static gains as well.

Listen on an MMDVM hat or a node with no radio: the Listen audio (decoded network and RF calls, bridged modes, tones and the ID) is flat, so with `advanced.listenEmphasis` on (the default) the same pre-emphasis curve is applied to a copy of it just before it is handed to the browser (`ListenHub.Publish`, one filter per Listen tag, cleared when a call ends). What goes on the air, to the network and to the meters is not touched. Audio that already went through the transmit pre-emphasis (Step's network audio when `flatAudio` is on) is published as is, so no frame is emphasised twice. An analog radio (SA818, sound chip) never gets it: its Listen audio carries the software pre-emphasis already when `flatAudio` is on.

Audio processing order. Receive (radio to network): PL filter, software de-emphasis (when on), receive gain, AGC. Transmit (network to radio): transmit gain, software pre-emphasis (when on), AGC. Recorded speech the node sends itself on an analog radio (the spoken mode name and link, "Not linked", a voice file as the station ID) gets the same pre-emphasis, but one fixed gain for the whole clip instead of the AGC, which would still be rising when a short clip ends: the clip is measured (ITU-T P.56, its first 5 seconds) and set to the level a call comes out at with the network to radio AGC target in use, within the AGC's maximum gain (`internal/native/node/clipsource.go`). So a clip or voice file recorded too quiet or too loud is corrected. The Morse ID and the test tone are not changed. The core runs at 8 kHz in 20 ms frames; the filters are designed for that rate (`internal/native/audio/dsp.go`). The static gain is exact (a power of ten of the dB value) and soft-limited. The emphasis filters are the two-way radio curve, as in AllStarLink's simpleusb: de-emphasis is a first-order low-pass with a 300 Hz corner (time constant about 530 microseconds), so the audio falls 6 dB per octave across the voice band, and pre-emphasis is its exact inverse, a high-pass rising 6 dB per octave. Both are normalized to 0 dB at 1 kHz and follow the analog curve within 0.3 dB from 300 Hz to 3 kHz at 8 kHz (pre-emphasis is -7.8 dB at 300 Hz and +9.2 dB at 3 kHz). Pre-emphasis output is soft-clipped and saturated, so full-scale speech cannot wrap; no separate limiter is needed. Software emphasis is for a radio whose own emphasis is off. For a SHARI or other SA818 radio, use the SA818 filters' emphasis off and software emphasis on, or the SA818's emphasis on and software emphasis off, but never both: the audio would get emphasis twice (Settings shows a warning when both are on). The PL filter is a 4th-order Butterworth at 300 Hz (about -3 dB at 300 Hz and more than 20 dB down at 100 Hz).

SA818 filters: the module's command is `AT+SETFILTER=<emphasis>,<highpass>,<lowpass>`, where 1 bypasses that filter and 0 turns it on (the programming manual's `AT+SETFILTER=0,0,0` turns all three on). The `radio.sa818Filter` flags mean "on" in the config, the API and Settings, and the node writes the inverse to the wire. An unset flag takes the default: emphasis off, high-pass on, low-pass on (`AT+SETFILTER=1,0,0`). The high-pass removes the PL tone from the received audio. The flags are written to the module with the rest of its values: by the Program button, when a save changes the channel, volume, tail tone or filters, and at boot when any of these differs from what the state file records. Volume is `AT+DMOSETVOLUME=<1 to 8>`. The tail tone is `AT+SETTAIL=1` (open) or `AT+SETTAIL=0` (closed), sent after the filters and only when `radio.sa818Tail` is set; unset, **nodespot** never touches the module's tail. Settings shows the squelch, volume, tail tone and filters recorded in `/etc/nodespot/sa818.json` when the module was last programmed (filters as "on" flags), or "unknown until programmed". The state file is version 3, which adds the tail tone. A version 2 file still reads (its tail is unset, as **nodespot** never sent one then), so an upgrade does not program the module again. A version 1 file was written by builds that sent the flags inverted, so it reads as unknown and the module is programmed again at boot. On an SA818 radio the PL filter is off unless set.

Delays: with a receive-on delay, a carrier must be present for `rxOnDelayMs` before the node starts passing receive audio, so that much of the start of a transmission is dropped. The key-up delay holds network audio for `txOnDelayMs` after the node keys PTT, so the transmitter (an SA818 takes a moment) is up before the first word; the audio waits in the queue, none of it is dropped. It applies only when PTT goes up: a transmission that starts during the hang plays at once. The transmit-off delay is added to the hang time before PTT is released.

Receive boost: `PUT /api/radio` accepts `rxBoost`; the control is the sound chip's microphone boost ALSA mixer control ("Auto Gain Control" on the CM108 family, see RX Boost above), and `GET /api/radio` reports `BoostAvailable` and `Boost`. A chip without the control ignores the setting.

The web tabs save by reading the current station, replacing only their own keys, and PUTting it to `/api/station`, so other fields (and unknown keys such as `md380`) survive.
