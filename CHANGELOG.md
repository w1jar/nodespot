# nodespot changelog

Release notes are taken from the section of the tag being released
(`## [X.Y.Z]`) when the tag has no annotation.

## [1.9.13] - 2027-01-02

### Added
- Record voice (Settings, Vocoders, Advanced): saves the sound before and after the vocoder, to find out why a transmission sounds bad

### Fixed
- Less warble with an AMBE stick, also one on an AMBE server: its noise suppressor is turned on
- A digital radio on an MMDVM hat sounds clear on AllStar, EchoLink and other modes that need its voice decoded: it was garbled

## [1.9.12] - 2027-01-01

### Added
- TX audio for SA818 and K4H818 radio boards: up to 5, 5.5 or 6 kHz for AllStar calls with Opus (Settings, Radio, Channel)

### Changed
- "Narrow channel" is now "FM bandwidth": Narrow (12.5 kHz) or Wide (25 kHz)
- The radio interface list has its own entry for a USB sound device with no radio, in place of the switch under Levels
- "USB interface (URI-style)" is now "USB radio interface (URI-style)", and "None (radioless)" is now "None"
- Less CPU load with a USB radio interface or radio board, most of all while nothing happens
- If you change TX audio, set it back to Standard before going back to 1.9.11 or older: those versions cannot load a configuration with it

### Fixed
- The Now calling bar lines up with the left edge of the page again

## [1.9.11] - 2027-01-01

### Fixed
- AllStar: with incoming connections on, the parrot 55553 no longer says your node is unreachable

## [1.9.10] - 2027-01-01

### Added
- AllStar: Opus audio at 48 kHz with nodes that support it; other nodes get µ-law as before (can be turned off)
- Listen and push-to-talk in the browser carry the full sound of an Opus call
- USB sound devices with no radio behind them can play and send Opus calls at 48 kHz (Settings, Sound, Levels, Advanced)
- The ASL tile shows HD on a link with Opus

### Changed
- If you turn Opus off, turn it on again before going back to 1.9.9 or older: those versions cannot load a configuration with it off

### Fixed
- The "connecting to" message now changes to "connected to" when the link is up, or says why it failed

## [1.9.9] - 2027-01-01

Everything new since 1.8:

### Added
- Listen bar at the bottom of every page while you listen: sound meter, mute, volume, talk button, microphone and speaker choice
- **Radio levels** on the Dashboard: how the network sounds on your radio and how you sound on the network
- AMBE server built in: other nodes can use this one's USB sticks and software vocoder
- Vocoders page in Settings: software, a USB stick or an AMBE server, also one for each timeslot
- Use a computer without a radio only as an AMBE server
- D-Star: talk from the browser without an AMBE stick
- D-Star radios on an MMDVM hat (experimental), with reflector linking and caller names on the radio
- YSF: DG-ID

### Changed
- One Listen button in the header instead of Auto Listen, Enable PTT and the buttons on each tile
- New layout for the Dashboard tiles, the Now Calling map and the phone header
- The RX and TX levels moved from the station popup to Radio levels
- D-Star is no longer marked Experimental, and sounds clearer without an AMBE stick
- P25 and YSF wide voice: more natural voices
- Encrypted backups have their own password
- The installer asks no questions: it sets up a normal node

### Fixed
- Listen: fewer clicks, also over plain http
- Lost packets are smoothed over on D-Star, DMR, BrandMeister, TGIF and YSF
- AMBE sticks and servers: fewer dropouts, and the end of a call is no longer cut off
- Signing in on the `http://` address works again after you have signed in on the `https://` address
- Split: the OLED and Nextion displays show calls on TS1 too

## [1.9.8] - 2026-12-31

### Added
- D-Star radios on an MMDVM hat (experimental): turn on **Experimental modes**, then set **MMDVM mode** to D-Star
- Link and unlink D-Star reflectors from a D-Star radio
- A D-Star radio shows the caller's name with their state, province or country (**Show caller names on the radio** in the D-Star settings)
- AMBE server: **Software** does D-Star too, for other programs that use the server

## [1.9.7] - 2026-12-30

### Added
- **Radio levels** button on the Dashboard: how the network sounds on your radio and how you sound on the network, for analog radios and MMDVM hats
- D-Star on an MMDVM hat: the Dashboard tile and the D-Star settings say that the hat does not transmit it
- Vocoders page: each timeslot has its own choice of software, USB stick, AMBE server or none
- Two AMBE servers, one for each timeslot

### Changed
- The RX and TX levels moved from the station popup to Radio levels
- The Dashboard's status line says MMDVM or ANALOG for the kind of node, not HAT or RADIO
- **Hat mode** in Settings, Radio, Channel is now called **MMDVM mode**

### Fixed
- Settings, Sound, Levels: with AGC off, the slider sets the gain instead of doing nothing
- EchoLink on an MMDVM hat: a station linked by callsign or conference name is heard on its node number, not on TG 99
- A reply on TG 99 talks on the linked station or reflector when its calls arrive on TG 99
- Vocoder install: no longer fails when the DVSwitch website's certificate has expired

## [1.9.6] - 2026-12-30

### Added
- After an update from 1.8, a one-time note on the Dashboard says where Listen is now
- A new nodespot version shows as a banner on the Dashboard, within about an hour of its release

### Changed
- Dashboard tiles: less space at the top and beside the flag; the settings, off and disconnect buttons are closer together
- On a phone the header is a row of named buttons: every page is one tap away
- Listen bar: the talk button is in the middle, the meter runs along the top edge, and a sliders button opens the audio panel
- The Listen button on the Dashboard is blue while Listen is off
- Map: the buttons and cards have the same corners as the rest of the app, and the call card has less space at the sides and beside the flag

### Fixed
- Turning push-to-talk from the browser on or off shows at once on every open page, the map included
- Beacon: the set-up steps match qso1.net (**No install (openSPOT)**, then copy the server address, port and password), and the Hotspot key field is now called Password

## [1.9.5] - 2026-12-30

### Changed
- Tiles on a phone: the call timer and the Listen mark line up with the callsign, as on the map
- Microphone meter: it moves more slowly, like the Listen meter

## [1.9.4] - 2026-12-30

### Changed
- D-Star is no longer marked Experimental
- Listen bar: the sound meter moves more slowly

## [1.9.3] - 2026-12-30

### Changed
- Nextion, N5NZZ layout: in Split, calls of every mode show on the DMR page, in the boxes of their timeslot

### Fixed
- Split: the OLED and Nextion displays show calls on TS1 too, not only TS2

## [1.9.2] - 2026-12-29

### Added
- Listen bar at the bottom of every page while you listen: sound meter, mute, volume, talk button, and microphone and speaker choice; large on the map, slim elsewhere
- Set your browser mic level by hand: one gain for digital modes, one for analog
- The Listen bar says so when it is muted

### Changed
- One Listen button in the header instead of Auto Listen, Enable PTT and the buttons on each tile
- The talk button waits 2 seconds after the destination changes, so you see where you will talk first
- Now calling on the map: larger flag, name and place under the callsign, no Google Maps link
- The caller in the Dashboard tiles has the same layout as on the map
- During a call only the border of a Dashboard tile lights up, not its background
- The Dashboard tiles have the darker background of the map's Now calling card
- Encrypted backups have their own password; it does not have to be your node password
- Backup and restore no longer ask for your node password
- Caller names from hamdb.org show up sooner when many new callers talk
- The full menu shows in narrower windows, from 1024 pixels wide
- AMBE server: AMBE3000F sticks work with programs that only accept an AMBE3000R (can be turned off)
- AMBE server: works with AMBE3000 boards that start in codec mode

### Fixed
- Talking from the browser on D-Star is no longer 3 dB louder than on the other digital modes
- Listen no longer stays stuck while connecting after a page load
- Split: Beacon can be started from the Dashboard's mode row, and runs on TS1 or TS2 like every other mode
- A talkgroup picked just as a DMR network logs in is no longer left on "waiting for login"

## [1.9.1] - 2026-12-28

### Fixed
- Talking from the browser on DMR, YSF or NXDN no longer freezes the node
- Voice comes back by itself after an AMBE server restarts
- The Dashboard no longer gets stuck on an old status
- A mode no longer shows TX after you switch away during a call and come back
- Push-to-talk in the browser says why when it cannot talk

## [1.9.0] - 2026-12-28

### Added
- AMBE server built in: other nodes can use this one's USB sticks and software vocoder
- Vocoders page in Settings: software, a USB stick or an AMBE server
- Use a computer without a radio only as an AMBE server
- A vocoder for each DMR timeslot, also with sticks or an AMBE server
- DVstick 33: all three channels
- One-click vocoder install wherever one is missing
- Green USB stick on a mode's card while an AMBE chip is in use
- D-Star: talk from the browser without an AMBE stick
- YSF: DG-ID

### Changed
- D-Star: clearer voices without an AMBE stick
- P25 and YSF wide voice: more natural voices

### Fixed
- AMBE sticks and servers: fewer dropouts, and faster recovery after a network problem
- Listen in the browser: fewer clicks, and the end of a call is no longer cut off

## [1.8.16] - 2026-12-30

### Fixed

- Vocoder install: no longer fails when the DVSwitch website's certificate has expired

## [1.8.15] - 2026-12-30

### Added

- A new nodespot version shows as a banner on the Dashboard, within about an hour of its release

## [1.8.14] - 2026-12-30

### Fixed

- Beacon: the set-up steps match qso1.net (**No install (openSPOT)**, then copy the server address, port and password), and the Hotspot key field is now called Password

## [1.8.13] - 2026-12-29

### Fixed

- Split: Beacon can be started from the Dashboard's mode row, and runs on TS1 or TS2 like every other mode

## [1.8.12] - 2026-12-27

### Added

- Now Calling map: a push-to-talk button, shown when push-to-talk is on in Settings
- Hold to Talk and SPACE always holds: how you press push-to-talk in the browser, set once for all your browsers

### Changed

- Push-to-talk in the browser: one click starts and the next one stops, as on a phone, unless you turn on Hold to Talk
- Arm PTT is now called Enable PTT
- K4H818 on the SHARI RevK PiX (USB) is no longer marked untested; the PiHat still is

### Fixed

- K4H818: pre-emphasis and de-emphasis are no longer applied twice on a node that had a SHARI before
- K4H818: the PL tone no longer gets into the received audio on a node that had a SHARI before
- Listen in the browser no longer adds a harsh, metallic edge to voices
- Now Calling map: the level meter no longer touches the edge of the Listen button

## [1.8.11] - 2026-12-26

### Added

- SD card image for 32-bit boards: the original Pi Zero W, Pi 1 and Pi 2

### Fixed

- Listen in the browser no longer sounds dull on a node without a radio

## [1.8.10] - 2026-12-26

### Added

- Raspberry Pi Imager: install nodespot from a ready-made SD card image, which updates itself on the first start
- Installer: on a Raspberry Pi it can prepare the Pi for an MMDVM hat or a SHARI PiHat
- Sign in with your Linux user name and password on new nodes; nodes that are already set up keep their account
- A warning, with an Install button, when a digital mode has no voice because the AMBE vocoder is not installed, also after a restore
- SD card image: `sudo` does not ask for a password

### Changed

- Restoring a backup no longer changes who can sign in

### Removed

- The one-time setup code

## [1.8.9] - 2026-12-25

**Updating from 1.7 with an MMDVM hat:** the transmit offset is no longer used. If you had set one, your hat's transmit frequency moves by that amount: it now transmits exactly on the transmit frequency.

### Added

- Nextion: a full set of TS1 boxes for DMR on a duplex hat, filled in by default on the L3, L3 HS and N5NZZ layouts

### Changed

- MMDVM hat: when you update from 1.7, your receive offset is used for every hat mode, not only DMR
- Nextion pages: DMR has separate TS1 and TS2 sections on a duplex hat, and no TS1 on a simplex hat
- Nextion: the talk group name box works on every mode and shows your favorite's name first

### Fixed

- Nextion: the destination box always shows the reflector or talk group itself, not a name (M17, P25, YSF)

## [1.8.8] - 2026-12-24

### Added

- Now Calling map: the TS1 and TS2 buttons turn red during a call, so you also see activity on the timeslot not shown
- Now Calling map: theme button next to Full Screen

### Changed

- Now Calling map: pinned favorites are one row on every screen, which scrolls by itself to those of the current mode (in Split, of the timeslot you pick)
- Now Calling map: Listen, TS1 and TS2 are easier to see as buttons
- Now Calling map: softer red outline on pinned favorites
- Now Calling map: a pinned favorite's dot turns red for a call on either timeslot, not only the one shown
- Now Calling map: the card keeps its size when nobody was heard yet
- The theme button switches between dark and light only; "System" is gone

## [1.8.7] - 2026-12-24

### Fixed

- Now Calling map: many more callers are shown at their own town instead of the middle of their state or country, small places included

## [1.8.6] - 2026-12-24

### Added

- Mic boost switch next to the receive level, now also on CM108 sound chips (SHARI and similar boards)

### Changed

- Auto-set turns the mic boost off when your audio is too loud even at the lowest receive level
- New installs on SA818 boards start with the mic boost off, as on AllStarLink; existing nodes keep their setting
- Beta channel: only the newest two versions of each release line (1.7, 1.8) stay in the apt repository; older ones are on the GitHub releases page

### Fixed

- Auto-set says when your radio is still too loud, instead of "Done"
- The receive level no longer says "move the slider left" when the slider is already at the bottom

## [1.8.5] - 2026-12-24

### Changed

- Now Calling map: a tap on a caller or on the card opens the caller's details, as on the Dashboard; the Google Maps link opens Google Maps
- Now Calling map: the row of earlier callers along the bottom is gone
- Now Calling map: softer blue dots; only the last caller's has a white ring and a glow
- Favorites and pinned favorites (Dashboard and map): the one a call is being transmitted on now, on the mode the radio is on, has a red outline

### Fixed

- Pinned favorites (Dashboard and map): the blue outline is only on the one the radio is on; one linked in the background keeps its green dot

## [1.8.4] - 2026-12-24

### Changed

- Now Calling map: on a phone on its side the pinned favorites are one row that scrolls sideways
- Now Calling map: the card leaves out the country for the US and Canada, where the flag shows it
- Now Calling map: the card has a faint red outline during a call and is dimmed for the last call

## [1.8.3] - 2026-12-24

### Changed

- Now Calling map: on a phone the time stays in the top row and the full screen button is under it; Listen is only the speaker there

### Fixed

- Now Calling map: a tap on a pinned favorite switches the map to that favorite's timeslot

## [1.8.2] - 2026-12-24

### Added

- Now Calling map: buttons for your pinned favorites, with the connected one and calls marked

### Changed

- Now Calling map: the caller's bubble has the callsign, the name and the place on three lines, with the state for the US and Canada and the country elsewhere
- Now Calling map: no row of earlier callers on a phone, and only the nodespot icon at the top left, without the name and the number of callers

### Fixed

- Dashboard: in Split, a tap on a pinned favorite asks which timeslot to use instead of replacing what runs on one

## [1.8.1] - 2026-12-24

### Added

- Now Calling map: a full-screen display of the callers for a tablet or a monitor, with a Listen button
- Settings: a "Find a setting" box that opens the page and marks the setting
- Search in Last heard

### Changed

- Settings: one list of pages in five groups (Station, Radio, Sound, Network, System) in place of the two rows of tabs, with the current value next to a page
- Settings: every setting has the same layout, and headings are one blue; yellow is only for warnings
- Settings: one save bar per page that names what changed; pages with unsaved changes are marked in the list
- Settings on phones: the list first, then one page at a time
- Clearer cards and borders in the dark and light themes

## [1.8.0] - 2026-12-23

### Added

- YSF, NXDN and P25 radios on an MMDVM hat, with every mode except D-Star
- MMDVM hat in YSF mode: link, unlink and switch modes from the radio's Wires-X menu
- MMDVM hat in YSF mode: a "Not linked" notice when you transmit with nothing linked
- YSF: V/D mode 1 calls are received
- MMDVM hat: a receive offset for each hat mode, and the receive tuner finds it in DMR, YSF, NXDN and P25
- Parrot on an MMDVM hat in YSF, NXDN and P25 mode
- D-Star mode (experimental): XRF, XLX, DCS and REF reflectors, heard on an analog radio and in the browser with no vocoder to install; talking works from the browser and needs an AMBE-3000 chip
- D-Star reflectors are listed by name (country and description), where the public XLX directory has one
- AMBE-3000 chip in place of the software vocoder (experimental): a USB stick or an AMBEserver
- A setting to never suggest installing a vocoder

### Changed

- The "MMDVM hat (DMR mode only)" radio interface is now "MMDVM hat"
- MMDVM hat: the receive offset you had is now the DMR receive offset; the other modes start at 0
- MMDVM hat: the transmit offset is gone; the hat transmits exactly on the transmit frequency
- The P25 NAC is typed in hex, as on radios (293, not 659)
- Parrot on an MMDVM hat always plays back what the radio sent
- Nextion, N5NZZ layout: D-Star calls show the destination and the caller's first name, city, state and country

### Fixed

- A mode removed right after switching modes could keep running in the background
- A transmission could go to the wrong reflector or talkgroup while a change was under way or after it failed

## [1.7.28] - 2026-12-24

### Added

- Mic boost switch next to the receive level, now also on CM108 sound chips (SHARI and similar boards)

### Changed

- Auto-set turns the mic boost off when your audio is too loud even at the lowest receive level
- New installs on SA818 boards start with the mic boost off, as on AllStarLink; existing nodes keep their setting
- Beta channel: only the newest two versions of each release line (1.7, 1.8) stay in the apt repository; older ones are on the GitHub releases page

### Fixed

- Auto-set says when your radio is still too loud, instead of "Done"
- The receive level no longer says "move the slider left" when the slider is already at the bottom

## [1.7.27] - 2026-12-24

### Changed

- Favorites and pinned favorites: the one a call is being transmitted on now, on the mode the radio is on, has a red outline

### Fixed

- Pinned favorites: the blue outline is only on the one the radio is on; one linked in the background keeps its green dot

## [1.7.26] - 2026-12-23

### Added

- Search in Last heard

## [1.7.25] - 2026-12-23

### Fixed

- Popups and menus no longer close when you select text or drag from inside them and let go outside

## [1.7.24] - 2026-12-23

### Fixed

- After switching modes, the old call could play on for a few seconds, on an MMDVM hat and in the browser

## [1.7.23] - 2026-12-23

### Changed

- Nextion, N5NZZ layout: YSF, P25, NXDN and M17 calls show the destination and the caller's first name, city, state and country

## [1.7.22] - 2026-12-23

### Fixed

- Restoring a backup from a node with an SA818 radio (SHARI and similar) was refused as "not a valid nodespot backup"; backups you already made restore now
- After a restore the node always programs the SA818 with the restored frequency and tones

## [1.7.21] - 2026-12-22

### Fixed

- SHARI and other analog radios: the Dashboard tile could show a station that only kerchunked instead of the one talking

## [1.7.20] - 2026-12-22

### Fixed

- SHARI and other analog radios: spoken announcements and a recorded voice ID were quiet and muffled; they now sound as loud and clear as calls from the network

## [1.7.19] - 2026-12-22

### Added

- SHARI and other analog radios: when you transmit with nothing linked, the Dashboard tile flashes and the node says "Not linked, transmission was not sent"

### Changed

- While you transmit, the Dashboard tile shows the talkgroup or station it goes to

## [1.7.18] - 2026-12-21

### Added

- Nextion: ON7LDS L3 HS and N5NZZ layouts, with Pi-Star layout names

### Changed

- Nextion layout is chosen in the Nextion pages card

### Fixed

- Names for NXDN callers
- radioid.net lists download right away when missing
- DMR talkgroup lost when picked during login

## [1.7.17] - 2026-12-21

### Added

- IPSC3 connections (VKDMR, IPSC3 ZL, UK, US and FreeDMR-UK).
- FreeSTAR connection in Add mode.
- Display tab under Settings > Station, where you set which Nextion page and boxes each mode uses.
- Nextion: a setting for how long "Listening" stays on the screen.
- SHARI: you can choose the SA818 serial port.
- Status display: name and location for YSF, P25, NXDN, M17 and EchoLink callers, from the hamdb.org cache.
- Nextion: the talker alias can go on any mode's page.

### Changed

