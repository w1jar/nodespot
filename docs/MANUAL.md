# nodespot installation and configuration manual

For nodespot 1.9.12

<!-- The line above is the one place the version is written. scripts/manual-pdf.mjs reads it for the PDF footer.
     When the UI changes, run `make manual` to retake the screenshots and rebuild docs/nodespot-manual.pdf. -->

This manual takes you from an empty SD card to a working radio node. You do not need to know Linux. Every step is a click, a short typed line or a setting you copy from this page.

A PDF version of this manual is in [docs/nodespot-manual.pdf](nodespot-manual.pdf).

## Contents

1. [What you need](#what-you-need)
2. [Installing nodespot](#installing-nodespot)
   - [On a new SD card](#on-a-new-sd-card)
   - [On a Pi or PC you already use](#on-a-pi-or-pc-you-already-use)
3. [First-run setup](#first-run-setup)
   - [Sign in](#sign-in)
   - [Set up your station](#set-up-your-station)
   - [Radio levels](#radio-levels)
   - [Listen in the browser](#listen-in-the-browser)
   - [Now Calling map](#now-calling-map)
   - [Push-to-talk from the browser](#push-to-talk-from-the-browser)
4. [Radio setup](#radio-setup)
   - [Analog radio (SA818 / SHARI)](#analog-radio-sa818--shari)
   - [MMDVM hat](#mmdvm-hat)
   - [Status display (OLED or Nextion)](#status-display-oled-or-nextion)
   - [Caller names](#caller-names)
5. [The modes](#the-modes)
   - [Vocoders](#vocoders)
6. [Mode announcements](#mode-announcements)
7. [Favorites and schedules](#favorites-and-schedules)
8. [QSO log](#qso-log)
9. [Backup and restore](#backup-and-restore)
10. [Updates](#updates)
11. [Secure page (HTTPS)](#secure-page-https)
12. [Troubleshooting FAQ](#troubleshooting-faq)
13. [Getting help](#getting-help)

## What you need

- **A Raspberry Pi.** A Raspberry Pi Zero 2 W or newer. Use the **64-bit** operating system; it gets every feature.
- **A microSD card**, 16 GB or larger, and a way to plug it into your computer.
- **A radio interface**, one of these:
  - a **SHARI USB** board (this includes the SHARI PiXX boards: Pi3U, Pi3V, Pi4U and Pi4V),
  - a **SHARI PiHat** (this includes the PiHat Neo and the Unistorm and 52Pi case versions),
  - a **URI-type CM108 USB interface** wired to your own radio,
  - or an **MMDVM hat** on the Pi's GPIO header, used with a digital radio (see below).
- **A power supply** for the Pi, and either an Ethernet cable or your Wi-Fi name and password.
- **A computer** on the same network, to prepare the card and to use the **nodespot** web page. No monitor or keyboard is needed for the Pi.
- **Accounts for the networks you want**, for example an AllStarLink node number and password, or an EchoLink registration. You can add these later, one mode at a time.

### Pick your radio

**nodespot** works with two kinds of radio. Pick the row that matches yours; the last column says which parts of this manual you need.

| You have | Your radio is | Read |
| --- | --- | --- |
| A SHARI board, or a URI-type interface on your own radio | An **analog** FM radio (SA818 module or a sound-chip interface) | [Radio setup, Analog radio](#analog-radio-sa818--shari), [The modes](#the-modes), [Mode announcements](#mode-announcements) |
| An **MMDVM hat** | A **digital** radio: a DMR handheld or mobile, or for the other MMDVM modes a radio of that kind | [Radio setup, MMDVM hat](#mmdvm-hat), [The modes](#the-modes) (the "On an MMDVM hat" notes), [Mode announcements](#mode-announcements) |

Everything else (Imager, installing, first-run setup, favorites, schedules, backup, updates) is the same for both. The hat can also be set to YSF, NXDN or P25, for a radio of that kind, and to D-Star, which is experimental.

> **32-bit boards.** The original Pi Zero W, the Pi 1 and the Pi 2 use the 32-bit operating system. **nodespot** works there as a hotspot and network node: the digital networks work, but the software vocoder and radio audio through a local radio interface are not supported. The radio board can still be programmed. Background modes start off there (you can turn them on in **Settings, Radio, Interface**). If you have a Pi Zero 2 W or newer, use the 64-bit system.

## Installing nodespot

There are two ways. Pick one:

| | [On a new SD card](#on-a-new-sd-card) | [On a Pi or PC you already use](#on-a-pi-or-pc-you-already-use) |
| --- | --- | --- |
| Good for | A new node, or a fresh start. The easiest way. | A Raspberry Pi OS or Debian you want to keep. |
| What happens to your data | **Everything on the card is erased.** | Your system and files stay. |
| How | Raspberry Pi Imager writes a card that has **nodespot** on it. Nothing to type on the Pi. | You run one command on it. |
| Runs on | Any Raspberry Pi | Any Raspberry Pi, and 64-bit PCs with Debian |
| Address of the web page | `http://nodespot.local` | `http://nodespot.local:8080` |

### On a new SD card

You write the card with the free Raspberry Pi Imager program on your computer. Imager asks one question per page; press **NEXT** after each one.

> **Everything on the card is erased.** To keep a node you already have, make a [backup](#backup-and-restore) first and restore it on the new card.

1. Install [Raspberry Pi Imager](https://www.raspberrypi.com/software/) (version 2.0.3 or later) on your computer and plug in the SD card. On the [**nodespot** website](https://w1jar.github.io/nodespot/#install), press **Open in Raspberry Pi Imager**. Imager starts and asks "Switch to a custom repository?": press **Switch repository**.

   If the button does nothing, start Imager yourself, open **App Options**, press **Edit** at **Content Repository**, choose **Use custom URL** and enter:

   ```
   https://w1jar.github.io/nodespot/imager.json
   ```

2. **Device.** Choose your Raspberry Pi model. The Zero models are further down the list.

   ![Imager, choose the device](images/manual/imager-1-device.png)

   **OS.** Choose **nodespot**, the only one in the list. For a Pi Zero W, 1 or 2 it is called **nodespot (32-bit)**; see [32-bit boards](#pick-your-radio) for what works there.

3. **Storage.** Choose your SD card. Check the name and size twice: everything on the card is erased.

   ![Imager, choose the storage](images/manual/imager-4-storage.png)

4. **Customisation: Hostname.** Type `nodespot`. This is the name you will use to find the Pi on your network.

   ![Imager, hostname](images/manual/imager-5-hostname.png)

5. **Customisation: Localisation.** Choose your capital city, time zone and keyboard layout. The time zone matters: schedules run in the node's time.

   ![Imager, localisation](images/manual/imager-6-localisation.png)

6. **Customisation: User** (the page says "Choose username"). Type a **Username** and a **Password**. The username may use only lowercase letters, numbers, underscores and hyphens. This manual uses `nodespot`. **You sign in to nodespot with this name and password**, so write both down. `sudo` on this card does not ask for the password.

   ![Imager, user](images/manual/imager-7-user.png)

7. **Customisation: Wi-Fi.** Skip this step if the Pi uses an Ethernet cable. Otherwise keep the **Secure Network** tab (use **Open Network** only for a network without a password), then type the **SSID** (your Wi-Fi name; in this manual, `MyWiFi`), the **Password** and the same password again in **Confirm password**. Tick **Hidden SSID** only if your network does not broadcast its name.

   ![Imager, Wi-Fi](images/manual/imager-8-wifi.png)

8. **Customisation: Remote access** (the page says "SSH authentication"). Optional: **nodespot** does not need it. Turn on **Enable SSH** if you want to log in to the Pi from a terminal.

   ![Imager, remote access](images/manual/imager-9-remote-access.png)

9. **Customisation: Raspberry Pi Connect.** Optional too. You can leave it off.
10. **Writing.** Click **Write**, then confirm the warning that the card will be erased. Wait until Imager has finished both writing and verifying.
11. When Imager says it is done, eject the card in your operating system before you remove it, because Imager does not always unmount the card itself. On Windows use "Safely Remove Hardware", or right-click the drive and choose Eject. On a Mac, eject it in Finder.
12. Put the card in the Pi, plug in Ethernet if you use it, and connect the power. After two or three minutes, open `http://nodespot.local` in a web browser on any device on the same network.

The page shows how far the Pi is. The first start updates **nodespot** and the system, prepares the Pi for a radio hat and restarts by itself. This can take a while, longest on a Pi Zero W, and happens only once. **Do not unplug the Pi.**

![The first start](images/manual/first-start.png)

If the Pi has no connection to the Internet, the page says so. It goes on by itself when the connection comes, or press **Continue without updating**. If an update fails, you can also press **Try again**. When it is done, the sign-in page opens: go on with [First-run setup](#first-run-setup).

### On a Pi or PC you already use

**nodespot** installs on Raspberry Pi OS and on Debian, version 12 or 13. Your files and programs stay. If the card runs AllStarLink 3, stop its Asterisk first, so that **nodespot** can use the radio: `sudo systemctl disable --now asterisk`.

You type one line on the Pi, from your computer. SSH must be on.

1. Open a terminal on your computer. On Windows 10 and 11 use PowerShell; on a Mac use Terminal.
2. Log in to the Pi with your user name and the Pi's name or address, and type your password when asked:

   ```sh
   ssh nodespot@nodespot.local
   ```

   The first time, answer `yes` when it asks about the fingerprint. If the name is not found, look for the Pi's address in your router's list of devices and use that address instead of `nodespot.local`.

3. Run the installer:

   ```sh
   curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo sh
   ```

   It adds the signed **nodespot** software source and installs **nodespot**. This takes a few minutes, and it asks nothing.

   If the installer says the system is still finishing its first start, wait a while and run it again. It will not change anything until the Pi is ready.

4. Open the address that the installer prints, for example `http://nodespot.local:8080`, in a web browser on any device on the same network. (The web page is on port 8080 unless you chose another.) Go on with [First-run setup](#first-run-setup).

> **No system on the Pi yet, and the ready-made card is not for you?** Write a card as in [On a new SD card](#on-a-new-sd-card), but start Imager without the button on the website. As **OS** choose **Raspberry Pi OS (other)**, then **Raspberry Pi OS Lite (64-bit)**, or **(32-bit)** for a Pi Zero W, 1 or 2. "Lite" means no desktop. Turn on **Enable SSH**. After you connect the power, wait about five minutes, then run the installer.
>
> ![Imager, Raspberry Pi OS (other)](images/manual/imager-2-os-other.png)
>
> ![Imager, Raspberry Pi OS Lite (64-bit)](images/manual/imager-3-os-lite.png)

## First-run setup

In the rest of this manual the address is `http://nodespot.local:8080`. On a node from the ready-made card, leave out `:8080`.

### Sign in

Sign in with your **Linux user name and password**: the ones you chose in Raspberry Pi Imager, or use for SSH. The user must be allowed to use `sudo`, as the user made in Imager is. `root` cannot sign in.

![The sign-in page](images/manual/login.png)

> **Nodes set up before version 1.8.10** keep their own **nodespot** account: go on signing in with that name and password. To use your Linux user instead, run `sudo nodespot admin use-linux` on the Pi.

> **Replacing an old node?** After you sign in, choose the **Restore from a backup** tab and have the backup file ready. See [Backup and restore](#backup-and-restore).

### Set up your station

The next page is **Set up your station**. For a new station only the callsign is required. You can change everything here later in **Settings**.

1. **Station callsign:** your callsign.
2. **Frequency (MHz)**, **CTCSS / DCS** and **Squelch (0 to 8):** the channel for the radio board. These show only for a board with a built-in radio module (SHARI). For a URI-type interface you set the frequency on the radio itself.
3. **FM bandwidth:** **Narrow (12.5 kHz)** or **Wide (25 kHz)**, to match your channel. With **Wide**, leave [TX audio](#tx-audio) on **Standard (3.4 kHz)** to start with.
4. **Identify the station:** keep it on if the node should send your callsign. You, the license holder, are responsible for station identification.
5. **Digital IDs** (optional): your **DMR ID** (used by BrandMeister, TGIF and DMR) and your **NXDN ID**.
6. **Radio interface:** leave it on **Automatic** unless the page picked the wrong board. See [Radio setup](#radio-setup).
7. Press **Finish setup**.

![Set up your station](images/manual/setup-station.png)

> **No radio on this computer, only vocoders for your other nodes?** Click **This computer is only an AMBE server** at the top of the page. See [A computer that is only an AMBE server](#a-computer-that-is-only-an-ambe-server).

The **Dashboard** opens. It is where you operate the radio, laid out like a radio's front panel. On a new node its mode row is empty, so the first thing to do is press **+ Add mode** and pick the modes you use (see [Adding and removing modes](#adding-and-removing-modes)). From the top:

- The **status line**: your callsign and small markers for the kind of node, **PTT** (red while the radio transmits), **COS** (green while it receives) and the **ID** countdown. The kind of node is **ANALOG** (a SHARI or other radio board, or a USB interface to your own radio), **MMDVM** (an MMDVM hat) or **NO RADIO**; on a phone ANALOG and MMDVM show only when something needs a look. The **Radio levels** button, beside the markers (on a phone beside your callsign), opens the level sliders of your radio, see [Radio levels](#radio-levels). A dot at its end means something needs a look: a schedule runs, schedules are paused, or the node is not running. With schedules, the line also has a small **Pause** switch and the next one ("Next Tue 07:00 · EchoLink N1CALL-L", or "Paused"; on a phone it wraps to a line of its own). With no schedules it says "No schedules" beside a blue **Add one** link. Press the rest of the line for the **station sheet**: each marker in words, for example "Radio board ready", "USB radio interface ready" or "MMDVM hat ready", the schedule controls (pause or resume, Manage), the system status and the **Restart nodespot** and **Restart node** buttons.
- Short notices when something needs a look: a mode error (with **Fix**), the audio tune hint, the hat hint, a missing vocoder. Press **X** to hide one. It stays hidden, also after a reload in this browser, until it changes (a different error text, a mic level that goes from low to high).
- The **mode row** (also on a phone, where it is a grid of three columns): a button for each mode you added, with its status dot. A tap switches the radio to that mode and reconnects its last target (on a duplex hat each timeslot's own); a mode with no last target just starts. A mode you disconnected on purpose starts without reconnecting. The running mode does nothing; a mode that is not set up opens its settings popup. In Split the button asks which timeslot first, and running modes are marked "· TS1" or "· TS2". The last cell, the blue **✎ Edit modes** button, opens the **Modes** popup where you add, remove and re-order modes and open their settings (see [Adding and removing modes](#adding-and-removing-modes)). On a new node the row is empty and offers only **+ Add mode**.
- The **radio tile**, the front panel of the radio. The tile shows the active mode, the one that uses the radio (other modes may run in the background, see [Background modes](#the-modes)), and links it to one target. Its top line is the mode and its status, in the status colour: "● ASL LINKED", "● ASL TX" (on a hat "TS2 · BrandMeister"), and during a call the time in UTC, where there is room. At its right is a green **USB stick** while an AMBE chip codes the call (see [Vocoders](#vocoders)), a green **HD** while ASL is linked with 48 kHz sound (see [Opus audio](#opus-audio-hd)), and two small buttons: the gear **ASL settings** opens the mode's settings popup, and the power button **Stop ASL** stops the mode (no confirmation; modes in the background keep running, and the first of them in the row becomes the active mode). With no mode active the tile says "No mode active. Pick one in the row above." and has no **Connect** button. Below the top line, in large type, is the linked target and its name, with a red **✕** to disconnect (it becomes **Reconnect** afterwards). During a call the border of the tile lights up: red when your radio transmits a caller from the network, blue when you transmit yourself, from your radio or from the browser. The tile then shows your own callsign and, on an analog radio, where your transmission goes, for example "sending to TG 91". On an analog radio the tile flashes amber when nothing is linked and your transmission goes nowhere (see [Where your transmissions go](#where-your-transmissions-go)). Only one call can be live at a time. The **caller row** shows the caller's country flag (hover over it for the country), the callsign and under it the first name and the place, looked up in the radioid.net list or on hamdb.org; on DMR the line above shows the talkgroup that is playing, with "receiving" after its name. The call time is at the right. Between calls the row shows the last station heard on that mode, dimmed so that it does not look like a live call, with how long ago ("7s ago") in place of the call time, or "Nothing heard yet". Next to a callsign a small badge with a history icon and a number, for example **↺ 3**, tells how many QSOs you logged with that call; press it to list them (see [Logging a QSO](#logging-a-qso)). Press the callsign for the caller's details. A blue speaker beside the time marks the tile you hear in your browser (see [Listen in the browser](#listen-in-the-browser)). A blue edge means linked, amber connecting, red an error. On a wide tile the caller row ends with **Log QSO** (on a phone or a narrow tile, tap the callsign instead). At the bottom, on a computer, is a row of large buttons for the mode's favorites (the linked one has a green dot and a blue border, which turns red while the node transmits a call on it; more favorites wrap onto further rows), with **Connect** at its end. On a phone the tile shows no favorites: **Connect** is a full-width button at the bottom (your favorites are in the tuner, and pinned ones in the Pinned row).
- On an MMDVM hat in DMR mode there is one tile per timeslot, **TS1** and **TS2**, in Split and in Duplex while a DMR mode runs on both slots. A tile shows that slot's own target and call timer. In Split each slot can run its own mode; on a duplex hat one mode runs, with one target per timeslot, and **Stop** stops it for both tiles. Other modes on a duplex hat (YSF, NXDN, P25 and so on) get one tile.
- **Pinned**: your pinned favorites of every mode, under the tiles. The one your radio is on now has a blue border, which turns red while the node transmits a call on it. The dot is green when the pin is linked, also by a mode in the background, and pulses red while the node transmits a call on it (a background mode's pin: while a call is heard on it). On a phone the buttons sit two to a row, on a computer as many as fit, and more pins wrap onto further rows (the row never scrolls sideways). Every pin has a dot like a favorite (see [Favorite dots](#asl-allstarlink)). One tap connects it; in Split a tap asks which timeslot, unless the mode already runs on one. With two or more pins, **Re-order** at the right of the Pinned line lets you put them in your own order, across modes: drag a pin by its handle (or focus the handle and press the arrow keys), then press **Done** to save, or **Cancel** to keep the old order. A newly pinned favorite goes to the end.
- **Last heard**: a history of the stations heard, newest first: callsign, name and place (city, region and country; a US state spelled out), the target, the mode and how long ago. Past calls are listed one after another; it is not a list of live calls. A switch above the list chooses **Active mode** (the default: only the calls of the mode you are using; in Split, the modes on the two slots) or **All modes** (background modes too); the browser remembers the choice. The list shows the 25 latest calls; **Show more** under it adds 25 more, back to the last 200 the node keeps (the list starts empty after the node restarts). Press a callsign for the caller details. Next to it the past-QSO badge shows how many QSOs you logged with that call and opens them, and on a computer **Log QSO** starts a QSO (on a phone, the caller details have both). The **Search** box above the list finds rows by any field: callsign, name, place, target or mode. Type more than one word to narrow it down ("texas bm"); a DMR ID is found from its first 6 digits on.

![The Dashboard's Last heard list, with the Active mode and All modes switch above it at the right](images/manual/last-heard.png)

Press **Connect** on the tile to open the **tuner**, the one place to change what a tile listens to. On a phone it fills the screen; on a computer it is a dialog. Its title is **Connect** and the mode, for example "Connect BrandMeister" (**Connect TS2 BrandMeister** on a hat), with **X** to close. It tunes the mode of the tile you opened it from (to change the mode, use the mode row above the tiles) and holds only the controls for choosing a target; the status, the talker and **Stop** are on the tile:

- the search field and the connect row: type a number, callsign or name; while you type, the matching entries of the mode's directory (talkgroups, reflectors) show below as search results. **Connect** connects to what you typed. On a DMR mode on a duplex hat, **TS1** and **TS2** pick the slot (in Split the tile fixes it);
- one list of the mode's favorites (on BrandMeister, TGIF and DMR+ with the static talkgroups). Where each talkgroup has a timeslot (a DMR mode on a duplex hat), the list shows one timeslot at a time, headed for example "TALKGROUPS · TS2": the **TS1** / **TS2** switch in the middle of the dialog's title bar picks it and also picks the timeslot **Connect** uses. Each row has a **Connect** (plug) or **Disconnect** (unplug) icon button and icons for **Make static** or **Make dynamic** (disabled, with the reason in its tooltip, when it cannot), the star (**Save as a favorite**, or remove), and on a favorite **Edit name or group**, **Pin to the dashboard** or **Unpin** and **Remove from the favorites** (asks first). On a phone these actions sit in a **⋯** menu next to Connect or Disconnect (the star there only saves; remove is its own item), and a pinned favorite shows a small pin after its name. Each row has a drag handle at its left when the list has two or more rows that can move: drag it with the mouse or a finger (or focus the handle and press the arrow keys) and the new position is saved the moment you drop it. On a mode with static talkgroups, statics and favorite talkgroups can be dragged into any order, and on a DMR mode with a slot per talkgroup each timeslot's list is ordered on its own. This order is kept on the node only (it is not sent to BrandMeister, TGIF or the master); the statics on the tile's title and the tile's favorite buttons follow it, and a new static or favorite goes after the ordered ones. Then the **Recent** targets.

Connecting closes the tuner and, in Split, goes to the tile's timeslot. To change the mode's settings, use the gear on the tile.

A message at the bottom of the page follows each connect, from the tuner, a favorite or a mode button. It says **connecting to** the target, then **connected to** it, or **could not connect to** it with the reason. If nothing comes back for 30 seconds it says **no answer yet**, and the node keeps trying.

![The Dashboard](images/manual/dashboard.png)

On a phone or a narrow window the page looks like this. The buttons at the top open the pages: **Home** (the Dashboard), **Map**, **Schedules**, **Log** (the QSO log) and **Settings**. Next to them are **Listen** and **More**, which has your account, the theme and **Sign out**. A dot on **More** means there are updates.

![The Dashboard on a phone](images/manual/dashboard-phone.png)

The tuner on a phone (the same controls, in one column):

![The tuner on a phone](images/manual/mode-switch-phone.png)

The **Listen** button at the top of every page plays the node's audio in your browser: see [Listen in the browser](#listen-in-the-browser).

The pages are **Dashboard**, **Map** (the [Now Calling map](#now-calling-map), which opens in a new tab), **Schedules**, **QSO log** and **Settings**. You set up the modes on the Dashboard, with **Edit modes** in the mode row (there are no separate pages for modes; old `#/connections?mode=…` links open the Dashboard with that mode's settings).

**Settings** has six groups of pages, listed at the left:

| Group | Pages |
| --- | --- |
| **Station** | Callsign and ID, Caller lookup, Host lists |
| **Radio** | Interface, Channel, Timing, Dial plan, Display |
| **AMBE** | Vocoders |
| **Sound** | Levels, Browser mic and PTT |
| **Network** | Connection, WiFi, Web page |
| **System** | Overview, Updates, Backup and restore, Services and logs, Diagnostics, Terminal, Account and about |

![Settings, Station, Callsign and ID, with the list of pages at the left](images/manual/settings-station.png)

- **Find a setting**, at the top, is the quickest way to a setting: type a word such as "squelch" and press the result. Its page opens with the setting marked.
- The list shows the present value next to some pages, for example your callsign or the frequency.
- A page with fields to save has a bar at its end that names what is **Not saved**, with **Discard** and **Save**. If you go to another page first, your changes are kept and the list marks the page **Not saved**. Many switches and sliders apply at once; the page says so.
- On a phone, Settings opens with the list. Each page has a **‹ Settings** button back to it.

Links and bookmarks to the old Settings pages (up to 1.8.0) still work.

Everyone who signs in has full access, so keep the password private. To change it, use **Settings, System, Account and about**. This changes the password of your Linux user, so SSH uses the new one too. (On a node with its own **nodespot** account it changes only that one.)

### Radio levels

**Radio levels** in the Dashboard's status line opens the sliders that set how loud your radio is, without going to Settings. It has two parts:

- **Network on your radio:** how other stations sound to you.
- **Your radio on the network:** how you sound to others.

![Radio levels on an analog radio](images/manual/radio-levels.png)

These sliders change your radio, for everyone who uses the node, and a change is saved when you let go of the slider. They do not change the sound in your browser: that is in the [Listen bar](#listen-in-the-browser) and its audio panel. When you are linked, a yellow line says that other stations hear a change of your level at once.

**On an analog radio** each part has:

- **Level:** up to 6 dB quieter or louder than normal. Under **Your radio on the network** it also moves your browser mic when that is on Auto level.
- **AGC:** evens out loud and quiet voices. It is on by default. With the AGC off there is no level to aim for, so **Gain** takes the place of **Level**: a fixed gain from -20 to +20 dB. Loud stations then stay loud and quiet ones quiet, and too much gain distorts. The gain for your radio does not change your browser mic.
- **TX level** and **RX level:** how loud the sound to and from the radio is right now.

**On an MMDVM hat** the sliders are those of the mode that is on. For BrandMeister, TGIF, Beacon, DMR+, YSF and NXDN on a DMR radio they are:

- **Radio volume:** how loud every call is on your radio. The hat in YSF or NXDN mode does not have it.
- **Level incoming calls** and **Target loudness:** even out loud and quiet stations, and how loud they then are. They need a [vocoder](#vocoders), except with the hat in P25 mode. A change applies from the next call. Judge it on your radio, because Listen in the browser levels the sound again.
- **Outgoing level:** makes your radio quieter or louder for the network.

![Radio levels on an MMDVM hat](images/manual/radio-levels-hat.png)

ASL, EchoLink, P25 and M17 on a DMR radio have **Level** and **AGC** as on an analog radio. In **Split**, with a mode of each kind on the two timeslots, both sets show, each with the modes it is for.

These are the same settings as on **Settings, Sound, Levels**. The link at the end opens that page, which also has the sound chip's levels, the mic boost and the guided test. Do the guided test there first; use Radio levels for a small change later. See [Tuning the audio and levels](#tuning-the-audio-and-levels).

### Listen in the browser

You can hear the node's audio in the browser you use for **nodespot**, on a computer or a phone, with no extra software. It also works when you open **nodespot** over plain HTTP.

Press **Listen**, the button with the headphones at the top of the page. On the Dashboard its name is blue while Listen is off. The whole button turns blue and the **Listen bar** opens at the bottom of the page. It stays there on every page while you listen. Press **Listen** again to stop.

![The Listen bar: the sound meter along the top edge, the speaker, the volume, the talk button and the sliders button](images/manual/listen-bar.png)

The **sound meter** is the line along the top edge of the bar. It grows from the middle: blue shows how loud the audio is, red shows your own voice while you talk.

From left to right the bar has:

- The **speaker**, which mutes the sound. While it is muted the bar says **Listen is muted**, so you know why you hear nothing (on a phone, **Muted** under the speaker).
- The **volume** (on a phone it is in the audio panel). It changes only the sound of **nodespot** in this browser, not the volume of your computer or phone.
- The **talk button** in the middle, when push-to-talk is turned on in Settings. It says where your voice goes, for example "Click to talk, BrandMeister 91". See [Push-to-talk from the browser](#push-to-talk-from-the-browser). With push-to-talk off, the bar shows what you listen to instead.
- **TS1** and **TS2**, only when both timeslots of a hat run a mode: the timeslot you hear, and talk on. On the map you pick it at the top instead.
- The **sliders button**, which opens the audio panel.

On the [Now Calling map](#now-calling-map) the bar is larger, for a tablet or a monitor.

#### The audio panel

The sliders button at the right end of the bar opens the most used sound settings. You can keep the panel open while you listen and talk. Close it with **X**, the sliders button or **Esc**.

![The audio panel above the Listen bar](images/manual/listen-panel.png)

- **This browser's microphone:** which microphone you talk with, its level and **Test mic**. These need push-to-talk and the secure page; see [Browser mic](#browser-mic).
- **Listen in this browser:** which speaker plays the sound (in browsers that let a page choose one), the **Volume** and **Mute**. 100% plays the sound as it comes; above that, up to 200%, it is made louder, for quiet speakers.

Everything in the panel is kept in this browser only. It changes nothing for your radio, the network or other browsers. For the levels of your radio use [Radio levels](#radio-levels) on the Dashboard.

#### What you hear

- the audio that goes to the radio: the network's callers, tones and your station ID;
- the return of a parrot (YSF reflector 22022, the DMR echo talkgroup, **nodespot**'s own Parrot mode, on a hat too), which goes to your radio like any other call. Your own transmissions are not played;
- with the hat in DMR mode, the calls of BrandMeister, TGIF, YSF and NXDN, which the node decodes first (see below);
- with the hat in P25 mode, the calls of P25, with no vocoder;
- D-Star calls, on a hat and with no radio too, with no vocoder to install (see [D-Star](#d-star)).

An ASL call with [Opus](#opus-audio-hd) plays with its full sound, clearer and brighter than other calls.

On an MMDVM hat, and on a node without a radio, the audio is flat, so Listen would sound duller than an analog radio's. **Settings, Sound, Levels, Advanced, Filters** has a switch, **Brighter Listen audio (emphasis)**, on by default, that adds the same treble lift an analog radio's Listen has. It changes only what you hear in the browser, never what goes on the air or to the network, and it is not shown for an analog radio, which does not need it.

![The Filters group in Settings, Sound, Levels, Advanced on a hat, with the Brighter Listen audio (emphasis) switch](images/manual/listen-emphasis.png)

A few things to know:

- **Listen stays on while you change things.** It keeps playing when you change the mode, the talkgroup or the reflector, here, on your radio or by a schedule, and when you go to another page. When nothing is connected the bar says **Nothing connected**, and the sound comes back when you connect again.
- **Two timeslots.** You hear one timeslot at a time, and Listen never goes to the other one by itself while both run a mode. With a [vocoder for each timeslot](#a-vocoder-for-each-timeslot), as the software gives you, you can listen to one slot while the other has a call. On the Dashboard, a blue speaker in the caller row marks the tile you hear.
- **Keys 1 and 2,** on the Dashboard, put Listen on the TS1 or the TS2 tile, and turn it off when you already hear that one. With a single tile either key turns Listen on and off. The keys do nothing while you type in a field or a dialog is open, or together with Ctrl, Alt or Meta.
- **Esc stops Listen, on any page.** When a dialog, a menu, a list or the audio panel is open, Esc closes that first; press it again to stop Listen.
- **It never starts by itself.** After you open or reload the page, or sign in again, nothing plays until you press **Listen**. Signing out stops it. Each browser has its own Listen, in one tab at a time: starting it in another tab, or on the map, stops it in the first. **nodespot** accepts up to four listeners at the same time.
- **The loudness is evened out for listening.** Quiet callers are raised by up to 12 dB and background noise fades to silence. This too affects only what you hear in the browser, never your radio or the network.
- **Nothing is recorded.** The audio is streamed to your browser and not stored. Only signed-in users can listen.
- **A short delay is normal** (about a quarter of a second). On a hat, the audio is held back so it stays in step with what the radio sends out.

The **Now calling** bar at the top of every page shows who is talking, or the last caller with how long ago. Press a call in it for the caller's details.

#### The vocoder warning

BrandMeister, TGIF, Beacon, DMR (other master), YSF and NXDN calls can only be played with a [vocoder](#vocoders). Without one, the **Listen** button shows a small yellow **warning triangle**. Press it for a note, "Digital voice can't be played without the vocoder", with an **Install** button and a link to the **Vocoders** page. Press **Install** and wait for it to finish. On a 32-bit system, where the software vocoder cannot be installed, the note has no install button. On an analog radio, ASL, EchoLink, P25, M17 and D-Star play without it.

![The Listen button with the vocoder warning and its Install button](images/manual/listen-vocoder-missing.png)

If you hear nothing: check that the **Listen** button is blue, that the bar does not say **Listen is muted** or **Nothing connected**, and that the tile shows a call. If the sound meter moves and you still hear nothing, look at the speaker chosen in the audio panel, the browser tab (it may be muted) and the volume of the computer or phone.

### Now Calling map

**Map** in the menu opens a full-screen map of the callers in a new tab, made for a tablet or a monitor in the shack. The map is built in and needs no map service.

![The Now Calling map: a live call with its bubble, earlier callers as dots, the Now calling card, the pinned favorites, and the Listen bar with the talk button at the bottom](images/manual/map.png)

- The map starts at the first caller and zooms out as others are heard, so that all of them stay in view. The caller on the air now pulses in red, with a bubble showing the callsign, the name and the place: city and state for the US and Canada, city and country for the rest of the world.
- The **Now calling** card at the bottom left shows the caller with the country's flag, the callsign, under it the first name and the place (without the country for the US and Canada), the mode and target, and the call time. It has a faint red outline during a call; after it, the card says **Last call** and is dimmed.
- Your **pinned** favorites are the row of buttons at the bottom right (under the card on a phone held upright). When they don't all fit, the row fades out at the ends and scrolls by itself to the favorites of the mode that runs now, on either timeslot; in Split, to those of the mode on the timeslot you pick with **TS1 | TS2**. Swipe or drag it, or turn the mouse wheel over it, to see the others; it goes back 20 seconds later, or when the mode changes. One tap connects, and switches the mode first if needed; in Split a tap asks which timeslot, unless the mode already runs on one. The borders and the dots are the same as on the Dashboard: blue for the one your radio is on now, red while the node transmits a call on it. With the **TS1 | TS2** switch, the dot turns red for a call on either timeslot, the border only for one on the timeslot shown. To add or re-order them, see **Pinned** under [Set up your station](#set-up-your-station).
- The map shows the **last 10 callers within 30 minutes**; their dots are blue, and the last caller's has a white ring and a glow. Callers in the same town share one dot, which names the newest. Calls shorter than 2 seconds (kerchunks) are left out. A map you have just opened starts with the calls the node still has, so it can show fewer at first.
- **Tap a caller** on the map, or the card, for the same details as on the Dashboard, with **Log QSO** and the lookup buttons. **Google Maps** there opens the caller's place in Google Maps.
- Drag the map to move it, and zoom with two fingers or the mouse wheel; more state and city names appear as you zoom in. The map then stays where you put it until you press **Show all callers**.
- **Listen** at the top left (on a phone only the headphones) plays the audio and opens the Listen bar at the bottom, as on every page: see [Listen in the browser](#listen-in-the-browser). It stops when you close the map.
- **To talk from the map**, use the large talk button in the Listen bar (on a phone it takes most of the width). It shows only when push-to-talk is on in Settings, and it sends your voice to the mode the map plays, in Split on the timeslot you picked with **TS1 | TS2**. While you talk the card says **You are talking**. See [Push-to-talk from the browser](#push-to-talk-from-the-browser).
- **TS1 | TS2**, next to Listen, shows only when both timeslots of a hat run a mode (the same one, or one each in Split). The map, the card and Listen follow the timeslot you pick, never both, and the browser remembers it. The one you picked has a blue outline. A button turns red, with a pulsing dot, during a call on its timeslot, so you also see activity on the one not shown (calls under 2 seconds are left out). A tap on a pinned favorite switches to that favorite's timeslot.
- The **theme** button (dark or light, the same setting as in the header) and the **full screen** button are at the top right, next to the clock, or under it on a phone (a browser that does not allow full screen has no button for it). Press the **nodespot** icon at the top left for the Dashboard.

![The map on a hat with two timeslots: the TS1 and TS2 switch, with a call on TS1](images/manual/map-timeslots.png)

**Where the places come from.** A caller's city, state and country come from the [caller lookup](#caller-names), the same as on the Dashboard. It is the place in the caller's registration, not where they are at the moment. When only the state or the country is known, the dot is in the middle of it. A caller with no known place is named in the card but has no dot.

**To keep a tablet's screen on,** open the map over the [secure page](#secure-page-https): browsers let a page keep the screen on only there, and some not at all. Otherwise set the tablet's own auto-lock to never.

### Push-to-talk from the browser

You can talk to the network from any page of **nodespot**, the [Now Calling map](#now-calling-map) included, with the microphone of your computer or phone. The talk button is in the Listen bar at the bottom, so turn on [Listen](#listen-in-the-browser) first. It sends your voice to what you listen to (a DMR talkgroup, a reflector, an ASL node and so on) as your station callsign, and it always says where that is.

**It goes to the network only.** It never keys your radio, never plays on the radio and is not heard on the radio's channel. It is not for talking on the air. The one exception is **nodespot**'s own **Parrot** mode: it records what you say from the browser and plays it back after its playback delay, on the radio and in Listen, so you can test the whole chain without a network. On an MMDVM hat in DMR mode this needs a [vocoder](#vocoders).

#### Turn it on

Push-to-talk is off until you turn it on, and while it is off the Listen bar has no talk button.

1. **The switch.** In **Settings, Sound, Browser mic and PTT**, turn on **Push-to-talk from the browser**. The node enforces it: with the switch off, nothing a browser sends is accepted. Turning it off again stops anyone who is talking at once. Pages that are already open follow the switch by themselves. Turning the switch on asks the browser for the microphone at once (on the secure page), so the first press does not stop at the browser's prompt.
2. **A secure page.** Browsers allow the microphone only on a secure page. If you opened **nodespot** with plain `http://`, the talk button says **PTT needs HTTPS**. Press it for a link to the secure page and sign in there; see [Secure page (HTTPS)](#secure-page-https).
3. **The microphone.** If the browser asks to use the microphone, choose **Allow**. If you blocked it, the button's note says "Microphone blocked: allow it in the browser settings"; change it in the browser's site settings for the node's address.

![The push-to-talk switch in Settings, Sound, Browser mic and PTT](images/manual/ptt-switch.png)

![The talk button on a plain HTTP page, with the link to the secure page](images/manual/ptt-https.png)

#### Talk

- **On a computer:** click the talk button to start and click it again to stop. Or hold the **Space** bar while you talk and let go to stop. Space works on every page, but not while you type in a field or have a dialog open; in Settings and the QSO log it still presses a button that has the focus.
- **On a phone or tablet:** tap the button to start and tap it again to stop.

![A phone with Listen on: the bar at the bottom with Tap to talk](images/manual/ptt-phone.png)

Two switches in **Settings, Sound, Browser mic and PTT** change this. They are saved on the node, for every browser and phone that uses it:

- **Hold to Talk** (off by default): hold the button while you talk and let go to stop, with a mouse and on a touch screen. The button then reads **Hold to talk**, and Space is held too.
- **SPACE always holds** (on by default): hold Space to talk and let go to stop. Turn it off to press Space once to start and again to stop.

While you talk the button is red with the time you have left, and the sound meter shows your voice in red.

![Talking: the red talk button with the time left, and the meter in red](images/manual/ptt-tx.png)

The border of the tile turns blue, the same as when you key up your radio, and the tile shows your callsign with **Web** and the time left.

![The tile while you talk from the browser](images/manual/ptt-tile.png)

**When the destination changes,** by you, your radio, a schedule or another browser, a transmission that is running stops. The button then says **Now on** and the new destination, and you can talk again after 2 seconds. This way you always see where you are about to talk.

#### What the button says

When the button is grey, press it to see why.

- **Click to talk**, **Tap to talk** or **Hold to talk**, and the destination: ready.
- **Click to stop** (**Tap to stop**, **Release to stop**), in red: you are sending.
- **Now on**, and a destination: the destination has just changed. Wait 2 seconds.
- **Busy:** someone else is talking (a caller from the network, or a station on your radio), or the radio is receiving, or a test tone or a tuning test is running, or the Parrot is recording a radio call or playing back. Wait until they finish and try again.
- **Connect to something to talk**, or **Pick a talkgroup to talk:** nothing is linked. Static talkgroups are for listening only until you pick one.
- **PTT needs HTTPS:** open the secure page.
- **Not sent:** the node refused, or the microphone is blocked. The note says why, for example that a DMR, YSF or NXDN mode has no [vocoder](#vocoders), or "Time limit reached": the transmit timeout ended your transmission (3 minutes unless you changed it in the Advanced settings). Let go and press again.

#### Safety rules

- Only one browser can talk at a time, and only one call at a time on a tile. If a caller or your own radio is already on that tile, you are refused (busy). You never cut into a call.
- If a station on your radio starts to talk while you do, your transmission ends at once: the radio comes first.
- It stops when you let go. It also stops at once when you leave the tab or minimise the window, when the connection to the node is lost, when the mode, talkgroup or timeslot changes, when no sound has arrived for 1 second, and when the node's transmit timeout runs out.
- It never starts the station ID, and nothing is recorded.
- With two timeslots you talk on the one you hear, picked with **TS1** and **TS2** in the Listen bar (and, on a DMR network on both slots, to that slot's talkgroup).

Your transmission shows as your station callsign in **Last heard**, with **Web** as the way it came in, like **Local radio** for your own radio.

#### Sounding right

Use a **headset**. With the computer's speakers on, your microphone hears the network's voices and sends them back, which is an echo for everyone. The browser cancels some of it, but a headset is the real fix. To check and set your microphone, see [Browser mic](#browser-mic) under Tuning the audio and levels.

## Radio setup

Go to **Settings, Radio, Interface**. The page has a **Radio interface** list. **Automatic** works for most people: the line under the list tells you what **nodespot** found ("Detected: ...") and what it thinks the board is ("Looks like: ...").

![Settings, Radio, Interface](images/manual/radio-interface.png)

Pick your board from the list if it is wrong. The two subsections below cover the analog boards and the MMDVM hat.

The same page has the switch **Keep modes running in the background** (on by default; off by default on a 32-bit board such as the original Pi Zero W, where you can turn it on), which controls background modes (see **Background modes** in the Dashboard section); press **Save** to apply it. With a hat set to **Split** timeslots it shows off and cannot be changed: Split runs one mode on each slot.

| Your hardware | Pick |
| --- | --- |
| SHARI USB, SHARI PiXX (Pi3U, Pi3V, Pi4U, Pi4V) | **SHARI USB (Pi3/Pi4)** |
| SHARI PiHat, PiHat Neo, Unistorm or 52Pi case version | **SHARI PiHat** |
| Another board with a CM108-type sound chip and an SA818 radio module | **Generic SA818 board** |
| SHARI RevK PiX (USB, K4H818 radio module) | **USB (SHARI RevK PiX)**, under **K4H818 (Experimental)** |
| SHARI RevK PiHat (K4H818 radio module) | **PiHat (SHARI RevK PiHat)**, under **K4H818 (Experimental)** (untested on hardware) |
| A URI-type CM108 or CM119 USB interface on your own radio | **USB radio interface (URI-style)** |
| A USB headset or sound device with a CM108-type chip and no radio | **USB sound device (no radio)**, see [A USB sound device with no radio](#a-usb-sound-device-with-no-radio) |
| An MMDVM hat on the Pi's GPIO header | **MMDVM hat** |
| No radio at all | **None** |

### Analog radio (SA818 / SHARI)

This part is for the SHARI boards and URI-type interfaces. If you use an MMDVM hat, go to [MMDVM hat](#mmdvm-hat).

#### SHARI USB

1. Plug the board into a USB port on the Pi.
2. Choose **SHARI USB (Pi3/Pi4)** (or leave **Automatic** on).
3. Set the channel on **Settings, Radio, Channel** (see below) and press **Save and program**. The node programs the radio module for you.

#### SHARI PiHat

The PiHat's radio module talks to the Pi's own serial port. The Pi normally uses that port for a text login screen, so **nodespot** has to switch it over once. A card with three steps guides you.

1. Choose **SHARI PiHat** (or leave **Automatic** on). The card **Set up your SHARI PiHat** appears.
2. **Step 1, Turn on the Pi's serial port:** press **Prepare serial port**.
3. **Step 2, Restart the Pi:** press **Restart** and confirm. It takes about a minute, and the page reconnects by itself.
4. **Step 3, Program the radio:** press **Program the radio**. The card then says that your PiHat is set up.

![The PiHat card, first step](images/manual/pihat-serial-setup.png)

![The PiHat card, after the first step](images/manual/pihat-serial-restart.png)

If something goes wrong, open **Details** in the card. It lists the port and what is using it. **Check again** tests the port once more.

**SA818 serial port.** The SHARI USB, the SHARI PiHat and the generic SA818 board have an **SA818 serial port** list under the **Radio interface** list: the port the radio module is programmed on. Leave it on **Board default** (**Automatic** for the generic board). Pick another port only when the automatic choice finds the wrong one, for example with two USB serial adapters; **Other device…** takes a device path such as `/dev/ttyUSB1`. The card says which port is in use. A Nextion screen (see [Status display](#status-display-oled-or-nextion)) cannot be on the same port.

#### URI-type interfaces

1. Plug the interface into a USB port and choose **USB radio interface (URI-style)**.
2. Set the frequency, tones and squelch on the radio itself. **nodespot** only keys the radio (PTT) and listens for the carrier.
3. If the node hears a carrier only when the channel is quiet, open **Advanced: pins and polarity** and turn on **Invert COS (low is carrier)**.

#### A USB sound device with no radio

A USB headset, or a speaker with a microphone, can play and send ASL calls with [Opus](#opus-audio-hd) at their full sound.

1. Plug it into a USB port on the Pi.
2. On **Settings, Radio, Interface**, choose **USB sound device (no radio)** and press **Save**.

The node never transmits with it: it does not key the device's PTT line.

> **Do not pick it with a radio connected.** The radio would not transmit.

![The radio interface list with USB sound device (no radio) picked](images/manual/usb-no-radio.png)

#### The channel (SHARI and other SA818 boards)

**Settings, Radio, Channel** sets the radio module:

![Settings, Radio, Channel](images/manual/radio-channel.png)

- **Frequency (MHz)**, **CTCSS / DCS** (a tone such as `100.0`, or a DCS code such as `D023N`; empty for none) and **Squelch (0 to 8)**.
- **FM bandwidth**: **Narrow (12.5 kHz)** or **Wide (25 kHz)**. With **Wide**, [TX audio](#tx-audio) shows under it.
- **Volume (1 to 8)**, **Tail tone** and the module's filters (**Pre/de-emphasis**, **High-pass**, **Low-pass**). The defaults are fine to start with.
- Press **Save and program**. **nodespot** programs the module when a value has changed. **Program the SA818** programs it again by hand.

#### SHARI RevK boards (K4H818, experimental)

The SHARI RevK boards carry a Kits 4 Hams K4H818 radio module instead of the SA818. **nodespot** programs it. The USB board (SHARI RevK PiX) works. The PiHat has **not been tried yet**: check its frequency and output with a meter or a second radio before you use the node on the air, and please report how it went.

1. In the **K4H818 (Experimental)** group choose **USB (SHARI RevK PiX)** for the USB board, or **PiHat (SHARI RevK PiHat)** for the PiHat. Automatic does not pick these boards: choose them yourself.
![Settings, Radio, Interface, with a K4H818 board](images/manual/radio-k4h818-interface.png)

2. Under the list, **K4H818 serial port** and **K4H818 reset** are filled in for the board (USB and the DTR line for the PiX; the Pi's serial port and GPIO 19 for the PiHat). Change them only for a board wired differently.
3. On the PiHat, switch the Pi's serial port over once, as for the SHARI PiHat: **Prepare serial port**, then **Restart**.
4. Fill in the **K4H818 radio module** card on **Settings, Radio, Channel** (below) and press **Save and program**. The preset reads the carrier (COS) on the sound chip's GPIO2 the same way as the SHARI boards do (tested on the USB board), and does not read the module's CTCSS signal (GPIO1). If the node hears nothing, or always hears a carrier, change **Invert COS** on the Interface page, under **Advanced: pins and polarity**.

![The K4H818 radio module card](images/manual/radio-k4h818-card.png)

The **K4H818 radio module** card has:

- **Receive frequency (MHz)** and **Transmit frequency (MHz)**: 144-148, 222-225 or 420-450 MHz, a whole number of kHz (146.5125 is refused, not rounded). An empty transmit frequency is the same as the receive one. With no receive frequency, **nodespot** leaves the module as it is.
- **TX audio**, under the frequencies: see [TX audio](#tx-audio).
- **Receive tone** and **Transmit tone**: one of the 38 CTCSS tones such as `100.0` (any other receive CTCSS is refused as not supported yet) or a DCS code such as `D023N` (`I` at the end for inverted); empty for none. **Squelch tail elimination (STE)** needs a tone.
- **Squelch (0 to 15)**, default 5. **Volume (0 to 39)**, default 30. **TX gain (0 to 15)**, default 11.
- **Filters**: emphasis, voice high-pass and low-pass, tone high-pass and low-pass, RSSI low-pass. All on by default.

With a K4H818, **nodespot** sets two filters of its own itself, so their switches in **Settings, Sound, Levels, Advanced** are greyed out and only show what is in use:

- **Software pre- and de-emphasis** is on only while the module's own emphasis is off, so the audio gets it once.
- **PL filter (receive)** is always on, because some of the tone gets past the module's own filter.

This also holds if the node had a SHARI before. What you saved for the SHARI is kept and applies again if you go back to it.

Press **Save and program**. **nodespot** programs the module when a value changed, and **Program the K4H818** programs it again by hand. **Read from the module** shows the firmware version and the settings the module holds, without changing them, next to what **nodespot** last wrote. Differences show as a warning, except a frequency: if the module reads back a different frequency from the one sent, programming fails with an error. Do not transmit until it has been programmed again.

Programming takes the radio off the air for a few seconds: the module is reset into its setup mode, receives nothing and cannot transmit, and is reset back into service at the end. **nodespot** never keys the radio during that time. At start the node programs the module only if the saved values differ from what it last wrote, to spare the module's memory.

The module's firmware must be 1.5.11 or later; with an older one **nodespot** stops and says to update it (ask Kits4Hams). If programming fails, the card says why in plain words, for example that the module did not announce itself after a reset (check the board, the serial port and the reset choice) or that it refused the transmit frequency (out of the band of the board's filter).

On the PiHat the node needs the Pi's GPIO 19. The package adds the node's user to the `gpio` group; restart the Pi once after installing if the card says it has no permission to use the GPIO.

#### TX audio

On ASL calls with [Opus](#opus-audio-hd) (the tile shows **HD**), a SHARI or other SA818 board, or a K4H818 board, can transmit more of the treble. **TX audio** on **Settings, Radio, Channel** sets how high it goes: **Standard (3.4 kHz)**, **5 kHz**, **5.5 kHz** or **6 kHz**. On an SA818 board it shows only with **FM bandwidth** on **Wide (25 kHz)**. Pick one and press **Save and program**.

- It changes only what the node transmits, not what it receives. Calls without Opus sound as before.
- Above **Standard** the module's own low-pass filter is switched off for you, and its switch is greyed out. Back on **Standard** it returns to your setting.
- The listener's radio has to pass the extra treble. Many handhelds cut off at about 3 kHz, so you may hear no difference.
- The signal gets wider, more so with a high transmit level: keep **Transmit level (sound chip)** on [Levels](#tuning-the-audio-and-levels) moderate, and check your local channel spacing.

> **Going back to 1.9.11 or older.** Set **TX audio** to **Standard (3.4 kHz)** and press **Save and program** first. Those versions cannot load a configuration with another choice.

#### Tuning the audio and levels

Go to **Settings, Sound, Levels**. One page holds everything about levels, arranged by direction. From the top: the **guided test** (an analog radio, or a DMR radio on an MMDVM hat), the box **Network on your radio** (how other stations sound to you), the box **Your radio on the network** (how you sound to others), the live **Last transmission** meter, the **Sound chip** card (analog radios only) and a folded **Advanced** section. (How you sound when you talk from the browser is on a page of its own, see [Browser mic](#browser-mic).) Each box has a row for each group of modes that is set up: on an analog radio one row, **All modes**; with an MMDVM hat one for **DMR, YSF, NXDN** and one for **AllStar, EchoLink, P25, M17**. If your radio audio has not been tuned yet, the Dashboard also shows a **Tune now** button.

The Dashboard has the most used sliders of this page too, see [Radio levels](#radio-levels).

The sliders move the level up or down by up to 6 dB from what the node aims for in each mode. A slider saves when you let go of it (a short message confirms it). **Advanced** has the AGC switches, the filters, **Use one fixed level in every mode** (a slider is then off and says it is fixed in Advanced), **Reset to defaults** with **Undo**, and a table of the levels in use. Old links to Audio Tuning open this page.

With the AGC of a direction turned off, its slider becomes **Gain (AGC is off)**, a fixed gain from -20 to +20 dB. Loud stations then stay loud and quiet ones quiet, and too much gain distorts.

**Guided test**

The guided test comes first on the page. It sets your levels by ear, so you do not have to read meters. Both kinds of radio use the same card, the same steps at the top, and the same answers.

1. **Set volume.** Turn your radio's own volume to about half and tick **My volume is about half**, then press **Start the guided test**. The node waits for you: if a test cannot start (no mode is chosen, the node is linked to a network, the slot is busy), the card says why.
2. **Listen.** Press **Play sample** and listen on your radio. Then answer **Too quiet**, **Comfortable** or **Too loud**. Too quiet or Too loud changes the level a step (3 dB the first time, 1 dB after that) and plays the sample again, until you answer Comfortable. Then press **Continue**.
3. **Talk** and **Results.** On an analog radio, talk twice and see the Results (press Play on a row to hear yourself as that network would send you). On a hat, talk three times, about 5 seconds each, in your normal voice; the Results show how loud your radio is, the **Outgoing level** that fixes it, and, when you are more than 6 dB off, advice to change the radio's mic gain one step (with **Talk again**).
4. **Summary.** The card lists what will change. **Apply** saves it at once, and **Undo** puts back what you had. **Talk again** goes back a step; **Cancel** leaves everything as it was.

While the test runs, the Dashboard shows that a guided test is running, with a Cancel button. A test you leave alone for 5 minutes ends by itself.

On an analog radio, the Listen step plays one sample for each kind of network, and nothing you say is passed on to a network while the test runs.

On an MMDVM hat with a DMR radio, the test has the same steps: Set volume, Listen, Talk, Results and Summary. The node sends the sample to your radio as a DMR call, through the vocoder, so it needs a [vocoder](#vocoders), a hat that transmits (the callsign, DMR ID and frequencies set, **RF power** above 0, and no restore hold), the station's DMR ID, a quiet slot and the leveler on; if one is missing, the card says which. While the sample plays, network calls on that slot are held back. Listen sets the leveler's **Target loudness** and the **Radio volume**. Too quiet raises the target loudness, up to -30 dBov. Too loud lowers the target loudness back to -38 dBov (the default), then lowers the Radio volume. When the node cannot go any further, the card asks you to turn your radio's own volume up or down a little.

![Guided test on an MMDVM hat in DMR mode, Listen](images/manual/audio-hat-test-listen.png)

In Talk the node switches to the Parrot, so nothing you say goes to a network, and measures each of your calls on the hat; a call with less than 2 seconds of speech does not count. After three good calls, Results show how loud your radio is and the **Outgoing level** the test would set. If you are more than 6 dB off, the card advises you to change the radio's mic gain one step; press **Talk again** after you do.

![Guided test on an MMDVM hat in DMR mode, Talk](images/manual/audio-hat-test-talk.png)

![Guided test on an MMDVM hat in DMR mode, Results](images/manual/audio-hat-test-results.png)

The Summary shows three settings: the target loudness, the Radio volume and the outgoing level. **Apply** saves all three in one step; one **Undo** puts all three back. The separate outgoing level test of earlier versions is gone: this test sets the outgoing level. When the test ends, the node goes back to the mode you were on.

**Your own listening sample.** The sample is, by default, generated speech of the mode names one after another. You can use your own recording instead, for the Listen step of either kind of radio and for **Play sample** on a hat. Put it on the node as `/etc/nodespot/prompts/levelcheck.pcm`. The file must be raw audio with no header: signed 16-bit little-endian, mono, 8000 Hz. Use about 10 seconds of normal speech in a normal voice. To convert a recording:

    sox in.wav -t raw -r 8000 -e signed -b 16 -c 1 levelcheck.pcm

or

    ffmpeg -i in.wav -f s16le -ar 8000 -ac 1 levelcheck.pcm

then copy `levelcheck.pcm` to `/etc/nodespot/prompts/`. The node brings the sample to its reference level (ITU-T P.56 speech level) before it plays it, so the loudness of your recording does not matter. A file that is empty or cannot be read is logged, and the default sample is used. The node reads the file each time it plays the sample, so no restart is needed. To go back to the default, delete the file.

**Sound chip, receive**

1. Take a handheld radio and talk on the node's frequency.
2. Press **Auto-set** and keep talking in a normal voice. The meter shows your level.
3. If you are too loud, Auto-set turns the level down and says so. Keep talking, or key up and talk once more, until it says **Done**. If you are still too loud at the lowest level, it also turns **Mic boost** off.
4. Talk again. **Last transmission** says whether the level is good. You can also move the **Receive level (sound chip)** slider yourself.

![Audio tuning, receive](images/manual/audio-tuning-receive.png)

**Mic boost** is a fixed gain of about 20 dB inside the sound chip, before the slider. If your level is good, leave it as it is. Turn it off if you are too loud with the slider at the bottom, and on if you are too quiet with the slider all the way up. Press **Auto-set** after you change it. The switch shows only when the sound chip has a boost. A new node on an SA818 board starts with it off (on with a CM119B chip). A node first set up with an earlier version keeps the boost as it was, which is usually on, so its levels do not change.

If Auto-set says you are **still too loud at the lowest receive level**, the radio itself sends too much sound to the chip. On an SA818 board lower **Volume (1 to 8)** in **Settings, Radio, Channel**, for example to 4. On another radio lower its own volume or audio output. Then press **Auto-set** again.

**Sound chip, transmit**

1. Under **Transmit**, press **Send test tone**. The node sends a 1 kHz tone for 5 seconds.
2. Listen on a handheld. Move the **Transmit level (sound chip)** slider until the tone is clear and not distorted, about as loud as other stations. There is no Auto-set here, because the node cannot hear what it sends.

![Audio tuning, transmit](images/manual/audio-tuning-transmit.png)

**With an MMDVM hat and a DMR radio** there is no sound card to tune, and the node cannot level your own radio for BrandMeister, TGIF, Beacon, DMR+, YSF or NXDN. The Levels page has no sound chip card then. It has the guided test at the top (above), and the **Radio level check** under **Last transmission**. Key up on the Parrot and talk for a few seconds. The node measures how loud your radio is, says whether to lower or raise your radio's mic gain (in the radio's menu or programming software), and keeps the last few results so you can change the setting and try again. The check needs a [vocoder](#vocoders). When your last three transmissions were all too loud or all too quiet, the Dashboard shows a small hint that links to the page. The check judges your own transmissions against its own fixed **Check target**, -38 dBov, which does not follow the Target loudness below.

**Leveling the network calls you hear.** With **Level incoming network calls** on, the node evens out the BrandMeister, TGIF, Beacon, DMR+, YSF and NXDN stations it sends to your radio (ASL, EchoLink, P25 and M17 are leveled by the audio settings before they reach the hat). With the hat in P25 mode it evens out the P25 calls instead. The leveler needs a [vocoder](#vocoders), except in P25 mode; without one the switch is grayed out with "Needs a vocoder." and calls go to your radio as they came. The leveler cuts a loud station by up to 24 dB and raises a quiet one by at most 6 dB, and it skips your own calls, parrots and the echo talkgroup. If the vocoder fails during a call, that call is sent as it came, not leveled, and the card says "Leveler: the vocoder failed, the last call was not leveled" until a later call is leveled or 10 minutes pass.

![Audio, network on your radio, with the hat leveler](images/manual/audio-hat-leveler.png)

- **Target loudness** (from -44 to -30 dBov, -38 by default) is how loud the leveler makes each call. Louder makes your radio louder, but loud stations get limited harder. It is grayed out while the leveler is off or the vocoder is missing, and a change applies from the next call.
- **Play sample** sends the guided test's sample to your radio as a DMR call, at the target loudness and Radio volume you have now, so you can hear the effect. It is grayed out, with the reason shown, when the vocoder is missing, transmit is not allowed, or the slot is busy.
- **Remember each station's level** (the station memory) remembers how loud each station is, not the correction it used, so a new target applies to every remembered station at once. A station the node has not heard before is held until about a second of its speech has been decoded, so its first words already play at the right level; the call then plays that much later, at its normal pace. A station the node knows starts at once at its remembered level. A change in the middle of a call is eased in, and a sudden loud word is cut at once.
- **Radio volume (all modes)**, at the top of **Network on your radio**, is the one knob: set your radio's own volume to about half, then set this once so it sounds right. It works with the hat in DMR or P25 mode, not in YSF or NXDN mode. The row of ASL, EchoLink, P25 and M17 below it is only a small adjustment, 0 by default, which sounds even with DMR and YSF. **Level details** in **Advanced** shows what the leveler aims at.

**Speech gate.** A leveled call goes on the air at the caller's first word: the silence before it and after the last word is not sent, and the radio is not keyed until there is speech. A call with no speech at all never keys your radio (Last heard lists it as "no audio"). Pauses between words are kept.

**Calls one after another.** A call that arrives on a time slot while another is playing waits until the first has finished. The new call goes on the air after a short gap (**Gap between calls**, 300 ms by default, in the hat's advanced timing), so radios that keep the previous caller on screen show the new one. **Now calling** follows the air, not the network: a call shows from its first burst on the air until the hat has played it out, plus the **Radio delay** (500 ms by default), the time your radio takes to play what it receives. If **Now calling** clears before you stop hearing the call, raise the radio delay.

To fix a radio that is always too quiet or too loud on the networks without touching its mic gain, run the guided test: its Talk and Results steps work out the **Outgoing level** for you. The **Outgoing level** slider under **Your radio on the network** is still there for manual changes.

##### Browser mic

The **Browser mic** card on **Settings, Sound, Browser mic and PTT** is for [push-to-talk from the browser](#push-to-talk-from-the-browser). The most used of its settings are also in the [audio panel](#the-audio-panel) of the Listen bar. **These settings are kept in this browser only**, not on the node: every computer and phone has its own microphone. The card is shown even while push-to-talk is off, with a note to turn it on with the switch above the card.

![The Browser mic card with a mic check result](images/manual/browser-mic.png)

- **Use a headset.** Speakers cause echo, because the microphone hears the network's voices.
- **Choose the microphone** in the [audio panel](#the-audio-panel), at the top. Until you allowed the microphone, the browser lists only **System default**: press **Allow the microphone to choose devices**.
- **Auto level** (on by default): the browser and the node keep your voice at the right level, the same way the node levels your radio's audio (when the radio AGC is on in Advanced). Most people leave it on. Turn it off to set the level by hand, see below.
- **Browser auto-gain** (with Auto level on; on by default) lets the browser raise a quiet microphone and lower a loud one. Turn it off if your voice pumps up and down, or when you want to set its level yourself with the slider. The browser's echo cancellation and noise suppression stay on. After you change it, the microphone is opened again the next time you press the talk button.
- **Mic gain** (with Auto level on) moves your voice up or down by up to 12 dB in 1 dB steps (0 by default). It is applied whether auto-gain is on or off, and loud peaks are limited so a boost does not clip.
- **Mic check** (**Test mic** in the audio panel) tests your microphone without transmitting anything. Press **Start mic check** and talk normally for 5 seconds; a level meter moves while you talk. The result is **Good**, **Too quiet: raise by N dB** or **Too loud: lower by N dB**, measured on your speech only (the pauses and the room noise are left out) against the node's leveling target (the radio-input target of the mode's audio path, -22 dBFS by default). With the radio AGC on (the node levels your voice itself), anything from 12 dB under the target upwards is **Good**, and it never says too loud; only a voice that is too quiet is flagged. With the radio AGC off, your level is sent as it is, so **Good** means within 3 dB of the target. If the peaks reach full scale, the result is **Peaks are clipping: lower by 6 dB**, whatever the level. **Apply** moves the mic gain slider by that much (up to its limit). With browser auto-gain on, the browser adjusts the level itself while you talk, so the result is only approximate; turn auto-gain off for an exact reading. The check needs the secure page and permission to use the microphone, like push-to-talk.

**Setting the level by hand.** Turn **Auto level** off and the card shows two gains instead, from -12 to +30 dB: **Digital** for DMR, YSF, P25 and the other digital modes, and **Analog** for ASL and EchoLink. The one marked **In use** is for the mode you are on. The browser's auto-gain is off then, and the node sends your voice at the level you set. Run the mic check: it measures your microphone and says what both gains should be, and **Apply** sets them. You can also move the sliders while you talk. Loud peaks are still limited; the audio panel says "Too loud: peaks are being limited" when that happens, so lower the gain.

![Auto level off: one gain for the digital modes, one for the analog modes](images/manual/listen-gains.png)

**On a phone or tablet.** Locking the screen or switching to another app stops the transmission and releases the microphone, on purpose. Keep the screen on and **nodespot** in front while you talk. On an iPhone or iPad without a headset, the sound may come out of the earpiece instead of the loudspeaker while the microphone is in use; plug in or connect a headset, or hold the phone to your ear.

**If it does not work.**

- **No permission prompt:** the page is not secure (the button says **PTT needs HTTPS**) or you already blocked the microphone for this address. Use the secure address, see [Secure page (HTTPS)](#secure-page-https).
- **Microphone blocked:** allow the microphone for the node's address in the browser's site settings, then reload the page. Some browsers keep the block until you reload.
- **The mic check hears nothing:** the wrong microphone may be chosen, or it is muted in the system's sound settings. Check the meter moves when you talk.
- **Choppy or robotic on the network:** the connection between the browser and the node is weak (Wi-Fi at the edge of its range, a busy mobile connection). Move closer to the router or use a cable.

#### Checking with Parrot

Parrot plays your voice back to you. It needs no network and no account, so it proves that the radio and the audio work.

1. On the Dashboard tap **Parrot** in the mode row. The tile shows the parrot running. (On **Settings, Sound, Levels**, **Switch to parrot** does the same.) If Parrot is not in the row, add it with **Edit modes**, **Add mode**.
2. Key your radio, say a few words and unkey.
3. A moment later you hear yourself. On an analog radio the **Codec** the parrot uses is picked on the tile (the Parrot tile has no **Connect** button) or with the gear, **Parrot settings**.
4. Press the power button on the tile (**Stop Parrot**) when you are done.

![Parrot](images/manual/mode-parrot.png)

> **On an MMDVM hat.** Parrot works in every MMDVM mode and needs no vocoder. It records your call and plays the same voice back (on DMR on the talkgroup and slot you used), after the **Playback delay (ms)** in Parrot's advanced settings (1 second by default). A recording is at most 60 seconds. Do not key up while the reply plays: it is ignored.

If you hear yourself clearly, the radio side is finished. Now choose a network.

#### Switching modes and dialing by DTMF

You can change the active mode, and tune or unlink its target, from the radio's own keypad. Key up, press `*`, then the digits, then press `#` or just unkey. For example, `*9004#` switches to YSF. A mode switch connects to the target that mode remembers, or keeps the target of a mode in the background (as a tap on the mode in the Dashboard's mode row does), and says the mode's name on the air. Anything the node does not recognize does nothing (the log says so).

The node reads the digits in this order:

1. **A mode's code** switches to that mode.
2. **The unlink code** (4000 by default) unlinks the active mode's link or target.
3. **A number** tunes that target in the **active** mode (there is no dial prefix). The numbers are the ones a DMR radio on an MMDVM hat dials (see [The DMR dial plan](#the-dmr-dial-plan)): an ASL or EchoLink node of up to 6 digits, a YSF or NXDN reflector or a P25 talkgroup of up to 5 digits, and an M17 reflector with 3 digits followed by a 2-digit module (01 is A), where the letters of a reflector name are keyed as on a phone keypad. On BrandMeister, TGIF, Beacon and DMR+ a talkgroup number tunes that talkgroup. That last form is for analog radios only: on a hat a DMR radio chooses the talkgroup itself.

| You key | What happens |
|---|---|
| `*9004#` | Switches to YSF |
| `*1997#` | Links ASL node 1997 (in ASL) |
| `*91#` | Tunes TG 91 (in BrandMeister, TGIF, Beacon or DMR+) |
| `*12345#` | Links YSF reflector 12345 (in YSF) |
| `*96702#` | Links M17-XOR module B (in M17) |
| `*4000#` | Unlinks the active mode |

A wrong code, a number the active mode does not dial (an ASL node with too few digits, for instance), a number in the Parrot or with no mode active, or an unfinished command does nothing. A new `*` starts over, and the digits are cleared when you unkey.

The codes are in the **Switch modes from the radio** card on **Settings, Radio, Dial plan**, which lists the **Mode code** of every mode. The defaults are the same as for the MMDVM hat: 9001 BrandMeister, 9002 TGIF, 9003 DMR+, 9004 YSF, 9005 NXDN, 9006 P25, 9007 M17, 9008 ASL, 9009 EchoLink, 9010 Beacon, 9999 Parrot. You can change them there. The unlink code is the dial plan's too (the default 4000 applies to an analog radio, since its field shows with a hat only). A mode code wins over a number that is the same.

After a mode switch the node says the mode's name when **Announce mode changes** is on. After a dial you hear where you linked ("linked to node 1 9 9 7", "linked to talkgroup 9 1"), and after an unlink you hear "unlinked", in the same voice (see [Mode announcements](#mode-announcements)). If **Announce mode changes** is off, or the clip cannot be played, there is no confirmation: look at the Dashboard tile. The node's log shows the digits it heard for each command, for example "audio: BM tuned to 3125 by DTMF *73125", so you can check what it decoded.

- **Wait before the first digit.** On a radio that uses a CTCSS tone, the node only hears you after the tone has opened its squelch. Pause about 300 ms (a third of a second) after you key up before you press `*`. Otherwise the first digit is lost.
- **Hold each key a moment.** A very short key press can be missed. Press each key for about a tenth of a second.
- **First word of the announcement cut?** The radio you listen on needs time to open its squelch after the node keys up. Battery save, dual watch, scan and a CTCSS tone squelch all add to it. Raise **Key-up delay** on **Settings, Radio, Timing** (500 ms by default, up to 1000 ms), or turn battery save, dual watch and scan off on that radio. The delay applies only when the node keys up from idle; network audio waits for it and is not lost.
- **A command never reaches the network.** Nothing before the first sound of your transmission is sent, and the audio is held back 40 ms so the `*` is caught before it goes out. Once the node hears the `*`, nothing you send is passed on until you press `#` or unkey. A transmission with no sound (a kerchunk) is not sent either. A `*` with no digits mutes the rest of that transmission. A command is at most 10 digits.
- **There is no PIN.** An analog radio sends no caller ID, so anyone who can key your receiver can switch the node and tune its targets. If your frequency is not private, turn off **Switch modes from the radio** in that card and press **Save**. With it off, no DTMF command works.

#### Where your transmissions go

On an analog radio the node cannot tell which talkgroup, reflector or node you mean, so a key-up always goes to the active mode's tuned target (D-Star is the exception: nothing is sent to it, see below). The target on the tile is where it goes (a talkgroup, reflector, node or station). When the mode is active but nothing is tuned, a key-up goes nowhere, and the node tells you (see below). With an MMDVM hat this does not apply (a DMR radio sends its own talkgroup), nor with the Parrot. The node never replies to the last call you heard: tune the target you want to talk on, from the web page or by DTMF.

**When nothing is linked** the tile flashes amber while you transmit and shows "Not linked, transmission was not sent". After you unkey, the node says the same sentence on the air. A node or station that connected to you counts as linked.

![The tile while you transmit with nothing linked](images/manual/not-linked.png)

- The voice follows the **Announce mode changes** setting (see [Mode announcements](#mode-announcements)). The tile flashes with the setting off too.
- You do not hear the voice after a key-up shorter than a second, a transmission with no sound, or a DTMF command, nor when part of your transmission did go out.
- After three such transmissions in a row the node stops saying it, so that two nodes on one frequency do not answer each other without end. It speaks again once something is linked, or after a minute without such a transmission. The tile keeps flashing.
- With D-Star active there is no warning, linked or not: the radio only plays D-Star calls, and what you transmit there goes nowhere (see [D-Star](#d-star)).

### MMDVM hat

An MMDVM hat is a digital radio board that plugs onto the Pi's GPIO header. A DMR handheld talks to the hat, and the hat talks to the network you chose. Setup is in **Settings, Radio**, on the pages **Interface** and **Channel**.

#### Hardware and connection

1. Fit the hat on the Pi's GPIO header with the Pi powered off, and attach its antenna (or a dummy load for the first tests).
2. Start the node and open **Settings, Radio, Interface**. In the **Radio interface** list choose **MMDVM hat** and press **Save**.
3. Open **Settings, Radio, Channel**. It now has a card named **MMDVM modem**. It shows the board, its firmware and whether it answers. The Pi normally uses its serial port for a text login screen and for Bluetooth, so the card has a **Prepare the Pi** button. Press it once. It frees the serial port for the hat. Restart the Pi if the card says a restart is needed.
4. **Reset modem** closes the serial port and opens it again. Use it if the hat stops answering.

![The MMDVM modem card](images/manual/mmdvm-modem.png)

The **Serial port** is `/dev/serial0` and the **Baud rate** is 115200 for nearly every hat; leave them alone.

#### MMDVM mode and transmit

![Settings, Radio, MMDVM hat settings](images/manual/mmdvm-hat.png)

- **MMDVM mode** (called **Hat mode** before 1.9.7): the kind of radio you use: **DMR**, **YSF**, **NXDN** or **P25**. The hat runs one of them at a time and both receives and transmits in it. Below it are the settings of that mode: the **NXDN RAN** (NXDN), the **P25 NAC (hex)** (P25, as your radio shows it, usually 293) and the mode's own receive offset (see "Receive offset" below). See [YSF, NXDN and P25 radios](#ysf-nxdn-and-p25-radios). **D-Star** is in the list too once **Experimental modes** is on.
- **Experimental modes** adds D-Star to **MMDVM mode**, for a D-Star radio. It is off by default. See [D-Star radios](#d-star-radios).
- **Timeslots** (on **Settings, Radio, Interface**, with the hat in DMR mode): **Simplex**, **Duplex** or **Split**; see "Timeslots: Simplex, Duplex or Split" below. The other MMDVM modes don't show it.
- **Transmit:** the hat sends network calls to your radio, in every MMDVM mode, once the station callsign and DMR ID and the receive and transmit frequencies are set. **RF power** 0 makes the hat listen only; empty is 100. After a backup is restored the hat only listens until you check the frequencies and press **Save** on **Settings, Radio, Channel**; the modem card says so. The modem card also says why a hat is not transmitting. Test into a dummy load at low power first, and only transmit where your license allows.
- **Source ID on the air for non-DMR callers** (hat in DMR mode only): the source ID a bridged caller with no DMR ID of their own carries to your radio: **My station ID** (the default) or **0 (none)**. Some radios show 0 or a blank, so test it on your radio. Saved with **Save** on that page; the setting itself is `station.fallbackId`.
- **CW ID on the hat:** off by default; applies at once. The modem sends your callsign in Morse after the hat transmits, within the station ID interval (10 minutes if none is set), in a quiet moment and never in the middle of a call, and once more when activity ends. A DMR radio does not decode it; it is for station identification. It does not follow the analog **Identify the station** switch, and only runs while the hat transmits (see **Transmit**). **CW ID level** (shown while the switch is on; 0 to 100 percent, default 50) sets the Morse tone's level; saving a change reopens the modem.
- **Advanced timing** (open it under the hat settings; both apply at once, without a restart):
  - **Gap between calls (ms):** 300 by default, 0 to 2000 in steps of 50. The pause before a call that waits behind another one on the same slot. Some radios keep the previous caller on screen without it.
  - **Radio delay (ms):** 500 by default, 0 to 3000 in steps of 50. How long your radio takes to play audio it receives; **Now calling** waits that long after the hat's audio ends. Raise it if Now calling clears before the audio ends.

#### Timeslots: Simplex, Duplex or Split

With an MMDVM hat in DMR mode, **Settings, Radio, Interface** has a **Timeslots** choice under the hat picker. Press **Save** on that page and confirm.

- **Simplex:** one timeslot (slot 2), any band. Use it for a hat with one radio chip.
- **Duplex:** both timeslots, one mode. Needs a dual-chip hat and takes UHF only. This is the default for a dual-chip hat, and for a hat the node can't identify.
- **ESSID:** in **Settings, Station, Callsign and ID**, next to the DMR ID, there is an **ESSID** field, 01 to 99 or empty (the default), shared by every DMR mode and used for every login whatever the Timeslots setting. The DMR ID times 100 plus the ESSID is the hotspot ID the networks see; empty uses the plain DMR ID. Older configs are converted when loaded: BrandMeister's ESSID wins, else TGIF's, then DMR+'s. When TGIF or BrandMeister stops, **nodespot** unlinks the hotspot: a call to 4000 for TGIF, and for BrandMeister either a drop of the dynamic talkgroups through the API (with a BrandMeister API key) or, without a key, the same call to 4000. Both are also done at login on a slot with nothing to tune. BrandMeister statics are not touched by that, but they follow the login type (see [BrandMeister](#dmr-brandmeister-tgif-and-dmr-other-master)): switching to or from Split moves them between the timeslots and the simplex slot when an API key is set.
- **Same network twice:** in Split two modes on the same DMR network at once (BrandMeister on TS1 and DMR+ pointed at a BrandMeister master on TS2) would share one login ID, so the second one is refused with a message naming the first. Stop it first, or use a mode on another network.
- **Split:** a different mode on each timeslot. Each network sees a simplex hotspot, so a network such as BrandMeister and another mode can be on the air at once. One mode can't be on both timeslots.

In Duplex one mode runs, with one target per timeslot. While a DMR mode runs on both slots the **Dashboard** shows one tile for each timeslot (stacked on a phone, side by side on a wide screen). Each tile shows its own slot: the call timer while someone talks on it, the talkgroup with its name and its state (for example "91" over "Worldwide · receiving", "Worldwide · hang 14 min", or "91, 93" over "Static" with nobody talking; or "Not connected"), its own talker (or the last call heard on the slot; empty when nobody was heard, or after the slot moved to another talkgroup or mode), a red **✕** that disconnects only that slot, and the favorites stored on that slot, with the one that is linked now highlighted. At most one call is live at a time. The mode name on either tile changes the one mode of both slots, and **Stop** on either tile stops it. A mode that uses only one slot, such as YSF, gets a single tile.

When the node finds a hat with one radio chip, the choice starts on **Simplex** (unless you saved another one), and **Duplex** and **Split** are greyed out with the note "This hat has one radio chip: simplex only."

A duplex hat hears a handheld only while it transmits. While the hat does not transmit (**RF power** 0, or after a restore until you press **Save**), the node listens in simplex on slot 2, whatever the choice.

Switching disconnects every mode, so Save asks you to confirm. Then pick the modes again. A configuration saved in Split can't be loaded by older versions.

In Split:

- The **Dashboard** shows the status line on top and two tiles below it, one for each timeslot (stacked on a phone, side by side on a wide screen). The tile of a timeslot that runs BrandMeister shows its static talkgroups and, for a tuned talkgroup (a static too, which stays static), a Disconnect (X) button. **Connect** on each tile opens the tuner for that slot; a mode running on the other slot is disabled there, and so are its pinned favorites. **Stop** on a tile stops only that timeslot's mode ("Nothing runs on TS1"). Each tile shows its own call timer, so the red **Now calling** bar is hidden on the Dashboard (it stays on the other pages).
- Set your radio's channel to the timeslot of the mode you want. Turn dual watch off if you want to hear only one slot.
- A favorite whose mode is already running goes to the timeslot it is on. Otherwise it asks which timeslot to use, for example **TS1 (empty)** or **TS2 (now BrandMeister)**; the other timeslot keeps running. **Connect** in the tuner and a tap on a mode in the mode row ask the same way, unless the tuner was opened from a slot's tile.
- **Last heard** shows the network of each call.
- A schedule has a **Timeslot**. Schedules saved before Split use TS2. A manual connect or disconnect does what **Manual action** says in Schedules, as in Duplex: pausing is global, and **Cancel** cancels only the windows of its own timeslot.
- A dial plan mode code changes only the timeslot you dialed it on. If that mode is already running on the other timeslot, it moves to the one you dialed and the other goes idle.

#### Timeslot, color code and frequencies

- **Receive frequency** and **Transmit frequency (MHz):** the channel of your hotspot. A simplex hat uses the same frequency for both. **nodespot** refuses frequencies outside the allowed bands. Set the receive frequency first; with it empty the node does not listen.
- **Color code:** 0 to 15, default 1. The radio's channel must use the same color code as the hat, or the hat ignores the radio.
- **Timeslot:** on a simplex hat, calls go out on **TS2** unless the mode's **Timeslot** setting says TS1. This is the convention for hotspots, so set your radio's hotspot channel to slot 2. On a duplex hat a mode on one slot (its **Timeslot** setting, a DMR network set to **TS1 only** or **TS2 only** with **Timeslots**, or Beacon, whose server takes TS2 only) hears your radio on either slot, and answers on the slot you last used, so the radio channel can be on TS1 or TS2. One call is heard at a time: a second radio call on the other slot is ignored. The Timeslot setting is in each mode's settings under **Advanced**.
- **RF power (%):** default 100. For the first test, set a low value such as 5.
- **Receive offset (Hz):** trims the frequency error between the hat and your radio. A radio can be off by another amount in each mode, so each MMDVM mode has its own, next to **MMDVM mode**: **DMR receive offset (Hz)**, **YSF receive offset (Hz)** and so on. Empty is 0. The receive tuner finds it (see [Calibration](#calibration) below), except in D-Star mode, where you set it by hand. It does not change the transmit frequency: the hat transmits exactly on the **Transmit frequency**.

> **Updating from 1.7.** The **Receive offset** you had is now the receive offset of every MMDVM mode. If a YSF, NXDN or P25 radio is not heard well, run the receive tuner in that mode. The **Transmit offset** is gone: if you had set one, the hat's transmit frequency moves by that amount.

In the codeplug of your DMR radio, create a hotspot channel with the hat's frequency, the same color code and the slot above. Add a receive group list with the talkgroups you use, and talkgroup 9990 (BrandMeister's echo test) for a first test on the network. To test the node alone, use the node's own Parrot mode (code 9999): it plays you back on any talkgroup.

#### YSF, NXDN and P25 radios

With a YSF, NXDN or P25 radio, set **MMDVM mode** to its kind. These modes run in simplex and need no timeslot or color code.

- **YSF:** tried on the air with one radio.
- **NXDN:** the narrow kind only, 6.25 kHz (4800 bit/s); set the radio to it. The **NXDN RAN** must match the radio's; 0 is the default. Tried on the air with one radio, in both directions.
- **P25:** the **P25 NAC (hex)** must match the radio's; 293 is the default, and F7E receives any NAC. Tried on the air with one radio.

**If the hat shows nothing when you key up** although the RAN or NAC is right, the radio is probably too far off frequency in that mode. If the radio has a transmit offset setting for the mode, correct it there. If not, run the receive tuner below in that mode: it searches up to 1000 Hz each way and finds the mode's own receive offset. Don't correct both.

**What you can reach.** Every mode except D-Star:

| Mode | Hat in YSF mode | Hat in NXDN mode | Hat in P25 mode |
| --- | --- | --- | --- |
| BrandMeister, TGIF, Beacon, DMR+ | yes | yes | needs the vocoder |
| YSF | yes | yes | needs the vocoder |
| NXDN | yes | yes | needs the vocoder |
| P25 | needs the vocoder | needs the vocoder | yes |
| M17 | needs the vocoder | needs the vocoder | yes |
| ASL, EchoLink | needs the vocoder | needs the vocoder | yes |

See [Vocoders](#vocoders). Where the two voice formats differ, the voice is converted and loses some quality. DMR networks were tried on the air with the hat in YSF mode; with the hat in NXDN or P25 mode the other modes were not.

**Dialing from the radio.** An NXDN or P25 radio links a target with a group call to its number, as a DMR radio does (see [The DMR dial plan](#the-dmr-dial-plan)); a group call to the unlink talkgroup (4000) unlinks. It cannot switch modes: use the web app or a schedule. NXDN and P25 talkgroups end at 65535; a call on a larger one arrives on the talk-through talkgroup (7), and you answer on that. An NXDN radio's calls on a DMR network go out on the talkgroup you dialed, and link nothing.

**Wires-X (YSF).** A YSF radio links with its Wires-X menu; the node answers it. Open Wires-X on the radio and pick a room from the list, or enter a five-digit room number:

- a mode's code (`09001` BrandMeister, `09004` YSF and so on, the same codes as in the dial plan) switches to that mode. Only a radio with your station's callsign, or with the callsign of a DMR ID in **Also allowed to switch**, may do this;
- `04000`, or **Disconnect** on the radio, unlinks;
- any other number links that reflector, talkgroup or node in the active mode.

The radio's room list has the favorites of the active mode first, then the modes, then the mode's own list. A favorite with a number over 99999 gets a room number from 80000 up, shown in the list, and so does a favorite with a [DG-ID](#ysf). The settings are in the **Wires-X dial plan** card on **Settings, Radio, Dial plan**, which is there in YSF mode in place of the DMR dial plan.

![The Wires-X dial plan card with the hat in YSF mode](images/manual/wiresx-card.png)

**Not linked (YSF).** When you transmit with nothing linked, the Dashboard tile turns amber and, with the vocoder installed, the node says "Not linked, transmission was not sent" about 1.5 seconds after you unkey.

#### Calibration

Hat crystals drift. If your handheld breaks up on the hat, or the hat often misses the start of a call, tune the receive offset with the **receive tuner** on **Settings, Radio, Channel**, in the **MMDVM modem** card. It tunes the MMDVM mode that is saved, with a handheld of that kind, so do it once for each mode you use: to tune another mode, choose it in **MMDVM mode** and press **Save** first. In YSF, NXDN and P25 the tuner was tested only in simulation, not yet on the air.

Put your handheld on the hat's channel, as the tuner shows it: the hat's receive frequency, with its color code (DMR) or NAC (P25). A YSF radio can use any DG-ID, and an NXDN radio any RAN.

1. Press **Start receive tuner** and confirm. The node restarts into the tuner, which takes a few seconds. While it tunes, the hat only listens (it never transmits) and the modes do not use it.
2. When the tuner says so, key up the handheld near the hat and hold PTT until it says **Done, release PTT**, about 50 seconds. You don't need to talk. The tuner tries 21 offsets (in DMR from -500 to +500 Hz in 50 Hz steps, in YSF, NXDN and P25 from -1000 to +1000 Hz in 100 Hz steps) and plots the bit errors at each one; the progress bar shows how far it is. An offset that is too far off decodes nothing and shows as **×** on the chart. If your radio's timeout timer stops the transmission, or you let go, the tuner waits: key up again and it carries on where it was.
3. At the end it suggests an offset, the middle of the range where the errors were lowest. Press **Save** to keep it; the node restarts and uses it. It is saved as the receive offset of the mode you tuned; the other modes keep theirs. **Search again** runs the same search again; **Close without saving** leaves the offset as it was. The tuner closes by itself after 15 minutes without saving.

![The receive tuner with its result](images/manual/mmdvm-rxtune.png)

If the tuner says every offset was equally good, the offset you have is fine. If it says the good range reaches the end of the search, the best offset may lie beyond it: use the command line below to look further.

The same measurement is on the command line, for a Pi without the web app or for manual tuning with keys:

```sh
sudo nodespot-node calibrate
```

It asks to stop the node while it runs and shows the live bit errors while you change the offset with the keys (`-sweep` steps through offsets, one key-up each). Like the tuner it measures the MMDVM mode that is saved, and saves that mode's offset. It only listens; it never transmits.

#### Signal quality (BER and loss)

With the hat in DMR mode the node measures how well the hat hears each radio, like Pi-Star does (in the other MMDVM modes only the receive tuner measures it):

- **BER** (bit error rate) is the share of bits the radio's error correction had to fix. Under 1 % is good; a few percent is audible; above that the audio breaks up.
- **Loss** is the share of voice bursts that were missing or too damaged to use.

You see them in four places:

- **On the tile**, at the right of the call (where **Log QSO** is for network calls), while you or another station transmits to the hat. They update about once a second.
- **In Last heard**, under each call the hat heard.
- **In the node log**, one line at the end of each call, such as "RF call from N0CALL to TG 91: 4.2 s, BER 0.8 %, loss 0.0 %".
- **On the MMDVM modem card**, as **Last RF call**.

![The live BER of your own transmission on the tile](images/manual/mmdvm-ber.png)

A high BER from a handheld near the hat usually means the **DMR receive offset** is off: run the receive tuner. Network calls have no BER: the hat only measures what it receives on the air.

#### The vocoder on a hat

DMR carries voice in a format called AMBE. When the hat is on DMR and you use BrandMeister, TGIF or DMR+, the voice goes straight through and needs no vocoder. A mode that carries ordinary audio needs a [vocoder](#vocoders) to turn the radio's AMBE into audio and back: **ASL**, **EchoLink**, **P25** and **M17**. Until the node has one, no voice passes between your radio and those modes; their settings say **Needs a vocoder** and have the button that installs it. For the other MMDVM modes see the table in [YSF, NXDN and P25 radios](#ysf-nxdn-and-p25-radios).

#### The DMR dial plan

A DMR radio changes the node's mode and target by dialing. The numbers are in the **DMR dial plan** card on **Settings, Radio, Dial plan** (it appears when the hat is on DMR; in YSF mode the **Wires-X dial plan** card is there instead).

![The DMR dial plan card](images/manual/dialplan-card.png)

**Switch mode with a private call.** Make a DMR **private call** (not a group call) from your radio to a mode's code. The node makes that mode the active one, the same as a tap on it in the Dashboard's mode row, and connects to the target the mode remembers. The default codes are:

| Mode | Code |
| --- | --- |
| BrandMeister | 9001 |
| TGIF | 9002 |
| DMR+ | 9003 |
| YSF | 9004 |
| NXDN | 9005 |
| P25 | 9006 |
| M17 | 9007 |
| ASL | 9008 |
| EchoLink | 9009 |
| Beacon | 9010 |
| Parrot | 9999 |

You can change a code in the card. A mode that is already active is left alone.

**Confirmation.** The node answers every switch with a short private call from the code back to your radio, on the slot you used, so your radio shows the code. It is silent unless **Announce mode changes** is on; then you hear the mode's name (see [Mode announcements](#mode-announcements)).

**Who may switch.** The station's own DMR ID may always switch. To allow other radios, type their DMR IDs in **Also allowed to switch**, separated by commas or spaces. A private call from any other ID is ignored. To stop switching from the radio altogether, turn off **Switch modes from the radio** and press **Save**.

**Dial a reflector or node.** For YSF, NXDN, P25, M17, ASL and EchoLink, make a normal **group call** to the number itself. The hint on each mode's row shows an example. For instance:

| You want | Group call to |
| --- | --- |
| ASL node 1997 | `1997` |
| EchoLink node 123456 | `123456` |
| A YSF or NXDN reflector, number 12345 | `12345` |
| A P25 talkgroup, number 10100 | `10100` |
| M17 reflector M17-123, module B | `12302` (123, then the module as two digits: 01 is A, 02 is B) |
| M17 reflector M17-XOR, module B | `96702` (letters dial as on a phone keypad: X is 9, O is 6, R is 7) |

There is no dial prefix. A group call to a number links that target (unless it is already linked) and talks on it. The one exception is the **Talk-through talkgroup** (7 by default, set in the dial plan card, 0 turns it off): a group call to it talks on whatever is linked now, whether you linked it from the radio or the web app, and never relinks. Link a target in the web app, then key up on any channel set to TG 7 and talk. With nothing linked the call is not passed on and the log says so. With it off, TG 7 is an ordinary number. A group call to 4000 links reflector, node or talkgroup 4000 like any other number. A YSF or NXDN reflector must be in the mode's list (see **Host lists**). An ASL node of seven digits cannot be dialed; link it in the web app. M17 has no number 4000 (the module would be 00), so it is refused. A number the mode cannot dial is refused and the log says why; the call is not passed on. An M17 code with letters is matched against the known reflector names; if two share a code (M17-ABC and M17-BAC are both 222), the node says so, links neither, and you link that one from the web app (see [Known issues](KNOWN_ISSUES.md)).

**Calls from the network.** Whatever is linked, whether you linked it from the radio or the web app, its calls reach your radio as group calls on the linked number: YSF or NXDN reflector 12345 arrives on TG 12345, ASL node 1997 on TG 1997, an EchoLink station on its node number (also when you linked it by callsign or conference name), and M17-123 module B on TG 12302. This holds from the first call after linking. Set your radio's receive group list to the numbers you use. A target with no number of its own (a name-only reflector) or one that does not fit in 24 bits is heard on **TG 99**; reply on TG 99 to talk on it.

**Talk-through.** In YSF, NXDN, P25, M17, ASL and EchoLink, a group call to the **Talk-through talkgroup** (default **7**) talks on whatever is linked now without relinking. It cannot be the same number as the unlink talkgroup. In BrandMeister, TGIF and DMR+ it has no special meaning: TG 7 tunes talkgroup 7 there.

**Unlink.** In YSF, NXDN, P25, M17, ASL and EchoLink only a **private call** to the **Unlink talkgroup** (default **4000**) drops the current link; a group call to it is an ordinary number. In BrandMeister, TGIF and DMR+ both a group call and a private call to it unlink. One number serves every mode.

Saving the card takes effect at once; you do not restart the node.

### Status display (OLED or Nextion)

A small screen can show the node's state: a 128x64 I2C OLED (the little screen on many MMDVM hats) or a Nextion serial touch screen. When idle it shows your callsign, the time, the mode and the node's IP address; during a call, the caller's callsign, name and place, the talkgroup or link, and whether the call comes from the radio or the network. The settings are on **Settings, Radio, Display**. The Nextion screen has not been tested on hardware yet; the card says so. Wiring and the details of each layout are in `docs/DISPLAY.md`.

![Settings, Radio, Display: a Nextion screen](images/manual/display-card.png)

1. Turn on **Use the display** (off by default) and pick the **Kind of display**.
2. **OLED:** pick the **Chip**, SSD1306 (0.96") or SH1106 (1.3"); if the picture is shifted or garbled, switch the chip. **Address** is 0x3c on most screens (0x3d on some) and the **I2C bus** is 1. **Prepare I2C** turns on the Pi's I2C bus; the Pi needs one reboot after it (the card says so). **Brightness**, **Rotate 180 degrees** and **Invert** set the picture. **Idle after (minutes)** and **Then** dim or blank the screen after a quiet time (0 keeps it as it is); a call wakes it.
3. **Nextion:** flash a layout on the screen first (a `.tft` file on a microSD card; **nodespot** ships none, the layouts are in the MMDVM-Display project on GitHub). Then set:
   - **Port:** `modem` sends through the MMDVM hat's own Nextion header; otherwise a serial port of the Pi or a USB serial adapter, such as `/dev/ttyAMA0` or `/dev/ttyUSB0`. It must not be the MMDVM modem's own port or the SA818's port: saving is refused then.
   - **Speed (baud):** 9600 unless the layout was made for another speed. With the **ON7LDS L3 HS** layout it is fixed at 115200 (on the `modem` port the hat's own speed applies).
   - The **layout** you flashed is picked in the **Nextion pages** card below (see **Nextion pages**).
   - **Brightness** during a call and **Idle brightness** while nothing happens (0 to 100).
   - **Listening hang (seconds):** when a call ends, the screen shows "Listening" in the call's box for this long (20 s by default, 1 to 600) before the idle page, as hotspot software does. The layout's own scripts (last heard lines, flags) act on it. It only changes the screen and never keys the radio.
   - **Show the date and time when idle.**
4. Press **Save**. The change applies at once. **Show test message** (Nextion) or **Show test pattern** (OLED) shows a test for about 10 seconds; the display must be on and saved first. **Discard** drops unsaved changes.

**In Split** (each timeslot of a duplex hat with its own mode) the display shows the calls of both timeslots; when both have one, the one that started last. The OLED has the timeslot at the top, `S1` or `S2`. The idle page names the mode on TS2.

**Who the caller is.** A DMR call usually carries only a DMR ID, and an NXDN call only an NXDN ID: the display looks them up in the radioid.net lists the web app downloads (see [Caller names](#caller-names)), as **Now calling** does. A caller those lists do not know (most YSF, P25, M17 and EchoLink callers) gets the name and place from the hamdb.org answers the web app keeps, when **Look up callsigns on hamdb.org** is on. An AllStar call shows the keyed node's callsign, with its description and location as the name and place; the destination is the node number. An EchoLink link (`-L`), repeater (`-R`) or conference is not named after its owner, since whoever talks through it is someone else. On a Nextion screen each text is sent whole (up to 64 characters), and the layout's box cuts it at its own length, so a longer or two-line box shows more.

**Nextion pages.** The **Nextion pages** card, under the display card, picks the layout and says which page of it each mode's calls go to and which text box gets each field of the call.

- **Layout** at the top of the card: the one you flashed, by its Pi-Star name. **G4KLX** is the standard layout. **ON7LDS L2** also shows the caller's name. **ON7LDS L3** is for DIY screens: the caller's details and the status numbers their scripts use. **ON7LDS L3 HS** is L3 at 115200 baud. **N5NZZ** is an L3 screen with its own boxes (on DMR the caller in `t2`, or `t0` on TS1, and no box for the callsign alone; on D-Star, YSF, P25, NXDN and M17 the caller in `t0`, the destination in `t1`, and the first name, city, state and country in `t2` to `t5`).
- The boxes below default to the chosen layout's. Picking another layout puts its defaults in; nothing is saved until you press **Save**, which saves the layout and the boxes together. You only change boxes for a layout of your own or one that differs from the stock ones.

![The Nextion pages card, DMR](images/manual/nextion-pages.png)

- The row of buttons picks the mode: D-Star, DMR, YSF, P25, NXDN, M17, AllStar, EchoLink and **Other modes** (the echo test and anything else). A dot marks a mode changed from the defaults, and a red button a mode with a problem.
- For the mode, set the **page** and the box of each field, in groups: **Caller** (the caller line such as "N N0CALL", the callsign, the name, the first name), **Address** (the address on one line, or the city, state, country and its three letter code apart) and **Call** (the destination, the talk group name, the mode's name and the talker alias, "N N0CALL Pat").
- The **destination** is always the talkgroup, reflector or node itself, such as `TG91` or `M17-XXX C`. The **talk group name** is its name, on any mode: your favorite's name if it is a favorite, otherwise the one in the downloaded lists. Only the DMR page of the L3 and N5NZZ layouts has a box for it by default.
- With a duplex hat, DMR has a section for each timeslot, **TS1** and **TS2**. A simplex hat uses only TS2, so there is no TS1 section. TS1 has a box for each field except the mode's name. The L3 and N5NZZ layouts fill them in:

  | Field | TS1 | TS2 |
  | --- | --- | --- |
  | Caller line | `t0` | `t2` |
  | First name | `t19` | `t14` |
  | City | `t20` | `t15` |
  | State | `t21` | `t16` |
  | Country | `t22` | `t17` |
  | Country code | `t200` | `t202` |
  | Destination | `t1` | `t3` |
  | Talk group name | `t10` | `t11` |
  | Talker alias | `t8` | `t9` |

  A TS1 callsign, name, address, city, state, country, country code or talk group name box left empty uses the TS2 box, and with no TS1 caller line box a TS1 call uses the TS2 boxes for everything. If you changed the DMR boxes before, press **Reset** on DMR to get these.
- **N5NZZ in Split:** calls of every mode go to the DMR page, in the boxes of the timeslot the mode is on. The pages of the other modes are not used until Split is off. The other layouts keep a page per mode.
- Leave a box empty when the page has none; only the page and the caller line box are required. A layout without the `M17`, `ASL` and `ECL` pages can send those modes to another page, such as `YSF`.
- Each mode has its own **Reset**, and **Reset to defaults** resets them all. Press **Save**; the change applies at once. A box name the screen cannot take, or one box used for two fields, is refused with the reason.

### Caller names

**Now calling**, the status display and the QSO log name a caller from two lists **nodespot** downloads from radioid.net: one of DMR IDs and one of NXDN IDs. They are on **Settings, Station, Caller lookup**.

![Settings, Station, Caller lookup: the radioid.net user list](images/manual/userlist.png)

- The switch of the **radioid.net user list** card turns both lists on or off (on by default). Off, a DMR or NXDN caller that sends only its ID shows as that number.
- A list that is not on the node yet is downloaded as soon as **nodespot** starts or the switch is turned on; if that fails it is tried again a few minutes later. After that both lists are checked once a day.
- The card shows how many **DMR IDs** and **NXDN IDs** the lists hold and when they were last updated. **Download now** fetches both at once.
- **Look up callsigns on hamdb.org** names the YSF, P25, M17 and EchoLink callers the radioid.net lists do not know; see the note on the card about what it sends.

## The modes

**nodespot** has one radio and works in **one active mode at a time**: ASL, EchoLink, BrandMeister, TGIF, Beacon, DMR (other master), YSF, P25, NXDN, M17, D-Star or Parrot. Whatever mode is active, its audio goes out on the radio (on an MMDVM hat, every mode except D-Star). Networks are never bridged to each other.

**Background modes.** A mode you switch away from is not stopped: it stays connected to its target in the **background**, so you can see where the action is. Only the active mode plays audio, goes out on the radio, takes push-to-talk and uses the vocoder; the voice of a background mode is dropped without being decoded. Its chip in the mode row has a green status dot, which pulses red while someone talks on it, and its calls are listed in **Last heard** with the mode's name. A tap on the chip makes it the active mode again, still linked (it does not dial its target again, and neither does a tap on a pin or favorite of the target a mode is already linked to); if a call is going on there, you hear it from that moment. To turn a mode off, make it active and press the power button on the tile: the first mode in the row that runs in the background then becomes the active mode, still linked (with none, no mode is active). Removing the active mode in **Edit modes** does the same, and removing a mode that runs in the background stops it (a mode that is not in the row never runs in the background). After an upgrade only the active mode is on; the others join the background once you have switched to them and away. After a restart every background mode connects again and the active mode becomes active again. **Parrot** always stops when you switch away from it. In **Split** timeslots there are no background modes: a switch stops the old mode as before. To turn background modes off, go to **Settings, Radio, Interface** and switch off **Keep modes running in the background**, then press **Save**: the node then runs one mode at a time, as before 1.6.0. Switching stops the old mode, saving the setting stops every background mode, and none start at boot. Connecting a mode in the background keeps its login on the network: two modes on the same DMR network with the same hotspot ID will fight over it, and a talkgroup a network drops after a while without traffic is dropped in the background too.

**DMR+ connections.** DMR+ is a list of connections you name yourself. On the Dashboard press **Edit modes** in the mode row, then **+ Add mode** and one of the three connection entries: **DMR+ connection** (start from *DMR+ IPSC2* or *Custom* and fill in the master), **FreeSTAR connection** or **IPSC3 connection** (pick the server, see [IPSC3 servers](#dmr-brandmeister-tgif-and-dmr-other-master)), and give it a name (for example "Home DMR+"; left empty, the preset's name is used). Each connection is its own mode with its own password, options, static talkgroups and favorites, and appears on the Dashboard, in mode switching and in the dial plan (the first keeps 9003, new ones get 9011 and up). For FreeSTAR (FreeDMR / SystemX **Options format**), static talkgroups work through the Talkgroups list or `TS1=`/`TS2=` in the options; FreeSTAR Selfcare passwords (`PASS=`) are not supported. Open a connection's settings to **Rename** it. Removing a connection from the row (X, then **Remove and clear settings**) deletes it with its favorites and disables its schedules; plain **Remove** only takes it off the row. BrandMeister, TGIF and Beacon stay single modes.

The Dashboard's **mode row** has a button for each mode you added; the running one is highlighted, a mode in the background has a green dot, and a mode's dot pulses red while it transmits (a background mode's during a call). A mode that is on and connected but has nothing to listen to (no target tuned and no static talkgroups) has a pale green dot. A tap on a button switches to that mode. A mode marked **Set up** still needs its settings (a tap opens them). A mode marked **Needs vocoder** needs a [vocoder](#vocoders). **Now calling** shows only the callers of the active mode (calls heard on a background mode are in **Last heard**). On an MMDVM hat, **Now calling** and **Last heard** show the callsign of your radio, marked "via RF", when you talk. The last cell, the blue **✎ Edit modes** button, opens the Modes popup.

#### Adding and removing modes

The row lists only the modes you added, so it holds what you use. On a new node it is empty: the Dashboard shows "No modes yet" and a blue **+ Add mode** button, and the tile says "No modes yet. Add one in the mode row above."

![A new node: the mode row is empty](images/manual/modes-empty.png)

Press **+ Add mode**. The list holds the modes that are not in the row yet (a mode that still needs its settings says **Set up**) and, at the end, **DMR+ connection**, **FreeSTAR connection** and **IPSC3 connection**, each for another DMR+ login (see **DMR+ connections** above). Pick one: it joins the row and its settings popup opens right away (a connection asks for its preset and name first).

![Add mode](images/manual/modes-add.png)

Once the row has modes, **✎ Edit modes** opens the **Modes** popup, one row per mode:

- the **handle** at the left: drag a mode to put the modes in your own order (or focus the handle and press an arrow key). The order is saved as soon as you drop, and it is used in the mode row, the Dashboard's mode switch and the favorite and schedule mode pickers. Modes you never moved follow the ordered ones in the built-in order;
- the status dot and the name;
- the **gear**: the mode's settings popup, opened on top of the Modes popup (closing it returns to the list);
- the **X**: takes the mode off the row. It asks first. **Remove** keeps the mode's settings, favorites and schedules (add it again any time with **+ Add mode**). **Remove and clear settings** also resets the mode to its defaults: saved settings, passwords and the remembered target are deleted (for a DMR+ connection the button reads **Delete connection** and the connection is deleted). If the mode is running, the dialog says so and removing it stops it. A mode that was never set up shows a gear and "Set up" on its chip; tap it to open its settings. Pinned favorites of a mode that is not in the row are hidden and come back when you add the mode again.

**+ Add mode** and **Close** are at the bottom.

![The Modes popup](images/manual/modes-popup.png)

On a phone the mode row is a grid of three columns (see the picture under [First-run setup](#set-up-your-station)) and the Modes popup fills the screen:

![The Modes popup on a phone](images/manual/modes-phone.png)

A mode that is not in the row can still be the active mode (a schedule, the radio's keypad or a DMR private call can switch to it), and the row then shows it until it stops. Taking a mode off the row hides nothing else: there is no separate hide setting.

#### Setting up a mode

The settings popup is a wide dialog (a full-screen sheet on a phone). Its **Save** button reads **Close** until you change something. You can open it from the Modes popup (the gear), from the gear on the mode's tile, by tapping a mode that is **Set up**, or from a notice such as a mode error (**Fix**). An old `#/connections?mode=…` link opens the Dashboard with the popup.

![ASL settings, the settings popup](images/manual/mode-asl-settings.png)

For every mode the steps are the same:

1. Add the mode to the row if it is not there (**+ Add mode**); its settings open at once. Otherwise open them with **Edit modes** and the mode's gear.
2. In the settings popup, fill in the fields and press **Save**.
3. On the **Dashboard**, tap the mode's button in the mode row (this starts it), then press **Connect** on the tile. Type or search for a target and press **Connect**, or press a favorite or a row of the list. On a computer your favorites also show as large buttons on the tile: press one to connect.
4. To leave, press the **X** next to the target on the tile, or **Disconnect** in the tuner (in the linked row's **⋯** menu). The power button on the tile (**Stop**) turns the mode off: a mode running in the background becomes active (the first in the row), otherwise no mode is active and the radio goes idle.

The node remembers the last target of each mode. After a restart it reconnects there, unless you disconnected on purpose. **Reconnect** connects to the last target again.

### Vocoders

BrandMeister, TGIF, Beacon, DMR (other master), YSF and NXDN carry voice in a format called AMBE. A **vocoder** turns it into sound and back. On an analog radio these modes need one to be heard and to talk. On an MMDVM hat the radio's own mode does not, but **Listen** in the browser, the leveler and the bridges between modes do (see [The vocoder on a hat](#the-vocoder-on-a-hat)). P25, M17 and D-Star are built in and need nothing; an AMBE chip, if you use one, also does D-Star.

Choose the vocoder on **Settings, AMBE, Vocoders**, then press **Save**:

- **Software** runs on this computer. It needs the 64-bit system.
- **USB stick**: a stick with a DVSI AMBE-3000 chip, such as a ThumbDV, a DV3000U or a DVstick, plugged into this computer.
- **AMBE server**: the stick or software of another **nodespot** on your network, or any other AMBE server.
- **None**: the node never suggests a vocoder. What needs one stays silent.

![Settings, AMBE, Vocoders, with two sticks plugged in](images/manual/vocoders.png)

#### The software vocoder

It is not installed at first. The page has an **Install** button, and so has every place that needs a vocoder: the mode's settings, the Dashboard and the **Listen** button. The install needs an internet connection and can take a few minutes. You do it once.

While the active mode has no vocoder, the Dashboard says so, for example "No voice on BrandMeister: the AMBE vocoder is not installed." Press **Install** there. If you close the notice with **X**, the **Listen** button keeps its [warning](#the-vocoder-warning). With an analog radio (a SHARI, for example) the node still transmits when a call comes in, but you hear no voice. With a DMR radio on an MMDVM hat the notice comes for the modes that reach the radio through the vocoder: "No voice between your radio and ASL", and the same for EchoLink, P25 and M17.

![The Dashboard says that BrandMeister has no voice without the vocoder](images/manual/vocoder-missing.png)

You can also install it together with **nodespot**: `curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_VOCODER=1 sh`.

#### A USB stick

Plug the stick in and open the Vocoders page: the stick is in the list. Choose it and press **Save**. **nodespot** finds the stick's speed by itself. The page shows **Ready**, **In use**, or what is wrong. A stick that you unplug and plug back in works again without a restart.

A stick on a serial port that does not look like one is under **Advanced**, **Stick on another serial port**. The ports your radio uses are not offered.

While a chip codes a call, the mode's tile on the Dashboard shows a green USB stick at its top right, also when the stick is on another computer.

![The green USB stick on the tile: a chip codes this D-Star call](images/manual/tile-stick.png)

#### An AMBE server on another computer

One stick can serve all the nodes in the house, for one call at a time.

1. On the computer with the stick, open **Settings, AMBE, Vocoders**. The line **Other nodes can use this one as their AMBE server** shows the address to use, for example `hotspot.local:2461`. It is one that this node does not use itself, if there is one. To leave a node's only stick to the others, choose something else for the node, such as **Software**, and add the stick under **Advanced**.
2. On the other node, choose **AMBE server**, enter that address and press **Save**. The page says **Connected** and the name of the chip.

An address without a port means port 2460. An AMBE server of another kind works too.

Other programs that use an AMBE server, such as Analog_Bridge, can use the stick or **Software** as well. Both do DMR, YSF, NXDN and D-Star; **Software** does D-Star from version 1.9.8.

Some programs, like older Analog_Bridge versions, accept only an AMBE3000R chip. So for a stick with the newer AMBE3000F chip, **Report as AMBE3000R** under **Advanced** is on by default; turn it off if a program should see the chip's own name.

A vocoder works for one node at a time. When that node has been quiet for 10 seconds, another one can have it; the time is under **Advanced**.

Use a network cable if you can. Every 20 milliseconds of voice goes to the server and back. On weak Wi-Fi some of it comes too late, and you hear short dropouts.

#### A vocoder for each timeslot

A vocoder works for one call at a time. In **Split** timeslots and on a duplex hat two calls can run at once, so the page has two parts, **Timeslot 1** and **Timeslot 2**. Each has its own choice of **Software**, a **USB stick**, an **AMBE server** or **None**.

![The Vocoders page on a duplex hat: timeslot 2 uses the second stick](images/manual/vocoders-timeslots.png)

- **Software** gives each timeslot its own.
- **Two sticks**, or one stick with more channels: give each timeslot one. A **DVstick 33** has three channels; timeslot 2 can take the same stick as timeslot 1, where the page says "Another channel of it".
- **Two AMBE servers:** choose **AMBE server** for both, pick **Another one** for timeslot 2 and enter its address. Two ports of the same server work too. The two addresses must differ; to use one server for both, pick **Share timeslot 1's**.
- **One stick for one timeslot only:** choose **None** for the other timeslot. That timeslot then has no Listen, leveler or cross-mode bridges for DMR, YSF and NXDN, and the stick is never taken by it.

**Sharing one vocoder.** Timeslot 2 can also share the stick or the server of timeslot 1. It then stays with the timeslot that used it first until 15 minutes after the last call. The other timeslot has no vocoder meanwhile. The Dashboard then says **Vocoder is pinned to TS2** (or TS1); press **Release** to free it at once. Push-to-talk in the browser counts as a call of its tile's timeslot.

> **Going back to 1.9.6 or older.** Those versions do not know a second AMBE server, or **None** on one timeslot only, and refuse the settings. Choose something else and press **Save** before you go back.

#### A computer that is only an AMBE server

A computer without a radio can offer its vocoders to your nodes and do nothing else. There are three ways to set it up:

- **With the installer**, also on a computer that already has **nodespot**: `curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_AMBE_ONLY=1 sh`.
- **With the ready-made SD card:** sign in, and on **Set up your station** click **This computer is only an AMBE server**.
- **On a node:** open **Settings, AMBE, Vocoders** and click **Use this computer only as an AMBE server** at the end of the page.

The radio and all modes are then off, and the web page shows only the AMBE server, the network and the system settings. The sticks that are plugged in at that moment are turned on. Tick what the computer should offer; each one shows the address to enter on your nodes. With no stick, tick **Software** and press **Install**.

![A computer that is only an AMBE server, with two sticks](images/manual/vocoders-server-only.png)

**Use this computer as a node again**, at the end of the page, brings the radio and the modes back.

### ASL (AllStarLink)

You need an AllStarLink account with a node number and a node password.

1. Open the settings of **ASL** (Dashboard, **Edit modes** in the mode row, its gear).
2. Fill in **Node number** and **Node password**. (**Advanced** has the **Registration server**; leave it alone.)
3. Press **Save**. While ASL is the active mode or runs in the background, the node registers by itself; the mode shows **Registered** or the reason it is not. The ASL tile on the Dashboard shows your node number in its title ("ASL 1999"). By default the node also stays registered while ASL is off, so other nodes always know it; the checkbox **Keep ASL registration active even when the mode is turned off** in the ASL settings turns that off, and the node then registers only while ASL runs. After you switch to ASL it can take a few seconds to register, and a link you start waits for that. The node also reports its status to stats.allstarlink.org (on by default; **Report status to AllStarLink** in **Advanced** turns it off), so AllStarLink's node pages show it online with its links.
4. In the input row, type a node number, a callsign or a name. The search lists matching ASL nodes. Press **Connect**.
5. Press **Disconnect** next to the linked node, or the **X** on the Dashboard tile, to leave the node.

> **Two machines.** AllStarLink sends incoming links to the machine that registered the node number last. Several **nodespot** instances that register the same node number conflict, so always use a different node number (or NNX) on each instance. With **Keep ASL registration active even when the mode is turned off** on (the default), a machine registers even while ASL is off.

**The Dashboard says a node refused the link.** After the node registers with AllStarLink (after a reboot, an update or a restart), other nodes may hang up on or refuse its links for up to about 10 minutes, until their node lists update. The warning names the node, says when to try again and goes away by itself after that time, or once a link works. Wait a few minutes and connect again.

![Dashboard warning: a node refused the link](images/manual/dashboard-refused.png)

**Favorite dots.** Every favorite of every mode has a dot (in the favorites list, in the Pinned row on the Dashboard and in the tuner list). It shows only what your own node does, not what happens elsewhere on the network:

- **green**: connected (for ASL, the node you are linked to);
- **pulsing red**: a call is coming through your node on it now (for ASL, the linked node is keyed);
- **grey**: not connected.

![The favorites in the tuner list with their dots: green for the connected one, grey for the others](images/manual/favorite-dots.png)

Hover over a dot to read its state ("Not connected", "Connected", "Call in progress"). The node does not link to your other favorites to find out whether they are keyed: such a link would stream that node's audio all day, and its owner would pay for audio nobody hears.

> **On an MMDVM hat.** A DMR radio reaches ASL through a [vocoder](#vocoders), so the settings of ASL say **Needs a vocoder** until the node has one. You can also link a node from the radio by making a group call to the node number (see [The DMR dial plan](#the-dmr-dial-plan)).

![The tuner for ASL](images/manual/mode-asl.png)

#### Opus audio (HD)

ASL links normally carry telephone-quality sound (µ-law, 8 kHz). Some nodes can also use **Opus** at 48 kHz, which sounds clearer and uses no more of your internet connection. **nodespot** uses it by itself with every node that has it, for links you start and links that come in. The tile then shows a green **HD** to the left of the gear. With any other node the link works as before, and there is no **HD**.

![The ASL tile on a link with Opus: HD to the left of the gear](images/manual/asl-hd.png)

Where you hear the difference:

- **Listen in the browser**, and **push-to-talk from the browser**: the full sound, both ways. Listen then uses about 0.8 Mbit/s between the node and your browser, something to know on a phone's data plan.
- **A USB sound device with no radio**: the full sound, when you pick [its entry](#a-usb-sound-device-with-no-radio) as the radio interface.
- **Your radio**: with [TX audio](#tx-audio) on **Standard**, what it transmits keeps the bandwidth, filters and deviation it always had. An analog radio can still sound a little cleaner, because the sound reaches it in better shape. An SA818 or K4H818 board can also send more treble: see [TX audio](#tx-audio).

To turn it off, open the ASL settings, **Advanced**, clear **Opus audio (48 kHz)** and press **Save**.

![Opus audio (48 kHz) under Advanced in the ASL settings](images/manual/asl-opus.png)

> **Going back to 1.9.9 or older.** If you turned Opus off, turn it on again and press **Save** before you go back. Those versions do not know the setting, and the node does not start with it.

### EchoLink

A radio node needs its own EchoLink registration. It logs in as your callsign followed by **-L** (a simplex link) or **-R** (a repeater), for example `N0CALL-L`. `N0CALL-L` and `N0CALL-R` are two separate EchoLink registrations, each with its own password, and each must be validated at echolink.org. Neither is the callsign you use in the EchoLink phone app. Register and validate the one you need before you connect.

1. Open the settings of **EchoLink** (Dashboard, **Edit modes** in the mode row, its gear).
2. **Node type:** choose **Simplex link (-L)** (the default) for a node with one radio on one frequency, or **Repeater (-R)** if the node works as a repeater.
3. **EchoLink callsign:** leave it empty to log in as your station callsign plus the suffix of the node type, for example `N0CALL-L`. The box shows that name in gray as a placeholder ("from station: N0CALL-L"), and it changes when you change the node type. If you type a callsign, it is used exactly as typed and the node type is ignored.
4. If your own callsign has no **-L** or **-R**, a warning says: "Without -L or -R this is a single-user login; EchoLink expects a radio node to use -L or -R." It is only a warning; **nodespot** does not block the login.
5. **EchoLink password:** the password of that node registration (the `-L` or `-R` one, not the phone app's).
6. Press **Save** (the button then reads **Close**), then tap **EchoLink** in the mode row. **nodespot** logs in to EchoLink.
7. Search for a callsign or node number in the input row and press **Connect**. The directory search works only after EchoLink has logged in; a number or callsign you type in full still connects.

> **On an MMDVM hat.** EchoLink works the same way as ASL: through a [vocoder](#vocoders) ("Radio: DMR, via vocoder"). From the radio, make a group call to the node number to link it.

If the EchoLink directory refuses the login, the mode shows a message such as "EchoLink refused the login for N0CALL-L" with the callsign it used, and what to check: that the callsign is validated at echolink.org and that the password belongs to that callsign.

![EchoLink](images/manual/mode-echolink.png)

### DMR: BrandMeister, TGIF and DMR (other master)

**Favorite dots.** The dots of the favorites work as for ASL (see [Favorite dots](#asl-allstarlink)): grey when not connected, green when connected, pulsing red while a call comes through your node. For a talkgroup, connected means the talkgroup the node is tuned to or, while the mode runs, one of the statics of the timeslot, so a static is green even when nothing is tuned. A static turns red only for a call to that talkgroup.

You need a DMR ID (your station settings have the field) and, for BrandMeister and TGIF, the **hotspot security password** from your account on that network. Install a [vocoder](#vocoders) first.

**BrandMeister**

1. Open the settings of **BrandMeister** (Dashboard, **Edit modes** in the mode row, its gear).
2. **DMR ID:** your DMR ID (empty means the one from your station).
3. **Hotspot security password:** the password from your BrandMeister account.
4. **Master server:** start typing a country or a number; pick the master closest to you from the list.
5. **Save**. In the input row, type a talkgroup number, for example `91`, and press **Connect**.

![BrandMeister](images/manual/mode-brandmeister.png)

> **On an MMDVM hat.** BrandMeister has a **Connection** setting. **Homebrew** logs in like a hotspot, with your SelfCare hotspot security password: both time slots, static talkgroups from SelfCare, and dynamic talkgroups made by keying up. **Rewind** carries one talkgroup on one slot and needs no SelfCare setup. Left on **Automatic**, a hat uses Homebrew. Without a hat the mode always uses Rewind. On a duplex hat, TS1 and TS2 each hold their own talkgroup, and **Timeslots** can limit the mode to one slot. Now calling and Last heard show the callsign of the radio that keyed up (looked up from its DMR ID), marked "via RF".

**Statics follow the login type.** BrandMeister keeps a duplex hotspot's static talkgroups per timeslot (TS1 and TS2) and a simplex hotspot's on a single slot, and it does not send statics stored on the other kind's slots. The node logs in as simplex on a simplex hat and in **Split** timeslots (each network sees a simplex hotspot), and as duplex otherwise. With a **BrandMeister API key** set (Advanced, saved on its own), **nodespot** looks after this by itself after each login: when you switch to Split or a simplex hat it moves your statics from TS1 and TS2 to the simplex slot (a talkgroup that was on both slots appears once), and when you switch back it puts each one on the timeslot it had before (a talkgroup that was on both goes on both again). Statics you add while simplex go to TS2 when you switch back; ones you remove while simplex are forgotten. The node learns each static's timeslot whenever it reads the list on a duplex login (statics you add in SelfCare count) and keeps it in `bmstatics.json` next to `node.json`, so it survives a restart; the file is not part of a backup. A note under the Talkgroups list says what was moved ("BrandMeister moved 2 statics to the simplex slot: TG 91 (TS1), TG 3100 (TS2)."), and the log has one line per move. If BrandMeister refuses or cannot be reached nothing is forgotten, and the move is tried again at the next login and every 5 minutes. **Without an API key nothing is moved**: a static on the wrong slot is marked "Not delivered" in the Talkgroups list with "BrandMeister doesn't send this while the hotspot is simplex" (or "duplex"); set a key, or move it in SelfCare.

![BrandMeister Talkgroups list after the node moved the statics to the simplex slot, with the note under the title](images/manual/bm-statics-moved.png)

*With an API key: the statics now sit on the simplex slot, and the note says what was moved.*

![BrandMeister Talkgroups list with TG 91 marked Not delivered](images/manual/bm-statics-wrong.png)

*Without an API key: TG 91 is still on TS1, so BrandMeister does not send it.*

**TGIF:** enter your **DMR ID** and the **Hotspot password**, press **Save**, then connect to a talkgroup the same way.

**IPSC3 servers** (VKDMR, ZL, UK, US and FreeDMR-UK). IPSC3 is the DMR server that replaces DMR+ IPSC2 on the VKDMR network and its sister networks. Each IPSC3 server is a DMR+ connection of its own:

1. On the Dashboard press **Edit modes**, **+ Add mode** and **IPSC3 connection**.
2. Pick the server: **VKDMR**, **IPSC3 ZL**, **IPSC3 UK**, **IPSC3 US** or **FreeDMR-UK**. The connection is named after it unless you type a name. Press **Add**; its settings open (the password is `passw0rd`, as on DMR+).

![Add mode, IPSC3 connection](images/manual/connection-ipsc3.png)

A node has **one connection per IPSC3 server**. A server that already has one is greyed out in the list ("already added"), and the node refuses a second connection to it, also when you change another connection's master to one of that server's addresses (any host name, IP address or port of the server counts). A node that already had two connections to one server keeps them, and both can still be edited.

How an IPSC3 connection differs from DMR+:

- **Linking.** The server routes a talkgroup only after a key-up on it has linked it. **nodespot** sends that short key-up for you when you tune a talkgroup, and again before you talk when the server has dropped the link, so talkgroups work as on DMR+. One talkgroup is linked at a time.
- **No relinking on its own.** The server drops a link after some time without voice on the talkgroup, yours or anyone's (90 s on most servers, 30 s on ZL). The node does not relink in the background, because each link plays the server's "linked" announcement. While a talkgroup is linked, the tile counts down to the drop under it ("WorldWide · drops in 1:12"); the count starts again from the server's timeout after each call, and stands still while someone talks. When the link drops, the server sends you its call channel again, and so the tile is back on it (**3100**, listening) with a yellow line that says which talkgroup dropped: "TG 91 WorldWide · link dropped · **Relink 91**". The tune is kept: your next key-up links it again, or tap **Relink 91** (or tune the talkgroup again). The X ends the tune, and the tile stays on the call channel.
- **Call channel.** Each network has one talkgroup that needs no link, on timeslot 2 (505 on VKDMR, 530 on ZL, 235 on UK, 3100 on US, 2350 on FreeDMR-UK). It shows as a static talkgroup, in the tuner and on the tile, whenever no other talkgroup is linked; static talkgroups of your own are not used on IPSC3.
- **Unlink** with TG 400 (4000 from the radio works too).
- **Talkgroups.** The tuner names the server's talkgroups and refuses one the server does not have.
- **Master server.** In an IPSC3 connection's settings the **Master server** list holds only the IPSC3 servers (each server's addresses, such as `us.ipsc3.net` and `us.ipsc3.net:55555`). A DMR+ connection's list leaves the IPSC3 servers out.
- A connection is taken as IPSC3 when its master is one of these servers. For an IPSC3 server the node does not know, set the advanced **Server software** setting to **IPSC3**.

![IPSC3 tile counting down to the drop](images/manual/ipsc3-linkup.png)

![IPSC3 tile after the link dropped](images/manual/ipsc3-linkdown.png)

### Beacon (QSO One)

**Beacon** is the mode for [QSO One](https://qso1.net) Beacon rooms, public rooms you reach from AllStarLink, EchoLink, a hotspot or an app. **nodespot** signs in to QSO One's DMR server the way a hotspot does, so Beacon is a mode of its own next to TGIF. Only DMR is supported here; QSO One's other networks are not offered. You need a free QSO One account with your callsign in its profile.

1. Get the values on qso1.net. The same steps are shown on the Beacon settings page, above the fields, until Beacon is set up.
   - Sign in and open **My hotspots** ([qso1.net/account/hotspots](https://qso1.net/account/hotspots)).
   - Press **Make a hotspot key** (up to 5 per account), then **No install (openSPOT)** on that hotspot. Ignore the install line: it is for Pi-Star and WPSD.
   - Type your 7-digit DMR ID and press **Save DMR ID**. It must be the DMR ID this node uses (the settings page shows it).
   - The page then shows the **server address**, **port** and **password** of this hotspot. **nodespot** has no built-in server, so you need all three.

   ![My hotspots on qso1.net after No install (openSPOT): type your DMR ID and press Save DMR ID](images/manual/beacon-qso1-dmr-id.png)

   ![My hotspots on qso1.net after Save DMR ID: the server address, port and password to copy](images/manual/beacon-qso1-values.png)

2. Open the settings of **Beacon** (Dashboard, **Edit modes** in the mode row, its gear). Enter your **DMR ID** (for example `3100001`) and copy the **Server address**, **Server port** (62031 to begin with) and **Password** from My hotspots. Press **Save**. Until the address, the port and the password are set, Beacon will not start and says so, pointing to My hotspots.
3. Pick a room by typing its number in the input row, for example `38306` (Worldwide), `38305` (Ragchew) or `38001` (Echo), and press **Connect**, or tap a favorite. Public room numbers run from 38001 to 40999. Look a room's number up on the [Beacon rooms list](https://qso1.net/guides/beacon-rooms); **nodespot** shows the room names from that list as you type. The tile shows **Room 38306**.

**How a room is picked.** When you pick a room, **nodespot** sends a short key-up (a voice header, a few frames of silence and the terminator) on the room's number to the server, so the room's calls reach you, and your voice goes out on the room's own number. QSO One's DMR server moves you to the room of a call, so there is no switching to talkgroup 9. **Disconnect** sends the same key-up on TG 4000, which stops Beacon sending to you. A DMR radio on an MMDVM hat can do the same: key up a group call on a room's number to move there (the node sends the room key-up for you, so the tile shows the new room, and that first call is heard in the room, even while a call is being received); a group call on TG 9 (or with no talkgroup) talks in the room you are in; a call on the room you are already in just talks; and 4000 stops. A private call keeps its own destination. Beacon has no Timeslot or Timeslots setting (see **Timeslots** below).

**One key per node.** Use one hotspot key for one node only; QSO One asks for this. **nodespot** has one Beacon mode, and it refuses to log in to the same server twice with the same ID (for example from a DMR+ connection).

**The password is never shown again.** After you save it the settings show **Password set** with **Replace** and **Clear**; the password is never sent back to the web page, never written to the audit log or the logs, left out of diagnostics reports (by its exact value, not by what it looks like), and kept out of generated config files. A backup holds it only when you tick "include passwords", like the other passwords. After you restore a backup without passwords onto a node that has no Beacon password, Beacon keeps its other settings and shows **Set up**: paste the password once more (a node that already has one keeps it).

**Talk on is gone.** Earlier versions had a **Talk on** setting (TG 9 or the room number). Speech now always goes to the room, and a saved Talk on value is ignored.

**Room names.** With a Beacon connection added, **nodespot** downloads QSO One's list of rooms (qso1.net/guides/beacon-rooms, with the developer's permission) so the tuner can search rooms by name and place and the tile shows the room's name. It is fetched as soon as you add the connection, then once a day at a random time that is different for every node, and never more than once in 24 hours, also when you press Refresh or restart. Without a Beacon connection it is never fetched. It shows as **Beacon rooms** with the other lists.

![The Beacon tuner: a search for "rag" finds the room 38305 Ragchew by its name](images/manual/mode-beacon.png)

**ID for app callers.** QSO One sends the calls of its app users (people with no DMR ID) under your own DMR ID. Under **Advanced**, **ID for app callers** chooses what your radio shows as the source: **My station ID** (the default) or **0 (none)**; some radios show 0 or a blank, so test it on your radio. Your own echo in an echo room keeps your ID, and only what the radio shows changes.

**Show calls on.** Under **Advanced**, **Show calls on** chooses the talkgroup your radio shows for the room's calls: **TG 9** (the default, where QSO One delivers them) or **The room number**, such as 38306, for the room you are tuned to. With the room number, the radio's RX group list must hold the rooms you use (or allow all talkgroups, or use digital monitor), since most radios only unmute for talkgroups in the list. With no room selected the calls stay on TG 9. Private calls and other talkgroups are not changed.

**Echo rooms.** QSO One puts your own DMR ID on the calls of its app users too, so a call under your ID is not always your echo. On Beacon the node takes such a call as your echo (not leveled, not counted as another station) only while you are in an echo room: a room number listed in **Echo rooms** under **Advanced** in the Beacon settings (numbers separated by commas or spaces, for example `38999, 39001`; empty by default; put your echo room there, for example `38001`), or a room whose name contains "Echo" or "Parrot". A favorite's name does not count, because the radio tunes by number. In any other room a call under your ID is leveled like any other station's.

**Timeslots.** You can use Beacon on TS1 or TS2. QSO One's server only takes TS2, but that is between the node and the server: **nodespot** moves your calls between the two. What your radio can use depends on **Timeslots** (Settings, Radio, Interface):

- **Duplex:** set your radio to either slot. Replies come back on the slot you last used. Until your first key-up after switching to Beacon, calls play on TS2, so a radio on TS1 must key up once to hear them. One call is heard at a time.
- **Split:** Beacon uses only the slot you put it on, TS1 or TS2. Another mode can run on the other slot.
- **Simplex:** set your radio to TS2.

**Troubleshooting.** While Beacon is the active mode, the node log has a few lines per call (not per frame), starting with `beacon`. Picking a room or pressing Disconnect logs `beacon key-up dst=... slot=2` (the key-up on the room, or on 4000 with `unlink=true`). Your own speech logs `beacon tx start` (with the room number as `dst`) and `beacon tx end` (with the number of frames sent). Whatever the server sends back logs `beacon rx start` (slot, source, destination) and `beacon rx end` (with `reason=terminator` or `reason=timeout`). A frame the node did not play logs `beacon rx dropped` with the reason, once per call. If you see `beacon tx end` but no `beacon rx start` after it, nothing came back from the server: check the room and that the hotspot is online on qso1.net. If you see `beacon rx dropped`, the reason says why the node ignored it. Packets of a type the node does not use are logged once as `beacon rx unexpected packet`. The hotspot key is never logged.

Dial code: 9010 (see [The DMR dial plan](#the-dmr-dial-plan)). The node says "Beacon" on a mode switch (see [Mode announcements](#mode-announcements)).

**DMR (other master):** use this for any other Homebrew (MMDVM) master. Enter your **DMR ID**, pick or type the **Master server** (`host` or `host:port`) and, if the master needs it, the **Master password**. Then connect to a talkgroup.

### YSF

1. Open the settings of **YSF** (Dashboard, **Edit modes** in the mode row, its gear). Check **Callsign** (empty means the station callsign) and press **Save**. Install the [vocoder](#vocoders) if asked.
2. In the input row, search by name or number and press **Connect**.

![YSF](images/manual/mode-ysf.png)

**DG-ID.** Some reflectors have several rooms, each with a number from 1 to 99, the **DG-ID**. Type the number in the **DG-ID** box next to the reflector; leave the box empty for any other reflector. The Dashboard shows the room after a `#`, for example `12345#22`, and you can type it that way too. Favorites, pins and schedules keep it; the favorite's window has the same box. A Fusion radio on a hat set to YSF can choose the room itself: a DG-ID set on the radio goes in place of the one you typed. Which rooms there are, the reflector's own web page says.

> **On an MMDVM hat.** From a DMR radio, YSF uses the same voice data as DMR, so it works through the hat. Dial the YSF code (9004), then reach a reflector with a group call to its number. A YSF radio on a hat set to YSF links with [Wires-X](#ysf-nxdn-and-p25-radios).

If the list of reflectors is empty, it has not downloaded yet. Open **Settings, Station, Host lists** and press **Refresh**.

![Settings, Host lists](images/manual/host-lists.png)

### P25

1. Open the settings of **P25** (Dashboard, **Edit modes** in the mode row, its gear). Check **Callsign** and **DMR ID** and press **Save**. P25 needs no vocoder.
2. In the input row, search for a talkgroup and press **Connect**.

> **On an MMDVM hat.** A DMR radio reaches P25 through two vocoders (DMR voice to audio, then audio to P25 voice, and back). It works, but the audio quality drops, and the P25 settings say so with a warning. For the best audio, use a P25 radio on a hat set to P25 (see [YSF, NXDN and P25 radios](#ysf-nxdn-and-p25-radios)).

![P25](images/manual/mode-p25.png)

### NXDN

1. Open the settings of **NXDN** (Dashboard, **Edit modes** in the mode row, its gear). Check **Callsign** and **NXDN ID** and press **Save**. Install the [vocoder](#vocoders) if asked.
2. In the input row, search for a talkgroup and press **Connect**.

> **On an MMDVM hat.** NXDN works from a DMR radio in the same way as YSF. An NXDN radio needs a hat set to NXDN (see [YSF, NXDN and P25 radios](#ysf-nxdn-and-p25-radios)).

![NXDN](images/manual/mode-nxdn.png)

### M17

1. Open the settings of **M17** (Dashboard, **Edit modes** in the mode row, its gear). Check **Callsign** and the **Module** (the default is C) and press **Save**. M17 needs no vocoder.
2. In the input row, search for a reflector, choose the module next to the box and press **Connect**.

> **On an MMDVM hat.** Like P25, M17 from a DMR radio is transcoded through two vocoders and loses audio quality. The M17 settings warn about it.

![M17](images/manual/mode-m17.png)

### D-Star

D-Star links your node to a D-Star reflector: **REF** (DPlus), **XRF** and **XLX** (DExtra) and **DCS**. You hear the reflector's calls and talk from the browser with nothing to install.

1. Add **D-Star** to the mode row (**Edit modes**, **+ Add mode**); its settings open. Check **Callsign** and press **Save**.
2. Press **Connect** on the tile. Type a reflector, such as `REF001` or `XRF757`, or part of a name or country, and pick it from the list. Choose the module next to the box and press **Connect**. You can also type both at once, such as `REF001 C`.

![D-Star settings](images/manual/mode-dstar-settings.png)

![Searching for a D-Star reflector by name](images/manual/dstar-picker.png)

The list holds the DExtra, DCS and DPlus (REF) reflectors. Those that are in the public XLX directory show their country and description; the others, such as most REF reflectors, show only their number. If the list is empty, it has not downloaded yet: open **Settings, Station, Host lists** and press **Refresh**.

**Where you hear it.**

| Your node has | Received D-Star calls |
| --- | --- |
| an analog radio | go out on the radio like the calls of any other mode, and **Listen** plays what goes on the air |
| an MMDVM hat in D-Star mode | go out to your D-Star radio (see [D-Star radios](#d-star-radios)), and are heard with **Listen** too |
| an MMDVM hat in any other mode | are heard with **Listen** in the browser only, never on the hat |
| no radio | are heard with **Listen** in the browser |

**nodespot** decodes the calls itself, or with an AMBE chip if you chose a stick or an AMBE server (see [Vocoders](#vocoders)). While the chip cannot be reached, **nodespot** decodes them itself. Quiet and loud callers are brought to about the same level. Only the calls of the module you linked to are played. During a call the tile says **TX** when it goes out on an analog radio or to a D-Star radio, and **Call** when it is heard in the browser only. A letter or suffix after a callsign (`N0CALL C`, `N0CALL/H`) is left out.

![A D-Star call on an analog radio: the tile says TX](images/manual/dstar-tile.png)

On an MMDVM hat in another mode than D-Star a yellow line on the tile, and in the D-Star settings, says so: "D-Star plays in the browser only. The hat in DMR mode does not transmit it."

![A D-Star call on an MMDVM hat: the tile says that the hat does not transmit it](images/manual/dstar-hat.png)

**Talking.** You can talk with [push-to-talk from the browser](#push-to-talk-from-the-browser), which needs no AMBE chip, or with a D-Star radio on a hat in D-Star mode. Push-to-talk is refused while the link is not up. A call goes only to the reflector module you keyed up on: if you retune, unlink or lose the link during the call, it ends.

**What an analog radio, or a radio on a hat in another mode than D-Star, sends never goes to a D-Star reflector.**

**REF reflectors.** The node logs in to the reflector by itself; you need no separate login program. The reflector's answer decides what you can do:

- A normal login gives read and write access: you hear the reflector's calls and can talk to it.
- If the reflector lets the node in to listen only, you hear its calls but cannot send. The Dashboard tile says **listen only** under the reflector, and its row in the **Connect D-Star** window has a **Listen only** badge. Push-to-talk says "The reflector lets this node listen only" and nothing goes out.
- If the reflector refuses the login (busy, failed), the node stays unlinked and shows the reason.

Most REF reflectors want your callsign registered for D-Star. If the login is refused, check that first.

![D-Star linked to a REF reflector](images/manual/mode-dstar.png)

D-Star has no mode code, so you cannot switch to it by DTMF or from a DMR radio, and the node does not say which reflector it linked to.

#### D-Star radios

A D-Star radio can talk through an MMDVM hat. This is **experimental**: it has been tried on the air with one radio, which heard and talked, linked reflectors and showed the callers' names.

1. Open **Settings, Radio, Channel**, turn on **Experimental modes**, set **MMDVM mode** to **D-Star** and press **Save**. Start with a low **RF power**.
2. Add the **D-Star** mode and link a reflector, as described above.
3. Program a channel in your radio with the hat's frequency and these callsigns (N0CALL stands for yours):

| Field in the radio | Set it to |
| --- | --- |
| RPT1 | your station callsign, with a module letter as the 8th character: `N0CALL B` |
| RPT2 | your station callsign with `G` as the 8th character: `N0CALL G` |
| UR (Your call) | `CQCQCQ` |
| MY | your callsign |

![MMDVM mode set to D-Star](images/manual/mmdvm-dstar.png)

The letter must be the eighth character: fill up a shorter callsign with spaces. The node takes calls whose RPT1 has your station's callsign, with any module letter; it ignores the others. Try **Parrot** first: it plays your own call back.

A D-Star radio reaches the D-Star mode and Parrot only, not the other modes. If the node shows nothing when you key up, check RPT1 first, then **D-Star receive offset (Hz)**: the receive tuner does not work in D-Star mode.

**Linking from the radio.** Put a command in UR and key up for a moment. The node does it when you unkey. Then set UR back to `CQCQCQ` to talk.

| UR | What it does |
| --- | --- |
| `REF001CL` | links to module C of REF001. The same for `XRF`, `XLX` and `DCS` reflectors: the reflector, the module letter, then `L` |
| `U` as the 8th character, after seven spaces | unlinks |

- Only a radio with your station's callsign in MY, or with the callsign of a DMR ID in **Also allowed to switch**, may do this.
- There is no answer on the air; the Dashboard shows the link.
- From Parrot, a link command goes back to the D-Star mode.
- Other commands (echo, info, a callsign) do nothing.

**Caller names on the radio.** The radio shows who is calling as the call's message: the first name with the state or province (US and Canada) or the country, such as "Sam, Ohio" or "Sam, Germany". A text that does not fit in 20 characters is shortened. The names come from the radioid.net list, then from hamdb.org. Someone heard for the first time may be shown a few seconds into the call, or from the next call on.

![D-Star settings on an MMDVM hat](images/manual/mode-dstar-hat-settings.png)

**Show caller names on the radio** in the D-Star settings turns this off and on; it is on by default. While it is on, the name takes the place of a message the caller sends. With it off, or for a caller who is in neither list, you see the caller's own message. A caller's position is passed on as it is.

## Mode announcements

Both radio kinds can speak the new mode's name on the air when the mode changes. This is useful when you switch by radio and cannot see the web page.

**When it plays.** After a mode switch **from the radio** (a private call on an MMDVM hat, or a DTMF command on an analog radio), or after a **schedule** changes the mode. It does not play after a tap on a mode in the web page, when the mode did not change, when the switch failed, or at start-up.

**Link announcements.** The same setting also makes the node say where it linked or that it unlinked, one short sentence after the link is made:

| Mode | You hear |
| --- | --- |
| BrandMeister, TGIF, Beacon, DMR+ | "linked to talkgroup 9 1" |
| P25 | "linked to talkgroup 1 0 1 0 0" |
| YSF, NXDN | "linked to reflector 1 2 3 4 5" |
| ASL, EchoLink | "linked to node 1 9 9 7" |
| M17 | "linked to reflector M17 X X X module B" |
| any mode, after an unlink | "unlinked" |

Link announcements are for **analog (sound-chip) radios only**. On an MMDVM hat they never play (the radio's display shows the talkgroup), and a mode switch or a schedule says the mode name only, as before. On an analog radio it plays after a **DTMF** dial or unlink and after a **schedule** links or unlinks. It does not play after **Connect** or **Disconnect** in the web page. When a DTMF mode switch or a schedule also connects to the target the mode remembers, you hear the mode name, a short pause and then the link, as one clip ("YSF", "linked to reflector 1 2 3 4 5"). The node says the link only once it is up, and waits up to 10 seconds for it; if it fails, you hear the mode name only. A target that cannot be said, such as a reflector with a name instead of a number, is skipped. The same rules as the mode name apply: it waits for a free channel, never cuts into a call and is skipped if the channel stays busy.

**Nothing linked.** On an analog radio and on an MMDVM hat in YSF mode the same setting makes the node say "Not linked, transmission was not sent" after you transmit with nothing linked (see [Where your transmissions go](#where-your-transmissions-go)).

**Turn it on or off.** Go to **Settings, Radio, Dial plan**. The switch **Announce mode changes** is in the **DMR dial plan** card (MMDVM hat) or the **Switch modes from the radio** card (analog radio). It is on by default. Press **Save** after you change it.

**It waits for a free channel.** On a hat the announcement starts about 1.5 seconds after you unkey, so the radio is ready to decode it. The node waits up to 5 seconds for the channel to be quiet. If it is still busy, the announcement is skipped. It never cuts into a call. On an analog radio the node keys the transmitter to play it; on a hat it is sent as the answer to your private call (or on the mode's slot for a schedule). On a hat set to YSF, NXDN or P25 there is no mode announcement.

**Use your own words.** The node has a built-in clip for each mode. To replace one, put a file with the same name in `/etc/nodespot/prompts/` on the Pi. It must be raw audio, signed 16-bit little-endian, 8 kHz, mono, with no header. Convert any recording with:

```sh
ffmpeg -i say-tgif.wav -f s16le -ar 8000 -ac 1 /etc/nodespot/prompts/tgif.pcm
```

The file names are `brandmeister.pcm`, `tgif.pcm`, `dmrplus.pcm`, `beacon.pcm`, `ysf.pcm`, `nxdn.pcm`, `p25.pcm`, `m17.pcm`, `allstar.pcm`, `echolink.pcm` and `parrot.pcm`. A missing or unreadable file is ignored and the built-in clip plays. You do not need to restart the node. On an analog radio the node sets the loudness of every clip to match calls from the network, so it does not matter if your recording is a little quiet or loud.

The link announcements are built from word clips: `linked_to.pcm`, `unlinked.pcm`, `talkgroup.pcm`, `reflector.pcm`, `node.pcm`, `module.pcm`, `not_linked.pcm` (the whole "Not linked, transmission was not sent"), the digits `0.pcm` to `9.pcm` and the letters `a.pcm` to `z.pcm`. Put your own in `/etc/nodespot/prompts/words/` (for example `/etc/nodespot/prompts/words/node.pcm`), in the same format. "M17" is the M17 mode clip, `m17.pcm`.

## Favorites and schedules

### Favorites

Every mode has its own favorites in the Dashboard's tuner, under the search field. On BrandMeister (Homebrew) and DMR+ the tuner also lists the static talkgroups under **Always on**; **Make always on** and **Remove from always on** in a row's **⋯** menu add or remove one. TGIF does too once you set a **TGIF API token** in its settings (Advanced): the statics TGIF holds for your hotspot show under **Always on**. The node reads them once after each login (and when you press Refresh), never on a timer; the locks are off while TGIF is not logged in. Without a token the TGIF list holds favorites only. See [DV.md](DV.md).

On a DMR mode where each talkgroup has a timeslot (a duplex hat), the tuner lists the talkgroups of one timeslot: the tile's, or the one picked with **TS1** and **TS2** in the middle of the dialog's title bar. The list title names the timeslot shown ("TALKGROUPS · TS2"). A talkgroup you add goes to that timeslot. On a phone, a row's actions are in its **⋯** menu.

![The tuner on a duplex hat: TS1 and TS2 in the title bar, the list shows TS1's talkgroups](images/manual/tune-timeslots.png)

**One call at a time on a timeslot** (BrandMeister over Homebrew, TGIF, DMR+). When the master sends several talkgroups on one timeslot (statics, the tuned talkgroup), the first call holds the timeslot until it ends; the others are not heard meanwhile. Each timeslot is in one of two states, shown on its tile:

- **Open** (nothing connected): the statics play, one call at a time. With nobody talking the tile lists them ("91, 93" over "Static"); during a call it shows the talkgroup playing ("91" over "World-wide · receiving").
- **Hang**: only one talkgroup (and private calls) plays, for a while:
  - after a group call ends ("3100" over "USA · hang 7 s" on the tile), for **Call hang (s)** seconds (a setting of the mode, default 10, 0 for off); a new call on it starts the time again, and a keyup with no talkgroup goes to it and connects it;
  - after a keyup on a talkgroup or a tap on a favorite, pin or row ("hang 14 min", shown in blue on the tile after the talkgroup name, for example "91" over "World-wide · hang 14 min"): TG 4000 or the X ends it at once (a static stays static, only the hang ends). Otherwise how long it lasts depends on what is connected:
    - **A static talkgroup** on BrandMeister (Homebrew) or DMR+ stays as long as people talk on it: it ends after **Tune hold (min)** minutes (a setting of the mode, in Advanced, default 15, 0 for never) with no keyup and no call with speech on it. A kerchunk does not count. A net you only listen to keeps it. When it ends, every static plays again.
    - **Any other talkgroup** on BrandMeister (Homebrew) or DMR+ ends 15 minutes after your last keyup or connect, whatever is heard: the master drops it then.
    - **A TGIF connect** does not time out (TGIF keeps a link until it is changed), so it shows no minutes.

BrandMeister (over Homebrew) and DMR+ start Open: after a restart, an update or a mode switch, nothing is connected and the statics play. The last talkgroup stays on the tile with **Reconnect**. TGIF and the other modes reconnect their last target as before.

Private calls play in every state. See [DMR_STATICS.md](DMR_STATICS.md) for the details.

> **Analog node.** A radio on a sound chip sends no talkgroup, so your key-up goes to the tuned talkgroup, or during a call hang to the talkgroup just heard. With nothing tuned and no hang it goes to your static talkgroup when you have exactly one (on TGIF the node knows it only with a TGIF API token) and connects it; otherwise it is refused ("Tune a talkgroup to talk"). Statics alone are receive-only. With two or more statics the list shows a warning: "Static talkgroups are receive-only on an analog radio: you hear calls you can't answer. Tune a talkgroup to talk on it." Prefer at most one static, and tune a talkgroup in the web page or by DTMF (`*791#` tunes TG 91, see [Switching modes and dialing by DTMF](#switching-modes-and-dialing-by-dtmf)). A node with an MMDVM hat is not affected.

1. To save a target, press the star on its row. Or press **Add** by **Favorites** to type one in. You can also put it in a group.
2. Press a favorite to connect (in the tuner, or on the Dashboard tile). This also switches to its mode.
3. **Pin** on a favorite's row (the pin button) shows it on the Dashboard tile whatever mode is running, and under **★ Pinned** in the tuner; one tap switches the mode and connects.
4. The row also has **Edit** (name or group) and **Remove**; drag a favorite by the handle at the left of its row to change the order; dropping it saves the position at once.

![The Add favorite dialog](images/manual/favorite-dialog.png)

### Schedules

A schedule connects or disconnects a target at set times, for example for a weekly net.

1. Open **Schedules** and press **Add schedule**.
2. Type a **Name** (optional), pick the **Mode** and the **Action** (**Connect** or **Disconnect**) and type the target.
3. Under **Repeat**, pick **Weekly** and tick the days, or pick **Once** and a **Date**.
4. Set the **Start** time. For a connect you can also set an **End** time: the node disconnects then.
5. Keep **Enabled** ticked and press **Save**.

![The Add schedule dialog](images/manual/schedule-dialog.png)

The page lists your schedules and the next events. Times are the **node's** time, which comes from the time zone you chose in Imager. The switch at the top (**Active** or **Paused**) pauses all schedules at once. **When I connect or disconnect manually** says what happens to schedules when you connect by hand: pause all until you turn them back on, pause for today, or cancel only the running window.

The node has one radio and one mode, so two schedules cannot overlap; the dialog warns you if they do.

![Schedules](images/manual/schedules.png)

## QSO log

**nodespot** can keep a log of your contacts. It is meant for the odd QSO you want on record, not as a contest logger. On the **QSO log** page times show in your browser's **local time zone** by default; a **Local / UTC** switch in the page header shows UTC instead, and the page remembers the choice in that browser. The header says which: "times are local (America/New_York)" or "times are UTC". The log keeps, and the exports write, UTC. The QSO window shows the start time in the same clock.

### Logging a QSO

1. Press **Log QSO** on the Dashboard tile (it logs the caller who is talking, or the last one heard) or on a **Last heard** row (the button sits next to the call sign). On a phone these two buttons are not shown: tap the call sign to open the caller sheet (the same sheet opens from the Now Calling bar) and press **Log QSO** there. You need to be logged in. Next to the call sign on the tile and in Last heard, a small badge with a history icon and a number, for example **↺ 3**, tells how many QSOs you already logged with that call sign (it only appears when there is at least one). Press it, or **Past QSOs** on the caller sheet, to open a list of them (newest first, times in UTC; the call must match exactly, so a `/P` call is listed apart), with a link to the QSO log filtered by that call.
2. The QSO starts at once, with the time of that transmission (UTC, to the second) as its start. A window opens in the middle of the page with the mode, the talkgroup or link and a running timer since the start. The keyboard cursor is in the **Call** field. On a phone the window fits the screen.
3. Fill in or correct the **call** (when you leave the field, an empty **Name** is filled in from the node's own call sign lists; see below), the **RST** sent and received (59 to begin with), the **name**, the **grid**, the **band** (and, if you like, the **frequency** in MHz) and the **notes** while you talk. Every change is saved as you type. Typing a frequency picks its band.
4. Press **End** when the QSO is over: the end time is now and the window closes. A QSO needs a call and a band to be ended; without a band the Band field shows "Pick the band; QRZ drops QSOs without one" and the QSO stays open (QRZ.com silently drops imported records that have no `BAND`). **Dismiss** deletes the QSO after you confirm ("Discard this QSO?") and closes the window.

Your own transmissions (for example your call echoed back by Beacon) start a QSO with the call, name and DMR ID empty; type the call of the other station. The window stays open until you press End or Dismiss. A click outside it does nothing, and **Escape** asks "Discard this QSO?" (the same question as **Dismiss**): **Enter** or **Discard** deletes the QSO, **Escape** or **Cancel** keeps it open. So a QSO is not lost by accident. Under **Notes** a small line, **QRZ comment**, shows the text the export will write as the ADIF `COMMENT` (see below), and updates as you type; it reads "(empty)" when there is none. You work one QSO at a time: while one is in progress, every Log QSO button opens its window instead of starting another.

A QSO in progress is kept on the node. After you reload the page its window opens again, and other browsers that are logged in show it too. If an older version left several QSOs in progress, the window shows the newest; the QSO log page lists them all, each with its own **End**. If a QSO with the same call and start time is in the log already, you are asked whether to open that one or to log another.

![The running QSO window, with the QRZ comment under Notes](images/manual/qso-window.png)

What is prefilled:

- **Call**: the caller's call where the mode carries one. AllStar does not send the talker's call, so Call starts empty (as do Name and Notes); the node and its description, such as "52879 (*FIRESIDE*)", are kept as the QSO's link. Type the call once you know it.
- **Name** when the call is known: leaving the **Call** field (not every key) looks it up in the radioid.net user list of the node (the one that names callers on the Dashboard) and on hamdb.org, and fills **Name** (the full name, as the Log QSO button fills it) and **Grid**, only if they are empty. hamdb.org answers the node has cached are used at once; a call it has not asked about yet is asked right away (the field waits at most a few seconds). This needs the hamdb.org callsign lookup to be on (it is by default; "Look up callsigns on hamdb.org" under Settings, Station, Caller lookup), and a call you look up this way is not counted against its limit of 5000 requests a day, which only the automatic lookups of heard callers keep (the answer is saved like the others). If the call is not found, or hamdb.org does not answer in time, nothing changes (a radioid.net name is still filled); a name you typed is never replaced and your own call is not looked up. The radioid.net list has names but no grids; a grid comes from hamdb.org only, which covers some countries (the US, Canada, Germany and more, not for example Russia), so for other calls Grid stays empty. The same works in the Add and Edit dialogs.
- **Mode** and the **talkgroup** (BrandMeister, TGIF, DMR+ and Beacon) or the **link** (reflector, room or node), the caller's **DMR ID** and the **name** when it is known.
- Your **frequency** and **band** from the radio settings (the SA818 channel or the MMDVM hat's receive frequency). When the node does not know its frequency, the band (and frequency) of your most recent QSO that has a band is used instead, so you usually pick it only once. Check it when you change band. Your **grid square** is filled in too. With the callsign lookup on ("Look up callsigns on hamdb.org" under Settings, Station, Caller lookup; it is on by default), your grid and the other station's grid are filled in from hamdb.org, when it has an address for the call. It covers the US, Canada, Germany and more, not every country. If the lookup is off or hamdb.org has no grid, your grid comes from your previous QSO and the other station's grid stays empty; type either one in **Edit** (**My grid** and **Grid**). The other station's grid is looked up in the background when the call is entered, so it may appear a few seconds after the QSO starts; a grid you typed is never replaced. It is exported as the ADIF field `GRIDSQUARE` and the CSV column `gridsquare`.

### The QSO log page

The QSO log is kept in its own database file, `qso.db`, next to the **nodespot** database. Updating from an older version moves your QSOs there by itself.

**QSO log** in the menu (**Log** on a phone) lists the QSOs, newest first, 50 to a page. Search by call, filter by mode and by a date range (the dates are in the clock the **Local / UTC** switch shows; a local day is converted to the right UTC range). **Add** opens a dialog to log a finished QSO by hand: pick the **Mode** (it starts with the mode of your newest QSO), type the call, and set the start and end time (both start as now), the band and the rest; a call and a band are needed. The Call field fills an empty Name and Grid when you leave it, as in the QSO window. The Add dialog has no DMR ID field (a QSO logged from a DMR call carries the caller's ID, and **Edit** shows it). **Edit** changes any field, including the times (shown in the clock of the switch, and saved as UTC); **Delete** asks first. A QSO in progress is marked **In progress** and has an **End** button. A QSO with no band shows an amber **no band** marker, and the **Only QSOs with no band** checkbox lists just those; use **Edit** to set the band. Editing a finished QSO needs a band too.

![The QSO log](images/manual/qso-log.png)

![The Add QSO dialog, with Name and Grid filled in after leaving the Call field](images/manual/qso-add.png)

If the node's clock is not synchronized (NTP), the page and the QSO window show a warning: the times of your QSOs come from that clock.

### Import

**Import** reads an ADIF file (`.adi`) into the log: your own earlier export, or the log of another program. Choose the file and press **Import**. The dialog then says how many QSOs were imported, how many were already in the log and how many records were skipped, with the reason for each of the first ones (for example a record without a call, or a mode **nodespot** does not have, such as SSB).

![The import dialog](images/manual/qso-import.png)

A QSO is already in the log when it has the same call, starts in the same minute, is in the same mode family (all DMR networks count as one, and AllStar, EchoLink and FM as one) and, when both have a band, has the same band. Such QSOs are skipped, so you can import the same file twice. The imported QSOs count as exported, because they come from a log that already has them: **Since last export** does not offer them again. A file exported by **nodespot** keeps its exact mode (BrandMeister, TGIF and so on).

### Export

**Export** downloads the log as a file named `nodespot-qso-YYYYMMDD-HHMMSS.adi` (ADIF) or `.csv`. Pick a range. The days are always **UTC days**, whatever the log page shows (the dialog says so):

- **Since last export** (the default): the QSOs never exported, and the ones you edited after they were exported.
- **Today**, **Last 7 days**, **Last 30 days**, **All**, or your own **From** and **To** dates.

The dialog shows how many QSOs it will export before you press **Download**. QSOs still in progress are skipped; end them first. The QSOs you export are marked as exported.

![The export dialog](images/manual/qso-export.png)

QRZ.com drops records without a band. If some of the QSOs in the range have none, the dialog says "N QSOs have no band; QRZ will drop them". They are left out of the file (and not marked as exported) unless you tick **Export anyway**; **Show them in the log** closes the dialog and lists them on the QSO log page so you can set their bands.

The ADIF file sets the mode like this:

| **nodespot** mode | ADIF MODE | SUBMODE |
|---|---|---|
| BrandMeister, TGIF, DMR+, Beacon | DIGITALVOICE | DMR |
| YSF | DIGITALVOICE | C4FM |
| D-STAR | DIGITALVOICE | DSTAR |
| M17 | DIGITALVOICE | M17 |
| P25, NXDN | DIGITALVOICE | none; the network is in the comment |
| AllStar, EchoLink | FM | none |

The exact **nodespot** mode is also in the extra field `APP_NODESPOT_MODE`, which is how an import tells BrandMeister from TGIF again.

Contacts over the Internet are marked as such (`PROP_MODE` INTERNET), and the ADIF `COMMENT` (the CSV column `comment`) says how the QSO went: the network and where, then your notes, on one line. For example "BrandMeister TG 91", "YSF YSF-TEST", "AllStar 52879 (*FIRESIDE*)" or "P25 TG 10200 - nice signal". QRZ shows it. A QSO with no network name (radio only) has just your notes in it. `NOTES` holds only your notes (with their line breaks). The talkgroup, link and DMR ID are also in extra `APP_NODESPOT_` fields that other programs ignore.

You can import the ADIF file by hand on QRZ.com with a free account (Logbook, Import). There is no upload to LoTW.

## Backup and restore

A backup is one file with your station, your mode settings, the radio module settings, favorites, schedules and the QSO log. With it you can put the same node on a new SD card.

### Make a backup

1. Go to **Settings, System, Backup and restore**.
2. Tick **Include the mode passwords** only if you want the passwords in the file.
3. Press **Download backup**.

![Backup](images/manual/backup.png)

> **Unless you encrypt it, the backup file is not encrypted.** It holds your network passwords if you ticked the box, and the password hash of the node's own **nodespot** account if it has one. Keep it like a password and do not share it.

To encrypt the file, tick **Encrypt the backup** and type an **encryption password** twice, before you press **Download backup**. It needs at least 8 characters and does not have to be your node password. The file then ends in `.tar.gz.enc`. **The backup can only be restored with this password. If you forget it, the backup cannot be opened.**

A backup does not include Wi-Fi, the hostname, the time zone or your Pi's users and their passwords. Set those in Imager again.

### Restore a backup

On a freshly installed node:

1. [Sign in](#sign-in). The page **Set up your station** opens.
2. Choose the **Restore from a backup** tab.
3. Choose the backup file and press **Upload and check**. For an encrypted backup the page first asks for its **encryption password**. For a backup made before version 1.9.2 that is the password you signed in to that node with when you made it.
4. Read the summary of what will be restored, then press **Restore** and confirm.

![Restore on a new node](images/manual/setup-restore.png)

On a node that is already running, use **Settings, System, Backup and restore, Restore from a backup…**; the steps from there are the same.

Do not run the old node and the new one at the same time. Both would log in to the networks with the same details.

The QSO log is **merged**, not replaced: the QSOs already on the node stay (including the ones you logged after the backup was made), a QSO that is already there is not added twice, and a QSO you deleted after the backup comes back. A QSO that was in progress in the backup is only taken when none is in progress on the node. Backups made before version 1.4.8 are merged the same way.

A backup does not hold the [software vocoder](#the-software-vocoder). If the restored modes need it and this node does not have it, the page names them when the restore is done: press **Install**.

A restore does not change who can sign in: you stay signed in, with the same password as before. A mode whose password was not in the backup keeps its other settings and shows **Set up**; type its password once more.

## Updates

When a new version of **nodespot** is out, a yellow banner shows at the top of the Dashboard (on a computer that is only an AMBE server, on its main page), usually within about an hour:

![The update banner on the Dashboard](images/manual/update-banner.png)

- **Update now** asks you to confirm, then installs the new version. **nodespot** restarts and a call in progress is cut off.
- **What's new** opens **Settings, System, Updates** with the list of changes.
- **Later** hides the banner in every browser until the next version is out. You can still update from the Updates page.

A small count of all updates, those of the Pi's operating system included, shows next to **Settings** and next to **Updates** in its list of pages.

To check for updates yourself:

1. Go to **Settings, System, Updates**.
2. Under **nodespot**, press **Check now**. If a new version is found, press **Update to <version>** and confirm. **nodespot** restarts, a call in progress is cut off, the active link drops for a moment and the page reconnects by itself.
3. Under **System packages**, press **Install <n> updates** to update the Pi's operating system. If it says a reboot is required, press **Reboot now** when you can spare a minute.
4. **Update channel:** **Release** gets versions after testing. **Beta** gets new versions sooner and may be less stable.

![Settings, Updates](images/manual/updates.png)

You can also update on the Pi itself with `sudo apt update && sudo apt upgrade`.

## Secure page (HTTPS)

Besides the normal address, **nodespot** answers over HTTPS on port 8443 (443 if you moved **nodespot** to port 80). Browsers only allow the microphone, needed for [push-to-talk in the browser](#push-to-talk-from-the-browser), on a secure page. The normal `http://` address keeps working and is never redirected.

1. Go to **Settings, Network, Web page** and, under **Secure page (HTTPS)**, press the link under **Secure address**, for example `https://nodespot.local:8443/` (`https://nodespot.local/` on a node from the ready-made card). You can also type it yourself.
2. The browser warns that the connection is not private. The node made its own certificate, which no browser knows. Compare the **SHA-256 fingerprint** shown in the settings with the one the browser shows (in Chrome: **Not secure**, **Certificate details**; in Firefox: **Advanced**, **View Certificate**). If they match, choose **Advanced** and **Proceed** (Firefox: **Accept the Risk and Continue**).
3. Sign in. HTTP and HTTPS are separate sites for the browser, so you sign in once on each. Do the click-through once per browser.

![Settings, Network, Web page: the secure page](images/manual/https.png)

If the warning comes back, the node's name or address changed and it made a new certificate: check the fingerprint again. The **Serve nodespot over HTTPS as well as HTTP** switch (on by default) turns the secure address off. If another program uses the port, the page says so and HTTP is not affected. With firewalld, the packaged `nodespot` service opens 8443; for another port, open it yourself. The HTTPS address can be changed with `https_listen` under `[server]` in `/etc/nodespot/nodespot.conf` (default `:8443`, or `:443` when the web port is 80).

## Troubleshooting FAQ

**I cannot find `nodespot.local`.**
Wait a few minutes after power-up. Check the cable or the Wi-Fi name and password you gave Imager. Find the Pi's address in your router's device list and use it instead: `ssh pi@192.0.2.20` and `http://192.0.2.20:8080`. Some Windows and Android setups cannot resolve `.local` names.

**The installer says the system is still starting up.**
A fresh card does its first-start setup and may restart. Wait 20 to 30 minutes and run the installer again.

**I forgot the password.**
It is the password of your Linux user. If you can still log in to the Pi in another way (an SSH key, another user), set a new one with `sudo passwd <user>`. If not, write the card again; with a [backup](#backup-and-restore) you get your settings back. On a node with its own **nodespot** account, run `sudo nodespot admin reset-password <user>`.

**The page refuses my name and password.**
Use the Linux user, not `root` and not your callsign. `sudo nodespot admin list` on the Pi shows who can sign in.

**The page says "Nobody can sign in yet".**
The computer has no user with a password who may use `sudo`. On a card from Raspberry Pi Imager, write the card again and set a user name and password. On another computer, give your user a password with `sudo passwd <user>`, or make a separate account for the web page with `sudo nodespot admin create`.

**The page does not open.**
**nodespot** uses port 8080 unless you chose another one, and port 80 on a node from the ready-made card. Use `http://nodespot.local:8080` or `http://nodespot.local`. If the node still does not answer, restart it from the footer (**Restart nodespot**) or power-cycle the Pi.

**The Dashboard says "Your radio audio hasn't been tuned yet."**
Do the steps in [Tuning the audio and levels](#tuning-the-audio-and-levels), or press **Dismiss** if you do not want the reminder.

**The radio transmits, but there is no voice.**
On BrandMeister, TGIF, Beacon, DMR (other master), YSF and NXDN the [vocoder](#vocoders) is probably missing, for example on a new card after a restore. The Dashboard says so: press **Install** there.

**I cannot hear anything on the radio.**
Check [Checking with Parrot](#checking-with-parrot) first. If you do not hear yourself, check the radio interface in **Settings, Radio, Interface** and the transmit level in **Settings, Sound, Levels**. Check that the mode is active and connected on the **Dashboard**.

**Others say I am too loud or distorted (analog radio).**
Press **Auto-set** under **Sound chip** in **Settings, Sound, Levels** and talk in a normal voice. If the slider is already at the bottom, turn **Mic boost** off, press **Auto-set** again, and see [Tuning the audio and levels](#tuning-the-audio-and-levels).

**The node hears a carrier only when the channel is quiet.**
The carrier polarity is the wrong way around. In **Settings, Radio, Interface** open **Advanced: pins and polarity** and change **Carrier polarity (carrierfrom)** (SA818 boards) or **Invert COS (low is carrier)**.

**The PiHat card says the radio cannot be programmed.**
Do the three steps in the **Set up your SHARI PiHat** card in order, including the restart. Open **Details** to see what is still using the serial port.

**A mode says "Needs a vocoder".**
Press **Install** there, or choose a stick or an AMBE server on **Settings, AMBE, Vocoders**. See [Vocoders](#vocoders). The software vocoder needs the 64-bit operating system.

**A mode says "Set up".**
It is missing a required value, usually a password or an ID. Open its settings and fill in the fields marked with a red star. For DMR, add your DMR ID in **Settings, Station, Callsign and ID**.

**EchoLink does not log in.**
The message names the callsign **nodespot** used ("EchoLink refused the login for N0CALL-L"). Check that this exact callsign (the `-L` or `-R` one) is validated at echolink.org and that the password is the one for it, not your phone app's. To log in as the other kind, change **Node type** (with the callsign box empty) or type the full callsign. Make EchoLink the active mode; the directory search only works once it has logged in.

**The reflector or talkgroup list is empty.**
The lists download once a day. Open **Settings, Station, Host lists** and press **Refresh**. The node needs internet access.

**My hat's radio shows signal but nothing is decoded.**
Check, in order: the radio's channel uses the same **color code** as the hat (default 1); the radio's channel frequency equals the hat's **Receive frequency**; the radio uses the right slot (TS2 for a simplex hat); and the radio sends a **group call** to a talkgroup in its list. If the audio breaks up, tune the **DMR receive offset** (see [Calibration](#calibration)). The **MMDVM modem** card must say the hat answers; if not, press **Prepare the Pi** and then **Reset modem**.

On a hat set to YSF, NXDN or P25 there is no color code or slot. Check the **NXDN RAN** or the **P25 NAC (hex)**, that an NXDN radio is on the narrow (4800, 6.25 kHz) kind, and the mode's own receive offset (run the receive tuner in that mode): see [YSF, NXDN and P25 radios](#ysf-nxdn-and-p25-radios).

**I hear nothing from the network on my radio (MMDVM hat).**
The hat must transmit: the callsign and DMR ID set in **Settings, Station, Callsign and ID**, the frequencies in **Settings, Radio, Channel**, **RF power** above 0, and no restore hold (press **Save** after a restore), or the hat only listens. Check that a mode is active and linked, and that the radio's channel slot matches the mode's timeslot. For ASL, EchoLink, P25 and M17 you need a [vocoder](#vocoders). On a duplex hat the radio must be on a slot the mode is linked to.

**My AMBE stick or AMBE server does not work.**
Open **Settings, AMBE, Vocoders**: it says what is wrong.

- A stick that is not in the list: unplug it, plug it in again and reload the page. Only one program can use a stick, so stop any other AMBE server on that computer.
- "Not answering" on an AMBE server: check that the other computer is on, that its Vocoders page shows the stick as **Ready**, and that the address and port are the ones it shows. A firewall between them must let UDP 2460 (and the ports after it) through.
- Short dropouts with a server: usually Wi-Fi. Try a network cable, or 5 GHz.

The log of the node has lines that start with "AMBE vocoder" (ready, call summary, timeouts). The log of the server, on the computer with the stick, is `journalctl -u nodespot-ambe`.

**A mode says "Needs a vocoder" on my hat.**
ASL, EchoLink, P25 and M17 need one to reach a DMR radio. See [The vocoder on a hat](#the-vocoder-on-a-hat).

**My Parrot reply does not come back (MMDVM hat).**
Make the call on a talkgroup in your radio's group list, speak for at least a second, and unkey. The reply plays after the **Playback delay (ms)** (1 second by default) on the same slot. A key-up while the reply is playing is ignored. The hat must transmit (see Transmit above).

**Switching modes from my radio does nothing.**
Check that **Switch modes from the radio** is on in **Settings, Radio, Dial plan**. On a hat, make a **private** call (not a group call) to the code, from your station's DMR ID or an ID listed in **Also allowed to switch**. On an analog radio, key up, wait a moment, press `*`, the code, then `#`, and hold each key a moment.

**How do I read the node's log?**
On the Pi run:

```sh
journalctl -u nodespot-node --since "10 min ago"
```

Lines such as "mode switch refused for ID", "the AMBE vocoder is not answering" or "AMBE vocoder answer timed out" (a chip) usually name the problem. Include them when you ask for help.

**A caller is not on the map.**
The map needs the caller's place from the lists in **Settings, Station, Caller lookup**; a caller without one is named in the card only. Calls under 2 seconds, and callers older than 30 minutes or beyond the last 10, are not shown. On a hat with two timeslots, check the **TS1 | TS2** switch.

**There is no radio audio on my old Pi Zero W.**
Radio audio is not supported on 32-bit boards. Use a Raspberry Pi Zero 2 W or newer with the 64-bit system.

**I need to send information to someone who helps me.**
Go to **Settings, System, Diagnostics**. Leave **Hide my callsign and public IP address** ticked, press **Download diagnostics** and read the file before you share it. Passwords and secrets are replaced by `<redacted>`.

![Diagnostics](images/manual/diagnostics.png)

## Getting help

**Questions and ideas:** ask in the **nodespot** forum: <https://github.com/w1jar/nodespot/discussions>. Say which **nodespot** version, computer and radio board or hat you have. Posting needs a free GitHub account; reading does not.

**Bugs:** report them on the issues page: <https://github.com/w1jar/nodespot/issues>. The quickest way is **Report a bug** in **nodespot** (**Settings, System, Account and about**, or the station sheet on the Dashboard): it opens the form with your version, hardware, radio and OS already filled in. Add the diagnostics file if you can. Never paste passwords into an issue or a forum post.

---

*When the nodespot screens change, run `make manual` to retake the screenshots and rebuild the PDF.*
