# nodespot

All-in-one multi-mode radio node for Raspberry Pi and mini PCs.

**nodespot** continues the archived [aslcp](https://github.com/w1jar/aslcp) project (final release 2.4). It is a fresh start with new package, service and path names, and there is no upgrade path from aslcp: install **nodespot** fresh.

**nodespot** runs its own node (`nodespot-node`): one radio and one network mode at a time, AllStarLink, EchoLink or a digital mode (DMR, YSF, P25, NXDN, M17). Whatever mode is active, its audio goes out on the radio; networks are never bridged to each other. **nodespot** also has a D-Star mode, for the browser and, as an experiment, a D-Star radio on an MMDVM hat; an analog radio plays its calls too. It does not need Asterisk, AllStarLink 3 (ASL3) or any hotspot software, and never installs them. The web page picks the mode and target, shows who is calling, keeps favorites per mode, runs schedules, tunes the radio and backs up and restores the node.

## Supported hardware

**MMDVM_HS compatible hats: DMR, YSF, NXDN and P25**
- One kind of radio at a time: DMR (simplex and duplex), YSF, NXDN (4800 bit/s) or P25 (simplex).
- A DMR handheld talks through the hat to BrandMeister, TGIF, DMR+ and other Homebrew masters.
- With DMR, duplex hats get both timeslots with a talkgroup each, or **Split**: a different mode on each timeslot.
- Cross-mode from your DMR radio: YSF and NXDN directly (the same voice data), AllStarLink, EchoLink, P25 and M17 through an AMBE vocoder (software, or an AMBE-3000 stick or server). Link a node or reflector with a group call to its number.
- nodespot's own MMDVM driver: no MMDVMHost, DMRGateway, Pi-Star or other hotspot software.
- A YSF, NXDN or P25 radio reaches every mode except D-Star, some through the AMBE vocoder. A YSF radio can link and switch modes from its Wires-X menu. A D-Star radio (experimental) reaches the D-Star mode only, and can link and unlink reflectors.

**Analog radio boards (SA818)**
- SHARI USB, including the SHARI PiXX boards (Pi3U, Pi3V, Pi4U, Pi4V)
- SHARI PiHat, including the PiHat Neo and the Unistorm and 52Pi case versions
- Other boards with a CM108-type sound chip and an SA818 module

**Your own radio**
- A URI-type CM108 or CM119 USB interface

**Experimental**
- SHARI RevK PiX with the Kits 4 Hams K4H818 module
- SHARI RevK PiHat with the K4H818 module (untested on hardware)

**No radio**
- A network-only node

![nodespot Dashboard on a desktop screen: AllStarLink linked to one node, with one call in progress](docs/images/manual/dashboard.png)

![nodespot Dashboard in dark mode: BrandMeister on a duplex MMDVM hat with TG 91 static on timeslot 1, TG 93 dynamic on timeslot 2, talkgroup favorites, and a call in progress](docs/images/brandmeister-timeslots-dark.png)

*BrandMeister on a duplex MMDVM hat, in dark mode: one talkgroup per timeslot, favorites, and a live call.*

**New to this?** Read the illustrated [installation and configuration manual](docs/MANUAL.md) ([PDF](docs/nodespot-manual.pdf)). It goes from an empty SD card to a working node. Rebuild the screenshots and the PDF with `make manual` after the UI changes.

## Features

- **Live dashboard** for the node: the active mode, its target, who is talking right now and for how long, and the last heard list, updated about once a second.
- **Connect and disconnect** the active mode's target (a node, reflector or talkgroup). One mode runs at a time, so two networks are never bridged by accident.
- **Dashboard** (operating the radio), laid out like a radio's front panel: a compact status line (callsign, ANALOG or MMDVM, PTT/COS/ID, schedules; tap it for schedule controls and system status; **Radio levels** opens the level sliders of the radio), then a tile for the active mode (one per timeslot on a duplex or split DMR hat) with the target, who is talking, the call timer and a glow for RX, TX and errors. Large buttons on the tile connect a favorite or a pin in one tap; **Connect** opens the tuner for the tile's mode (the connect row with search, then favorites, always-on talkgroups and recent targets, with a ⋯ menu per row). The tile's gear opens the mode's settings and its power button stops the mode. A badge with the number of QSOs you logged with a caller sits next to the callsign and opens them; **Log QSO** is beside it on a computer (on a phone, tap the callsign). Last heard follows.
- **Listen and push-to-talk in the browser**: the **Listen** button in the header plays the node's audio on every page and opens a bar at the bottom with a sound meter, mute, volume, the choice of microphone and speaker, and an optional talk button (Settings, Sound, Browser mic and PTT; it needs the secure HTTPS page, Settings, Network, Web page) that talks to the connected network from your computer or phone and says where it sends. It never keys the local radio (**nodespot**'s own Parrot plays it back, for a test). Keys 1 and 2 put Listen on the TS1 or TS2 tile. A mic test sets your level, automatically or with one gain for digital and one for analog modes.
- **Now Calling map**: **Map** in the menu opens a full-screen map of the last 10 callers for a tablet or a monitor, with the live caller pulsing in a bubble, a Now calling card with the country flag, name and place, the same Listen bar in a larger size and, on a two-slot hat, a TS1 | TS2 switch. Tap a caller for the details, with a link to the place in Google Maps. The map is built in; it loads nothing from a map service.
- **Mode row** (Dashboard): a button for each mode you added (AllStar, EchoLink, BrandMeister, TGIF, Beacon, DMR+ connections, YSF, P25, NXDN, M17, D-Star and Parrot); a tap switches to it, the active one is highlighted and not-ready ones are marked. The blue **Edit modes** button at its end opens the Modes popup: drag to re-order, a gear for a mode's settings (with the AMBE vocoder install for the modes that need it), X to remove a mode (keeping or clearing its settings) and **Add mode** (also a new DMR+, FreeSTAR or IPSC3 connection; one per IPSC3 server). A new node starts with an empty row. `#/?mode=<mode>` opens a mode's settings; the old `#/connections` pages redirect to the Dashboard (`/connections?mode=<mode>`, `/modes` and `/settings/modes/<mode>` open that mode's settings).
- **Favorites** with groups and ordering.
- **Node search** by number, callsign, description or location in the connect bar and favorites, using the AllStarLink node list.
- **Opus audio on AllStarLink**: 48 kHz sound in the browser with nodes that support it, µ-law with the rest ([docs/OPUS.md](docs/OPUS.md)).
- **AllStarLink status reports**: like a stock node, the ASL mode reports its link and when it is keyed to stats.allstarlink.org, so AllStarLink's node pages show it online (on by default; ASL mode, Advanced).
- **Digital modes** (DMR, YSF, P25, NXDN, M17 and D-Star) on the built-in engine, with **Parrot** to hear yourself back and a **Now calling** strip. See [Digital modes](#digital-modes).
- **AMBE server** built in: software vocoders and AMBE-3000 USB sticks for this node and, over UDP, for other computers, set up in **Settings, AMBE, Vocoders**. A computer without a radio can be only an AMBE server.
- **Schedules**: connect and disconnect nodes at set times (weekly or one-off), with a global on/off switch, an upcoming list, and a choice of what happens when you connect by hand.
- **Radio tune**: receive and transmit levels and the SA818 channel, tones, squelch and filters.
- **Backup and restore** (Settings, System): download one file with the node settings, the SA818 settings, the account, favorites and schedules. Network passwords are only included when you ask. Restore it on a freshly installed node during setup or later.
- **Settings** (the Settings item in the top bar, with the groups Station, Radio, Sound, Network and System and a "Find a setting" box; the modes' own settings are in the Dashboard's Modes popup): CPU temperature, load, uptime, node service status and restart, web port, WiFi, a browser terminal, updates and diagnostics.
- **Diagnostics**: download one `.tar.gz` with versions, recent logs, network summary, disk and memory, service states and your config files, to ask for help. Secrets are replaced by `<redacted>`; a checkbox (on by default) also hides your callsign and public IP. Password files, private keys and the **nodespot** database are never included. Read it before posting it publicly.
- **One sign-in**: your Linux user name and password, the same as for SSH. Everyone who signs in has full access; the login is rate-limited, with CSRF protection.
- **Updates from the web page**: a banner on the Dashboard says when a new version is out; Settings, System, Updates shows the installed and available version with release notes, lets you pick the release or beta channel, and installs updates on request.
- **Built-in bug reporting**: Settings, System, Account and about has a prefilled issue form, and Settings, System, Diagnostics has a diagnostics download that removes private data.
- Light and dark themes, works on phones and tablets.
- Small and safe: one static binary, runs as an unprivileged, hardened systemd service; a tiny root helper performs only package updates, firewall changes and similar system tasks.

<p>
  <img src="docs/images/manual/dashboard-phone.png" alt="nodespot Dashboard on a phone" width="260">
  <img src="docs/images/manual/updates.png" alt="Settings, System, Updates" width="520">
</p>

### Schedules

![Schedules page with two schedules and the upcoming list](docs/images/manual/schedules.png)

## Requirements

- Debian 12 (bookworm) or Debian 13 (trixie), or Raspberry Pi OS based on either. A fresh Raspberry Pi OS Lite 64-bit works.
- No AllStarLink 3 or Asterisk: **nodespot** runs its own node. On a card that already runs ASL3, stop Asterisk (`sudo systemctl disable --now asterisk`) so the native node can use the radio.
- A 64-bit system (recommended): an ARM board (arm64) or a PC (amd64). A Raspberry Pi Zero 2 W or newer running Raspberry Pi OS Lite (64-bit) is plenty and gets every feature.
- A 32-bit ARM board (armhf), such as the original Raspberry Pi Zero W (ARMv6, single core, 512 MB) running Raspberry Pi OS Lite (32-bit), is supported as a hotspot and network node: digital modes and networks work. The software AMBE vocoder is not available (a USB AMBE-3000 stick or another computer's AMBE server codes AMBE there), and analog radio interfaces (USB sound cards, SA818 audio, ASL or EchoLink voice through a local radio) are not supported on 32-bit boards (the SA818 can still be programmed). The installer prints this note on armhf. Background modes are off by default there (they can be turned on). A Raspberry Pi Zero 2 W or newer should use the 64-bit OS. ARMv5 (armel) is not supported.
- Root access (sudo) for the installation.

## Install

There are two ways:

| | |
| --- | --- |
| **[New SD card](#new-sd-card)** | Raspberry Pi Imager writes a card with **nodespot** on it. Everything on the card is erased. |
| **[Existing Raspberry Pi OS or Debian](#existing-raspberry-pi-os-or-debian)** | One command installs **nodespot**. Your system and files stay. |

### New SD card

For any Raspberry Pi: Imager picks the 64-bit image for a Pi 3, 4, 5 or Zero 2 W, and the 32-bit one for a Zero W, 1 or 2 (hotspot and network node only; see Requirements). No monitor, keyboard or terminal needed.

1. Install [Raspberry Pi Imager](https://www.raspberrypi.com/software/), version 2.0.3 or later.
2. On the [website](https://w1jar.github.io/nodespot/#install) press **Open in Raspberry Pi Imager**, and allow Imager to switch the repository. Or enter `https://w1jar.github.io/nodespot/imager.json` in Imager under **App Options**, **Content Repository**, **Use custom URL**.
3. Choose your Pi, **nodespot** and your SD card. Set a host name (for example `nodespot`), a user name and password, and your Wi-Fi if you use no cable. Then write the card.
4. Put the card in the Pi, power it up and open `http://nodespot.local` after a few minutes. The first start updates everything and shows its progress on the page.
5. Sign in with the user name and password from step 3.

### Existing Raspberry Pi OS or Debian

On the node:

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo sh
```

The script adds the signed **nodespot** apt repository, installs the `nodespot` package and prints the address of the web page. Open it and sign in with your Linux user name and password, not root (8080 is the default port; see [Web port](#web-port)).

On a freshly flashed card, wait for the first-boot setup to finish before installing. The installer checks this (first-boot services, another running apt/dpkg or a held dpkg lock) and refuses to change anything until it is done; just run it again later. `NODESPOT_SKIP_PREFLIGHT=1` skips the check. A pending reboot only produces a warning. Package operations started from the web UI wait up to 10 minutes for the apt lock instead of failing.

Any Raspberry Pi that runs 64-bit Raspberry Pi OS works. On 32-bit Raspberry Pi OS (such as a Raspberry Pi Zero W) **nodespot** installs as a hotspot and network node, with no software vocoder and no analog radio audio; see Requirements. The [manual](docs/MANUAL.md#on-a-pi-or-pc-you-already-use) shows how to write such a card and log in to it.

### Digital modes at install

Digital modes are built into the node; there is nothing to enable. `NODESPOT_DV=1`, which enabled them in 2.x, is still accepted and does nothing. Prefer to do it by hand? See the manual steps on <https://w1jar.github.io/nodespot/>.

### A radio hat at install (`NODESPOT_HAT`)

For a radio hat on the Raspberry Pi's pins (an MMDVM hat or a SHARI PiHat), `NODESPOT_HAT=1` (or `yes`, `true`) prepares the Pi as **Prepare the Pi** in the settings does: the serial port is freed for the hat (the login on it and Bluetooth are turned off) and the I2C bus for small displays is turned on. This needs a restart, which the installer leaves to you. Without it the installer changes nothing on the Pi, and you can prepare it later in the settings:

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_HAT=1 sh
```

### AMBE vocoder at install (`NODESPOT_VOCODER`)

The software AMBE vocoder, which DMR, YSF and NXDN voice need unless an AMBE-3000 stick or server does it, is normally installed later from **Settings, AMBE, Vocoders** or a mode's settings (Dashboard, mode row, Edit modes, the mode's gear). To install it during the install instead, run the installer with `NODESPOT_VOCODER=1` (`yes` and `true` work too; any other value is refused):

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_VOCODER=1 sh
```

It uses the same code as the web page's Install button (`nodespot-helper vocoder-install --wait`) and runs after **nodespot** is installed and started; it can take a few minutes. If the vocoder cannot be installed (unsupported system, no network, apt error) the installer prints a warning and still finishes successfully; install it later from a mode's settings. It cannot be combined with `NODESPOT_TAKEOVER=undo`.

### Only an AMBE server (`NODESPOT_AMBE_ONLY`)

A computer without a radio can just offer its vocoders to the **nodespot** nodes on the network. `NODESPOT_AMBE_ONLY=1` (or `yes`, `true`) makes it only that, also on a later run; without it the computer becomes a node. It cannot be combined with `NODESPOT_HAT=1` or `NODESPOT_TAKEOVER=undo`.

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_AMBE_ONLY=1 sh
```

On a ready-made SD card, sign in and click **This computer is only an AMBE server** on the setup page. Later the same is in **Settings, AMBE, Vocoders**, with **Use this computer as a node again** to undo it.

### First login

A node from the ready-made card is at `http://<your-node>`. The installer ends by printing the address of the web page: `http://<your-node>:8080`, with your port if you chose another. Sign in with your **Linux user name and password**, the ones you use for SSH. The user must be allowed to use `sudo`; root cannot sign in. After that you set up the station, or restore a backup from an existing node.

The web page and SSH share this password: "Change password" in the settings changes both, and so does `passwd`. Forgot it? Set a new one as another user or root with `sudo passwd <user>`. To see who can sign in, run:

```sh
sudo nodespot admin list
```

**Nodes set up before 1.8.10** keep their own **nodespot** account, with its own password. Forgot that one? Run `sudo nodespot admin reset-password <user>`. To sign in with the Linux user instead, run `sudo nodespot admin use-linux`.

**No Linux user with a password**, for example on a server with SSH keys only? Set one with `sudo passwd <user>`, or give **nodespot** its own account with `sudo nodespot admin create`.

### Web port

**nodespot** listens on TCP port 8080 by default. To pick another port when installing, set `NODESPOT_PORT` (1024-65535, or exactly 80; **nodespot** runs without privileges, so other lower ports, 443 included, are refused):

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_PORT=8181 sh
```

The installer writes it to `listen` in `/etc/nodespot/nodespot.conf` (`listen = :8181`, or `listen = 192.0.2.10:8181` to bind one address), restarts **nodespot** and warns if another program already uses the port. To change it later, rerun the installer the same way, or edit `listen` and run `sudo systemctl restart nodespot`. Port 80 needs a systemd drop-in granting `CAP_NET_BIND_SERVICE`; the installer writes it for `NODESPOT_PORT=80` (only then; default installs stay unchanged), or let **nodespot** write it for you in the System tab (below). **nodespot** serves plain HTTP, so 443 is not offered.

#### Port 80

You can move **nodespot** to port 80 in **Settings, Network, Web page**, so the panel answers on `http://<your-node>/`. Port 80 must be free: if a web server such as Apache runs, stop it first. The move writes a systemd drop-in (`/etc/systemd/system/nodespot.service.d/port80.conf`) and changes `listen`, then restarts **nodespot**. The page shows the new address; open it within 60 seconds to confirm. If you do not, **nodespot** goes back to its old port by itself, so you cannot lock yourself out. The old port is closed after the move (old bookmarks stop working), and **Move back** undoes it.

#### Port 80 and the other ASL web services at install (`NODESPOT_TAKEOVER`)

To make **nodespot** the only web UI of the node, on port 80, run the installer with `NODESPOT_TAKEOVER=1` (`yes` and `true` work too; any other value is refused):

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_TAKEOVER=1 sh
```

It implies `NODESPOT_PORT=80` unless you give `NODESPOT_PORT` yourself. After the package is installed, the installer stops and disables the ASL web services that would compete with **nodespot**, but only those that exist on the node and are enabled or running, and prints each one:

- Allmon3 (`allmon3.service`);
- the web server of the ASL web UIs: `apache2.service`, `lighttpd.service` or `nginx.service`, whichever is there (the ASL3 appliance image uses Apache for its landing page and for asl-web-ui);
- the asl-web-ui backend (`asl-web-ui.service`) and Supermon (`supermon.service`, `supermon2.service`, `supermon-ng.service`), if they run as services.

Asterisk and app_rpt keep running, and so does everything else the node needs to stay on the air; the node is not taken off the air. Cockpit (port 9090) does not compete with **nodespot** and is left as it is. Nothing is uninstalled.

Then **nodespot** moves to port 80 (drop-in `/etc/systemd/system/nodespot.service.d/port80.conf` with `AmbientCapabilities` and `CapabilityBoundingSet` = `CAP_NET_BIND_SERVICE`, `listen = :80`, port 80 opened in firewalld) and the panel is at `http://<your-node>/`. If another program still holds port 80 after the takeover (for example a web server the installer does not know), the installer names it, does not move **nodespot**, finishes on the old port and exits with status 1; the services it turned off stay off until you undo.

What was turned off is recorded in `/var/lib/nodespot/takeover.list`. To undo, run the installer once more:

```sh
curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_TAKEOVER=undo sh
```

**nodespot** moves back to the port it had before (8080 unless you set another), then exactly the recorded units are enabled and started again. `apt purge nodespot` also turns Apache and Allmon3 back on; the other units are only restored by the undo command.

#### ASL3 telemetry

The installer no longer touches ASL3 (`NODESPOT_ASL_TELEMETRY` is gone). On a card that still has ASL3, turn its daily usage report off by hand:

```sh
sudo systemctl disable --now asl-telemetry.timer
sudo systemctl mask asl-telemetry.timer asl-telemetry.service
```

### Firewall

If firewalld is running, the package and the installer open the configured port for you: the firewalld service `nodespot` for 8080, a plain TCP port for any other port. If you edit `listen` by hand, open the new port yourself (`sudo firewall-cmd --permanent --add-port=<port>/tcp && sudo firewall-cmd --reload`); a package upgrade also opens the configured port. With another firewall (ufw, nftables, a router), allow the TCP port from your LAN yourself. **nodespot** also answers over HTTPS on port 8443 (`https_listen` in `nodespot.conf`; the firewalld service `nodespot` covers it) with a self-signed certificate; see the manual, "Secure page (HTTPS)". Do not expose the port to the internet without a reverse proxy that provides TLS.

**AMBE server.** Other computers reach it on UDP 2460 and up (2460 and 2461 by default), with no login. Open the ports yourself: `sudo firewall-cmd --permanent --add-port=2460-2461/udp && sudo firewall-cmd --reload`.

**Incoming AllStar links (optional).** With "Accept incoming connections" turned on in the ASL mode settings, other AllStar nodes can link to yours while ASL is active and idle. **nodespot** opens UDP 4569 in firewalld itself (service `nodespot-iax`) while it listens. On a home router, forward UDP 4569 (or the "Local IAX2 port" you set) to the device. Behind carrier-grade NAT (CGNAT, common on mobile and some fiber or satellite connections) no port forward is possible and incoming links cannot work; outgoing links still do.

## Digital modes

**nodespot** has its own built-in digital voice support, so a node can talk on digital networks. Supported modes:

- **BrandMeister**, **TGIF** and **Beacon** (QSO One's Beacon rooms) (DMR), and **DMR - Other** for any other Homebrew master, including DMR+ (pick a master from the list or type its address).
- **YSF** (System Fusion) reflectors (with a DG-ID, `12345#22`, for reflectors that have rooms), **P25** and **NXDN** talkgroups, and **M17** reflectors.
- **D-Star**: REF, XRF, XLX and DCS reflectors. Calls are heard on an analog radio and in the browser, with nothing to install; talking works from the browser, with no AMBE-3000 chip needed. A D-Star radio talks through an MMDVM hat in D-Star mode (experimental), links reflectors and shows the callers' names.
- **Parrot**: a local test with no network and no account. You hear yourself back a second after you unkey, which proves the audio path.

There is nothing to enable. Enter your callsign and DMR ID in **Settings, Station, Callsign and ID**, then press **Edit modes** in the Dashboard's mode row, **Add mode**, pick the network you want and set it up (for BrandMeister, the master server and the hotspot security password). DMR, YSF and NXDN voice needs a vocoder: an AMBE-3000 stick, another computer's AMBE server, or the software one, which a mode offers with an **Install** button. The software vocoder needs a 64-bit OS; on a 32-bit board (armhf) the page says it is not supported.

On the **Dashboard**, the tile for the active mode shows the target (a talkgroup, reflector or node), who is talking and a call timer, with one tile per timeslot on a duplex or split DMR hat. **Connect** opens the tuner: a tune entry, favorites, recent targets and all targets for the mode, and **Last heard** lists recent calls. The node resumes in the last mode after a restart. More in [docs/DV.md](docs/DV.md).

![The tuner for BrandMeister with talkgroup favorites](docs/images/manual/mode-brandmeister.png)

![BrandMeister settings](docs/images/brandmeister-settings.png)

## Updating

Either of:

- **Settings, System, Updates** in the web page: *Check now*, then *Update*. Links are not affected; the page reconnects by itself.
- `sudo apt update && sudo apt upgrade`

## Terminal

**Settings, System, Terminal** (off by default): a Linux login prompt in the browser, using xterm.js. Turn it on in that section, then *Connect* and log in with a Linux account name and password; no root shell is handed out. It closes after 15 minutes without typing, two sessions at most; the audit log records when it was used, never what was typed.

## WiFi

**Settings, Network, WiFi**: scan, add a network (with or without a password), remove one, reorder the saved networks, connect now. If the node has no network for 3 minutes and no Ethernet cable, it opens an unprotected setup network called `nodespot-<hostname>`; join it and open `http://10.42.0.1:<port>`. It switches off when a saved network connects. Use it only to set up WiFi, because others nearby can see what you type. Administrators can turn it off there. It needs NetworkManager and a WiFi device.

## Uninstall

```sh
sudo apt remove nodespot     # keeps the account and favorites in /var/lib/nodespot
sudo apt purge nodespot      # also deletes them
```

`apt purge` also deletes the config history left by earlier versions (`/var/lib/nodespot-config-history`), the AMBE server's settings and **nodespot**'s digital modes state (`/var/lib/nodespot-dvstate`, `/var/lib/nodespot-dvstate-history`). Your Asterisk config stays.

## Questions and ideas

Ask in the [nodespot forum](https://github.com/w1jar/nodespot/discussions) (GitHub Discussions): **Q&A** for help with installing, settings, radios, hats and networks, **Ideas** for features you would like to see. Posting needs a free GitHub account; reading does not.

## Reporting bugs

Please [open a bug report](https://github.com/w1jar/nodespot/issues/new?template=bug_report.yml). The quickest way is **Report a bug** in **nodespot** (Settings, System, Account and about, or the station sheet on the Dashboard): it opens the form with your version, hardware, radio and OS already filled in.

Add logs if you can, either of:

- the diagnostics file: **Settings, System, Diagnostics**. It lists versions, system and node state, configuration and the recent server log. IP addresses, passwords and secrets, email addresses and other stations' callsigns are removed automatically, but please read it before you attach it;
- `journalctl -u nodespot -n 100 --no-pager`

Never paste passwords or other private data into an issue. To ask for a specific feature, [request a feature](https://github.com/w1jar/nodespot/issues/new?template=feature_request.yml).

![Settings, System, Account and about](docs/images/settings-about.png)

## Security

Please report vulnerabilities privately, not in public issues. See [SECURITY.md](SECURITY.md).

## Acknowledgements

**nodespot**'s dashboard and favorites design is inspired by [AllScan](https://github.com/davidgsd/AllScan) by David Gleason (NR9V). **nodespot** is an independent implementation and is not affiliated with or endorsed by the AllScan project.

## License

**nodespot** is free software, licensed under the GNU General Public License v3.0 or later. See [LICENSE](LICENSE).

## Development

**nodespot** is a Go server (`cmd/nodespot`, plus the root helper `cmd/nodespot-helper`) with a Svelte 5 + Vite + Tailwind web UI (`web/`) embedded in the binary. This repository holds the source, the releases and, on the `gh-pages` branch, the signed apt repository served at <https://w1jar.github.io/nodespot>.

Requirements: Go (version in `go.mod`), Node 22 and npm for the web UI, `make`. Building the packages also needs network access the first time (nfpm is fetched with `go run`).

```sh
make web         # build the web UI into internal/webui/dist
make build       # bin/nodespot for this machine
make test        # go test ./...
make test-race   # go test -race ./... (slower; on request)
make demo        # simulated node; login demo / demo
make debs        # dist/nodespot_<version>_{arm64,amd64}.deb
make print-version
cd web && npm run dev:mock   # UI dev server with a mock API
```

Layout: `cmd/` (binaries), `internal/` (packages: `native`, `dv`, `api`, `auth`, `store`, `updates`, `helper`, ...), `web/` (UI), `packaging/` (nfpm config, systemd units, `install.sh`, `publish-apt.sh`), `docs/` (design, API and handover notes), `tools/`.

Known problems and workarounds: [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md). Read [docs/NATIVE_NODE.md](docs/NATIVE_NODE.md), [docs/MMDVM.md](docs/MMDVM.md) and [docs/API.md](docs/API.md). Planned work: [docs/PLAN-dev-builds.md](docs/PLAN-dev-builds.md) (developer builds, deferred). Removed and parked features: [docs/REMOVED-asl-scan.md](docs/REMOVED-asl-scan.md) (ASL scan links, removed in 1.6.6) and [docs/PARKED-bm-lastheard.md](docs/PARKED-bm-lastheard.md) (BrandMeister last-heard dots, parked in 1.6.6).

### Releasing

Add a `## [X.Y.Z]` section to `CHANGELOG.md`, then push the tag `vX.Y.Z`. The Release workflow builds the three debs, publishes them to the `beta` suite of the apt repository (the `gh-pages` branch) and creates a GitHub pre-release. The **Promote** workflow (manual, input: version) moves the same packages to `stable`.