- Nextion: "Listening" now stays 20 s after a call (was 2 s).
- Nextion: M17, AllStar and EchoLink calls go to their own pages (M17, ASL, ECL). If your layout has no such pages, set those modes to YSF in Nextion pages.
- Nextion: P25 and NXDN show the talk group.
- Nextion: names are no longer cut short; the screen's box sets the length.
- EchoLink links and AllStar nodes are no longer looked up as if they were people.

### Fixed

- AllStar status display shows the node's callsign instead of its number twice.
- DMR on duplex hats: a key-up on a slot with nothing tuned no longer uses the other slot's talk group.
- Nextion, AllStar and EchoLink: the first-name box no longer shows the callsign.

## [1.7.16] - 2026-12-19

### Added

- M17: the node log now has a line when a received call ends without its last frame ("m17: call ended without its last frame"), when a call's frame number goes back, and when a call is picked up again after a pause. With `-debug` every received call is logged too.

### Fixed

- DMR, YSF and NXDN with the software AMBE vocoder: a transmission (browser push-to-talk, or an analog radio's audio) no longer starts until the vocoder has answered. Before, a vocoder that did not answer (stopped, or never started) still put a call on the network carrying only silence. The audio from before the first answer is dropped; a frame that misses in the middle of a call is still sent as silence, as before.
- DMR, YSF and NXDN: a transmission now ends when the software AMBE vocoder stops answering (25 frames in a row), instead of sending silence until you unkey. The node checks the vocoder about once a second and lets you talk again as soon as it answers. Browser push-to-talk shows "ended" with the reason `vocoder`.
- MMDVM hat with AllStar, EchoLink, P25 or M17: a call from the network is no longer keyed to the radio when the software AMBE vocoder does not answer its first 5 frames. Before, a frame the vocoder did not answer in time counted as coded, so the radio could key up on silence.
- Browser push-to-talk on DMR, YSF, NXDN, P25 and M17: the audio now only goes to the talkgroup (and slot, and group or private call) that was selected when you pressed the button. Changing the talkgroup while you talk ends the transmission ("ended", reason `mode`) and drops the audio still waiting to go, instead of sending it to the new talkgroup.
- M17: the audio of a received call could stop mid-transmission, on the radio and in the browser, until the next call. Two causes: a reflector that starts the frame number again mid-stream (urfd does when a header is repeated) had every later packet dropped as late, and a pause of about 1.5 s in the packets ended the call in the node while the network still played it, so the rest was dropped (this one could happen on every DV network, DMR, YSF, P25 and NXDN too). Both now keep playing: a frame number that goes back is taken as a new start once 3 packets count up from it (their audio is held for that moment, then played). Late copies of old packets are mostly not played: one or two are dropped when the count goes on, and soon after a new start a packet with the frame number and payload of one already played is dropped too, also when its fresh packet was lost. A late copy of an old end packet does not end the call. This is a guess from frame numbers and payloads, so 3 late copies in a row can still play as a new start, and a lost or late packet can still cost a short piece of audio. Packets that are not played no longer keep a silent call open. A frame number that wraps from 32767 to 0 (after about 22 minutes of one transmission) no longer cuts the audio either.
- M17: three more receive faults, found by a new randomized test that plays 12,000 synthetic calls with restarts, lost, repeated and reordered packets, pauses and wraps through the receiver. A repeated packet that arrived after its call had ended started a short phantom call, and after a pause it could cut off another caller. It is now dropped when it comes from the same caller within 5 s of the call; a packet from another caller, or from the same caller later, starts its call as before, even with the same stream ID and sound. Two restarts at the same frame number lost 40 ms of audio; both now play, so when one of the two is a late packet of the old count instead, it plays once, out of order (40 ms). Late repeats of old packets just after a restart could drop fresh audio, or keep the call open until the 1.5 s timeout.
- Nextion screen, DMR: a simplex hat's calls now show in the TS2 boxes, as hotspot software shows them. Before, a call with slot 1 (or none) took the TS1 boxes. Only a duplex hat's TS1 calls use the TS1 boxes now.
- Nextion screen, `l3` layout: the DMR page's boxes now get what the layout expects: the first name after the callsign and in `t14`, the city in `t15`, the state (the region outside the USA) in `t16`, the country in `t17`, its three letter code ("USA") in `t202` and the talk group's name in `t11`. Before, the city and state were in one box, cut short. The details come from the RadioID list.
- Nextion screen, `l2` and `l3` layouts: the DMR talker alias box shows "N " (or "R " for a call from the radio), the caller's callsign and their first name when known (from the RadioID list), as MMDVMHost sends an alias (nodespot does not decode the alias the radio sends). Before, it showed the name (`l2`) or nothing (`l3`).
- Nextion screen: "Listening" no longer shows during a call. When a call ends, the call's own box shows "Listening" for 2 s before the idle page, as hotspot software does at the end of a call, so a layout's script can act on it (to make a last heard line, for one). The talk group and alias boxes keep the call until the idle page, so the script can read them, and a new call during the hang writes all its boxes again. The hang only changes the screen; it never keys the radio. Before, the other slot showed "Listening" during the call and the page went to idle without it.
- Nextion screen, idle page: the mode line (`t31`) fits the box's 20 characters with the talk group whole, as "BM TG 313136". Before, a long talk group was cut ("BrandMeister TG 3131").

## [1.7.15] - 2026-12-19

### Added

- BrandMeister (Homebrew) and DMR+: a **Tune hold (min)** setting in each mode's Advanced settings, default 15. It sets how long a tuned static talkgroup stays tuned with no voice on it. 0 keeps it until you change it.
- BrandMeister (Homebrew), TGIF and DMR+: with exactly one static talkgroup, a keyup with nothing tuned and no call hang goes to that static and tunes it, instead of "Tune a talkgroup to talk". With two or more statics it is still refused. On TGIF the node knows the statics only with a TGIF API token.

### Changed

- BrandMeister (Homebrew) and DMR+: a tuned static talkgroup now stays tuned as long as people talk on it. Any call with speech on it starts its 15 minutes (the Tune hold) again; a kerchunk does not. Before, it ended 15 minutes after your own last keyup, so a net you were only listening to could end your tune mid-net. When the time runs out every static plays again. A dynamic talkgroup still ends 15 minutes after your last keyup, as the master drops it then.

## [1.7.14] - 2026-12-18

### Added

- MMDVM hat: a receive tuner in the web app (Settings › Radio, under the MMDVM modem card) finds the hat's **Receive offset** by itself. Press Start, key a DMR handheld on the hat's frequency and hold PTT until it says done, about 50 seconds (you don't need to talk). The node listens at every offset from -500 to +500 Hz in 50 Hz steps, measures the bit errors at each, shows them on a chart and suggests the middle of the best range. One press saves it. The node restarts into the tuner and back (a few seconds each way); while it tunes, the hat only receives (RF power 0, never transmits) and the modes do not use it. Closing without saving, or 15 minutes, leaves the offset as it was. `sudo nodespot-node calibrate` stays for the command line.
- MMDVM hat, DMR: the bit error rate (BER) and loss of calls the hat receives, like Pi-Star. Live at the right of the tile while a station (or your own radio) transmits to the hat, per call in Last heard, one line in the node log when the call ends ("RF call from N0CALL to TG 91: 4.2 s, BER 0.8 %, loss 0.0 %") and the last RF call on the MMDVM modem card. BER counts the bits the radio's error correction had to fix; loss is the share of voice bursts that were missing or too damaged to use.

### Fixed

- MMDVM hat settings: an empty Receive offset or Transmit offset field showed 100 in grey, as if 100 Hz were the default. Empty means 0, and the field now shows 0.

## [1.7.13] - 2026-12-18

### Changed
- Backup: the Beacon (QSO One) hotspot key is now in a backup made with "include passwords", like the other passwords. A backup made without passwords still leaves it out.

### Fixed
- Restore: a mode with no password in the backup and none on the node (such as Beacon after a backup made without passwords) keeps its other settings (server, port, DMR ID, echo rooms and so on) and only asks for the password again. All of its settings were dropped.
- Clearing a required password in a mode's settings (EchoLink, BrandMeister, TGIF, the Beacon hotspot key) no longer leaves a node config that fails to load, which stopped the node from starting at its next restart. The mode keeps its other settings and shows the password missing.

## [1.7.12] - 2026-12-18

### Changed
- Dashboard: the tile shows the caller's country again, after the city and region ("Sampleburg, Bavaria, Germany"), both during a call and for the last station heard. The flag stays next to the callsign.

## [1.7.11] - 2026-12-18

### Fixed

- Sound-chip radios (such as the Shari): switching to a mode while one of its calls is in progress (a mode running in the background) now shows the caller on the dashboard tile as the call plays; the tile stayed dark until the next call. The call is listed once in Last heard.
- Dashboard: a call that carries on after switching to a reflector linked to the one it started on (the same caller and audio from both) now lights the new reflector's button red and shows under it in Last heard; it kept the first reflector, so the new button stayed green.

## [1.7.10] - 2026-12-17

### Changed

- Dashboard tile: between calls, the last caller is grey, so a finished call no longer looks like a live one, and " · 7s ago" follows the callsign, centred on its line; the line under it keeps the name and place as during the call, so the row no longer shifts when a call ends.

### Fixed

- Dashboard tile: the dots between the static talkgroups sit in the middle of the numbers in every font (they sat low in some browsers).
- Dashboard tile: the past-QSO badge after a callsign (↺ 2) is smaller and sits in the middle of the callsign in every font (it sat low).

## [1.7.9] - 2026-12-17

### Changed

- Dashboard: Last heard shows the 25 latest calls (was 12), and Show more under the list adds 25 more, back to the 200 the node keeps.
- Dashboard tile: the static talkgroups read "3125 · 3181 · 8804" with small grey dots in place of commas ("Static 3125 · 3181" in the slot lines).

## [1.7.8] - 2026-12-16

### Fixed

- Dashboard tile: the caller's flag no longer blinks off and on during a call that keeps dropping out (a flaky transmission).

## [1.7.7] - 2026-12-15

### Changed

- The install page and the README list the supported hardware up front: MMDVM_HS compatible hats (DMR, simplex and duplex), the SHARI SA818 boards, URI-type interfaces, the experimental K4H818 boards and radioless.

## [1.7.6] - 2026-12-15

### Changed
- Bug report form: the ASL3 / Asterisk version field is gone (nodespot runs its own node), and a Radio field is new. Settings, About shows the radio, and Report a bug fills in the version, hardware (the board's model), radio (the MMDVM hat and its mode, the radio board or USB interface with its sound chip, or none) and OS; Hardware is now a text field, because GitHub does not fill in drop-downs.
- Dashboard tile: the last caller heard shows like a live caller (the call sign large, with the flag; tap it for the details), with the name and how long ago ("36s ago") under it.
- Now calling bar: between calls it shows the last caller like a live call, in the normal colours, with how long ago ("57s ago", "5m ago") in place of the call time. Pressing a call, or the last caller, anywhere in its half (or the bar) opens the caller's details instead of the mode's Connect popup. Nothing else in the bar links to the mode any more ("Nobody is talking", "No calls yet").

### Fixed
- Report a bug in the Dashboard's station sheet filled in only the version; it now fills in the same fields as Settings, About.
- Report a bug did not select the hardware in the form.

## [1.7.5] - 2026-12-14

### Added
- Dashboard: the caller's country flag next to the callsign on the tile, with the country name on mouse-over (from the radioid.net list or hamdb.org; official colours, flag-icons). Tap the flag, like the callsign, for the caller's details.

### Changed
- Dashboard: the caller's place on the tile is the city and region only (the flag next to the callsign shows the country; hover the place for the full text). Last Heard and Now calling show city, region and country, for US callers too (US states spelled out in full, such as "Pembroke, North Carolina, United States").
- Dashboard: a DMR tile waiting for traffic shows its statics as the head ("91, 93, 3100") with "Static" on the line under it, instead of "Static 91, 93, 3100".

## [1.7.4] - 2026-12-14

### Changed
- When a DMR master never answers the login, the tile and the log now say "login failed: no answer from the master" instead of "login refused: login timeout", and the log names the master's address. Nothing came back, so nothing was refused: try another master. A real refusal still names the step the master refused ("login failed: master refused the password"); "login refused" is now "login failed" for every login error.
- On BrandMeister, DMR+, TGIF and other Homebrew masters, a login retried because the master did not answer now comes from the same UDP port each time, as MMDVMHost and Pi-Star do, instead of a new port on every try. After a session the master did answer, the next login still takes a new port.
- The log has a "logged out" line when a DMR network session ends because the mode was turned off or switched, and a "session ended, logging in again" line when a session ends and the node logs in again, so the log shows how the last session ended.
- The Homebrew login (BrandMeister with a hat, DMR+, TGIF) names the MMDVM hat's hardware in the package field, as other hotspot software does: `MMDVM_` and the board family from the modem's version text, with MMDVMHost's names (`MMDVM_MMDVM_HS`, `MMDVM_MMDVM_HS_Hat`, `MMDVM_ZUMspot`, `MMDVM_DVMega`, and `MMDVM` or `MMDVM_DMO` for a full-size modem). BrandMeister's dashboard showed nodespot as the hardware ("nodespot (MMDVM)"); nodespot stays in the software field (`YYYYMMDD_nodespot`). The name is read at each login: until the modem has answered, right after the node starts, the package is `MMDVM` alone. Without a hat it stays `MMDVM_nodespot`.
- The warning for the DMR+ mode on a BrandMeister master with no MMDVM hat now says what happens: "BrandMeister keeps Homebrew logins for hotspots and repeaters with a radio, and refuses a login with no frequencies, as a node without an MMDVM hat sends. Use the BrandMeister mode instead." docs/DV.md and docs/MMDVM.md link BrandMeister's own statement of the rule (https://wiki.brandmeister.network/index.php/Homebrew_repeater_protocol).

### Fixed
- Updates: **System packages** no longer lists or counts the nodespot package. It was shown twice (in the nodespot card and in System packages), and after installing it from the nodespot card it stayed listed under System packages until the next daily check. Installing system updates still installs a pending nodespot update too, and the dialog then says so (the panel restarts).

## [1.7.3] - 2026-12-14

### Changed
- The web app uses each device's own fonts again, as before 1.7.2 (Segoe UI and Consolas on Windows, Roboto on Android, San Francisco on iPhone and Mac): the bundled Inter and JetBrains Mono looked too condensed. The header's "nodespot" and page name stay lined up on their baseline whatever the font.
- On BrandMeister and DMR+ the 15-minute countdown after a keyup or Connect now reads "hang 14 min" instead of "tuned 14 min", since there is no Tune button any more. The manual and docs/DMR_STATICS.md call it a hang too: a slot is Open, or holds one talkgroup for a while (the call hang after a call, or the 15 minutes after a connect). The status `detail` in the API changes the same way.

- The DMR tile shows the timeslot's state under the talkgroup, in small lowercase type: "91" over "World-wide · receiving" while a call plays, "World-wide · hang 10 s" during the call hang, and "World-wide · hang 15 min" in blue after a Connect or a tap on a talkgroup. With nobody talking and only statics it shows "Static 91, 93" with no second line (the Standby line, the Static and Dynamic badges and the list of other statics are gone).
- "TG" is gone before talkgroup numbers on the tile, in the Connect dialog, in the caller sheet ("Talkgroup 91"), in the Now calling bar and in Last Heard. On AllStar, Last Heard no longer puts "Node" before the node number.

### Fixed
- The tile's caller line showed "TG" and the target after every callsign, even on AllStar ("N0CALL · TG 2000"). It now shows the callsign only; the line above says which talkgroup is playing.

## [1.7.2] - 2026-12-14

### Changed

- The web app ships its own fonts, Inter for text and JetBrains Mono for callsigns and numbers, served by the node (no internet needed). Every phone and computer now shows the same letters, and the header's "nodespot" and page name now line up on their baseline on every device (on some phones the page name sat a little low).

## [1.7.1] - 2026-12-13

### Changed

- The tile's **Tune** button is now **Connect**, with the plug icon of the Connect buttons in its dialog, and the dialog it opens is titled "Connect BrandMeister" (or the mode at hand). The sliders icon was easy to mistake for audio settings; "Tune" stays for audio tuning only.

## [1.7.0] - 2026-12-13

### Added

- Esc stops Listen on any page, like pressing the speaker of the tile you hear (Auto Listen and Arm PTT go off too). When a dialog, a menu or an open list is showing, Esc closes that first.

### Changed

- New nodespot logo: a hotspot with a stub antenna sending radio waves. The browser tab icon shows it on a blue tile; the header, the login page and setup show it in the accent colour next to the name.
- The line under the current page in the header no longer touches the header's bottom border.
- After a page reload the speaker you were listening to no longer pulses with a ring offering to resume; every speaker starts off, as in a new tab.
- The keyboard focus ring is thinner (1.5 px instead of 2 px).
- Turning off the active mode (the power button on the tile, or removing it in **Edit modes**) makes the first mode of the mode row running in the background active, still linked, instead of leaving no mode active. With no background mode, no mode is active as before. Split timeslots are unchanged.

### Fixed

- Removing a mode from the mode row while it ran in the background left it connected to its network, out of sight (and it started again at boot). It now stops when it leaves the row; a mode left running that way by an earlier release stops when the node starts.
- On a phone the page name in the header sat slightly higher than the name nodespot; they now line up.
- The Parrot settings dialog (the gear) only pointed elsewhere for the codec. The **Codec** picker is now on the Parrot tile, in place of its **Tune** button, and in the settings dialog.
- After you clicked Auto Listen, Arm PTT or a speaker button, Space or Enter pressed it again (Space, meant as push-to-talk, turned Auto Listen off when PTT was not armed). These buttons now let go of the focus after a click or tap; from the keyboard they keep it.
- The drag handles in Re-order and in the tuner's list showed a focus ring after a mouse click followed by Esc; like other buttons, they now show it only when you move with the keyboard.

## [1.6.11] - 2026-12-13

### Changed

- The DMR modes (BrandMeister, TGIF, Beacon, DMR+) list their settings in the same order: DMR ID, the server, the password, then Timeslots and Call hang side by side on a line of their own (Call hang alone when Timeslots is not shown). Under Advanced the callsign comes first, then Timeslot. TGIF's Master server is no longer under Advanced (leave it empty for tgif.network).
- Tune is as wide as the mode settings window.

### Fixed

- On a mode with one timeslot the close button (X) of Tune sat in the middle of the title bar; it is at the right again.

## [1.6.10] - 2026-12-13

### Fixed

- In Tune, statics and favorite talkgroups can be dragged into any order: a static no longer has to stay above the favorites. The favorites on the tile follow that order.

## [1.6.9] - 2026-12-13

### Added

- Static talkgroups can be re-ordered in Tune by dragging (or with the arrow keys). The order is kept on the node and never sent to the network, and the statics title on the tile follows it.

### Changed

- While a static or the talkgroup of a call hang is heard, the tile says "TG 91 · receiving" instead of Listening; during the call hang that follows it counts down ("TG 91 · hang 10 s"), and the favorite pill of that talkgroup pulses blue.
- A call with no speech (a kerchunk, or only silence) starts no call hang, and a running hang is kept as it was.
- In Tune a tap on the name of a talkgroup or favorite no longer connects it: only its Connect button does.

### Fixed

- On a hat the call hang starts when the node has finished playing the call on the air, after the leveler and the hat buffer, not when the network's stream ends. Before, the hang left on the tile was a few seconds short (7 s instead of 10).
- Push-to-talk from the browser during a call hang was refused with "Tune a talkgroup to talk": like a keyup on the radio, it now goes to the talkgroup heard last and tunes it.

## [1.6.8] - 2026-12-13

### Changed

- The statics title on a Dashboard tile drops the "TG" and lists up to four: "Static 3125, 3181, 3100, 3127 +1". On a narrow tile it lists as many as fit on its one line and puts the rest in "+N" ("Static 3125, 3181 +2").
- The **Arm PTT** button in the header (and its menu item) is always shown while push-to-talk is on in Settings, so the other buttons no longer move; it is disabled until Auto Listen is on.

## [1.6.7] - 2026-12-13

### Added

- **Call hang** (BrandMeister over Homebrew, TGIF, DMR+): after a group call ends on a timeslot with nothing tuned, only that talkgroup plays there for the hang time (default 10 seconds, a new call on it starts the time again), so a net is followed through its pauses instead of the next static cutting in. A keyup with no talkgroup during the hang (an analog radio, or a radio on an MMDVM hat set to no talkgroup) goes to that talkgroup and tunes it. The setting is **Call hang (s)** in each of those modes (0 turns it off). The tile shows it: "TG 3100 · hang 7 s".
- Static talkgroup rows in the Tune dialog have **Connect** (a static is tuned like any talkgroup: only it then plays on its timeslot) and, while tuned, **Disconnect**, which only ends the tune.
- On BrandMeister over Homebrew and DMR+, a tune ends by itself 15 minutes after the last keyup or tune on its timeslot, for a dynamic and a static talkgroup alike; nothing is sent to the master (a static stays static). The tile shows the time left: "tuned 14 min". A keyup to TG 4000 or the X still ends it at once. A TGIF tune does not time out, as TGIF keeps the link.
- The caller on a Dashboard tile shows the talkgroup of the call after the callsign ("N0CALL · TG 91"), so with two statics on a timeslot you can see which one is playing.

### Changed

- **A tuned talkgroup now mutes the statics on its timeslot** (BrandMeister over Homebrew, TGIF, DMR+): while a talkgroup is tuned, only it and private calls play there, until the tune ends (15 minutes without a keyup, not on TGIF), TG 4000 or X. Before, the statics played as well. On TGIF the tuned talkgroup now filters too.
- BrandMeister over Homebrew and DMR+ start with nothing tuned (after a restart, an update or a mode switch), so the statics play; the last talkgroup stays on the tile with Reconnect. Before, the node tuned the last talkgroup again, which now would mute the statics for 15 minutes. TGIF and the other modes still reconnect.
- **Disconnect (X) on a tuned BrandMeister static no longer removes the static** from the BrandMeister profile: it only ends the tune, and the static keeps playing. Remove a static with its lock.
- A keyup with no talkgroup (an analog radio) on a timeslot with nothing tuned and no call hang is refused with "Tune a talkgroup to talk".
- The Tune dialog lists one timeslot at a time, chosen by the **TS1** / **TS2** switch in the middle of its title bar (which also picks the timeslot **Connect** uses). The **Split by timeslot** option is gone. On a phone the row actions (Make static or dynamic, favorite, edit, pin, remove) are in the **...** menu; from the sm width up they are icon buttons.
- The status dot of a mode in the mode row is pale green while the mode is on and connected but has nothing to listen to: no talkgroup or target is tuned and it has no static talkgroups. It turns plain green once something is tuned or a static exists.

### Fixed

- A tuned talkgroup that is also a static had no Disconnect (X) on its Dashboard tile; it has one now, and it only ends the tune.
- Calls disappeared from Last heard a few seconds after they ended, sooner the busier the other modes: the page read the node's log only when it loaded. It now reads it again after every call.
- Tuning the talkgroup that was playing (tapping the favorite of a static mid-call) cut its audio until the next call; the call now keeps playing.
- Tuning a talkgroup that is a static on its timeslot (BrandMeister and DMR+ over Homebrew) sent a kerchunk to it: a short keyup under your callsign in the network's last heard, and a doubling if someone was talking. Statics get no kerchunk now; dynamic talkgroups still do, to link them.
- A Dashboard tile with only static talkgroups (nothing tuned) showed grey **Idle** with no outline while the statics played; it shows green **Linked** with the green outline now.
- Two talkgroups talking at the same time on one timeslot (two statics, or a static and the tuned talkgroup) no longer take turns packet by packet, which chopped the audio and filled Last heard with very short calls: the first call holds the timeslot until it ends (or 1.5 seconds pass without packets), then the next one plays. BrandMeister over Rewind and Beacon are unchanged.
- The **Now calling** bar on the other pages listed the callers of every mode, background modes included. It now shows only the callers of the active mode (in Split timeslots, of the mode on each slot); calls heard on a background mode stay in **Last heard**.
- The **...** row menu in the Tune dialog (on a phone) and the same menu elsewhere (Schedules) is no longer cut off by the list or the dialog: its items are always all visible, and the menu opens upward when there is more room above the button.

## [1.6.6] - 2026-12-12

### Changed

- Every favorite and every pinned favorite, in every mode, has a dot that shows only what your own node does: grey when it is not connected, green when it is (a DMR static talkgroup counts as connected), pulsing red while a call comes through your node on it. The dot has a text label for screen readers and on hover ("Not connected", "Connected", "Call in progress"). A mode running in the background counts too: with BrandMeister in the background, its tuned talkgroup and its statics are green and a call on one turns that one red, on the Dashboard pins and in the mode's list.

### Removed

- The AllStar scan links to favorites (1.6.2 to 1.6.5) and the AllStar setting **Never scan these nodes** (a saved list is ignored). The pale green "scanned and idle" dot is gone, and **Disconnect** hangs up the far node again, instead of keeping the call as a scan link. A scan link is a monitor link to someone else's node that streams its audio all day, so owners of private nodes would pay bandwidth for audio nobody hears.
- The BrandMeister last-heard feed and its red "busy on the network" dot (1.6.3 to 1.6.5). It is parked, not deleted: see docs/PARKED-bm-lastheard.md (and docs/REMOVED-asl-scan.md for the scan links).

## [1.6.5] - 2026-12-12

### Added

- The Dashboard warns when a node hangs up on or refuses our AllStar link within 10 minutes of this node registering with AllStarLink (for example after a reboot or an update): other nodes refuse it until their node lists update. The alert names the node, says when this node registered and when to try again, and goes away by itself after the 10 minutes or when a link works. The node status carries it as `refusedOut`.

### Changed

- The node stays registered with AllStarLink while the AllStar mode is off, as before 1.6.2, so other nodes always know it. The new AllStar setting **Keep ASL registration active even when the mode is turned off** (on by default) turns this off; the node then registers only while AllStar runs, active or in the background, as in 1.6.2 to 1.6.4. Several nodespot instances that register the same node number conflict (AllStarLink sends incoming links to the one that registered last): always use different node numbers (or NNX) on different instances.

## [1.6.4] - 2026-12-12

### Changed

- The Tune dialog rows: **Connect** and **Disconnect** are icon buttons (a plug, an unplug), the same size as the others. With **Split by timeslot** on, the two tables are narrow, so the other actions move into a **⋯** menu (Make static or dynamic, with the reason when it cannot; Save as a favorite; Edit, Pin or Unpin, Remove) and a pinned favorite shows a small pin after its name; with one table they stay icons.

### Fixed

- In 1.6.3 a DMR talkgroup that had been disconnected (the X) stayed silent on its timeslot even after it was made static, and the statics stopped playing too, until the timeslot was tuned again or the node logged in again. Each timeslot now plays a group call only when its talkgroup is the one tuned there or one of that timeslot's statics; private calls always play, and a talkgroup you key up on the radio is tuned. The statics come from the BrandMeister profile (static, auto-static and timed) and from the DMR+ static talkgroups; with none known yet (and on Beacon, TGIF and DMR - Other) the filter stays as it was. A call that is not played is logged once per talkgroup until the timeslot is tuned again ("TG 3100 not tuned or static on TS2, not played"), and it makes the node read the BrandMeister profile again, so a static added on BrandMeister's website plays within about a minute. A timeslot with nothing tuned plays its statics, no longer the talkgroup tuned on the other timeslot.
- The dot of a static talkgroup's favorite on a tile and on the Dashboard's Pinned row now follows the tile: solid green while it is a static of the tile's timeslot, pulsing red only while the node plays a call to that talkgroup. It no longer pulses red with BrandMeister's last-heard feed, ahead of the delayed audio. Likewise the tuned talkgroup's dot (on the tile, a pin and the Tune dialog) pulses red only for a call to it, no longer for a call to a static on the same timeslot. The pill's highlight and what a tap does are unchanged.

## [1.6.3] - 2026-12-12

### Added

- Every BrandMeister favorite has a dot in the favorites table, the Dashboard's Pinned row and the Tune dialog list, like the AllStar scan dot: green is linked (the tuned talkgroup or a static), pulsing red is someone talking on it anywhere on BrandMeister (or heard on the node while linked), pale green is followed and quiet, grey is not followed (BrandMeister not running, feed not connected, TG 8, 9, 4000 and 9990). It comes from BrandMeister's public last-heard feed (read only; followed only while BrandMeister runs, as the active mode or in the background). New SSE event `bmactive` with `followed` and `tgs`.

### Changed

- Unlinking BrandMeister (the X on a tile or a favorite) now says in the log how it went out when it did not use the API: by a call to TG 4000 and why (no API key, the mode not connected, the timeslot not linked in the node's status, the API call failed), or "nothing to unlink, nothing sent" for a timeslot the node did not see as linked.

### Fixed

- In Split a timeslot's tile showed the last caller heard on that timeslot in another mode (a BrandMeister TS1 caller on a DMR master's TS1 tile). It now shows only callers of its own mode.
- A running mode's chip dot pulses red during a call again. In Split it never lit, and after a mode switch it could flash red for a call on the previous mode: it read the mode list, a copy read now and then, instead of Now calling, and with a hat it lit on the radio's PTT, which stays on while the hat sends the previous mode's call out of its buffer.
- After disconnecting a DMR talkgroup (the X), the rest of the call that was on air when you pressed it kept playing on the radio for a few seconds and lit the tile again. The call now ends at once and that talkgroup is no longer heard on that timeslot until you tune it again; other talkgroups, statics included, still play. If the master keeps sending it afterwards (the unlink did not take), the log says "TG 91 still arriving on TS1 after it was unlinked".

## [1.6.2] - 2026-12-12

### Added

- AllStar scan links: while AllStar runs, the node keeps a silent link to each AllStar favorite and knows at once whether that node is keyed, without listening. Received audio is thrown away, the far node's radio stays quiet, and scan links are not shown in the link list or reported to AllStarLink. With AllStar active every AllStar favorite is scanned; in the background only the pinned ones; with AllStar off none. Your own node, the node you are linked to, EchoLink numbers, numbers below 2000 and the nodes in the new ASL setting "Never scan these nodes" (for parrots and the like) are not scanned. A node that ends a scan link itself is not scanned again until AllStar restarts or its favorite is edited.
- Every AllStar favorite has a dot in the favorites table, the Dashboard's Pinned row and the Tune dialog list: green is linked, pulsing red is keyed, pale green is scanned and idle, grey is not scanned.

### Changed

- The Dashboard's Last heard list shows only the active mode's calls by default; a switch above it shows all modes, background ones included. The browser remembers the choice.
- Registration with AllStarLink runs only while AllStar runs (active or in the background), not whenever AllStar is configured. Switching to AllStar can take a few seconds to register; a link waits for it, up to the link wait. AllStarLink sends incoming links to the machine that registered the node number last, and a machine with AllStar off refused them. Each machine needs its own node number to run AllStar at the same time.
- The favorites activity scan that polled stats.allstarlink.org is gone, with `GET /api/favorites/stats`, `PUT /api/favorites/scan` and the Favorites scan setting; the scan links replace it. A `[favstats]` section in nodespot.conf is ignored.
- The ASL tile's title shows your node number ("ASL 1999").

### Fixed

- Disconnecting from an ASL favorite (or linking to another node) puts it back on its scan link at once, and linking to a scanned favorite takes over its scan link: the call stays up and changes role, as ASL3 goes between transceive and monitor, instead of hanging up and redialing, which some nodes hung up on (cause code 16), leaving the favorite unscanned for 10 minutes. When the link cannot be kept (the node dropped it, or incoming links are off), the scan link waits about 3 seconds before dialing and retries soon if that dial fails. A favorite whose scan link is still connecting says "Connecting" and the last error in its dot's tooltip, instead of "Not scanned".
- Switching away from BrandMeister no longer waits for BrandMeister's API to drop the dynamic talkgroups (up to 3 s per slot when it was slow): the drops run in the background, both slots at once, and BrandMeister does not start again before they end.
- A Homebrew master (BrandMeister, TGIF, DMR+) that does not answer one login no longer shows an error: the mode keeps logging in, and only a second timeout in a row is an error.
- Switching to ASL no longer flashes an "ASL registration" alert while the node is still registering; the alert shows only when a registration attempt fails.
- AllStarLink status reports are sent only while AllStar runs (active or in the background). A nodespot with AllStar configured but off no longer reports, so it no longer overwrites another machine's stats for the same node number.
- A link change is reported to AllStarLink about 200 ms later, as app_rpt does, instead of at the next interval.
- Switching ASL favorites while one is transmitting keeps the right talker and dots. Linking to a favorite in the middle of its transmission shows its TX and callsign at once (a keyup could be lost during the takeover of its scan link, and the call then showed "Someone"), the favorite left mid-transmission pulses red at once instead of reading Idle until its next keyup, and on a hat the new node's callsign replaces the old one while the radio carries on in the same transmission. On a hat, switching from a node that was talking to an idle one no longer shows the old node's callsign and TX on the new one (and pulses its dot) for the second or two the hat plays the old call out. The linked favorite's dot in the tile's favorites row and the Tune list now pulses red during a call, as on the Pinned row.
- On a hat, a long AllStar transmission no longer loses its talker on the Dashboard while it is still on the air. When the far node paused for about half a second and went on, AllStar counted a new keyup but the hat carried on in the same transmission, and a minute later the tile showed "Last heard" with the audio still playing. The same talker keying again now continues the call on the air.

## [1.6.1] - 2026-12-12

### Changed

- On a 32-bit board (armhf, such as the original Raspberry Pi Zero W) background modes are off by default: a mode switched away from stops, as before 1.6.0. Turn on **Keep modes running in the background** in Settings, Station, Radio to use them. A node that never saved that switch gets the new default, so a 32-bit node updated from 1.6.0 stops its background modes. Other boards are unchanged.

## [1.6.0] - 2026-12-12

### Added

- Background modes: a mode you switch away from stays connected and tuned in the background, so you can see where the action is. Only the active mode plays audio, goes out on the radio, takes push-to-talk and uses the vocoder; a background mode's voice is dropped before it is decoded. Switching back to it starts decoding at once, also in the middle of a call.
- A background mode's chip in the mode row has a green status dot. A mode's dot pulses red while it transmits, the active mode's too (a background mode's while a call is heard on it).
- A pinned favorite a background mode is tuned to is highlighted like one on the active mode. A pin's dot pulses red while it transmits (a background mode's pin while a call is heard on it).
- Calls heard on a background mode go to Last heard (and Now calling's recent list) with the mode's name.
- After a restart every background mode connects again to its target, and the active mode becomes active again.
- A switch in Settings, Station, Radio (Interface card), **Keep modes running in the background**, turns background modes off: then a node runs one mode at a time, as before. With a hat on Split timeslots it is off and cannot be changed.

### Changed

- Switching modes no longer stops the old mode; the power button on the tile stops the active mode. After the upgrade only the active mode is on: a mode joins the background once you switch away from it.
- A tap on a pin, a favorite or a typed target the mode is already linked to (the active mode or one in the background) no longer dials it again; a link that dropped is dialed again.
- Parrot always stops when you switch away from it. In Split timeslots there are no background modes; switching works as before.

## [1.5.4] - 2026-12-12

### Added

- Beacon room names: with a Beacon connection added, the tuner searches QSO One's rooms by name and place, and the tile shows the room's name. The list is downloaded from qso1.net (with the developer's permission) when the connection is added, then once a day at a random time per node, and never more than once in 24 hours.

### Changed

- Beacon talks on the room's own number. QSO One's server now moves a hotspot to the room of a call, so the switch to TG 9 is gone, and so is the Talk on setting (a saved value is ignored).
- Every request nodespot makes sends its own User-Agent, `nodespot/<version> (+https://w1jar.github.io/nodespot)`. The AllStar registration keeps the one the AllStar servers expect.
- Tune dialog: the Re-order button is gone; drag a favorite by its handle and the new position is saved when you drop it.

## [1.5.3] - 2026-12-11

### Added

- Auto Listen: a headphones button in the header (in the menu on a phone) keeps browser Listen on while you change mode, reflector or talkgroup. It stays on the heard tile through those changes and calls on the other timeslot; when that tile goes away it moves to the only tile that can be heard, else to the first tile with a call, else it waits for one. Pressing the speaker of the heard tile turns Listen and Auto Listen off. Off after a page reload.
- Arm PTT: with Auto Listen on and push-to-talk enabled in Settings, a microphone button in the header (in the menu on a phone) arms the tiles' push-to-talk, and it stays armed through reflector, talkgroup and mode changes until you turn it off. Without Auto Listen, Listen on a tile arms its push-to-talk as before.
- When Auto Listen is on its header button is filled blue, and Arm PTT's is filled red.

### Fixed

- On a hat, a mode, reflector or talkgroup change now drops the old call's audio still waiting for the vocoder and for browser Listen. Before, a slow vocoder could go on decoding up to several seconds of the old call after the switch, so Listen sounded garbled and the next mode's own audio (AllStar after Brandmeister, for example) could be garbled while the vocoder caught up. Under Auto Listen the browser also drops what it has buffered when the heard tile's mode or target changes.

## [1.5.2] - 2026-12-11

### Added

- Experimental support for the Kits 4 Hams K4H818 radio module on the SHARI RevK boards, untested on hardware. In the radio picker, group "K4H818 (Experimental)": "USB (SHARI RevK PiX)" and "PiHat (SHARI RevK PiHat)". nodespot programs the module (frequencies, CTCSS and DCS tones, squelch, volume, TX gain, filters) over its serial port, reads back and shows what it holds, and holds PTT off during the session. The carrier is taken from the sound chip's GPIO2 the same way as on the SHARI boards until the vendor confirms (Invert COS flips it); the module's CTCSS signal (GPIO1) is not read by default. Frequencies must be in 144-148, 222-225 or 420-450 MHz and a whole number of kHz, receive CTCSS must be one of the 38 known tones, and the module needs firmware 1.5.11 or later. If the module reads back a different frequency from the one sent, programming fails. Nothing is sent when a value is refused. The RF drive setting is not offered and AT+96 is never sent. See docs/K4H818.md for the known gaps.
- The current time in UTC during a call or QSO: on a timeslot tile after the call timer ("UTC 05:36:02", "05:36Z" on a phone) and in the Log QSO window next to its timer. Always UTC, whatever clock the QSO log is set to.

### Changed

- The picker entry "SHARI PiHat / Pi Zero" is now "SHARI PiHat".

## [1.5.1] - 2026-12-11

### Changed

- Dashboard: your own transmissions look the same whether you key up from the browser or your radio: the tile turns blue and shows your callsign (it used to be red for browser push-to-talk, and a radio keyup read "Local station").

## [1.5.0] - 2026-12-11

### Added

- Modes popup: the **Edit modes** button at the end of the Dashboard's mode row opens a list of the modes in the row. Drag a mode by its handle to re-order, press its gear for its settings (they open on top of the list), or its X to take it off the row: **Remove** keeps the mode's settings, favorites and schedules, **Remove and clear settings** also resets the mode (a DMR+ connection is deleted). Removing a running mode stops it (the dialog says so). A DMR+ connection's second button reads **Delete connection**. **Add mode** lists the modes that are not in the row and **DMR+ connection** (a new connection); the mode you add opens its settings right away.
- Past QSOs badge: a small history icon with the number of QSOs you logged with a caller, next to the callsign on the Dashboard tile and in Last heard (only when there is at least one). It opens the list of those QSOs.
- API: `addedModes` in the settings (`null` on a node from before 1.5.0 that never saved it, `[]` on a new node) and `PUT /api/settings/added-modes {addedModes}`.

### Changed

- The Connections page is gone. Mode settings open as a popup on the Dashboard, from the Modes popup, from the gear on the mode tile and from alerts. Old `#/connections?mode=<mode>` links open the Dashboard with that mode's settings. The popup is wider (896 px), and its **Save** button reads **Close** until something is changed.
- The mode row is a list of the modes you added, instead of every mode minus the hidden ones; Hide is gone. A new node starts with an empty row (only **Add mode**); a node that is updated keeps the modes it showed. A running mode that is not in the row still shows, so it can be stopped. A tap on a mode in the row always switches to it, on a phone too. On a phone the row is a grid of three columns. `hiddenModes` and `PUT /api/settings/hidden-modes` stay for old clients and are read only to fill the row of an updated node.
- The mode tile's header reads "● ASL LINKED", or "● ASL TX 00:17" during a call: the mode, its status and the call time, in the status colour, with the gear (the mode's settings) and the power button (stop) at the right. With no mode active the tile says "No mode active. Pick one in the row above." and has no **Tune** button.
- Pinned favorites of modes that are not in the row are hidden and come back, in their old places, when the mode is added again. A mode that was never set up shows a gear and "Set up" on its chip, and a mode you add starts after its first setup. Stopping a mode shows a "<mode> stopped" toast, and the Parrot tile reads "Ready".
- The Tune popup is wider (960 px), titled "Tune <mode>", and holds only the connect row and the list of favorites or talkgroups. It tunes the mode of its tile; the status, the talker, Stop and the mode row are no longer in it.
- On a phone the tile and Last heard have no **Log QSO** button: tap the callsign for the caller sheet, which has **Log QSO** and **Past QSOs**. On a computer **Log QSO** stays beside the callsign. The **Past QSOs (N)** button on the tile is replaced by the badge.

### Fixed

- BrandMeister's Parrot (TG 9990) is always called as a private call, over Homebrew and Rewind, whatever the favorite says.
- Browser push-to-talk on a DMR slot with only static talkgroups says "Pick a talkgroup to talk on. Statics are listen-only." (API `why` `target`) instead of keying nowhere.

## [1.4.17] - 2026-12-10

### Added

- The ASL mode reports the node's status to AllStarLink (stats.allstarlink.org) as a stock node does, so AllStarLink's node pages show it online with its links and when it is keyed. On by default; turn it off in the ASL mode's advanced settings (Report status to AllStarLink).

## [1.4.16] - 2026-12-10

### Changed

- The Dashboard tiles no longer show a TX or RX badge during a call: the red or blue tile already says it.
- Listen plays through an AudioWorklet on the secure page (https), so Chrome no longer warns that ScriptProcessorNode is deprecated; on plain http it works as before.

### Fixed

- On the secure page (https) the header no longer shows "Reconnecting…" now and then while the node is quiet: the live connection was cut after 10 seconds without an update (Chrome logs `ERR_HTTP2_PROTOCOL_ERROR` on `/api/events`).

## [1.4.15] - 2026-12-10

### Added

- Hold to talk on touch screens (Settings → Station): on a phone or tablet, hold the push-to-talk button instead of tapping to start and stop. Saved per browser.
- Listen buttons in the Now calling bar at the top of every page, at the left of each call like the speaker on the Dashboard tiles.

### Changed

- Listen keeps playing when you leave the Dashboard, and after a reload the button offers one tap to resume.
- The push-to-talk microphone button is hidden while Push to talk is off in Settings, and turning on Listen then shows a one-time notice.
- Turning on Push to talk in Settings asks the browser for the microphone right away.
- The web page no longer asks the node for the BrandMeister talkgroups every 15 seconds. It reads them when the page loads, when you come back to the tab, and after nodespot's own changes; a static changed in SelfCare shows after a reload.

### Fixed

- BrandMeister statics: making several talkgroups static (or not) in quick succession no longer shows an earlier one undone while BrandMeister catches up.

## [1.4.14] - 2026-12-10

### Added
- **Past QSOs with a caller:** a **Past QSOs (N)** button next to **Log QSO** on the Dashboard tile (and on the caller sheet) shows how many QSOs you logged with that call sign and only appears when there is at least one; it opens a list of the QSOs you already logged with that call sign (newest first, with a link to the QSO log). `GET /api/qso` has a new `call` filter for an exact match.

### Changed
- **Dashboard tile on a phone:** push-to-talk is a big full-width **Tap to talk** bar under the tile (the small microphone button is hidden there); the **Past QSOs** and **Log** buttons sit on their own row under the call, so the caller's call sign is no longer cut off (a call longer than 10 characters is set one size smaller). **Log QSO** reads **Log** on a phone. Computers and tablets are unchanged.
- **Dashboard tile, "Last heard" line:** the call sign is now a button that opens the caller details, like the live talker and the Last heard list.

## [1.4.13] - 2026-12-10

### Fixed
- **Dashboard tile speaker and mic buttons** no longer jump when Listen is turned on or off: both icons are the same size and stay centred in their buttons in every state, with the level meter, the "1"/"2" key hint (now under the speaker's ×) and "Space" in a strip along the bottom edge.

## [1.4.12] - 2026-12-10

### Added
- **Secure page (HTTPS):** nodespot now also answers over HTTPS (port 8443, or 443 when the web port is 80; `https_listen` in `nodespot.conf` changes it) with a self-signed certificate made on the node (`/var/lib/nodespot/tls/`) and renewed when the host name or address changes, a first step towards push-to-talk in the browser, which needs a secure page. HTTP keeps working and is not redirected. Settings, System, Secure page shows the address, the certificate's names, expiry and SHA-256 fingerprint (to check the browser's one-time warning) and a switch (on by default). API: `GET` and `PUT /api/system/https` (docs/API.md).
- **Push-to-talk from the browser:** a microphone button next to the speaker in each Dashboard tile's talker row sends your voice from the browser to the network of the tile's mode, as your station callsign (shown as "Web" in Last heard). Hold the button or Space (only on the tile whose Listen is playing) on a computer, tap to start and stop on a phone. It goes to the network only, never keys the local radio, and is refused while a caller or the radio is busy; it ends when you let go, leave the tab, the connection drops, no audio arrives for 1 second, the mode changes, a local station keys the radio, or the transmit timeout runs out. It is off by default: the new switch "Push-to-talk from the browser" in Settings, Station turns it on (the server enforces it), and it needs the secure page and Listen on for that tile; until then the button is shown greyed with a note saying why. API: new binary messages (key, audio, unkey) and text states on the WebSocket `/api/audio/listen`, and `GET` and `PUT /api/audio/ptt` (docs/API.md); the node's audio socket now carries both ways. Keys **1** and **2** toggle Listen on the TS1 and TS2 tiles (either key on a single tile; ignored in inputs and dialogs, on key repeat and with Ctrl/Alt/Meta), with a "1"/"2" hint under the speaker on fine pointers while Listen is off. nodespot's own Parrot plays back browser transmissions after its delay, on the radio and in Listen (on a DMR hat this needs the vocoder; the key is refused only while the Parrot records a radio call or plays back).
- **Browser mic** card (Settings, Station, Audio): tunes the microphone of push-to-talk from the browser, per browser (kept in that browser, since each device has its own microphone). A **Browser auto-gain** switch (on by default) for the browser's own gain control (echo cancellation and noise suppression stay on), a **Mic gain** slider (-12 to +12 dB, applied before sending), and a **Mic check** that records 5 seconds of your voice on this page without transmitting, shows a level meter and says Good, Too quiet or Too loud with the dB to change, and **Apply** to move the slider. The push-to-talk button's note links to it. The mic check judges against the node's leveling target (the radio-input target of the mode's path, -22 dBFS by default): with the radio AGC on, anything from 12 dB under the target up is Good and it never says too loud; with it off, within 3 dB; and it warns "Peaks are clipping: lower by 6 dB".

### Changed
- **Push-to-talk from the browser** is now leveled like your radio's audio: the node runs the same radio-to-network AGC (the target loudness of the mode's path, with your level offset, when the radio AGC is on) on the browser's voice before it is encoded, so a quiet or hot microphone no longer sounds quieter or louder on the network than your radio does.

