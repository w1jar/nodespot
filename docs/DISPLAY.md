# Displays

nodespot-node can drive a small status display. The OLED is tested on an MMDVM hat; the Nextion screen is not tested yet. Both show the same information.

- **Idle:** the callsign, the time, the mode and the node's IP address.
- **During a call:** the callsign of the talker, the name and place, the talkgroup and slot, and RX (heard from the radio) or TX (heard from the network). A DMR call often arrives with only a DMR ID: nodespot-node looks it up in the radioid.net list that the web app downloads (the same list "Now calling" uses) and shows the callsign, name and place. It only reads that file, `/var/lib/nodespot/user.csv` (option `-radioid`, `-radioid ""` turns it off), and never uses the network for it. The package makes that one file readable for it (the list is public data; the directory can not be listed by other users and the database stays private). With no entry, or no readable list, the DMR ID is shown as the callsign. An NXDN call with only an NXDN ID is looked up the same way in radioid.net's NXDN list, `nxdn.csv` next to `user.csv` (never in the DMR list: the same number is someone else there); with no entry the NXDN ID is shown. A caller the list does not know (most YSF, P25, M17 and EchoLink callers have no DMR ID) is looked up by callsign in the web app's hamdb.org cache, `/var/lib/nodespot/hamdb-cache.json` (option `-hamdb`, `-hamdb ""` turns it off), for the name, first name, city, state and country. The node only reads that file too and never asks hamdb.org itself: the web app asks about the callsigns it hears (see docs/API.md "hamdb.org lookup"), and the answer is on the screen within about 10 s, during the call when it is still going on. A callsign hamdb.org does not know, or any while "Look up callsigns on hamdb.org" is off, shows as sent. An AllStar node (usually a hub under someone's callsign) and an EchoLink link (`-L`), repeater (`-R`) or conference (`*NAME*`) are never looked up in either list: whoever talks through them is not their owner. A plain EchoLink callsign is one person on a PC or a phone and is looked up. On AllStar the node only knows which linked node keyed up, not who spoke: the call shows the node's callsign from the AllStar node list the web app downloads, `/var/lib/nodespot/astdb.txt` (option `-astdb`, `-astdb ""` turns it off), and the node's description and location as the name and place (the node's own listing, not a person); the destination stays the node number. The node looks up only the nodes it hears, in the background, so the callsign is there a moment after the call starts; a node the list does not have shows as its number.

Settings are in **Settings > Radio > Display** (with its own Save; the Nextion page map is the **Nextion pages** card under it, with its own Save). Everything applies as soon as it is saved, without a restart: changing the chip, bus, address, port or speed closes the old connection and opens the new one. The card shows whether the display was found and the reason when not. "Show test pattern" (OLED) or "Show test message" (Nextion) shows a test for about 10 seconds; the display must be on and saved first.

Config (`station.display` in `node.json`):

```json
{
  "display": {
    "enabled": true,
    "type": "oled",
    "controller": "ssd1306", "bus": 1, "address": "0x3c",
    "rotate180": false, "brightness": "medium", "invert": false,
    "idleMinutes": 10, "idleAction": "dim",
    "nextion": { "port": "modem", "baud": 9600, "layout": "standard",
                 "brightness": 50, "idleBrightness": 20, "hangSeconds": 20, "clock": true }
  }
}
```

Both kinds live in the same object; `type` (`oled` default, or `nextion`) picks the one in use. Unset values take the defaults.

## I2C OLED (128x64)

The little screen on many MMDVM hats. The owner's is a 0.96" SSD1306 on I2C bus 1 at address 0x3c; a 1.3" one is usually an SH1106.

### Wiring

| OLED | Pi header |
| --- | --- |
| GND | pin 6 (GND) |
| VCC | pin 1 (3.3 V) |
| SCL | pin 5 (GPIO 3) |
| SDA | pin 3 (GPIO 2) |

Hats with the OLED on board are already wired this way. Use 3.3 V, not 5 V, unless the screen's board says it takes 5 V.

### Turn on I2C

Press **Prepare I2C** in the card (or run `sudo raspi-config`, Interface Options, I2C). It sets `dtparam=i2c_arm=on` and loads `i2c-dev` at boot. A reboot is needed once. Then check the screen is seen:

```
sudo i2cdetect -y 1
```

