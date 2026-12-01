# nodespot installation and configuration manual

For nodespot 1.0.7

<!-- The line above is the one place the version is written. scripts/manual-pdf.mjs reads it for the PDF footer.
     When the UI changes, run `make manual` to retake the screenshots and rebuild docs/nodespot-manual.pdf. -->

This manual takes you from an empty SD card to a working radio node. You do not need to know Linux. Every step is a click, a short typed line or a setting you copy from this page.

A PDF version of this manual is in [docs/nodespot-manual.pdf](nodespot-manual.pdf).

## Contents

1. [What you need](#what-you-need)
2. [Preparing the SD card](#preparing-the-sd-card)
3. [Installing nodespot](#installing-nodespot)
4. [First-run setup](#first-run-setup)
5. [Radio setup](#radio-setup)
6. [The modes](#the-modes)
7. [Favorites and schedules](#favorites-and-schedules)
8. [Backup and restore](#backup-and-restore)
9. [Updates](#updates)
10. [Troubleshooting FAQ](#troubleshooting-faq)
11. [Getting help](#getting-help)

## What you need

- **A Raspberry Pi.** A Raspberry Pi Zero 2 W or newer. Use the **64-bit** operating system; it gets every feature.
- **A microSD card**, 16 GB or larger, and a way to plug it into your computer.
- **A radio interface**, one of these:
  - a **SHARI USB** board (this includes the SHARI PiXX boards: Pi3U, Pi3V, Pi4U and Pi4V),
  - a **SHARI PiHat** (this includes the PiHat Neo and the Unistorm and 52Pi case versions),
  - a **URI-type CM108 USB interface** wired to your own radio.
- **A power supply** for the Pi, and either an Ethernet cable or your Wi-Fi name and password.
- **A computer** on the same network, to prepare the card and to use the nodespot web page. No monitor or keyboard is needed for the Pi.
- **Accounts for the networks you want**, for example an AllStarLink node number and password, or an EchoLink registration. You can add these later, one mode at a time.

> **32-bit boards.** An older Raspberry Pi, such as the original Pi Zero W, can only run the 32-bit operating system. nodespot installs there as a hotspot and network node: the digital networks work, but the software AMBE vocoder and radio audio through a local radio interface are not supported. The radio board can still be programmed. If you have a Pi Zero 2 W or newer, use the 64-bit system.

## Preparing the SD card

You write the operating system to the card with the free Raspberry Pi Imager program on your computer. These steps use Imager version 2. Imager asks one question per page; press **NEXT** after each one.

1. Install [Raspberry Pi Imager](https://www.raspberrypi.com/software/) (version 2.0 or later) on your computer, plug in the SD card and start Imager.
2. **Device.** Choose your Raspberry Pi model. The Zero models are further down the list.

   ![Imager, choose the device](images/manual/imager-1-device.png)

3. **OS.** In the list of operating systems, choose **Raspberry Pi OS (other)**.

   ![Imager, Raspberry Pi OS (other)](images/manual/imager-2-os-other.png)

   Then choose **Raspberry Pi OS Lite (64-bit)**. "Lite" means no desktop, which is what you want.

   ![Imager, Raspberry Pi OS Lite (64-bit)](images/manual/imager-3-os-lite.png)

4. **Storage.** Choose your SD card. Check the name and size twice: everything on the card is erased.

   ![Imager, choose the storage](images/manual/imager-4-storage.png)

5. **Customisation: Hostname.** Type `nodespot`. This is the name you will use to find the Pi on your network.

   ![Imager, hostname](images/manual/imager-5-hostname.png)

6. **Customisation: Localisation.** Choose your capital city, time zone and keyboard layout. The time zone matters: schedules run in the node's time.

   ![Imager, localisation](images/manual/imager-6-localisation.png)

7. **Customisation: User** (the page says "Choose username"). Type a **Username** and a **Password**. The username may use only lowercase letters, numbers, underscores and hyphens. This manual uses `nodespot`. Write both down: you need them once, to run the installer.

   ![Imager, user](images/manual/imager-7-user.png)

8. **Customisation: Wi-Fi.** Skip this step if the Pi uses an Ethernet cable. Otherwise keep the **Secure Network** tab (use **Open Network** only for a network without a password), then type the **SSID** (your Wi-Fi name; in this manual, `MyWiFi`), the **Password** and the same password again in **Confirm password**. Tick **Hidden SSID** only if your network does not broadcast its name.

   ![Imager, Wi-Fi](images/manual/imager-8-wifi.png)

9. **Customisation: Remote access** (the page says "SSH authentication"). Turn on **Enable SSH**. You need it to run the installer. Then choose how to log in: password authentication is the simple choice, and it uses the username and password from step 7.

   ![Imager, remote access](images/manual/imager-9-remote-access.png)

10. **Customisation: Raspberry Pi Connect.** This is optional and nodespot does not need it. You can leave it off.
11. **Writing.** Click **Write**, then confirm the warning that the card will be erased. Wait until Imager has finished both writing and verifying.
12. When Imager says it is done, eject the card in your operating system before you remove it, because Imager does not always unmount the card itself. On Windows use "Safely Remove Hardware", or right-click the drive and choose Eject. On a Mac, eject it in Finder.
13. Put the card in the Pi, plug in Ethernet if you use it, and connect the power. **Wait about five minutes.** The first start does some setup of its own and may restart once.

## Installing nodespot

You type one line on the Pi, from your computer.

1. Open a terminal on your computer. On Windows 10 and 11 use PowerShell; on a Mac use Terminal.
2. Check that the Pi is on the network:

   ```sh
   ping nodespot.local
   ```

   If you get replies, press Ctrl+C to stop. If not, look for the Pi's address in your router's list of devices and use that address instead of `nodespot.local` below.

3. Log in to the Pi (use the user name you chose, and type your password when asked):

   ```sh
   ssh pi@nodespot.local
   ```

   The first time, answer `yes` when it asks about the fingerprint.

4. Run the installer:

   ```sh
   curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo sh
   ```

   It adds the signed nodespot software source, installs nodespot and prints a **one-time setup link** at the end. This takes a few minutes.

   If the installer says the system is still finishing its first start, wait a while and run it again. It will not change anything until the Pi is ready.

5. Copy the setup link. It looks like `http://nodespot.local:8080/#/setup?code=123456`. If you lose it, show it again on the Pi with:

   ```sh
   sudo nodespot admin setup-code
   ```

6. Open the link in a web browser on any device on the same network. (The web page is on port 8080 unless you chose another.)

Later, you sign in at `http://nodespot.local:8080`:

![The sign-in page](images/manual/login.png)

## First-run setup

### Create the administrator

1. On the **nodespot setup** page, the **Create admin** tab is selected. The setup code is already filled in from the link.
2. Type an **Admin username** and a **Password** (at least 8 characters). Type the password again in **Confirm password**.
3. Press **Create admin and sign in**.

![Create the administrator](images/manual/setup-admin.png)

> **Replacing an old node?** Choose the **Restore from a backup** tab instead. You need the setup code and the backup file. See [Backup and restore](#backup-and-restore).

### Set up your station

The next page is **Set up your station**. Only the callsign is required. You can change everything here later in **Settings**.

1. **Station callsign:** your callsign.
2. **Frequency (MHz)**, **CTCSS / DCS** and **Squelch (0 to 8):** the channel for the radio board. These show only for a board with a built-in radio module (SHARI). For a URI-type interface you set the frequency on the radio itself.
3. **Narrow channel (12.5 kHz):** tick it for a narrow-band channel.
4. **Identify the station:** keep it on if the node should send your callsign. You, the license holder, are responsible for station identification.
5. **Digital IDs** (optional): your **DMR ID** (used by BrandMeister, TGIF and DMR) and your **NXDN ID**.
6. **Radio interface:** leave it on **Automatic** unless the page picked the wrong board. See [Radio setup](#radio-setup).
7. Press **Finish setup**.

![Set up your station](images/manual/setup-station.png)

The **Dashboard** opens. It shows the station, who is calling, your pinned favorites and the last heard stations.

![The Dashboard](images/manual/dashboard.png)

On a phone the same page looks like this, and the menu button at the top right opens the pages:

![The Dashboard on a phone](images/manual/dashboard-phone.png)

The pages are **Dashboard**, **Modes**, **Schedules** and **Settings**. Settings has seven groups: **Station**, **Access**, **System**, **Maintenance**, **About** and **Account**. Under **Station** you find the tabs **Station**, **Radio**, **Audio**, **Caller lookup** and **Host lists**.

![Settings, Station](images/manual/settings-station.png)

To add other people, use **Settings, Access, Add user**. A user can be an admin, an operator or a viewer.

## Radio setup

Go to **Settings, Station, Radio**. The **Interface** card has a **Radio interface** list. **Automatic** works for most people: the line under the list tells you what nodespot found ("Detected: ...") and what it thinks the board is ("Looks like: ...").

![Settings, Radio, Interface](images/manual/radio-interface.png)

Pick your board from the list if it is wrong:

| Your hardware | Pick |
| --- | --- |
| SHARI USB, SHARI PiXX (Pi3U, Pi3V, Pi4U, Pi4V) | **SHARI USB (Pi3/Pi4)** |
| SHARI PiHat, PiHat Neo, Unistorm or 52Pi case version | **SHARI PiHat / Pi Zero** |
| Another board with a CM108-type sound chip and an SA818 radio module | **Generic SA818 board** |
| A URI-type CM108 or CM119 USB interface on your own radio | **USB interface (URI-style)** |
| No radio at all | **None (radioless)** |

### SHARI USB

1. Plug the board into a USB port on the Pi.
2. Choose **SHARI USB (Pi3/Pi4)** (or leave **Automatic** on).
3. Set the channel in the **Channel** card (see below) and press **Save**. The node programs the radio module for you.

### SHARI PiHat

The PiHat's radio module talks to the Pi's own serial port. The Pi normally uses that port for a text login screen, so nodespot has to switch it over once. A card with three steps guides you.

1. Choose **SHARI PiHat / Pi Zero** (or leave **Automatic** on). The card **Set up your SHARI PiHat** appears.
2. **Step 1, Turn on the Pi's serial port:** press **Prepare serial port**.
3. **Step 2, Restart the Pi:** press **Restart** and confirm. It takes about a minute, and the page reconnects by itself.
4. **Step 3, Program the radio:** press **Program the radio**. The card then says that your PiHat is set up.

![The PiHat card, first step](images/manual/pihat-serial-setup.png)

![The PiHat card, after the first step](images/manual/pihat-serial-restart.png)

If something goes wrong, open **Details** in the card. It lists the port and what is using it. **Check again** tests the port once more.

### URI-type interfaces

1. Plug the interface into a USB port and choose **USB interface (URI-style)**.
2. Set the frequency, tones and squelch on the radio itself. nodespot only keys the radio (PTT) and listens for the carrier.
3. If the node hears a carrier only when the channel is quiet, open **Advanced: pins and polarity** and tick **Invert COS (low is carrier)**.

### The channel (SHARI and other SA818 boards)

The **Channel** card sets the radio module:

![Settings, Radio, Channel](images/manual/radio-channel.png)

- **Frequency (MHz)**, **CTCSS / DCS** (a tone such as `100.0`, or a DCS code such as `D023N`; empty for none) and **Squelch (0 to 8)**.
- **Narrow channel (12.5 kHz)**, **Volume (1 to 8)**, **Tail tone** and the **Filters**. The defaults are fine to start with.
- Press **Save**. nodespot programs the module when a value has changed. **Program the SA818** programs it again by hand.

### Tuning the audio and levels

Go to **Settings, Station, Audio**. The **Tuning** card has two steps. If your radio audio has not been tuned yet, the Dashboard also shows a **Tune now** button.

**1. Receive**

1. Take a handheld radio and talk on the node's frequency.
2. Press **Auto-set** and keep talking in a normal voice. The meter shows your level.
3. The card reports whether the level is good. You can also move the **Receive level (sound chip)** slider yourself.

![Audio tuning, receive](images/manual/audio-tuning-receive.png)

**2. Transmit**

1. Press **Next: transmit**, then **Send test tone**. The node sends a 1 kHz tone for 5 seconds.
2. Listen on a handheld. Move the **Transmit level (sound chip)** slider until the tone is clear and not distorted, about as loud as other stations. There is no Auto-set here, because the node cannot hear what it sends.

![Audio tuning, transmit](images/manual/audio-tuning-transmit.png)

### Checking with Parrot

Parrot plays your voice back to you. It needs no network and no account, so it proves that the radio and the audio work.

1. Go to **Modes** and choose **Parrot**, then press **Start parrot**. (On the Audio tab, **Switch to parrot** does the same.)
2. Key your radio, say a few words and unkey.
3. A moment later you hear yourself. The card shows the **Last test** level.
4. Press **Stop parrot** when you are done.

![Parrot](images/manual/mode-parrot.png)

If you hear yourself clearly, the radio side is finished. Now choose a network.

## The modes

nodespot has one radio and works in **one mode at a time**: ASL, EchoLink, BrandMeister, TGIF, DMR (other master), YSF, P25, NXDN, M17 or Parrot. Whatever mode is active, its audio goes out on the radio. Networks are never bridged to each other.

The **Modes** page has a button for each mode. The active one has a check mark. A mode marked **Set up** still needs its settings. A mode marked **Needs vocoder** needs the software AMBE vocoder (see below).

![The Modes row](images/manual/modes-row.png)

For every mode the steps are the same:

1. Open **Modes** and press the mode's button.
2. Open its settings (the collapsible **<mode> settings** card below the mode card), fill in the fields and press **Save**.
3. Type or search for a target in the input row and press **Connect**. Connecting makes that mode the active one. **Make active** switches to the mode without connecting.
4. To leave, press **Disconnect**: on the linked row of the list (the row's **Connect** button turns into it), or next to the linked target at the top when that target is not in the list. **Stop <mode>** makes no mode active and the radio goes idle.

The node remembers the last target of each mode. After a restart it reconnects there, unless you disconnected on purpose. **Reconnect** connects to the last target again.

On a phone the page stacks into one column:

![The Modes page on a phone](images/manual/modes-phone.png)

If you do not use some modes, press **Edit** in the Modes row and untick them, or use **Hide this mode** in the mode's settings. Settings, favorites and schedules stay.

### The software AMBE vocoder

BrandMeister, TGIF, DMR (other master), YSF and NXDN carry voice in a format that needs the **software AMBE vocoder**. It is not installed at first. It needs the 64-bit system and an internet connection.

1. Open one of those modes and its settings. A yellow box says **Needs the software AMBE vocoder**.
2. Press **Install**. A banner shows the progress. It can take a few minutes.
3. When it finishes, all of those modes lose their **Needs vocoder** tag.

You only do this once. (You can also install it during the install by running the installer with `NODESPOT_VOCODER=1`: `curl -fsSL https://w1jar.github.io/nodespot/install.sh | sudo NODESPOT_VOCODER=1 sh`.) P25 and M17 do not need it.

### ASL (AllStarLink)

You need an AllStarLink account with a node number and a node password.

1. Open **Modes, ASL, ASL settings**.
2. Fill in **Node number** and **Node password**. (**Advanced** has the **Registration server**; leave it alone.)
3. Press **Save**. The node registers by itself; the mode shows **Registered** or the reason it is not.
4. In the input row, type a node number, a callsign or a name. The search lists matching ASL nodes. Press **Connect**.
5. Press **Disconnect** on the linked node's row to leave the node.

![ASL](images/manual/mode-asl.png)

![ASL settings](images/manual/mode-asl-settings.png)

### EchoLink

A radio node needs its own EchoLink registration. It logs in as your callsign followed by **-L** (a simplex link) or **-R** (a repeater), for example `N0CALL-L`. `N0CALL-L` and `N0CALL-R` are two separate EchoLink registrations, each with its own password, and each must be validated at echolink.org. Neither is the callsign you use in the EchoLink phone app. Register and validate the one you need before you connect.

1. Open **Modes, EchoLink, EchoLink settings**.
2. **Node type:** choose **Simplex link (-L)** (the default) for a node with one radio on one frequency, or **Repeater (-R)** if the node works as a repeater.
3. **EchoLink callsign:** leave it empty to log in as your station callsign plus the suffix of the node type, for example `N0CALL-L`. The box shows that name in gray as a placeholder ("from station: N0CALL-L"), and it changes when you change the node type. If you type a callsign, it is used exactly as typed and the node type is ignored.
4. If your own callsign has no **-L** or **-R**, a warning says: "Without -L or -R this is a single-user login; EchoLink expects a radio node to use -L or -R." It is only a warning; nodespot does not block the login.
5. **EchoLink password:** the password of that node registration (the `-L` or `-R` one, not the phone app's).
6. Press **Save**, then press **Make active**. nodespot logs in to EchoLink.
7. Search for a callsign or node number in the input row and press **Connect**. The directory search works only after EchoLink has logged in; a number or callsign you type in full still connects.

If the EchoLink directory refuses the login, the mode shows a message such as "EchoLink refused the login for N0CALL-L" with the callsign it used, and what to check: that the callsign is validated at echolink.org and that the password belongs to that callsign.

![EchoLink](images/manual/mode-echolink.png)

### DMR: BrandMeister, TGIF and DMR (other master)

You need a DMR ID (your station settings have the field) and, for BrandMeister and TGIF, the **hotspot security password** from your account on that network. Install the software AMBE vocoder first.

**BrandMeister**

1. Open **Modes, BrandMeister, BrandMeister settings**.
2. **DMR ID:** your DMR ID (empty means the one from your station).
3. **Hotspot security password:** the password from your BrandMeister account.
4. **Master server:** start typing a country or a number; pick the master closest to you from the list.
5. **Save**. In the input row, type a talkgroup number, for example `91`, and press **Connect**.

![BrandMeister](images/manual/mode-brandmeister.png)

**TGIF:** enter your **DMR ID** and the **Hotspot password**, press **Save**, then connect to a talkgroup the same way.

**DMR (other master):** use this for any other Homebrew (MMDVM) master. Enter your **DMR ID**, pick or type the **Master server** (`host` or `host:port`) and, if the master needs it, the **Master password**. Then connect to a talkgroup.

### YSF

1. Open **Modes, YSF, YSF settings**. Check **Callsign** (empty means the station callsign) and press **Save**. Install the software AMBE vocoder if asked.
2. In the input row, search by name or number and press **Connect**.

![YSF](images/manual/mode-ysf.png)

If the list of reflectors is empty, it has not downloaded yet. Open **Settings, Station, Host lists** and press **Refresh**.

![Settings, Host lists](images/manual/host-lists.png)

### P25

1. Open **Modes, P25, P25 settings**. Check **Callsign** and **DMR ID** and press **Save**. P25 needs no vocoder.
2. In the input row, search for a talkgroup and press **Connect**.

![P25](images/manual/mode-p25.png)

### NXDN

1. Open **Modes, NXDN, NXDN settings**. Check **Callsign** and **NXDN ID** and press **Save**. Install the software AMBE vocoder if asked.
2. In the input row, search for a talkgroup and press **Connect**.

![NXDN](images/manual/mode-nxdn.png)

### M17

1. Open **Modes, M17, M17 settings**. Check **Callsign** and the **Module** (the default is C) and press **Save**. M17 needs no vocoder.
2. In the input row, search for a reflector, choose the module next to the box and press **Connect**.

![M17](images/manual/mode-m17.png)

## Favorites and schedules

### Favorites

Every mode has its own list under the input row, headed with its target label (Talkgroups, Reflectors, Nodes). The list holds your favorites; on BrandMeister (Homebrew) and DMR+ it also holds the static talkgroups, each with a badge and a lock.

1. To save the target you typed, press the **star** on its row in the list (a target you typed appears there as a row). Or press **Add** in the list header to type one in. You can also put it in a group.
2. Press a favorite to connect. This also switches to its mode.
3. Press the **pin** next to a favorite to show it on the Dashboard under **Pinned**, where it connects with one tap.
4. The **...** menu has **Edit**, **Move earlier**, **Move later** and **Remove**.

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

## Backup and restore

A backup is one file with your station, your mode settings, the radio module settings, the nodespot users, favorites and schedules. With it you can put the same node on a new SD card.

### Make a backup

1. Go to **Settings, Maintenance, Backup & restore**.
2. Tick **Include the mode passwords** only if you want the passwords in the file.
3. Press **Download backup**.

![Backup](images/manual/backup.png)

> **The backup file is not encrypted.** It holds the nodespot password hashes and, if you ticked the box, your network passwords. Keep it like a password and do not share it.

A backup does not include Wi-Fi, the hostname, the time zone or your Pi user accounts. Set those in Imager again.

### Restore a backup

On a freshly installed node:

1. Open the setup link from the installer (or run `sudo nodespot admin setup-code` for the code).
2. Choose the **Restore from a backup** tab and make sure the **Setup code** is filled in.
3. Choose the backup file and press **Upload and check**.
4. Read the summary of what will be restored, then press **Restore** and confirm.

![Restore on a new node](images/manual/setup-restore.png)

On a node that is already running, use **Settings, Maintenance, Backup & restore, Restore from a backup...** and type your password to confirm.

Do not run the old node and the new one at the same time. Both would log in to the networks with the same details.

After the restart, sign in with your old account. A mode whose password was not in the backup shows **Set up** again; type its password once more.

## Updates

nodespot tells you when an update is ready: a count shows next to **Settings** and on the Updates tab.

1. Go to **Settings, System, Updates**.
2. Under **nodespot**, press **Check now**. If a new version is found, press **Update to <version>** and confirm. nodespot restarts, the active link drops for a moment and the page reconnects by itself.
3. Under **System packages**, press **Install <n> updates** to update the Pi's operating system. If it says a reboot is required, press **Reboot now** when you can spare a minute.
4. **Update channel:** **Release** gets versions after testing. **Beta** gets new versions sooner and may be less stable.

![Settings, Updates](images/manual/updates.png)

You can also update on the Pi itself with `sudo apt update && sudo apt upgrade`.

## Troubleshooting FAQ

**I cannot find `nodespot.local`.**
Wait a few minutes after power-up. Check the cable or the Wi-Fi name and password you gave Imager. Find the Pi's address in your router's device list and use it instead: `ssh pi@192.0.2.20` and `http://192.0.2.20:8080`. Some Windows and Android setups cannot resolve `.local` names.

**The installer says the system is still starting up.**
A fresh card does its first-start setup and may restart. Wait 20 to 30 minutes and run the installer again.

**I lost the setup link, or I forgot the password.**
On the Pi, run `sudo nodespot admin setup-code` to show the setup link code again. To set a new password for a user, run `sudo nodespot admin reset-password <user>`. `sudo nodespot admin list` lists the accounts.

**The page does not open.**
nodespot uses port 8080 unless you chose another one. Use `http://nodespot.local:8080`. If the node still does not answer, restart it from the footer (**Restart nodespot**) or power-cycle the Pi.

**The Dashboard says "Your radio audio hasn't been tuned yet."**
Do the steps in [Tuning the audio and levels](#tuning-the-audio-and-levels), or press **Dismiss** if you do not want the reminder.

**I cannot hear anything on the radio.**
Check [Checking with Parrot](#checking-with-parrot) first. If you do not hear yourself, check the radio interface in **Settings, Station, Radio** and the transmit level in **Settings, Station, Audio**. Check that the mode is active and connected on the **Modes** page.

**The node hears a carrier only when the channel is quiet.**
The carrier polarity is the wrong way around. In **Settings, Station, Radio** change **Carrier polarity (carrierfrom)** (SA818 boards) or tick **Invert COS (low is carrier)** under **Advanced: pins and polarity**.

**The PiHat card says the radio cannot be programmed.**
Do the three steps in the **Set up your SHARI PiHat** card in order, including the restart. Open **Details** to see what is still using the serial port.

**A mode says "Needs vocoder".**
Open the mode's settings and press **Install** in the yellow box. See [The software AMBE vocoder](#the-software-ambe-vocoder). It needs the 64-bit operating system.

**A mode says "Set up".**
It is missing a required value, usually a password or an ID. Open its settings and fill in the fields marked with a red star. For DMR, add your DMR ID in **Settings, Station, Station**.

**EchoLink does not log in.**
The message names the callsign nodespot used ("EchoLink refused the login for N0CALL-L"). Check that this exact callsign (the `-L` or `-R` one) is validated at echolink.org and that the password is the one for it, not your phone app's. To log in as the other kind, change **Node type** (with the callsign box empty) or type the full callsign. Make EchoLink the active mode; the directory search only works once it has logged in.

**The reflector or talkgroup list is empty.**
The lists download once a day. Open **Settings, Station, Host lists** and press **Refresh**. The node needs internet access.

**There is no radio audio on my old Pi Zero W.**
Radio audio is not supported on 32-bit boards. Use a Raspberry Pi Zero 2 W or newer with the 64-bit system.

**I need to send information to someone who helps me.**
Go to **Settings, Maintenance, Diagnostics**. Leave **Hide my callsign and public IP address** ticked, press **Download diagnostics** and read the file before you share it. Passwords and secrets are replaced by `<redacted>`.

![Diagnostics](images/manual/diagnostics.png)

## Getting help

Ask a question or report a problem on the nodespot issues page: <https://github.com/w1jar/nodespot/issues>. The quickest way is **Settings, About, Report a bug** in nodespot: it opens the form with your versions already filled in. Add the diagnostics file if you can. Never paste passwords into an issue.

---

*When the nodespot screens change, run `make manual` to retake the screenshots and rebuild the PDF.*