## [1.4.11] - 2026-12-10

### Fixed
- **Listen on an MMDVM hat** no longer plays frames of silence in place of a network caller's quiet frames, which made quiet stations choppy, with pauses the radio does not have; the `-debug` "listen: call" line now names the talker and counts every frame Listen throws away.

## [1.4.10] - 2026-12-10

### Added
- **Brighter Listen on an MMDVM hat:** a new switch, "Brighter Listen audio (emphasis)" (`advanced.listenEmphasis`, on by default; Settings, Station, Audio, Advanced, Filters, shown for a hat only), runs the analog radio's pre-emphasis curve over the hat's Listen audio so it sounds like a SHARI's. It applies to the browser only, never to the air or the network, once per frame (audio that already carries `flatAudio`'s emphasis is not emphasised again), and an SA818 radio is unchanged.
- **Hear in browser:** a control in the talker row of each Dashboard tile plays the node's audio in the browser (what goes to the radio, and on a DMR, YSF or NXDN hat the network's calls, decoded with the vocoder; all levelled by a listen-only AGC). Without the vocoder the control shows a warning with the install action. One tile at a time. Not playing it shows a crossed-out speaker; while playing the speaker waves pulse and a thin meter under it shows the real level; the idle "Last heard" row gets a neutral card like the live one. It never starts by itself and works over plain HTTP. API: `POST /api/audio/ticket` and the WebSocket `GET /api/audio/listen` (docs/API.md); the node serves the audio on a new socket, `/run/nodespot-node/audio.sock`. The demo (`--demo`) and the mock UI (`npm run dev:mock`) make a voice-like sound.