You should see `3c` (or `3d`). The nodespot-node service user must be in the `i2c` group; the package does this, and a service restart picks it up.

### Settings

- **Chip:** SSD1306 (0.96") or SH1106 (1.3"). **If the picture is shifted or garbled, switch the chip.** The SH1106 has a 132 column memory, so the wrong choice shows a two pixel shift and noise at the edge.
- **Bus** (default 1) and **address** (0x3c or 0x3d).
- **Rotate 180**, **brightness** (low, medium, high) and **invert**.
- **Idle time and action:** after that many minutes with nothing happening the screen dims or blanks (0 is never). A call or a restart wakes it.

### Screens (128x64)

```
Idle                        Call                         Test
+------------------------+  +------------------------+  +------------------------+
| N0CALL        12:34    |  | N0CALL         RX      |  | #### test pattern ##### |
| DMR                    |  | N1CALL  (name)        |  | border, grid, corners   |
| 192.0.2.10           |  | TG 91  TS2             |  | and the chip name       |
|                        |  | (place)  (mode)        |  |                         |
+------------------------+  +------------------------+  +------------------------+
```

The time uses the Pi's timezone. Go reads it once, so after changing the timezone restart nodespot-node for the clock to follow.

## Nextion (serial screen)

A Nextion is a serial touch screen with its own page layouts. **nodespot** writes text to fields of a layout that you flash on the screen. **Not tested on hardware**: no Nextion was available. The instructions, page names and box names were checked against the source of the public MMDVM-Display program and its layout readme files (github.com/g4klx/MMDVM-Display), and the code that sends them is written from scratch.

### Wiring

Two ways:

1. **Through the MMDVM hat (`modem`).** Most hats have a 4 pin Nextion header (5 V, GND, TX, RX) wired to the modem's serial port. Plug the screen in and set the port to `modem`. **nodespot** sends the screen's bytes through the hat's serial passthrough command, so no Pi UART is used. This works only with the MMDVM radio, and the transfer is low priority and best effort: when the hat is busy with voice, an update waits or is skipped and the next one repaints. Buttons pressed on the screen are read and ignored.
2. **A serial port of the Pi.** Screen 5 V to pin 2 or 4, GND to pin 6, screen RX to Pi TX (GPIO 14, pin 8), screen TX to Pi RX (GPIO 15, pin 10). The Pi's pins are 3.3 V, which the screen's RX accepts. The port is `/dev/ttyAMA0`, `/dev/ttyS0`, `/dev/serial0` or a USB serial adapter `/dev/ttyUSB0`. The port must be free: the serial console must be off (Prepare the Pi does this for the hat's port; `raspi-config`, Interface Options, Serial Port, login shell No, hardware Yes, otherwise) and it must **not** be the MMDVM modem's own port. Saving is refused with that message when it is.

### Flash a layout

The screen shows nothing useful until a layout is flashed with a `.tft` file. **nodespot** ships none. The layouts are in the Nextion layout folders in the github.com/g4klx/MMDVM-Display repository: the standard ones, and the L2 and L3 ones (each with `.HMI` sources and compiled `.tft` files per screen size; the folder readmes describe them). Hotspot users know them by their Pi-Star names: G4KLX (the standard one), ON7LDS L2 and ON7LDS L3. Most screens made by others (DIY screens, such as N5NZZ's) are made for the L3 layout.

Put the `.tft` for your screen size on a FAT32 microSD card (formatted, one file), power the screen with the card in it and wait for "update successful", then remove the card and power it again. Pick the **same layout** in the **Nextion pages** card.

### Settings

- **Port** and **speed**. Default 9600 baud, which is the default of the MMDVM-Display program too. A layout flashed to run at another speed (the layout readmes say how to set one, for example 115200) needs the same speed here. Not used for `modem`: the hat's port has its own speed.
- **Layout**, in the **Nextion pages** card, named as Pi-Star names it (its value in `layout` in brackets):
  - **G4KLX** (`standard`, default): the call page boxes of every mode.
  - **ON7LDS L2** (`l2`): also has the talker alias box of a DMR call, in green. It shows "N N0CALL Pat": the callsign and the first name when known (see the DMR row below).
  - **ON7LDS L3** (`l3`): for DIY screens. Also shows the caller's details (first name, city, state, country and its three letter code) and the talk group's name, and after each change stores a status number in `MMDVM.status` and clicks the hidden button `S0` (`click S0,1`) so the screen's own script can act on it, as the layout's readme describes.
  - **ON7LDS L3 HS** (`l3hs`): the L3 layout at 115200 baud. The port always runs at 115200, whatever the speed set; the layout must be flashed to run at 115200 too.
  - **N5NZZ** (`n5nzz`): N5NZZ's screen, an L3 layout, driven as L3. Its DMR page has no callsign box of its own (the caller line, `t2` or `t0` on TS1, shows it). Its D-Star, YSF, P25, NXDN and M17 pages also show the caller's first name, city, state and country. In Split, calls of every mode go to the DMR page (see the pages table).
- **Brightness** (0 to 100, the `dim=` instruction) during a call and **idle brightness** while nothing happens. With brightness 0 no `dim` instruction is sent and the screen keeps its own.
- **Clock:** show the date and time when idle.

### What is sent

Every instruction ends with three `0xFF` bytes. Each text is sent whole, up to 64 characters (the country code, 3); the quote, the backslash and control characters are left out, since they would end the instruction. The layout's box cuts the text at its own length (its `txt_maxl`, set in the layout file), so a layout with a longer or two-line box shows more. When the connection opens **nodespot** sends an empty instruction, then `bkcmd=0` (no replies; whatever the screen sends is read and dropped), and for the L3 layouts (`l3`, `l3hs`, `n5nzz`) status 0. Below, `l3` stands for all three L3 layouts.

With the default [Nextion pages](#nextion-pages):

| Page | When | Boxes |
| --- | --- | --- |
| `MMDVM` | idle | `t2` date and time, `t1` status, `t0` callsign, `t3` address (or `(ip unknown)`), `t30` and `t32` the frequencies and `t20` to `t22`, `cpuload` (`?`, **nodespot** has no value for them), `t31` the mode and talk group (the layout's box for the place, which holds 20 characters; there is no box for the mode; when the line is longer, "BrandMeister" becomes "BM" and another name is cut, so the talk group stays whole: "BM TG 313136"); `l3` also `t4` callsign and `t5` |
| `DMR` | a DMR call | TS2: `t2` ("2 R CALL"), `t3` ("TG91"), alias `t9`; TS1: `t0`, `t1`, alias `t8`. A simplex hat (and a node without a hat) is on TS2, as hotspot software shows it; only a duplex hat's calls on TS1 use the TS1 boxes. The other slot's boxes are left as they are. `l3`: the caller line ends with the first name ("2 N CALL Pat"), `t13` callsign, `t14` first name, `t15` city, `t16` state (the region outside the USA), `t17` country, `t202` the country's three letter code ("USA"), `t11` the talk group's name (your favorite's, else the talkgroup lists'); on TS1 `t19`, `t20`, `t21`, `t22`, `t200` and `t10`. The alias box (`l2` and `l3`) gets "N N0CALL Pat": the direction letter ("N" from the network, "R" from the radio) and a space, as MMDVMHost sends it, so a layout that strips the first two characters gets the alias. **nodespot** does not decode the talker alias the caller's radio sends, so the alias is the callsign and the caller's first name from the RadioID list, when known (with no first name, the callsign alone). The details come from the RadioID list, else the hamdb.org cache; when neither knows the caller, the city box has the place the network sent, if any |
| `DStar`, `P25`, `NXDN` | a call in that mode | `t0` caller; `P25` and `NXDN` also `t1` ("TG91"); `l3` NXDN also `t18` callsign and `t19` name |
| `M17`, `ASL`, `ECL` | an M17, AllStar or EchoLink call | `t0` caller, `t1` destination (the reflector, the AllStar node, the EchoLink node) |
| `YSF` | a YSF call, and the echo test and any other mode | `t0` caller; `t1` (the DG-ID box, shows the mode name for the other modes) |

"R" is a call from the radio towards the network, "N" a call from the network to the radio. Only fields that changed are sent.

"Listening" is never written during a call. When a call ends, its page shows "Listening" in the call's caller box for the hang time, 20 s by default (**Listening hang** in the Nextion settings, `hangSeconds`, 1 to 600), as MMDVMHost does at the end of a call: "2 Listening" in `t2` for a DMR call on TS2 (`t0` "1 Listening" on TS1), "Listening" in `t0` on the other pages. Then the idle page follows. A layout's own script can act on the "Listening", for example to make a last heard line from the call: the `l3` layout makes one from `t2` and one from the alias box. So the other boxes keep the call through the hang (MMDVMHost clears the talk group and alias boxes after the "Listening"; here the idle page clears them). When a duplex hat's call moves to the other slot with no pause, the old slot gets its "Listening" and its other boxes are cleared after the new call is written (not the ones both slots share). For DMR, `l3` gets the call-end status number (72 on TS2, 64 on TS1) before the "Listening" and its status number (69 or 61); on the other pages the "Listening" status number (41 D-Star, 81 YSF, 101 P25, 121 NXDN) is the call's end. A new call during the hang takes the page back and writes all its boxes again, changed or not, as MMDVMHost writes every call: the layout's script may have cleared some at the "Listening" (a flag script clears the talk group and country boxes). The hang only changes the screen and never keys the radio. A layout's script that checks `t2` on a Nextion timer (400 ms by default) sees the "Listening" and can act on it. A layout that shows the caller's flag finds it with its own script, from the callsign; **nodespot** sends nothing for it.

```
MMDVM page (idle)            DMR page (call)               YSF page (call)
+--------------------+       +--------------------+        +--------------------+
| N0CALL    12:34    |       |                    |        | N N1CALL           |
| mode / TG          |       | 2 N N1CALL  TG91   |        |                    |
| 192.0.2.10         |       | (name)             |        |                    |
+--------------------+       +--------------------+        +--------------------+
```

### Nextion pages

Which page of the layout each mode's calls go to, and which text box gets each field of the call, is set in the **Nextion pages** card of **Settings > Radio > Display**. A row of buttons picks the mode (D-Star, DMR, YSF, P25, NXDN, M17, AllStar, EchoLink and "Other modes", which is the echo test and any call heard with no mode); a dot marks a mode changed from the defaults, and a red button a mode with a problem. Each mode has its page and a box for each field, in three groups:

- **Caller:** the caller line ("R N0CALL"), the callsign alone, the name ("Pat Doe") and the first name ("Pat").
- **Address:** the address on one line ("City, ST", as the network or the lists give it), and the city, state, country and the country's three letter code ("USA") apart. With no city, state or country known, the city box gets the address the network sent, when there is no address box.
- **Call:** the destination (the talk group as `TG91`, the AllStar node, the EchoLink node or the reflector the node is linked to: always the number or designator, such as `M17-XXX C`, never a name), the talk group name (the name of that talk group, reflector or node, on any mode: your favorite's name when it is a favorite, else the one in the talkgroup, host or AllStar node lists, else the one the link came with; empty when there is none), the mode's name (for a page shared by several modes, such as "EchoLink"), and the talker alias ("N N0CALL Pat", see below). The stock layouts have a talker alias box only on the DMR page; on another mode's page it is empty by default, for a layout that adds one.

With a duplex hat, DMR has a section for each timeslot, **TS1** and then **TS2**. A simplex hat has only TS2, so its card shows no TS1 section (its saved TS1 boxes are kept, unless one of the boxes shown now uses the same name). There is a TS1 box for each field but the mode's name; with no TS1 caller line box, a TS1 call uses the TS2 boxes. With one, a TS1 callsign, name, address, city, state, country, country code or talk group name box left empty means that both slots use the TS2 box; an empty TS1 first name, destination or talker alias box means that TS1 has none. Leave a box empty when the page has none. A layout without M17, ASL and ECL pages can point those modes at another page, such as `YSF`. Each mode has its own Reset, and **Reset to defaults** resets them all; both are saved when you press Save.

The layout is chosen at the top of the card. The defaults depend on it; changing it moves the modes still on their defaults to the new layout's, and keeps the ones you changed. In the table, `l3` stands for the three L3 layouts:

| Mode | Page | Caller line | Destination | Other |
| --- | --- | --- | --- | --- |
| D-Star | `DStar` | `t0` | | `n5nzz`: see below |
| DMR | `DMR` | `t2` | `t3` | TS1: caller line `t0`, destination `t1`. `l2` and `l3`: talker alias `t9` (TS1 `t8`). `l3`: callsign `t13` (both slots), first name `t14` (TS1 `t19`), city `t15` (`t20`), state `t16` (`t21`), country `t17` (`t22`), country code `t202` (`t200`), talk group name `t11` (`t10`). `n5nzz`: the same without the callsign box `t13` |
| YSF | `YSF` | `t0` | | `n5nzz`: see below |
| P25 | `P25` | `t0` | `t1` | `n5nzz`: see below |
| NXDN | `NXDN` | `t0` | `t1` | `l3`: callsign `t18`, name `t19`. `n5nzz`: see below |
| M17 | `M17` | `t0` | `t1` | `n5nzz`: see below |
| AllStar | `ASL` | `t0` | `t1` | |
| EchoLink | `ECL` | `t0` | `t1` | |
| Other modes | `YSF` | `t0` | | mode name `t1` |

On `n5nzz`, D-Star, YSF, P25, NXDN and M17 have the same boxes, each on its own page: caller line `t0`, destination `t1`, first name `t2`, city `t3`, state `t4`, country `t5`.

On `n5nzz` in Split (each timeslot of a duplex hat with its own mode), calls of every mode go to the DMR row's page, in the boxes of the timeslot the mode is on, with the destination the mode has ("M17-XXX C"). The other modes' rows are not used until Split is off. The other layouts keep each mode's own page.

In Split, every display shows the calls of both timeslots; when both have one, the one that started last. The OLED has the timeslot in its top line (`S1`, `S2`).

Only the rows that differ from the defaults are saved, in `station.display.nextion.pages`, keyed by mode (`dstar`, `dmr`, `ysf`, `p25`, `nxdn`, `m17`, `allstar`, `echolink`, `other`). A mode that is not there uses the default of the layout; a row is taken whole, so a saved row does not inherit boxes from the default.

```json
"display": {
  "type": "nextion",
  "nextion": {
    "port": "modem",
    "pages": {
      "allstar": {"page": "ASL", "caller": "t0", "dest": "t1"}
    }
  }
}
```

Fields of a row: `page` (the layout's page name), `caller` (the caller line, "R N0CALL" from the radio or "N N0CALL" from the network), `callsign`, `name`, `first` (the first name), `place` (the address on one line), `city`, `state`, `country`, `countryCode`, `dest` (the destination), `tgName` (the name of the talk group, reflector or node), `mode` (the mode's name), `alias` (the talker alias, any mode), and for DMR the TS1 boxes `caller1`, `callsign1`, `name1`, `first1`, `place1`, `city1`, `state1`, `country1`, `countryCode1`, `dest1`, `tgName1` and `alias1`. `page` and `caller` are required; page and box names are 1 to 29 letters, digits or `_`, and box names start with a letter; a box can be used once in a row; only DMR has the TS1 boxes, and they need `caller1`. The node refuses a save with a row that breaks these rules. Every box of the row is written with each call, empty when the field is not known, so nothing of the call before stays.

The L3 status numbers are sent only on the MMDVMHost layouts' own pages (`DStar`, `DMR`, `YSF`, `P25`, `NXDN`), not on pages you point a mode at. On the `l2` layout the DMR page's talker alias box also gets its color and font size; a talker alias box on another mode's page gets the text alone.

### Through the modem

The hat's serial port is reached with the MMDVM `SERIAL_DATA` command (`0x80`): a frame `0xE0, length, 0x80` and the screen's bytes, with the same command coming back for what the screen sends. **nodespot** keeps the frames small (48 bytes) and spaces them, so voice is not delayed.

### Not done

- The DMR talker alias (the text the caller's radio sends): it is not decoded, so the alias boxes show the direction letter and a space, then the callsign and the caller's first name from the RadioID list (or the hamdb.org cache) when known. An AllStar node and an EchoLink link or conference are stations, not a person: their name (the node's listing, a favorite's label) gives no first name, so their alias is the callsign alone and the first name box stays empty.
- The other pages and fields of the layouts: FM, POCSAG, last heard lists, menus, the modes and networks indicators, disk free, CPU temperature and load, sleep, the screen's own clock, the buttons (the commands the L2 and L3 layouts send, which start with `0x2A`).
- The L3 layout waits for the screen's reply after each click, so its script sees the fields before the next change. Replies are off here, so a quick succession of calls can overwrite fields before the script has run.

## Check the display from the API

`GET /api/radio/device-check` includes the display's I2C bus (device present, node access, whether something answers at the address) and, for a Nextion, whether the serial port exists or the hat is present. See [API.md](API.md).

## Not supported yet

- HD44780 character LCDs (I2C backpack).
- Serial TFT screens other than Nextion.
- LCDproc.