### Changed
- **Listen** no longer plays the audio your own radio receives (your own transmissions), on an MMDVM hat and on an analog radio: it plays only what goes to the radio (network callers, a parrot's return, tones, the station ID).
- A duplex hat now always runs the second software vocoder copy, one per timeslot, so a call on one timeslot no longer garbles the other's decoded audio (Listen and the leveler).

### Fixed
- **Listen** plays a parrot's return on a hat (YSF reflector 22022 or NXDN talkgroup 10 through the Reflector, the DMR echo talkgroup, and the Parrot mode's own playback): it was not copied to the Listen path at all. The return is still not leveled and not counted as another station.
- On a duplex hat, a YSF or NXDN call repacked to DMR no longer takes the radio's own DMR ID for an echo, and the levelled talker and Listen/net tap show the original YSF or NXDN station instead of the node's mapped DMR ID.

## [1.4.9] - 2026-12-09

### Added
- BrandMeister statics now follow the hotspot's login type. BrandMeister keeps a duplex hotspot's static talkgroups per timeslot (TS1 and TS2) and a simplex hotspot's on slot 0, and does not send statics stored on the other kind's slots (a static on TS1 stayed silent after the node logged in as simplex). The node remembers the timeslot of each static it has seen while the login was duplex (also those added in SelfCare). When the login becomes simplex (a simplex hat, or Split timeslots) it moves the statics from TS1 and TS2 to slot 0 (a talkgroup on both slots once); when it becomes duplex again it moves them back to their remembered slots (a talkgroup remembered on both gets both; one added while simplex goes to TS2; one removed while simplex is forgotten). It runs once after each login, needs the BrandMeister API key, moves nothing twice, and logs one Info line per move ("BrandMeister: moved 2 statics to the simplex slot: TG 91 (TS1), TG 3100 (TS2)"). A failed move keeps the memory and is tried again at the next login and every 5 minutes. The memory is the new file `bmstatics.json` next to `node.json`; it is not part of backups. Without an API key nothing is moved: the Talkgroups list marks a static on the wrong slot "Not delivered" ("BrandMeister doesn't send this while the hotspot is simplex"), and a note under the list says what the node last moved.
- API: `GET /api/bm` adds `staticsNote` and, on a subscription, `wrongSlot`.

### Fixed
- In Split timeslots a mode's chip on the Dashboard and Connections could stay "Connecting…" after it had logged in, until the page was reloaded: the page did not re-read the modes list when a mode only moved from connecting to ready. It now refreshes on every change of a mode's state.

## [1.4.8] - 2026-12-09

### Added
- QSO log: leaving the **Call** field (in the QSO window and in the Add/Edit dialog) looks the call up and fills an empty **Name** (the full name, as the Log QSO button has it) and an empty **Grid** with what it finds: the radioid.net user list first, then hamdb.org. With the hamdb.org lookup on, a call the node has not asked about before is asked right away (waiting at most 4 seconds, answer saved like the others), so a call hamdb.org knows is filled the first time. The radioid.net list has names but no grids, and hamdb.org covers only some countries (for example the US, Canada and Germany, not Russia), so the grid can stay empty. Nothing found, no answer in time, or a Name you typed already: nothing changes.
- QSO log: times show in the browser's local time zone by default, with a **Local / UTC** switch in the page header (remembered in this browser). The header says which ("times are local (America/New_York)" or "times are UTC"), and the date filters and the Add/Edit times follow the switch. Storage and the ADIF and CSV exports stay UTC.
- API: `GET /api/qso/lookup?call=` gives the `name` and `grid` the node knows for a call, asking hamdb.org when it has to (logged-in users).
- QSO log: **Import** reads an ADIF file (`.adi`) into the log, from nodespot's own export or from another logging program (DMR, C4FM, D-STAR, M17, P25, NXDN, FM, EchoLink and AllStar records). QSOs already in the log (same call, same start minute, same mode family and, when both have one, the same band) are skipped, so importing a file twice is safe; the dialog reports how many were imported, how many were already there and which records were skipped and why. Imported QSOs count as exported, so **Since last export** does not offer them again.
- ADIF export: a new `APP_NODESPOT_MODE` field carries the exact nodespot mode, so exporting and importing again keeps BrandMeister, TGIF, DMR+ and Beacon apart (they share `MODE` DIGITALVOICE, `SUBMODE` DMR).
- API: `POST /api/qso/import` (multipart, field `file`) imports an ADIF file and answers `{"imported", "duplicates", "skipped", "errors"}`; audit `qso.import`.

### Changed
- The hamdb.org callsign lookup is now on by default, for new installs and for nodes where it was never set; a node where it was turned off keeps it off. Turn it off under Settings, Station, Caller lookup, Look up callsigns on hamdb.org.
- hamdb.org lookup: the limit is 500 requests a day (was 100). Calls you look up yourself in the QSO log are not counted against it; the automatic lookups of heard callers keep it.
- QSO log: the **Add** dialog no longer has a **DMR ID** field (**Edit** still does, and QSOs logged from a DMR call keep the caller's ID).
- QSO log: **Add** opens a dialog to log a finished QSO by hand, with a **Mode** selector (it starts with the mode of the newest QSO), the start and end time (now) and the band of the node. It no longer starts a QSO in progress.
- The export dialog says that its dates are UTC days, whatever the log page shows.
- The QSO log now lives in its own database file, `qso.db` next to `nodespot.db`. nodespot moves your QSOs there by itself at the first start of this version; nothing to do. The old table is removed only after the copy is saved, and a start that is interrupted simply continues the move the next time.
- Backups include the QSO log (`nodespot/qso.db` in the archive); backups made by older versions still restore. A restore now **merges** the QSOs of the backup into the node's QSO log instead of replacing it: QSOs logged since the backup are kept, a QSO that is already in the log is skipped (same rule as the import), and a QSO you deleted after the backup comes back. A QSO that was in progress in the backup is taken only when no QSO is in progress on the node. The counts are written to the log and the audit log (`backup.restore.qso`).

### Fixed
- QSO log: **Add** failed with "Unknown mode" because it sent no mode. A QSO added by hand now always has one, and can be saved and exported.
- The header no longer keeps showing Reboot needed after a reboot, a service restart or a package install that changed the marker until Updates was opened (and no longer misses a marker that appeared): the flag now follows the system's reboot-required marker, which is read at start and then every minute, and all open browsers are updated when it changes.

## [1.4.7] - 2026-12-09

### Added
- A QSO log. Press **Log QSO** (on the Dashboard tile of the current or last caller, on a Last heard row, or on the Now Calling sheet) and a QSO starts at once. A centered window shows the call, the mode, the talkgroup or link and a running UTC timer, and lets you change the call, RST, name, grid, band, frequency and notes while you talk (everything is saved as you type). It stays open until **End** (sets the end time) or **Dismiss** (deletes the QSO after you confirm); Escape asks whether to dismiss it (Enter discards, Escape or Cancel keeps it), and a click outside does nothing. Under Notes the window shows the QRZ comment the export will write, live. **End** needs a band, because QRZ.com silently drops records without one: the **Band** field is prefilled from the node's frequency, or, when the node does not know it, from your last QSO that has a band, and typing a frequency picks the band. One QSO at a time: while one is in progress, Log QSO opens its window. QSOs in progress are kept on the node, so the window is back after a reload and in other browsers. On AllStar the call, name and notes start empty; the node and its description ("52879 (*FIRESIDE*)") are the QSO's link. Your own transmissions (your call or DMR ID, with or without a suffix such as /P or an ESSID, for example echoed back by Beacon) start a QSO with the call, name and DMR ID empty, and the log never fills in a grid for your own call.
- A **QSO log** page in the menu: newest first, with search by call, a mode filter and a UTC date range. Edit and delete a QSO, add one by hand, and see the QSOs in progress with an **End** button. All times are UTC. QSOs without a band get an amber "no band" marker and can be listed on their own. A warning shows when the node's clock is not synchronized.
- Export the log as ADIF (`.adi`) or CSV: **Since last export** (the default), Today, Last 7 days, Last 30 days, All, or your own UTC dates. The dialog shows how many QSOs will be exported; QSOs still in progress are skipped, and QSOs without a band (which QRZ would drop) are left out, and not marked exported, unless you tick **Export anyway**. The ADIF `COMMENT` (and a `comment` CSV column) carries the network and the talkgroup or link, then your notes ("BrandMeister TG 91", "YSF YSF-TEST", "AllStar 52879 (*FIRESIDE*)"), so QRZ shows it; P25 and NXDN are named there too. Exported QSOs are marked, and one that you edit later counts as new for the next export. QRZ.com free accounts can import the ADIF file by hand; there is no LoTW upload.
- Grid squares from hamdb.org: with the callsign lookup on, your own grid (MY_GRIDSQUARE, the grid of your station callsign) and the other station's grid (GRIDSQUARE) are filled in when hamdb.org has an address for the call (the US, Canada, Germany and more, not every country); otherwise they stay empty and you can type them in **Edit**. The other station's grid is also a new ADIF field and a new CSV column (`gridsquare`, last). The lookup uses the existing cache and daily limit; no extra requests.
- API: `GET`/`POST /api/qso`, `GET`/`PUT`/`DELETE /api/qso/{id}`, `POST /api/qso/{id}/end`, `GET /api/qso/defaults` and `GET /api/qso/export` (logged-in users; `open=1` lists the QSOs in progress, `noband=1` those without a band; `band_required` refuses ending one without a band; `lastBand` and `lastFreqMHz` in the defaults); see docs/API.md.

## [1.4.6] - 2026-12-08

### Changed
- The API docs now list the backup password fields (`encrypt`, `password`, `backupPassword`) and the backup errors, and match the current backup and restore replies.
- The manual's backup screenshot now shows the "Encrypt with my password" option.

### Fixed
- On a duplex MMDVM hat, opening the Audio page after the radio had keyed could freeze the node: the auto-leveler stopped, and the Radio and Audio pages, the display and the status stopped updating until a restart.

## [1.4.5] - 2026-12-08

### Changed
- The hat's “ID for callers without a DMR ID” is now “Source ID on the air for non-DMR callers” in Settings → Radio (MMDVM card); the saved setting is unchanged.

### Fixed
- With an MMDVM hat and "CW ID on the hat" on, the status strip and the station popover no longer show "ID off": they show the hat's CW ID (on, due, last sent) and ignore the analog ID switch. API: `id.kind` is `"cw-hat"` then.

### Added
- CW ID on the hat (off by default, under the hat settings). The modem sends your callsign in Morse within the station ID interval (10 minutes if none is set) after the hat transmits, in a quiet moment (never in the middle of a call), and once more when activity ends. A DMR radio does not decode it; it is for station identification. It does not follow the analog "Identify the station" switch, and is applied at once. The tone has its own level, "CW ID level" (percent, default 50; the modem was getting 0 before, so the Morse could be silent on real hardware); saving a change reopens the modem. API: `station.radio.mmdvm.cwId`, `cwIdLevel`.
- Encrypted backups: tick "Encrypt with my password" on the backup screen and the file (`.tar.gz.enc`) is encrypted with your nodespot password (scrypt and AES-256-GCM). A restore asks for the password the backup was made with. If you forget it, the backup cannot be opened. Unencrypted backups work as before. API: `encrypt` and `password` on `POST /api/backup`, `backupPassword` on the restore upload, errors `backup_password_required` and `bad_backup_password` (docs/BACKUP.md "Encrypted backups").

## [1.4.4] - 2026-12-08

### Added
- Beacon (QSO One) as a network mode of its own, next to TGIF (DMR only). Enter your DMR ID, the hotspot key (`QB1-...`), and the server address and port from My hotspots on qso1.net (they are different for each user, so there is no built-in server; Beacon will not start until the address, the port and the key are set, and says where to find them). The settings page shows the steps to get them. Then connect to a room by its number (for example 38306); the tile shows "Room 38306". Rooms are listed at https://qso1.net/guides/beacon-rooms (not bundled).
- Picking a room sends a short key-up on the room's number (a voice header, a few frames of silence and the terminator), then you talk on TG 9; Disconnect sends the key-up on TG 4000. Talking on TG 9 is assumed from QSO One's hotspot guides and is not yet confirmed on their server. A radio on an MMDVM hat does the same: key up on a room number to move there, on TG 9 to talk, on 4000 to stop.
- The hotspot key is a write-only secret: the settings show "Key set" with Replace and Clear and never the key itself. It is kept only in the node's own settings: never in the audit log, logs, diagnostics or generated config files, and never in a backup, even with "include passwords" (after a restore, enter it again). Use one key per node.
- Beacon says "Beacon" on a mode switch.
- Beacon runs on timeslot 2 only, so it has no Timeslot setting and never uses both slots of a duplex hat. In Split it can only be put on TS2: picking it for TS1, or a schedule with it on TS1, is refused with "Beacon runs on timeslot 2 only", and a Beacon saved on TS1 is not restored.
- **Talk on** under Beacon's Advanced settings: **TG 9** (the default, as QSO One's hotspot guides say) or **The room number**, which sends your talk to the room you are in instead. Try the room number if the server does not hear you.
- Beacon receives on either timeslot (it still sends on TS2), and the node log has one line per Beacon call to help find problems: `beacon key-up`, `beacon tx start`/`end` (with the talkgroup used), `beacon rx start`/`end`, and `beacon rx dropped` with the reason, once per call. No `beacon rx start` after you unkey means nothing came back from the server. The hotspot key is never logged.
- A radio on an MMDVM hat moves to a Beacon room by keying up on the room's number, even while someone is talking in the current room (the move was skipped during a received call, and Beacon rooms are rarely quiet). That first call is also sent, on TG 9. TG 9 (or no talkgroup) talks in the current room, and 4000 leaves.
- Re-order the modes by dragging. On Connections, **Edit** now shows a drag handle on each mode next to its show/hide box; drag it with a mouse or a finger, or focus it and use the arrow keys. Each move is saved at once. The order is used on the Connections row, the Dashboard's mode switch and the favorite and schedule pickers; modes you have not placed follow in the built-in order.
- API: `modeOrder` in the settings, and `PUT /api/settings/mode-order {modeOrder}`.
- A mode on one timeslot of a duplex hat (Beacon, a DMR network set to TS1 only or TS2 only, and the reflector and bridge modes) now hears your radio on either timeslot, so a radio left on the other slot is no longer ignored. The call reaches the mode as a call on its own slot, and calls from the network, and announcements, go out on the slot your radio last keyed. If two calls arrive at once, one on each slot, the second is dropped.
- Beacon plays a QSO One echo back to your radio. The echo comes back under your own DMR ID, and the node had been dropping it as its own call coming back (`rf: dropped a network call from the RF talker`).
- QSO One sends the calls of its app users under your own DMR ID too, so on Beacon a call under your ID is taken as your echo only in an echo room: a room listed in the new **Echo rooms** setting under Advanced (put your echo room's number there), or a room whose name contains "Echo" or "Parrot". Anywhere else it is leveled like any other station.
- **ID for app callers** under Beacon's Advanced settings: QSO One sends its app users' calls (people with no DMR ID) under your own DMR ID. **My station ID** (the default) shows that ID on your radio as before; **0 (none)** shows source ID 0 instead (some radios show 0 or a blank, so test it on your radio). Your own echo in an echo room keeps your ID. Only what the radio shows changes; the log and the level check still see the real ID.
- **Show calls on** under Beacon's Advanced settings: **TG 9** (the default, where QSO One delivers every call) or **The room number**, which shows a call on the room you are tuned to (for example 38306) so the radio can tell rooms apart. Most radios only unmute for talkgroups in the RX group list, so with the room number the list must hold the rooms you use (or allow all talkgroups, or use digital monitor). With no room selected, calls stay on TG 9. Talking back is unchanged: your call still goes out on the room you are in and then on TG 9 (or on the room, per **Talk on**).

### Changed
- Parrot's dial code is now 9999 (was 9010). Beacon takes 9010, and the Parrot comes last in the mode lists, after Beacon. Codes you added yourself for connections start at 9011 as before; a saved plan that holds the old Parrot code 9010 gets the new default.

### Fixed
- Package builds no longer fail when Go's module proxy lists a new Go release before it is fully published: the Go used to build the packaging tool (nfpm) is pinned (`NFPM_GO` in the Makefile) instead of taking the newest release.
- A DMR network set to **TS1 only** or **TS2 only** on a duplex hat also took the other slot's calls, unchanged, and its announcements could go out on the wrong slot.

### Security
- Logs and diagnostics remove a saved hotspot key (any secret in the settings) by its exact value, not only by its `QB1-` look.

## [1.4.3] - 2026-12-08

### Added
- Drag to re-order favorites. **Re-order** above a mode's favorites list (with two or more favorites) shows a drag handle on each row; drag it with a mouse or a finger, or focus it and use the arrow keys. **Done** saves the new order with one request, **Cancel** keeps the old one.
- The Pinned row on the Dashboard has its own order across modes, no longer grouped by mode. **Re-order** on its header line works the same way (shown with two or more pins). A newly pinned favorite goes to the end of the row; pins you already have keep the order they showed.
- API: `pinPosition` on a favorite, and `POST /api/favorites/pinned-order {ids}` (the ids of every pinned favorite).

### Changed
- The ⋯ menu on a favorite's row is gone. The row has its own **Edit**, **Pin**/**Unpin** and **Remove** buttons (Remove still asks first).
- **Move earlier** and **Move later** are gone; re-ordering is by dragging.

## [1.4.2] - 2026-12-07

### Changed
- A caller's country shows in its everyday name instead of the radioid.net spelling: "Korea Republic of" is now "South Korea", and likewise "Argentina Republic" (Argentina), "Macedonia" (North Macedonia), "Bosnia and Hercegovina" (Bosnia and Herzegovina), "Luxemburg" (Luxembourg), "Swasiland" (Eswatini), "Mauretania" (Mauritania), "Brunei Darussalam" (Brunei), "Turkiye" (Türkiye), "México" (Mexico) and "Aaland Islands" (Åland Islands). hamdb.org answers get the same names.
- The tile no longer says "Quiet: nobody heard yet". With nobody heard, that part of the tile is empty and keeps its height, so the tile does not grow when the first caller appears.

### Fixed
- "Last heard" on a tile is cleared when the tile's target changes to another talkgroup, reflector or mode. A reconnect to the same target, also after a disconnect, keeps it.
- The Dynamic or Static badge under a target with no name lines up with the target's left edge instead of sitting indented.
- A favorite button without a name shows the green dot of the linked one on the same line, before the number, instead of alone on a second line. The button keeps the height of the others.

## [1.4.1] - 2026-12-07

### Changed
- The Pinned row under the Dashboard tiles no longer scrolls sideways: more pins wrap onto further rows (two per row on a phone, as many as fit on a computer).
- On a phone the tiles no longer show their favorites; **Tune** is a full-width button at the bottom of the tile. On a computer the favorites stay and wrap onto further rows instead of scrolling, with **Tune** at the end.
- The "Your transmissions go to ..." line is gone from the tile. The Tune dialog still shows it.
- **Add one** beside "No schedules" in the status line is a plain blue link with a chevron (40 px tap area), and the status line has 8 px of space below it so nothing touches the tile on a phone.

## [1.4.0] - 2026-12-07

### Changed
- The Dashboard is now the one place to operate the radio, and the Modes page is now **Connections** (setup only).
  - Dashboard, laid out as a radio's front panel and built phone first. A status line on top: the callsign and small markers for the radio, PTT, COS, the station ID and the next schedule, with a dot when something needs a look. With schedules, the line also carries a small Pause switch and the next one ("Next Tue 07:00 · EchoLink N1CALL-L", or "Paused"; on a phone it wraps to a line of its own and is cut short if long), and the switch does not open the sheet; with no schedules it says "No schedules" beside an "Add one" button to the Schedules page. Tap the rest of the line for the station sheet: the markers in words, the RX/TX levels, the schedule controls, the system status and the restart buttons (moved there from the bottom of the Dashboard).
  - One radio tile per timeslot on a split DMR hat, and on a duplex hat while a DMR mode runs on both timeslots; otherwise one (YSF, NXDN, P25 and the other modes on a duplex hat get one tile, not a TS1 and a TS2 tile). The tile shows the mode and state (or the call timer), who is talking (the caller is the largest line), and the linked target in a smaller type with X or Reconnect. It glows by state: red with TX while the radio transmits a network caller, blue with RX while your own station is keyed, blue edge when linked, amber while connecting, red on an error. Between calls it shows the last station heard on that mode. At the bottom: large buttons for the mode's favorites (the linked one has a green dot before its number and a blue border), then **Tune**. Every pinned favorite is in one **Pinned** row under the tiles, the running mode's included (a tap on one connects it; the connected pin has a blue border and a green dot, like the tile favorites; in Split a tap on a pin asks which timeslot unless the mode already runs on one).
  - Everything clickable shows the hand cursor.
  - The disconnect × on a tile is red, and the Reconnect button that replaces it after a disconnect is the same height (44 px), so the tile keeps the same height when you disconnect (the target block is the same height in every state, with or without a name or "Last:").
  - Tighter Dashboard tiles: 8 px between tiles and 12 px of padding at the sides and the bottom of each tile. The Tune button is labelled "Tune" (no ellipsis).
  - Each tile with a running mode has a small power button, **Stop {mode}**, beside the mode name (away from the disconnect ×). It stops that mode with no confirmation, as Stop in the tuner does: in Split only that timeslot's mode, on a duplex hat the one mode and so both tiles. The tile then shows "The radio is idle" (Split: "Nothing runs on TS1").
  - On a desktop-width screen (large breakpoint and up) a row of mode chips sits above the tiles, the tuner's chips with their status dots (no Pinned chip). One click switches the radio to that mode and reconnects its last target (a duplex hat restores each timeslot's own); a mode with no last target just starts. In Split it asks which timeslot first, as a favorite does, and running modes are marked "· TS1"/"· TS2". The mode that is running does nothing; a mode that is not set up opens its Connections settings. If you disconnected that mode on purpose, the chip starts it without reconnecting.
  - Callsigns have no dotted or hover underline.
  - The status line no longer repeats the logo's tower icon before the callsign.
  - **Tune** and the mode name on the tile open the tuner, the one place to change what a tile listens to (a bottom sheet on a phone, a dialog on a computer). It shows the mode card from the old Modes page, with the mode chips on top (every mode with its state dot; the chip you browse has a blue border; in Split the mode on the other slot is disabled; Add connection and the hidden modes follow the chips). The card is the old one: the mode's title, state and Make active / Stop, its status with Disconnect and Reconnect, who is talking, the search with a timeslot choice and Connect, then one list of its favorites (and the static talkgroups on BrandMeister, TGIF and DMR+) with Connect, the star, the lock for statics and the ⋯ menu of each favorite, and Recent. Connecting closes the tuner and, in Split, goes to the tile's timeslot. The gear opens the connection's settings on the Connections page.
  - Notices (mode errors with Fix, the audio tune hint, the hat hint, the vocoder install) are compact and can be hidden with ×; a hidden notice stays hidden (also after a reload, in this browser) until it changes, for example a different error text or a mic level that goes from low to high. Last heard is a compact list: callsign, name and place, the target, the mode and how long ago.
  - With the slot tiles shown, each tile has its own call timer and the red Now calling bar is hidden on the Dashboard (it stays on the other pages). Its links open the tuner on that mode (`#/?panel=<mode>`).
  - Connections: the mode row with Add connection, Edit (show or hide) and the hidden modes, and the mode's settings (open by default, with Hide this mode, Rename and Remove). `#/connections?mode=<mode>` opens and scrolls to a mode's settings. `#/modes` and `#/modes?mode=<mode>` redirect there. The page title has no "Active:" line any more; the check mark on the mode row shows the active mode.
  - The mock dev server has `npm run dev:mock:split` (a split DMR hat with a call on each slot).
  - The manual and its screenshots are updated for the new Dashboard, tuner and Connections page (one mode, one target per slot, at most one live call in any shot), the README screenshots are retaken too (they showed the predecessor project's ASLCP panel), and the PDF is rebuilt.

### Fixed

- On a phone, the Disconnect button in a linked row of the Tune dialog's list stuck out past the right edge of the card (the row held the badge, star, ⋯ and Disconnect on one line, wider than the card). The buttons now stay together and wrap below the name when the card is narrow; no card or dialog overflows at 320, 375 or 414 px.
- A mode you disconnected on purpose no longer links again when you stop and start it, or when you click its chip on the Dashboard. The mode comes back with nothing linked; "Last: X" and Reconnect still show the last target. The node always knew this, but the mode list did not tell the web app, so the chip reconnected the last target regardless (`GET /api/modes` entries now have `unlinked`, and `offSlots` for a single slot unlinked on a duplex hat). Static talkgroups on BrandMeister, TGIF and DMR+ are the network's and still come back; a new connect, or Reconnect, links again.
- After an upgrade or restart, the status line could show the MMDVM hat as "not found" (red) until a mode was started, although the hat was working. It now updates by itself, and shows "starting" (amber) while the hat is still opening. "Not found" is now shown only when the serial device is missing.

## [1.3.0] - 2026-12-07

### Added
- Named DMR+ connections. The single DMR+ mode is now a list of connections you name yourself ("Home DMR+", "FreeSTAR"), added with **Add connection** on the Modes page (a preset fills the master and options; there is no FreeSTAR API key). Each connection has its own master, password, options, Options format, static talkgroups and favorites, and shows up everywhere as its own mode: Dashboard, Modes, mode switching, the dial plan and the Split timeslot cards. BrandMeister and TGIF stay as they are.
  - Connection IDs are `dmr` for the first one and `dmr:<random>` for the others; they never change when you rename. Rename and Remove are in the connection's settings; even `dmr` can be removed. Removing a connection deletes its favorites, disables (does not delete) its schedules and drops it from the hidden modes.
  - Dial plan: `dmr` keeps code 9003; new connections get the next free code from 9011. Edit them on Settings > Station > Radio.
  - **Options format** (advanced, per connection): `dmrplus` (default, `TS1_1=11;TS2_1=21`) or `freedmr` (`TS1=91,3100;TS2=23426`, for FreeDMR and SystemX masters such as FreeSTAR).
  - FreeSTAR Selfcare passwords are not supported: `PASS=` in the extra network options is refused (a master reads it only when it is the sole option, so it cannot be mixed with the statics). Statics work through the Talkgroups list, or `TS1=`/`TS2=` in the options. Every Homebrew login logs its options at Info (`<connection>: login options: ...`, with any `PASS=` value hidden).
  - Split: two connections on the same master host are refused, naming both connections.
  - Calls (Now calling, Last heard, the status lines) show the connection's name, e.g. "FreeSTAR · TG 320 · TS2", not "DMR+".
  - API: `GET /api/connections/presets`, `POST /api/connections`, `PATCH /api/connections/{id}`, `DELETE /api/connections/{id}`, `POST /api/modes/{mode}/statics` and `DELETE /api/modes/{mode}/statics/{slot}/{group}`; `GET /api/modes` entries have `base` and `conn`. `/api/dmr/static*` still works for `dmr`. Encode the `:` of an ID as `%3A` in paths.
  - The config version is now 2 and an older build cannot load it: take a backup before downgrading.
- Split timeslots. With an MMDVM hat in DMR mode, the Interface card in Settings > Radio has one **Timeslots** choice: **Simplex**, **Duplex** or **Split** (it replaces the Duplex checkbox). The choice starts on Simplex for a hat the node finds has one radio chip. In Split each timeslot runs its own mode, and each network sees a simplex hotspot. Switching disconnects every mode.
  - The Dashboard shows the radio as a compact strip on top and a card per timeslot below it. A card running BrandMeister shows its static talkgroups.
  - A favorite goes to the timeslot its mode is on. Otherwise it always asks which timeslot to use ("TS1 (empty)", "TS2 (now BrandMeister)"). Connect and Make active on the Modes page ask the same way.
  - Last heard shows the network of each call.
  - A schedule names a timeslot. Schedules saved before this one use TS2. A manual action follows your Manual action setting as in Duplex: pause is global, and only cancel is limited to the windows of its own timeslot.
  - A dial plan mode code changes only the timeslot it was dialed on. A mode already running on the other timeslot moves to it.
  - A configuration saved in Split can't be loaded by older versions.
  - The Now calling bar at the top is two halves in Split too, TS1 and TS2, each with its own call ("YSF · US-WolfDen", "BrandMeister · TG 91") and a link to the Modes page of that timeslot's mode. A timeslot with no mode says "Nothing runs on TS2."
- Disconnect for the linked BrandMeister talkgroup. BrandMeister keeps the last talkgroup used (it makes it auto-static), and it can now be dropped from nodespot: the row in the Talkgroups list and the slot lines (Dashboard and Modes) show Disconnect while it is linked. A static still has no Disconnect: remove it with its lock.
- Duplex hat dashboard: the same TS1 and TS2 cards as Split, both showing the mode, each with its own talkgroup, talker, Disconnect and favorites. There is no mode picker in Duplex: you change the mode on the Modes page. The cards show on the Dashboard only.
- TGIF static talkgroups (optional). Set a TGIF API token in the TGIF settings (Advanced) and the Talkgroups list of the TGIF mode shows the hotspot's statics as locked, per slot, and the lock adds or removes one through TGIF's Static Talkgroups API. Without a token nothing changes. The node reads the list once after each TGIF login (and when you press Refresh or open the page, at most every 30 seconds), keeps it, and writes only when you lock or unlock: there is no polling, and a busy or unreachable API (429, 503, network error) is retried later with backoff. The locks are off while TGIF is not logged in, and a simplex hotspot uses TS2 only. Errors show in plain words ("TGIF refused: the static talkgroup limit is reached", "TGIF says the hotspot is offline"). Saving or removing the token shows the statics and locks at once, without a page reload (the node tells the page when the card changes), and a linked talkgroup that is not static is labelled "Linked" (TGIF keeps it until you change it or unlink with 4000), not "Dynamic". The token is stored like the other secrets, never returned or logged, and is left out of diagnostic bundles.

### Changed
- One station ESSID for all DMR modes (BrandMeister Homebrew, DMR+ and TGIF) replaces the ESSID in each mode's settings. It is in Settings > Station next to the DMR ID, empty by default, and is used for every DMR login whatever the Timeslots setting. BrandMeister over Rewind still logs in with the plain DMR ID. A saved config is migrated when it loads: BrandMeister's ESSID wins, else the first one set in TGIF then DMR+, and a station ESSID that is already set is never overwritten; the log notes once when the modes had different ESSIDs. In Split, a second mode that would log in to the same DMR network as the mode on the other timeslot (for example BrandMeister on TS1 and DMR+ pointed at a BrandMeister master on TS2) is refused with a message, because both would share one login ID. A configuration with the station ESSID can't be loaded by older versions.
- TGIF: when the mode stops (Stop, a mode or Timeslots switch, a clean shutdown) the node sends a call to 4000 (a group call, the same one Disconnect sends) on each network slot of the login before it logs out (both slots on a duplex hat, one in simplex or Split), and at login on a slot with nothing tuned or restored; each send is logged at Info ("unlink: 4000 on TS2 (login, nothing to tune)"). TGIF keeps the last link per ID and slot across logins, so the dashboard could show nothing while TGIF still had a talkgroup linked. DMR+ on another master is not affected.
- BrandMeister (the BrandMeister mode on Homebrew, and DMR+ pointed at a BrandMeister master): with an API key set, the dynamic talkgroups are dropped, quietly, through the API when the mode stops (Stop, a switch to another mode, a clean shutdown), as Drop dynamics does (a Timeslots switch drops once), and at login on a slot with nothing tuned or restored (in the background, so the login is not held up; a tune of that slot cancels and waits for it first). Without a key (and always for DMR+, which has none) the node sends the same call to 4000 as TGIF does, before the logout and at login on idle slots. BrandMeister over Rewind is not affected, and static talkgroups are never touched by either.
- BrandMeister: the Dashboard and Modes page no longer show Auto-static or a dynamic countdown ("Dynamic, drops in N min"); the talkgroup shows as soon as it is linked, with no badge, as TGIF's does. A talkgroup that BrandMeister lists as auto-static is no longer listed on its own. Statics keep their Static badge and lock. The node still reads the profile to know the statics and to drop a talkgroup that BrandMeister has dropped. DMR+ pointed at a BrandMeister master follows the same status line.
- The Allow transmit switch is gone. A DMR hat transmits network calls once the callsign, DMR ID and frequencies are set; RF power 0 keeps it listen only ("0 makes the hat listen only. It never transmits."). YSF, NXDN and P25 hat modes still never transmit. After a backup restore the hat waits, with the modem card saying "Transmit is paused after a restore. Check the frequencies and press Save in the Channel card.", until you press Save in Settings > Radio. When you upgrade, a hat that already has frequencies set starts transmitting, whatever the old switch said, so check the RF power and the antenna first.
- The node log has a line for every RF call it passes on, with its timeslot, talkgroup and ID ("rf: RF call"), not only for the calls it refuses.

### Fixed
- Split timeslots: a mode activated on a timeslot no longer stays on Connecting… on the Dashboard until the page is reloaded. The web server now reads the node's status again after every change it makes, so a slower reply can't put an older state back.
- Split timeslots: the BrandMeister profile is now read in the background on a login and every 5 minutes, as in Duplex, so the status line shows BrandMeister's statics ("static in SelfCare").
- BrandMeister: on a tune (Connect, a favorite, a schedule, Reconnect) the node now reads the profile at once, past the 1 minute cache, and again every 10 seconds until BrandMeister lists the talkgroup (static, dynamic, timed or auto-static), for at most 2 minutes, on a simplex hat, Split and duplex alike. BrandMeister can take a minute to list it. The read also refreshes the Talkgroups card, and the Modes page reads it as soon as the status line changes, so a static shows as soon as it is known instead of at the 5 minute read. An RF key-up still schedules one read about 20 seconds later.
- A Play sample you stopped no longer goes out after you press Stop.
- The Dashboard status no longer stays out of date when a refresh after a change (such as starting the guided audio test) fails once: the web server now tries the read again, up to 3 times.

## [1.2.2] - 2026-12-06

### Fixed
- The Audio page no longer shows a stray "-25 dB" on its own line under the Level trim slider of AllStar, EchoLink, P25 and M17. The total level is back in the value label at the right of the slider's title, where it was before the sliders were shared.
- The help under "Level incoming network calls" is two short sentences; the details are in the MANUAL.
- **ID for callers without a DMR ID** shows in Settings and first-run setup only when the radio is an MMDVM hat running DMR. On other radios it has no effect, so it is hidden. A saved value is kept.

## [1.2.1] - 2026-12-05

### Added
- A Target loudness setting for the hat leveler (`levelerTargetDb` in the MMDVM settings, -44 to -30 dBov in 1 dB steps, -38 by default and left out at the default). It is the level the leveler brings every network call to, and it applies live, from the next call. A higher target means more boost and harder limiting. The station memory keeps levels, not corrections, so a new target applies to every remembered station at once. The radio level check still judges your own transmissions against its fixed -38 dBov.
- Play sample next to the Target loudness slider: the guided test's sample voice, sent to your radio as a DMR call through the hat at the current target and Radio volume (`POST` and `DELETE /api/radio/hat/sample`). It is disabled, with the reason, when the software vocoder is missing, transmit is not allowed or the slot is busy.
- A guided test for a DMR radio on an MMDVM hat, with the same steps as the sound chip's: Set volume, Listen, Talk, Results and Summary. In Listen you play the sample and answer Too quiet, Comfortable or Too loud until it is comfortable (Too quiet raises the target loudness up to -30 dBov; Too loud lowers it to -38 dBov, then lowers the Radio volume; network calls are held back while the sample plays). In Talk you talk three times on the Parrot and the node measures your radio. Results show your level, the Outgoing level the test would set and, when you are more than 6 dB off, advice to change the mic gain, with Talk again. Apply saves the target loudness, the Radio volume and the outgoing level in one write, and one Undo puts all three back. YSF, NXDN and P25 hats are blocked for now.

### Changed
- The Audio page looks and works the same for a sound chip and a hat: the guided test comes first for both, with the same steps, answers, summary and wording, the sliders and switches are the same controls, and Level details in Advanced describes the hat leveler too.
- The Radio level check card says "Check target" for its fixed -38 dBov, so it is not mistaken for the leveler's Target loudness.
- The MANUAL explains how to use your own recording as the listening sample.

## [1.2.0] - 2026-12-05

### Added
- The hat leveler no longer falls back to a level estimated from the radio's gain index readings. When the vocoder fails or falls behind during a call, the leveler stops for that call and changes nothing: the call keeps the gain it had (a remembered station's level, else 0 dB), the limiter stops too, and nothing from the call is saved to the station memory. The node logs `hat leveler: vocoder failed, call not leveled` at Warn with `slot`, `src` and `reason`, and `hat.levelerError` (`{at,slot,src,reason}`) in `GET /api/radio/input` shows the last such call; the Radio level check card shows "Leveler: the vocoder failed, the last call was not leveled". It clears when a later call is leveled, or after 10 minutes. The gain index stays as the speech gate (it never sets a level) and as the limiter's reference. The `hat leveler` log line loses `input` and the `fallback` start. See docs/MMDVM.md and docs/API.md.
- The hat leveler is one AGC loop. A slow follower meters the decoded call's active speech over a sliding window of about 2 s of speech and moves the correction toward the target (-38 dBov, limited to -24 to +6 dB, no boost below -50 dBov) by 0.12 dB per 20 ms frame; the meter publishes it to the radio side through a non-blocking poll, so the radio never waits. With under 0.5 s of speech the starting correction holds, and with no usable vocoder the leveler does not level the call (see the entry on a vocoder failure below). A fast limiter on the radio side, with no latency, cuts any frame more than 6 dB above the call's running gain-index speech level (up to 18 dB, released over about 15 frames); the final gain is limited to the driver's range. A remembered station starts at its remembered level (the level it settled at). A station the node has not heard is held from its first word until about 1 s of decoded speech, with no time limit (see the speech gate entry below). This replaces the earlier early, one-second and three-second decisions, the deadband and step, the ramp and the memory override.
- A level check for a DMR radio on an MMDVM hat. A DMR radio's audio passes to BrandMeister, TGIF, DMR+, YSF and NXDN untouched, so the node cannot level it; it now decodes a copy of each transmission with the software AMBE vocoder, only to measure it (nothing is forwarded, and a slow or missing vocoder never delays a frame), compares the ITU-T P.56 speech level with what the networks expect and tells you whether to lower or raise your radio's mic gain. Settings > Audio Tuning shows a Radio level check card with the last results instead of the guided test, Last transmission works on a hat (`lastRx.source` is `dmr`), and the Dashboard shows a small dismissible hint when your last three transmissions were all too loud or all too quiet (`hat` in `GET /api/radio/input`, `radio.hatTrend`).
- The DMR radio level check judges you against a fixed target of -38 dBov, and DMR audio between a hat and AllStarLink, EchoLink, P25 and M17 is brought to the right level in both directions (a fixed makeup gain of 13 dB, limited to 0 to 24). The median level of other stations' calls from BrandMeister, TGIF and DMR+ is shown for comparison only (`hat.othersDb`, `hat.othersCalls` in `GET /api/radio/input`); loud radios among them no longer move the target or the advice.
- A leveler for DMR, YSF and NXDN, an option on the Radio level check card (`levelerOn` in the MMDVM settings, on by default and turned off on the card), that evens out loud and quiet network stations: it follows each BrandMeister, TGIF, DMR+, YSF or NXDN call's level toward the target and limits sudden loud words (described in the next entry), and can remember each station's level (on by default, with a button to clear it). On DMR it rides on the DMR receive level in one gain step; YSF and NXDN calls are leveled on a YSF or NXDN hat, and on a DMR hat when the selected mode is a YSF or NXDN reflector, and remembered per station (callsign or NXDN ID), and the Other stations list shows what it did to each call ("leveled +6 dB", `levelDb`). The total cut is limited to 24 dB.
- The ITU-T P.56 active speech level is in the level reports and in Last transmission ("Speech level: -26 dBov (ITU-T P.56)"), measured over the speech only, as speech codecs are tested.
- A guided test on Settings > Audio Tuning: set your handheld to about half volume, listen to a sample voice and say if it is comfortable, talk twice, and the node measures how loud you are on every network, lets you play back how you sound, and applies the result (with Undo). The test comes first on the page and is the obvious action.
- A per-codec level correction (`advanced.levelTrimDb`, -6 to +6 dB for AMBE, IMBE, Codec 2, GSM and u-law) that makes up for what each codec does to the level. The guided test sets it.
- Last transmission says "You went out at -25 dB" (the level after the AGC, `p56OutDb`); the technical line ("Into the node: X dBov · Sent to the network: Y dBov") is under Details.
- Settings > Audio Tuning, a page being tried out, with one manual level control per direction ("Your radio on the network" and "Network on your radio", -6 to +6 dB in half-dB steps). It shows a live level bar while you transmit, warns when you are linked, and "Use per-mode levels" explains what replaces your Audio tab target and can be undone. The Audio tab is unchanged.
- An outgoing level on the hat card shifts your own DMR, YSF and NXDN transmissions by a fixed amount. The guided test (Talk and Results) sets it; the slider stays for manual changes.
- The hat leveler logs one line per call: `hat leveler` with `slot`, `mode`, `caller`, `start`, `heldMs`, `startDb`, `avgGainDb`, `minGainDb`, `maxGainDb`, `limitedMs`, `limitMaxDb`, `callDbov`, `outDbov` and `input`.
- Audio Tuning shows "Your levels now" in plain words, per direction and grouped like the results (AMBE modes, P25, M17, EchoLink, AllStarLink): the target, your change, the fix for the network and the total, with the date the guided test was last applied (`advanced.levelTunedAt`).
- "Reset to defaults" on Audio Tuning clears your changes, the fixes and the test date in one save, after a confirmation, and offers Undo. Fixed levels set on the Audio tab are kept.
- While a guided test runs, the dashboard shows "Guided audio test running: transmissions are not passed on" with a Cancel button (`radio.tuneRunning`).
- A new Station setting, **ID for callers without a DMR ID**, picks the source ID a bridged or cross-mode caller with no DMR ID of their own carries to a DMR radio: **My station ID** (the default, as before) or **0 (none)**. Some radios show 0 or a blank, so test it on your radio. The config key is `station.fallbackId` (`station` or `zero`).
- Network calls on a hat start on the first word. The leveler drops the leading silence of every call it levels: frames before the first one whose gain-index level is over the speech floor are not sent, so the radio keys on the first word, with no added delay (the test reads each frame's own bits). Trailing silent frames at the end of a call are dropped too; pauses inside the speech are never shortened. A call with no speech at all never keys the radio and is listed in Last heard as "no audio" (`noAudio` on the heard entry and on the Now calling call).
- Held audio goes to the hat at the real-time rate, never more than six bursts (360 ms) ahead of the air, so a held call cannot fill the hat's buffer.
- No tailgating on a hat: on each slot a call that arrives while another is playing waits until the first has played out, and its header goes on the air after the first call's terminator. The two slots are independent, and nothing is cut or mixed.
- Now calling follows the air. On a hat, a network call shows as talking from its first burst on the air until the hat's buffer has played out after its terminator, in every indicator (the dashboard, the strip, Last heard and the API); a call waiting behind another shows once the first has finished. On a sound-chip radio a call shows while the transmitter is keyed.
- A gap between back-to-back calls on a hat (`callGapMs` in the MMDVM settings, 0 to 2000 ms in steps of 50, default 300; under Advanced timing on the hat settings, applied live). A call that waits behind another on a slot goes on the air that long after the first call's audio has played out on the hat, so radios that keep the previous caller on screen show the new one. The hat is not keyed or unkeyed for it: on a duplex hat the slot sends idle bursts during the gap. The gap is part of the node's air timing.
- Now calling follows the real air of the radio. The end of a call on a hat now comes from the hat itself: the node waits until the hat's status reports the slot's buffer empty, then adds the radio delay (`radioDelayMs`, 0 to 3000 ms in steps of 50, default 500, also under Advanced timing, applied live), the time your radio takes to play the audio it receives. When the hat reports nothing within a second of the expected end, the node's own timing is used. A call starts showing at its first burst on the air plus the same delay, and a call waiting behind another shows only after the first has really ended.

### Changed
- The hat's timing follows the fill the hat reports: a duplex hat starts sending late and held up to 13 bursts while the node counted six. Pacing, the air end when the hat never reports the slot empty, the gap and the air end fallback now use the hat's own fill, so the hat stays about six bursts ahead. See docs/MMDVM.md.
- The hat's level slider on Audio is now "Radio volume (all modes)" at the top of "Network on your radio", because it always lowered everything the hat sends to the radio, not only DMR. It is shown on a DMR hat only (a YSF or NXDN hat never used it), and the AllStar row's total says "then -9 dB radio volume" when it is below 0. A change to the radio volume now applies at once, even to a call in progress, instead of from the next call. It is the one knob for every mode: set the radio's own volume to about half, then the slider once. The slider of AllStar, EchoLink, P25 and M17 is now a small trim around "even with DMR and YSF", 0 by default; saved values are kept.
- When no AGC target is set on the Audio tab, the node now picks it by mode: -25 dBFS for vocoder modes (DMR networks, YSF, NXDN, P25, M17) and for network to radio in every mode, -22 for ASL and EchoLink. A target set on the Audio tab still applies to every mode, exactly as before.
- The guided test now starts with Listen, then Talk, Results and Summary; Results Play uses the level chosen in Listen. Two usable takes are enough and their average is used. A take is rejected only for less than 2 s of speech, clipping, or being too quiet; two takes more than 6 dB apart show "one take may have been off-mic" with Talk again, and the test can continue. The talk step shows "Take 1 of 2", the speech heard so far and a list of takes with their level or the reason.
- While the guided test runs, what the radio hears is held back from the active mode only while a take is recorded and while the test plays audio to the radio, not for the whole test. Leaving the page cancels the test, and an idle test ends after 5 minutes instead of 30.
- Audio and Audio Tuning are one Audio tab, arranged by direction, with a row for each group of modes; only what applies to your radio is shown.
- Dialing from a DMR radio no longer uses a dial prefix. In YSF, NXDN, P25, M17, ASL and EchoLink a group call to a number links that target and talks on it (TG 12345 links YSF reflector 12345, TG 1997 links ASL node 1997, TG 12302 links M17-123 module B), and a group call to a number that is already linked just talks. A group call to 4000 links 4000 like any other number. A number the mode cannot dial is logged and the call is not passed on.
- In those modes only a private call to the unlink talkgroup (4000 by default) unlinks. In BrandMeister, TGIF and DMR+ both a group call and a private call to it unlink; nothing else changes there.
- Calls from the network reach the radio on the linked target's number as the talkgroup (YSF or NXDN reflector number, P25 talkgroup, ASL or EchoLink node number, M17 keypad digits and module), whether you linked it from the radio or the web app, from the first call. The last keyed talkgroup is gone. A target with no number, or one that does not fit in 24 bits, is heard on TG 99 and the log says so.
- A group call to the talk-through talkgroup (7 by default, set in the dial plan) talks on whatever is linked now without relinking, so you can link from the web app and talk from any radio.
- The dial prefix setting is removed from the dial plan, the web app and the API. A saved plan with `prefixes` loads and the prefixes are dropped at the next save; a radio that dialed 712345 now dials 12345. On an analog radio the DTMF numbers lose the prefix too (`*12345#`, `*1997#`, `*91#`).
- Known issues: M17 reflectors whose names give the same keypad digits cannot be told apart from a radio; link them from the web app (docs/KNOWN_ISSUES.md).
- Phone app logins are confirmed with AllStarLink's new App Authentication service (`api.allstarlink.org`), as AllStarLink is retiring the Web Transceiver check. Updated apps send a one-time token and their callsign, and the callsign must match the one AllStarLink confirms; apps that still send a legacy token keep working until AllStarLink stops them (2027-06-03). Nodes that do not use the new service stop accepting apps on 2027-12-06, so keep your apps up to date.
- The hat leveler needs the software AMBE vocoder. Without it the leveler is off (the node checks at startup, at every settings change and every minute while it is missing), the checkbox on the Audio tab is disabled with "Needs the software vocoder." (`hat.vocoderMissing`), and network calls go to the radio untouched. With the leveler off, network calls are not processed at all on their way to the hat (no gate, hold, limiter or silence dropping); the check of your own radio's level is unchanged.
- A new station is held until about 1 s of its speech has been decoded, with no time limit (the 1.5 s cap is gone). A call that ends first plays at the level decoded so far, else at 0 dB; a vocoder failure plays it at 0 dB, not leveled. A remembered station still starts at its remembered level at once.
- Calls that reach a DMR hat through the transcoding bridge (AllStar, EchoLink, P25, M17) are no longer leveled by the hat leveler, and the hat leveler's trim for them is gone: the audio AGC before the encoder levels them. The hat leveler does not measure them either.
- The node deletes the old call recordings at start. Earlier test builds could record network calls for a level review under the `levelreview` folder of the state directory; the review and the recorder are gone, so the node removes that folder once and logs one line with the number of files and bytes freed. The old `recordCalls`, `recordMaxMb` and `recordDays` settings in `node.json` are accepted and dropped at the next save.

### Fixed
- Now calling on a hat no longer drops a network caller when the network ends the call, while the hat is still playing it (it went off early by as much as the audio was behind the network). The node's own transmit switch, which follows the network's audio, ended every call on the air when it dropped; on a hat only the hat's air end now ends a call, and a network end that arrives first never reaches the dashboard, the strip, Last heard or the API.
- The gap between back-to-back calls on a hat now applies to any call that would follow the previous one on its slot sooner than `callGapMs`: also one that started while the hat still played the previous call after all of its bursts were sent (a call held until its first word, for example), and one that started just after the slot drained.
- Network calls no longer go silent on the radio after a short internet hiccup while the caller is still talking: the node rides out pauses of up to 1.5 seconds and puts the call back on the air if it was cut.
- The audio levels page no longer warns that you're linked to an audience while you're on the Parrot.
- The node could not read the downloaded host lists (the folder was created without access for other users), so reflectors dialed from the radio were reported as not in the list, and talkgroup names and BrandMeister master detection failed. The folder is now world-readable, and an upgrade repairs an existing one.
- A saved dial plan whose unlink talkgroup is 7 loads with talk-through off.
- The leveler help on the Audio tab describes the follower, the limiter and how a call starts.

## [1.1.4] - 2026-12-02

### Changed
- On the Modes page the link line of every mode (ASL, EchoLink, YSF, NXDN, P25, M17, and DMR networks without timeslot lines) has a Disconnect button, as on the Dashboard and the timeslot lines of BrandMeister. The linked row of the list keeps its Disconnect too.
- README shows BrandMeister on a duplex hat with both timeslots, in dark mode; the manual's screenshots and PDF are refreshed.

### Fixed
- A test of incoming IAX2 calls no longer fails on occasion by redialing before the line was free. The line is now freed before a call reports it has ended.

## [1.1.3] - 2026-12-02

### Changed
- On an analog radio a DTMF command no longer reaches the network. Nothing is sent before the first sound of a transmission, and the radio's audio is held 40 ms before it goes out, so a `*` is caught before any of it is sent. A transmission that is only a command, or a key-up with no sound (a kerchunk), sends nothing: no key-up and no Last heard entry on the network.
- The browser tab shows the callsign and the node's hostname ("N0CALL · node1") on every page once signed in, so several nodes are told apart.

## [1.1.2] - 2026-12-02

### Added
- Dialing by DTMF on an analog (sound-chip) radio. After `*`, the digits are a mode's code (as before), the unlink code (`*4000#` unlinks the active mode), or the dial prefix and a number, which tunes that target in the active mode with the numbers of a DMR radio on an MMDVM hat: ASL and EchoLink nodes padded to 6 digits (`*7001997#` is ASL node 1997), YSF, NXDN and P25 numbers (`*712345#` is YSF reflector 12345), and M17 reflectors with a 2-digit module (letters keyed as on a phone keypad). On BrandMeister, TGIF and DMR+ the prefix and a talkgroup tunes it (`*791#` is TG 91). Anything else does nothing and is logged. The "Switch modes from the radio" checkbox turns all of it off. On an analog radio a dial or unlink is confirmed by voice when "Announce mode changes" is on (see the link announcements below). The hat and DTMF share the number resolution, and the Settings card and the dial hints show both ways. See the manual, "Switching modes and dialing by DTMF".
- Link announcements. With "Announce mode changes" on, the node says where it linked, in the same voice as the mode names: "linked to talkgroup 91" (DMR networks and P25), "linked to reflector 12345" (YSF and NXDN), "linked to node 1997" (ASL and EchoLink), "linked to reflector M17 X X X module B" (M17) and "unlinked". Link announcements are for analog (sound-chip) radios only: on an MMDVM hat they never play, because the radio's display shows the talkgroup, and a hat announces the mode name only, exactly as in 1.1.1. On an analog radio it plays after a DTMF dial or unlink and after a schedule links or unlinks, not after Connect in the web page. After a DTMF mode switch or a schedule that connects to the remembered target, the mode name and the link are one clip ("YSF", then "linked to reflector 12345"), played once the link is up (the node waits up to 10 seconds; if it fails, only the mode name is said). A target with nothing to say (a reflector with a name instead of a number) is skipped. The words are 42 built-in clips (`internal/native/prompts/words/`), and any can be replaced with a file in `/etc/nodespot/prompts/words/` (for example `node.pcm`). A schedule's unlink uses a new `announce` argument on the node's disconnect.
- On an analog radio, the mode card (Modes and Dashboard) says where your transmissions go: "Your transmissions go to TG 91" (or the reflector, node or station), or "Nothing tuned: your transmissions are not sent" in a warning color when the active mode has no target. It is not shown with an MMDVM hat or for the Parrot.
- On an analog radio, the talkgroups list of a DMR mode warns when it has two or more static talkgroups: static talkgroups are receive-only, so you hear calls you can't answer; tune a talkgroup to talk on it. With one static, or with an MMDVM hat, there is no warning.

### Changed
- Replies to DMR+ static talkgroups on an analog node are now documented behavior, not a known issue: a key-up goes only to the tuned talkgroup, statics are listen-only, and the node never routes a reply to the last call heard (no "reply hang"). The entry is removed from docs/KNOWN_ISSUES.md, and docs/MANUAL.md and docs/DV.md describe it.

### Fixed
- DTMF digits right after another digit could be missed (`*73125` tuned TG 125). The detector needed a pause of two silent frames before it took the next key, so a digit that followed another with a gap under 40 ms was dropped, and a high tone 8 dB or more below the low one was refused. A different digit is now taken at once, and a tone pair up to 12 dB off is accepted. The node's log now shows the digits heard ("BM tuned to 3125 by DTMF *73125"), also for a mode switch and an unlink.

## [1.1.1] - 2026-12-02

### Added
- The talkgroups list of a DMR mode can be split into TS1 and TS2 tables, side by side (stacked on a phone) (a "Split by timeslot" checkbox by the list, on by default and remembered per mode in the browser). Each talkgroup is in the table of its slot, every action works in both, and a new talkgroup goes to the table of the slot chosen in the connect box. Modes with no per-target slot are unchanged.
- Local transmissions on an analog node show in Now calling and Last heard under the station callsign (or "Local radio" with none set), marked "local radio", with the mode and the tuned target. An analog radio sends no ID, so anyone keying the receiver is listed under the station callsign. A node with an MMDVM hat is unchanged (its RF calls show "via RF").
- docs/KNOWN_ISSUES.md lists known issues. The first: on an analog node a reply goes to the tuned talkgroup, so a call heard on a static DMR+ talkgroup cannot be answered, and with only statics and nothing tuned a key-up is sent nowhere.

### Changed
- The node has one account with full access. Roles (admin, operator, viewer) and the Users page are gone: whoever is signed in can do everything, and Setup refuses to create a second account.
- On upgrade, and when a backup is restored, the oldest administrator is kept and every other account is deleted and signed out.
- The `role` field is gone from the API, and the user endpoints (`GET`/`POST /api/users`, `PUT`/`DELETE /api/users/{id}`) are removed. Login, logout, setup, `/api/me` and changing your own password stay. See docs/API.md.

## [1.1.0] - 2026-12-02

### Added
- A DMR radio can dial M17 reflectors with letters in their names: each letter dials as its phone-keypad digit (M17-XOR B is 96702). If two known reflectors share a code, the node says so and links neither.
- The manual (docs/MANUAL.md and the PDF) covers the MMDVM hat: picking a radio, hat setup and calibration, the DMR dial plan, DTMF mode switching, mode announcements and new FAQ entries. All screenshots are now in dark mode.
- A "DMR dial plan" card in Settings > Station > Radio (on a DMR hat; a sound-chip radio shows the switch, the codes and the announce toggle) and switching modes by private call: a private call from the station's DMR ID, or one of the IDs listed in the card, to a mode's code makes that mode active and is answered by a short silent private call from the code; the codes are 9001 to 9010 by default (BrandMeister, TGIF, DMR+, YSF, NXDN, P25, M17, ASL, EchoLink, Parrot) and can be changed, and the switch can be turned off.
- Switching modes by DTMF from a sound-chip (analog) radio: key up and press `*`, then a mode's code from the dial plan (for example `*9004` for YSF), then `#` or unkey, and the node switches to that mode and says its name. It uses the dial plan's "Switch modes from the radio" setting (`dialPlan.modeSwitch`) and codes; there is no PIN, and anyone who can key the receiver can switch. While a command is being keyed the radio's audio is not sent to the network. The Settings > Station > Radio card for a sound-chip radio shows the switch, the code table and "Announce mode changes", and `GET`/`PUT /api/dialplan` report `analog`. See docs/NATIVE_NODE.md.
- "Announce mode changes" (on by default): after a mode switch from a radio (a DMR private call or a DTMF command) or by a schedule, not after Make active in the web app, the node says the new mode's name on the air. A DMR hat sends the clip through the software AMBE vocoder (as the answer to a switch from the radio, or on the mode's Timeslot for a schedule), a sound-chip radio keys PTT and plays it, and it waits up to 5 seconds for a free channel and never cuts into a call. The setting is `dialPlan.announce` in node.json, a toggle in Settings > Station > Radio (the DMR dial plan card, or the switch card of a sound-chip radio), and part of `GET`/`PUT /api/dialplan`. Replace the built-in clips with raw s16le 8 kHz mono files in `/etc/nodespot/prompts/`.
- A simplex MMDVM hat now marks the calls it transmits with the active mode's Timeslot (direct mode TS2 by default, the hotspot convention, or TS1) instead of the MS sync, which has no timeslot and made radios show TS1. The Timeslot setting now also exists for YSF, NXDN, ASL, EchoLink, P25, M17 and Parrot on a DMR hat (advanced, default 2): on a duplex hat it picks the slot the mode is linked to. Receive is unchanged. See docs/MMDVM.md.
- Parrot now works with an MMDVM hat in DMR mode, with no vocoder by default. When Parrot is the active mode, the node records the radio's DMR AMBE frames as they arrive and, after the call ends and the playback delay has passed, plays the same frames back over the hat at the frame rate, to the same talkgroup and on the slot the call came in on, from the node's own DMR ID. The recording cap (60 s) and the *Playback delay* setting apply; a key-up during the playback is ignored. The Modes card says "Radio: DMR" and no longer shows "RF calls not passed" or "Needs vocoder" for Parrot. The *Codec* setting is a transcoding test on a DMR hat: plain, the default, replays the frames as received, and any other codec decodes them with the software AMBE vocoder, runs them through the codec and re-encodes them (the Modes card then says "Radio: DMR, via vocoder"); the Now talking panel and the status line follow the recording and the playback.
- AGC and the static gains in Settings > Station > Audio (`radioAgc`, `modeAgc`, the AGC targets, `agcMaxDb`, `rxGainDb`, `txGainDb`) now apply to calls an MMDVM hat in DMR mode bridges through the software AMBE vocoder (ASL, EchoLink, P25 and M17), so ASL audio no longer reaches the radio far too loud. The Audio tab shows the AGC card and the gains on a DMR hat; the DMR receive level stays for DMR network calls.
- A DMR radio on an MMDVM hat in DMR mode now reaches ASL, EchoLink, P25 and M17. The radio's AMBE is decoded to audio with the software AMBE vocoder and the mode's audio is encoded back and sent on the hat's one slot (slot 2 of a duplex hat), so these modes no longer say RF calls are not passed. ASL and EchoLink show "Radio: DMR, via vocoder". P25 and M17 pass through two vocoders (AMBE to audio to IMBE or Codec2 and back): it works but loses audio quality, the card says "Radio: DMR, transcoded" and warns to use a P25 or M17 radio for the best audio. From the radio, a dial prefix from the DMR dial plan and a node number link ASL or EchoLink (7 and 1997: TG 7001997), a P25 talkgroup or an M17 reflector and module (7 and 12302: M17-123 module B) from the radio; an ASL node of seven digits can still be linked in the web app. A dialed P25 talkgroup or M17 reflector takes its address from the mode's reflector list or the downloaded host lists. If the software AMBE vocoder is not answering, a call from the mode is not keyed on the radio and the log says so. The Modes page shows "Needs vocoder" for them until the vocoder is installed.
- DMR+ static talkgroups. The node keeps them in the DMR+ settings (`statics`, a slot per talkgroup) and sends them in the Homebrew login OPTIONS string: `TS1_n`/`TS2_n` per slot on a duplex hat, all `TS2_n` on a simplex hat or with no hat, merged with the other extra network options without duplicates (entries typed by hand move into the list on the next save). The Modes page lists them in its Talkgroups list (a lock on each row), which uses the new admin endpoints `POST /api/dmr/static` and `DELETE /api/dmr/static/{slot}/{group}`; a change logs in again, so the link drops for a moment. `GET /api/modes` gives DMR+ `statics` and `staticsDuplex`. The Timeslot setting stays visible for DMR+ on a duplex hat. With Timeslots set to TS1 only or TS2 only, every static is sent on that slot.
- On a DMR mode with a talkgroup per slot (duplex hat, Timeslots Both), the Now calling bar is always two fixed halves of equal width, TS1 left and TS2 right (two stacked rows, TS1 on top, on a narrow screen), each with its slot's call or "Nobody is talking", so the bar no longer changes shape when a call starts or ends. The mode card on the Modes page and the dashboard always shows both TS1 and TS2 rows while the mode is active; a slot that is not linked reads "Not connected · Last: <talkgroup> · TSn" with a Reconnect that links only that slot.
- BrandMeister over Homebrew with an API key: switching talkgroups, or pressing Disconnect, first clears the old slot's dynamic talkgroups through the BrandMeister API (like *Drop dynamics* in the Talkgroups list header), without the TG 4000 kerchunk that BrandMeister answers with a spoken "not linked". A disconnect then sends nothing to the master. If the API call fails, or there is no key, a disconnect still sends TG 4000 and a tune goes on as before. RF key-ups, statics and other modes are unchanged.
- BrandMeister over Homebrew, duplex or simplex hat, no API key needed: when the connected dynamic talkgroup has expired (BrandMeister's own expiry from the last profile, else 15 minutes after your last key-up or tune) and a fresh profile read about 30 seconds later no longer lists it on the slot, the mode shows not connected, as after an RF TG 4000 key-up but sending nothing to BrandMeister. The tune is kept for *Last* and Reconnect. A talkgroup that is still listed, a static, a key-up since, or a failed read (tried again after a minute) leaves the link alone.
- Talkgroup names for BrandMeister and TGIF. The host lists now include the two networks' public talkgroup lists (BrandMeister API v2 `/talkgroup`, TGIF `/dmr/talkgroups/json`), downloaded once a day with the others, kept on failure and shown as two more rows in Settings > Station > Host lists. The tune box suggests talkgroups as you type digits or words ("91 World-wide", "3100 USA"; a bare number still works), the mode status says "TG 91 World-wide" (slot and BrandMeister dynamic text unchanged), Now calling and Last heard name the talkgroup when no favorite does, the Talkgroups list shows the name next to each talkgroup, and a new favorite is named after it.
- BrandMeister over Homebrew on a duplex hat: the node reads the hotspot profile in the background (no API key) at start or login, every 5 minutes and after each add, remove or drop, sharing the Talkgroups list's cache and once-a-minute limit. Static talkgroups from the last read count as known for 15 minutes.
- A talkgroup that is static on one slot is no longer retuned or sent on the other: an RF key-up is consumed with the log line and mode note "TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1." and the tune box, favorites, `/api/select` and `/api/connect` answer the same message as a 409 error. Unknown statics allow the call.
- New *Timeslots* setting (Both, TS1 only, TS2 only) for BrandMeister, TGIF and DMR on a duplex hat. With one slot, only that slot is offered, targets use it, RF calls on the other slot are refused with "TS2 is off (Timeslots: TS1 only)" and network traffic on it is not passed to the radio. The login stays duplex.
- BrandMeister (Homebrew), TGIF and DMR on a duplex hat with Timeslots set to Both: the mode holds one group talkgroup per slot. Tuning one slot leaves the other linked, network calls on both slots play on the radio at once, Disconnect (`POST /api/disconnect` with `{"slot": 1|2}`) can drop one slot (quietly on BrandMeister with an API key, else TG 4000), and both slots are remembered for Reconnect and restarts. The status lists each slot (`slots`) and both talkers (`talkers`), Now calling gives both current calls (`calls`), and the BrandMeister expiry check runs per slot. Schedules can carry a `slot`, and windows on different slots of such a mode no longer conflict. Single-slot setups are unchanged.
- Web app, one talkgroup per slot: the mode card on the Modes page and the dashboard shows a line per linked slot (talkgroup, TS1/TS2, its own Disconnect, timer and Now talking), the Now calling bar shows both calls side by side while two run, and the schedule editor has an optional Timeslot (None, TS1, TS2) for such modes, listed as "· TS1". Modes with one target look as before.
- MMDVM hat: with the hat in DMR mode and YSF or NXDN selected, a DMR radio now talks to the linked reflector. An RF group call on any talkgroup goes to the reflector, repacked with no vocoder; reflector calls come back as DMR on slot 2 (the one slot of a simplex hat). 7 and a five-digit number links that reflector, TG 4000 unlinks, and private calls and the echo test are logged and dropped. Frames that are not AMBE+2 (YSF Voice FR) are skipped with a log line. The Modes card says "Radio: DMR, repacked", and the "RF call not passed on" refusal no longer shows for these modes. The `-hostlists` flag of `nodespot-node` is back, and `opts.IsBMMaster` (dropped with it by mistake) is set again.
- BrandMeister statics, shown in the Talkgroups list of the BrandMeister mode (Homebrew connection and administrators only): the hotspot's static and auto-static talkgroups per slot (TS1 and TS2, or simplex), with add and remove for statics, *Drop dynamics* (in the list header, available for every slot whenever an API key is set) and Clear for the auto-static group, through BrandMeister API v2. Dynamic talkgroups are not listed from the profile, because it lags behind changes by several seconds. *Drop dynamics* on the slot the node is tuned to also disconnects the mode quietly (shown as not connected, target kept for *Last* and Reconnect, no TG 4000 kerchunk), since BrandMeister no longer routes that talkgroup. It refreshes once a minute while visible and at once after a change; the node caches BrandMeister's answer for 60 seconds. The API key is set in the BrandMeister settings under Advanced; without a key the locks are disabled and the list says to set a key. New admin endpoints `GET /api/bm`, `POST /api/bm/static`, `DELETE /api/bm/static/{slot}/{group}`, `POST /api/bm/drop-dynamic`, `POST /api/bm/drop-call-route` and `PUT`/`DELETE /api/bm/key`.
- BrandMeister status line (Homebrew): the main mode card no longer counts down as if a talkgroup were still subscribed after Drop dynamics; it says "dropped; key up to bring it back" until the next key-up. While the last profile is under 2 minutes old, the line uses BrandMeister's facts for the current talkgroup (static in SelfCare, dynamic with BrandMeister's expiry, or auto-static) instead of the key-up guess. No extra BrandMeister requests. See docs/DV.md.
- BrandMeister API key: stored on the node like the mode's other secrets, never returned (only `keySet`), never logged, and changing it does not restart the mode. Without a key the locks are disabled. See docs/DV.md.
- BrandMeister connection selector. With an MMDVM hat fitted, the BrandMeister mode has a *Connection* setting: *Homebrew* (logs in to the BrandMeister master on port 62031 like an MMDVM hotspot, with the SelfCare hotspot security password, the DMR ID plus ESSID and the hat's frequencies, color code and power: both timeslots, two talkgroups at once, static talkgroups from SelfCare, dynamic ones from a local key-up) or *Rewind* (one talkgroup on one timeslot, no SelfCare setup, no timeout). Left on Automatic, a hat, simplex or duplex, uses Homebrew, so static talkgroups and the Talkgroups list work on a simplex hat too. Without a hat the setting is hidden and ignored and the mode always uses Rewind, because BrandMeister restricts Homebrew logins from nodes without an MMDVM hat. The mode status names the connection.
- Dynamic talkgroup timer. On a Homebrew connection to a BrandMeister master (the BrandMeister mode, or the DMR mode with a BrandMeister master) the mode status counts down from the last local key-up: "TG 91 (dynamic, drops in 12 min unless you key up or it is static in SelfCare)", and after 15 minutes "may have dropped; key up to bring it back". The Modes page now shows this status line under the linked target.
- Warning for the DMR mode on a BrandMeister master with no MMDVM hat: "BrandMeister limits Homebrew logins from nodes without an MMDVM hat: audio can stop after the first transmission. Use the BrandMeister mode instead." It shows with the mode's settings and status and does not block the mode.
- A timeslot for each target when the selected DMR mode runs on both slots of a duplex hat (BrandMeister on its Homebrew connection, TGIF, DMR):
  - the tune box has a TS1/TS2 toggle, defaulting to the slot last used, else TS2; a single-slot connection shows none and ignores a slot in the request;
  - `POST /api/select` and `POST /api/connect` take an optional `slot`, and `GET /api/modes` gives such a mode `slots` and `slot`;
  - favorites have an optional `slot` (none means TS2), shown as "· TS1" or "· TS2" on chips and pins, set in the favorite dialog or from the tune box; the same talkgroup on the two slots is two favorites;
  - the status line, the talker line and Now calling name the slot ("TG 91 · TS1") when both slots are in use, and the BrandMeister dynamic timer counts from the current target's slot.
  TGIF now accepts TS1 as well (it was fixed to slot 2). Saved `slot1` and `slot2` Radio settings from development builds are ignored. See docs/MMDVM.md and docs/DV.md.
- Status displays. Settings > Station > Radio has a Display card for the small I2C OLED on MMDVM hats (128x64, SSD1306 or SH1106, such as the 0.96" one on I2C bus 1 at 0x3c) or a Nextion serial screen (Standard, L2 and L3 layouts; on a serial port of the Pi or through the MMDVM hat's own serial port with the port `modem`). Both show the callsign, clock, mode and IP address when idle, and who is talking, the talkgroup and slot, and RX or TX during a call. Settings apply live; Prepare I2C turns the Pi's I2C bus on (a reboot is needed once); a test pattern or test message checks the screen. New API: `GET /api/display`, `POST /api/display/test`, `POST /api/display/prepare`, and `i2c` and `nextion` in the radio device check. The Nextion screen is not tested yet. No Nextion layout files are shipped. See docs/DISPLAY.md.
- MMDVM hat: a group call from the radio to a talkgroup the BrandMeister, TGIF or DMR mode is not tuned to now retunes the mode to it first, then passes the call on, as other hotspot software does. Before, the call went out on a talkgroup the connection was not subscribed to, and BrandMeister answered "Talkgroup Blocked". The retune is the same as a tune from the UI (target, status, remembered tune), the BrandMeister subscription is sent before the voice header, and the log has one line with the from and to talkgroup. A call to TG 4000 unlinks and is not passed on. Private calls (the Parrot, TG 9990, included) never retune, nothing retunes while a network call is playing, and there is no return timer: the mode stays on the last talkgroup keyed. Tested on air with BrandMeister: retune to TG 3100 with no "Talkgroup Blocked" and replies heard; a second key-up on the same talkgroup did not retune; a private call to Parrot 9990 did not retune; TG 4000 unlinked and was not passed on; a key-up during a network call did not retune. Tested on air with TGIF and DMR+ as well: retuning to a talkgroup keyed on the radio and linking talkgroups work. Open for later: the sticky-talkgroup behavior of DMR+ masters, and the frame queue (about 1.28 s) being shorter than the 3 s re-login wait. See docs/MMDVM.md.
- MMDVM hat: YSF, NXDN and P25 hat modes are implemented but untested on the air, and disabled. The driver has the serial commands, frame types, mode enables, TX levels and status fields for them, RF frames reach the YSF, NXDN and P25 reflector clients through the RF endpoint (YSF passes DN voice and drops and logs VW full-rate frames; P25 uses an IMBE endpoint), and a fake modem tests both directions. Settings > Radio shows them as "Not tested yet" and they cannot be selected or saved; the backend refuses them unless the `experimentalModes` setting (node.json only, default off) is on. Their transmit stays inhibited even with Allow transmit on (only the DMR hat transmits). See docs/MMDVM-YSF.md, docs/MMDVM-NXDN.md and docs/MMDVM-P25.md for the choices, what is unverified, and the on-air test plans.
- An "MMDVM hat (DMR mode only)" radio interface in Settings > Station > Radio, for an MMDVM hat on the Pi's GPIO header. The node opens `/dev/serial0` (115200 baud by default), reads the board, firmware version, protocol and build date, and polls its status (state, flags, buffer overflows). With a receive frequency set it also configures the hat in simplex (transmit power 0) and receives DMR on slot 2 from a handheld, passing the call to the linked BrandMeister, TGIF or DMR network as it was heard (no re-encoding), and showing the talker as "via RF" in Now calling and Last heard. With Allow transmit off (the default) it never transmits on RF. With another mode active (AllStar, EchoLink, YSF and so on) RF calls are not passed on, and the modem card says so. Allow transmit is off by default and is turned off whenever a backup is restored.
- The radio page's MMDVM modem card shows the board (and whether it can run duplex), firmware, protocol, state, flags, overflow counts and the last error, with "Reset modem" (closes the serial port and opens it again) and "Prepare the Pi" for admins. Prepare the Pi removes the serial console from `cmdline.txt`, sets `enable_uart=1` and `dtoverlay=disable-bt` under `[all]` in `config.txt`, stops and disables `serial-getty@ttyAMA0` and `hciuart` where they exist, and says when a reboot is needed; running it again changes nothing. The card also checks the serial port (where it points and whether the node can open it).
- The modem settings (serial port, baud, duplex, receive and transmit frequency, offsets, RF power, color code, Allow transmit, reset GPIO) are saved with the station and included in backups. The receive and transmit frequencies are checked against what the modem accepts (its bands, the banned ranges, and UHF only for a duplex hat), with the reason shown in Settings and by the node; the transmit power is sent as 0 unless Allow transmit is on.
- The MMDVM modem card shows the receive state (configured, listening, or receiving a call on slot 2 with source and destination), the duplex note and the node's remarks.
- API: `GET /api/radio/modem`, `POST /api/radio/modem/reset`, `GET /api/radio/device-check` and `POST /api/radio/prepare` (admin). The modem's unique ID is never shown or returned.
- `sudo nodespot-node calibrate`: tunes the MMDVM receive offset against a handheld by showing the corrected bit errors of each received call, live in manual mode or as a table with `-sweep`, and saves the best `rxOffsetHz` on request. It receives only (power 0, simplex), stops the node service while it runs and starts it again, and keeps the config file's owner and mode.
- MMDVM hat transmit (tested on the owner's hat: a private call to Parrot 9990 answered in simplex and in duplex, the duplex wake-up and receive, the TX timeout cut, and stopping the service mid-reply unkeyed the hat; a group call from the network to a TG in the RX group list is not tested yet): with Allow transmit on and a receive frequency set, network DMR calls on slot 2 are sent over the hat (header, voice and terminator), within the hat's buffer space. A duplex hat is set up in duplex, answers the handheld's wake-up with DMR_START 1 and receives while it transmits; simplex still works. A TX timeout (the endpoint's plus a driver backstop, `txTimeouts` in the status), abort on service stop and on a mode change during a call, and RF-versus-network contention as designed. With Allow transmit off nothing changes. New settings `txInvert`, `rxLevel` and `txLevel` (node.json); unset values default to duplex on, TX invert on, RF power 100, levels 50, 115200 baud and `/dev/serial0`, and saved values are never overridden. Saving a calibrated RX offset leaves the TX offset alone. Test into a dummy load at low power first; see docs/MMDVM.md.
- MMDVM hat: a "DMR receive level" setting (`voiceLevelDb`, Settings > Station > Audio, 0, -3, -6, -9, -12, -18 or -24 dB, default 0 dB as received) lowers the network DMR calls the hat transmits to your radio, for handhelds that are too loud even at their lowest volume. Only the 5-bit gain field of each AMBE+2 voice frame is rewritten, with no audio decode, so the radio's decoder lands on the original level minus the setting; the rest of the frame, erasure and tone frames, calls from the radio to the network and the other hat modes are untouched. Very quiet talkers cannot go below the codec's minimum. It is part of the saved settings and backups, and applies from the next call without a restart. Tested on air: -9 dB gave a subtle but audible drop; use -12 to -24 dB for a bigger one. See docs/MMDVM.md.

### Changed
- The DMR dial prefix and unlink talkgroup moved from the settings of each mode into the dial plan, with the saved values carried over when the config loads, so nothing changes on air; there is now one unlink talkgroup for all modes (a node that had different ones keeps the first value that differs from 4000, in the alphabetical order of the mode names).
- Clicking a caller in Now calling, a talker line or Last heard opens one details sheet for that caller on that timeslot (name, location, DMR ID, mode, talkgroup or reflector, TS1/TS2 where slots apply, RF or network, start time, duration, with QRZ and radioid.net buttons). It replaces the Last heard lookup menu, and if the talker changes while it is open it keeps the clicked caller and marks the call as ended.
- Modes page: a linked row's button turns into Disconnect in the list (the status line keeps one only for a target that isn't in the list), and the row Connect buttons are outlined in the accent color so they stand out.
- Modes page: Reconnect buttons name what they reconnect to, such as "Reconnect TG 92".
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect (Disconnect when linked), and clicking a row connects; a Static or Auto-static row has no Connect and clicking it does nothing. On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it; *Drop dynamics* is a button in the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
- TGIF and BrandMeister settings drop *Extra network options* (DMR+ keeps it; a saved value is ignored). The *Timeslot* setting is hidden on a duplex hat over Homebrew, where the hat's *Timeslots* setting picks the slot. A callsign field shows one hint, not two. The idle slot row reads "Not connected · TS2 · Last: TG 91" and no longer repeats the slot.
- The Now calling bar opens the Modes page of the call's mode instead of a details sheet. On a mode with a talkgroup per slot each half links on its own, to its slot's mode.
- Dev builds of a branch take their version from the top release heading of CHANGELOG.md when it is newer than the next patch release, so this branch builds `1.1.0~dev.N.g<sha>` instead of `1.0.10~dev.N.g<sha>`. A node running one is no longer offered a 1.0.x release over it, and the 1.1.0 release still installs over it.
- BrandMeister over Homebrew with an API key: the lock on a talkgroup in the Talkgroups list makes it a static in BrandMeister's profile, or removes it, on its slot. BrandMeister's own profile is the truth; connecting, favorites and schedules stay dynamic. If BrandMeister refuses a static, its message shows ("BrandMeister refused TG 91 as static: ..."). Without an API key the locks are disabled.
- *Disconnect* on a BrandMeister slot (API key set) whose talkgroup is a static in BrandMeister's profile now removes that static too. If BrandMeister refuses, the disconnect still happens and the answer says so (`notice` of `POST /api/disconnect`).
- The mode named DMR is now shown as DMR+ in the web app, the mode card and the docs. Mode ids, settings and the API are unchanged.
- The package no longer depends on `git`, which was left over from the removed config history. A `git` that is already installed stays.
- Dashboard: while someone is talking, the whole mode card lights up (red, or blue for the local station) instead of a framed line inside it; the talker line has no border of its own.
- DMR: when the master is a BrandMeister master of the DMR host list (an entry named `BM_...`) and no password is set, the mode no longer falls back to the generic `passw0rd`. It is shown as not set up, with "Set the hotspot security password from BrandMeister SelfCare". Other masters keep the `passw0rd` fallback.
- DMR and TGIF: the advanced Hotspot ID is replaced by an optional ESSID (two digits, 01 to 99) shown next to the DMR ID. The login ID is the DMR ID times 100 plus the ESSID, as other hotspot software does; empty uses the DMR ID. A saved Hotspot ID of DMR ID plus 01 to 99 becomes that ESSID and one equal to the DMR ID becomes empty, both at start; any other saved value keeps working and is logged once. BrandMeister is unchanged.
- MMDVM hat: when a DMR network (TGIF, DMR, or BrandMeister on its Homebrew connection) runs on a duplex hat, it gets both slots, and its login now says slots `3` (both), as other hotspot software does; otherwise it stays `4`. Network calls are sent over the hat on their own slot, and a handheld's call goes to the selected mode on the slot it came in on. The selected mode owns the radio; nothing is routed per slot.
- The Pi's boot files (`cmdline.txt`, `config.txt`) are now edited by one shared code path for the MMDVM hat, the I2C display and the SA818 serial port setup: the same `/boot/firmware` or `/boot` detection and the same `.nodespot-orig` backup of each file's first original.
- Settings > Station > Audio now explains when the AGC is used: for every call through an analog radio (SHARI or a USB interface), in any mode including the digital modes decoded by the software AMBE vocoder, and never on the MMDVM hat, which passes DMR calls as digital frames. On an MMDVM node the tab shows the DMR receive level (moved from Settings > Station > Radio, with its own Save) in place of the analog level meters, test tone and AGC.
- MMDVM hat vocoder badges now depend on the hat mode (the correction to the entry below: with the default DMR hat, YSF and NXDN pass RF calls as raw AMBE frames too). With a DMR, YSF or NXDN hat, ASL, EchoLink, P25 and M17 would need the software AMBE vocoder; with a P25 hat, BrandMeister, TGIF, DMR, YSF and NXDN would. D-Star is out of scope.
- MMDVM hat: the "Needs vocoder" badge and the "no voice until the AMBE vocoder is installed" toast no longer show for any mode with the mmdvm preset. BrandMeister, TGIF and DMR pass RF calls as raw AMBE frames, so they need no vocoder; every other mode shows a muted "RF calls not passed in this preview" badge instead. Without the mmdvm preset nothing changes.
- With an MMDVM hat, the AMBE vocoder install banner no longer says the DMR networks have no voice: on a DMR hat it says the radio already works on BrandMeister, TGIF and DMR+ and only calls between the radio and ASL, EchoLink, P25 or M17 wait for the vocoder.
- Modes page: a mode's settings moved out of its card into their own collapsible card below it, so they no longer run into the target list.
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
- Publish dev build reuses the debs of the commit's passing CI run instead of building and testing again, so it takes a minute or two. Without a CI run (for example a docs-only commit) it builds and tests as before; a failed CI run stops it.
- CI keeps its Go build cache current (a fresh cache per commit, restored from the newest), so builds and tests recompile only what changed instead of more on every run.

### Fixed
- The reply to a mode switch from the radio now waits until you unkey; it used to go out while you were still transmitting and the radio did not play it.
- The hat no longer keeps transmitting when the modem stops taking bursts or a transmission is left open: a slot the modem takes nothing from for 2 s is dropped, and a call left open with nothing to send is ended after the hang plus 2 s. Each DMR transmission is logged as `mmdvm: tx done` with its burst counts, and the duplex transmitter changes are logged.
- A YSF, NXDN, P25 or M17 parrot's reply to a DMR radio on the hat was dropped as the radio's own call coming back. The loop guard is now off while the linked target is a parrot (its name contains "parrot", YSF reflector 22022, or talkgroup 10 on NXDN and P25); other targets keep the guard.
- On a duplex MMDVM hat, the spoken mode announcement and the silent switch notice now wait until the radio's own call has ended and its hang time and a guard of about 1 s (about 1.5 s after the radio unkeys with the default hang) have passed, so the radio decodes them instead of showing a signal and no call; the announcement starts with about a third of a second of silence so the radio can lock on; they wait up to the hang time longer than before for a free channel. The announcement clips are also quieter, and YSF is announced as "System Fusion". If the software AMBE vocoder does not answer in time, the log says so and the radio gets the silent notice instead of a silent clip, and a sent announcement is logged as `announce: sent <mode>` with its slot, IDs, frame counts and driver write errors.
- EchoLink favorites: a conference such as *ECHOTEST* could not be saved ("target must be an EchoLink node number or a callsign"). Favorites now accept conferences written with stars around the name.
- The station card's PTT and COS now follow the MMDVM hat live: the node publishes both (and the Dashboard's Local station) whenever a slot's RF or network call starts, ends or hangs, or the modem's TX flag changes, instead of showing stale values until the next status read.
- Your own RF call now shows in Now calling and Last heard when the hat's calls go to ASL, EchoLink, P25, M17 or the Parrot, under that mode with "via RF", the slot and the talkgroup, and shows your callsign, looked up from your DMR ID.
- A reply that starts right after you unkey (an ASL parrot, EchoLink ECHOTEST) was dropped as busy because it began during the half-second hang after your call; it now waits for the hang to end and goes on the air.
- BrandMeister over Homebrew: keying up on a dynamic talkgroup did not restart the "drops in N min" countdown when the profile had been read shortly before. The later of the key-up's 15 minutes and BrandMeister's own expiry now counts, and the node reads the profile again about 20 s after a key-up.
- Modes page: the M17 reflector box suggests reflectors from the downloaded M17 list as you type again, and picking one fills in the reflector.
- On a DMR mode with a talkgroup per slot, disconnecting one slot, both slots one at a time, or every slot no longer forgets a slot's last talkgroup: both are kept and shown as *Last* with Reconnect (`last` and `lastSlots` of `GET /api/modes`), and connecting one slot again keeps the other slot's remembered talkgroup. A slot disconnected on purpose is still not linked again when the mode is activated.
- BrandMeister status line (Homebrew): right after you reconnected to a talkgroup it could say "not subscribed; key up to bring it back" although you were subscribed, because BrandMeister's profile lags by several seconds. A talkgroup the profile does not list now shows the key-up guess, and a tune (connect or retune) on a slot clears its "dropped" mark. See docs/DV.md.
- The dashboard station card no longer says "No radio" with the MMDVM hat preset. It shows "MMDVM hat" and the modem's state (ready, not responding or not found); the PTT badge is on while a network call goes out over the hat and COS while the hat receives an RF call, and both go off when the call ends, instead of following the unused sound-chip radio.
- Missing spaces after a schedule's target label before "(optional)", and before "dynamic" in the network addresses.
- The favorites hint on the Modes page read "No favorites for YSF yet.Save a target..." with no space; the same missing space is fixed in the backup warning and the first-administrator text.
- BrandMeister refused the Homebrew login (DMR mode) with MSTNAK right after the hotspot config packet, because that packet (RPTC) had zero frequencies. With an MMDVM hat (radio preset mmdvm and a receive frequency set), TGIF and DMR now send the hat's configured receive and transmit frequencies (without the board trim offsets; a simplex hat sends its one frequency twice), its color code and, when the hat has an RF power setting, the power as 0 to 99 percent. Without a hat nothing changes. The station has no location, description or URL setting, so those stay blank; the DMR mode's extra network options `location`, `description`, `url`, `latitude`, `longitude` and `height` fill them if you set them.
- BrandMeister refused the Homebrew login at the hotspot details step (MSTNAK after RPTC): it wants a software field that starts with a YYYYMMDD date and a package field that starts with `MMDVM`. The software field is now the build date and `_nodespot` (was `nodespot`), and the package field is `MMDVM_nodespot` (was `nodespot-1.0.0`, whatever the version). BrandMeister then closed the login (MSTCL): a duplex hat (different receive and transmit frequencies) now logs in with the duplex slots byte `3`, as other hotspot software does, and an empty description is sent as `nodespot`.
- A master that refuses a Homebrew login (MSTNAK) was reported only as "login rejected". The message now names the step: "master refused the ID", "master refused the password", "master refused the hotspot details" or "master refused the options", and the mode status shows it after "login refused:".
- Typing in a number field of a mode's settings (the DMR ID, for example) showed the error `(t[r.key] ?? "").trim is not a function`. The number input put a number in the form's draft where the code expects text; drafts are text again, and the helpers that read them accept numbers too.
- The I2C OLED and the Nextion showed only the caller's DMR ID during a DMR call. nodespot-node now looks the ID up in the radioid.net list the web app keeps (read-only, in memory, never on the network) and shows the callsign, name and place, with the place on its own OLED line and in the Nextion `l3` place box; the ID is still shown when the list has no entry.
- MMDVM hat on a Raspberry Pi 5: the serial port defaults to `/dev/ttyAMA0` (`serial0` is the debug UART there), and Prepare the Pi turns the port on with `dtparam=uart0=on` (no `disable-bt`, which a Pi 5 does not need), as the SA818 PiHat setup does.
- With an MMDVM hat as the radio, the SA818 serial check no longer sends the SA818 test command to the Pi's serial port, where the hat is.
- MMDVM hat: an RF call heard while no mode is selected was dropped silently (the log said "no mode on the slot can carry it") and never showed as a talker. It now shows as "via RF" in Now calling and Last heard, with the note "No mode selected: this call is not passed on", and the log says "RF call not passed on: no mode is selected (select BrandMeister, TGIF or another DMR network)". Nothing is sent anywhere, and the call ends on its terminator or the timeouts. A selected mode that cannot carry RF calls keeps its own message and shows no talker. Tested on air with BrandMeister.
- MMDVM hat: changing the TX timeout (`advanced.txTimeoutS`) or the hang time in Settings did not reach the hat until nodespot-node was restarted. Both are now applied to the RF endpoint and the modem driver as soon as they are saved. Tested on air with BrandMeister: lowering the timeout without a restart cut a long call at the new value.
- MMDVM hat: an RF call heard before the DMR network had logged in was shown as talking but silently lost. The node now refuses it, and the log says "not logged in yet".
- A BrandMeister, TGIF or DMR login that stays pending now asks whether another device is logged in with the same DMR ID.
- docs/DV.md no longer describes an ESSID in the identity; it explains the Hotspot ID of the DMR and TGIF modes and how to run a second device on BrandMeister.
- The dashboard and Modes page showed the green active dot on a favorite only for the slot tuned last. On a DMR mode with a talkgroup per slot, a favorite linked on the other slot now shows the dot too.

## [1.0.9] - 2026-12-01

### Added
- Dev builds on demand: the "Publish dev build" workflow builds any branch and publishes it as a dev build. A tester installs one from Settings > Updates > "Install a dev build" by typing its commit hash (7 or more characters): the page shows the branch, commit, date and notes, and installs the build after a confirmation. Nodes never install dev builds by themselves and no channel follows them. The debs are kept on a rolling "Dev builds" pre-release (the 10 newest builds) and listed in a signed index; the node checks the index signature against the nodespot key and the package checksum before installing. A build that is not newer than the installed version is refused (no downgrades).

### Changed
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
- RX Boost is off by default for the SA818 presets (SHARI USB, SHARI PiHat and generic SA818); a value set by the user is kept.
- The SHARI USB and SHARI PiHat descriptions say which boards use which: the PiHat, PiHat Neo and the Unistorm and 52Pi case versions use PiHat; the SHARI PiXX (Pi3U, Pi3V, Pi4U, Pi4V) use USB.
- Raspberry Pi 5: the SA818 serial port is `/dev/ttyAMA0` (not `serial0`, which is the debug port there), preparing it adds `dtparam=uart0=on`, and a console on the debug port (`ttyAMA10`) counts as a console on the port.
- The SHARI preset is now "SHARI USB (Pi3/Pi4)" (`shari-usb`) in the SA818 radio board family. Saved configs with the old `shari` preset keep working unchanged, and so does the remembered audio tune; the node status and radio info now report the preset as `shari-usb`.
- Docs: the carrier polarity is explained at the sound chip's pin, as AllStarLink's simpleusb reads it (`carrierfrom=usb`: carrier when the pin is low). Behavior is unchanged.

## [1.0.5] - 2026-11-29

### Changed
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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
- Modes page: the boxed "Connect to a ..." card is now one input row (the target field, the TS1/TS2 picker where slots apply, Connect), with one short help line, and the Favorites section is one list headed with the mode's target label (Talkgroups, Reflectors, Nodes), on every mode. Each row has a star and Connect or "Linked". On BrandMeister (Homebrew) and DMR+ the list also holds the static talkgroups, with a state badge (Static, Auto-static, Dynamic) and a lock that makes a talkgroup static or removes it, which replaces the BrandMeister SelfCare card, the DMR+ Static Talkgroups card and the per-slot Static button; Drop dynamics moved to the list header. The slot rows (Modes and Dashboard) now agree with the statics: "TS1 · Static TG 91" with Listening, "TS2 · TG 92 Dynamic · Static TG 93", and Reconnect only after a dynamic talkgroup. See docs/DV.md.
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

