# MMDVM hat: D-Star

Status: **the D-Star hat mode is experimental (since 1.9.8).** It is offered in
the web app once **Experimental modes** is on (`experimentalModes`); without
it the node refuses the mode on save, and runs a node saved with it as DMR,
with a warning in the log. The **D-Star mode** itself is not experimental
(since 1.9.4): received calls are also heard in the browser and on an analog
radio. No AMBE-3000 chip is needed: **nodespot** codes D-Star in software, or
a chip does.

**Tried on the air with one radio** (a DM-32UV with D-Star firmware,
2026-12-31): receive, the Parrot, linking from the radio and the callers'
names on its display. Talking from the browser is not tested on the air.
The hat mode was written from the MMDVM serial protocol and the reflector
protocols.
This page says what was built, what the tests prove, what they do not, and
how to test it. It is part of [MMDVM.md](MMDVM.md); the other hat modes are
[MMDVM-YSF.md](MMDVM-YSF.md), [MMDVM-NXDN.md](MMDVM-NXDN.md) and
[MMDVM-P25.md](MMDVM-P25.md).

## What it does

- A D-Star radio talks through the hat to a D-Star reflector: XRF and XLX
  reflectors over DExtra (UDP 30001), DCS reflectors over DCS (UDP 30051)
  and REF reflectors over DPlus (UDP 20001).
- **REF reflectors (DPlus).** The node links straight to the reflector: no
  separate login program. It sends the DPlus connect, waits for its echo,
  then logs in with the callsign (without the module) and the serial
  `DV019999`. The reflector answers `OKRW` (read/write), `OKRO` (receive
  only), `BUSY` or `FAIL`. Only a valid answer from the reflector the node
  asked links it; until then nothing is sent or played. The Dashboard shows
  the link with its access, for example `REF001 C · read/write`. With
  `OKRO` the node listens only: PTT is refused ("The reflector lets this
  node listen only") and nothing from the radio goes out. `BUSY`, `FAIL` or
  any other answer leaves the node unlinked with the reason. A REF
  reflector's owners decide who may log in: most want the callsign
  registered (the D-Star gateway registration), and some allow only some
  callsigns or modules. The node cannot check this before it tries; the
  answer it gets says whether it may. A REF reflector sends every module's
  calls to each client: the node plays and passes on only the module it
  linked (RPT2 or RPT1 names it), and drops the others and any frame whose
  call it did not see start. The node does not assume a REF reflector is
  also reachable as XRF or DCS.
- A radio's voice is not decoded. Its D-Star frames (AMBE voice and slow
  data, 12 bytes every 20 ms) go to the reflector as they are, and the other
  way. No AllStar, EchoLink or other mode reaches D-Star, and D-Star is not
  converted for a hat of another mode; the D-Star tile and the mode's settings
  say so (`radioWarning` in the mode list). The exception is the Parrot, which replays the radio's own
  frames as they came.
- **The browser's Listen and PTT.** Listen plays the reflector's calls, and
  PTT sends D-Star frames to the reflector (coded voice, filler slow data, the
  sync pattern every 21 frames).
- **In software** (`internal/dv/ambe2400`): **nodespot**'s own D-Star codec,
  nothing to install. It was fitted to what an AMBE-3000 does, and is used
  unless the encoder in use is a chip that codes D-Star. The software vocoder
  of the AMBE server has the same codec (from 1.9.8) for other programs; the
  node does not use it there, so its D-Star voice needs no server and both
  timeslots can code at once. Each call has its own encoder and decoder. What
  was checked of its sound is in [DV.md](DV.md), "Voice codecs".
- **With an AMBE-3000 chip** (a USB stick, here or in another machine's AMBE
  server) the chip codes D-Star. The software takes over while the chip is
  down or refuses the D-Star rate, on receive also while the link to it is
  being opened again, and on transmit when the other timeslot has the chip.
  On transmit it then codes the rest of that call, also once the chip is
  back. On receive, frames are not played while the other timeslot has the
  chip. The chip switches between the DMR and the D-Star rate as frames of
  each come, and in Split it is pinned to one timeslot's conversation as for
  DMR. The D-Star rate (RATEP `0130 0763 4000 0000 0000 0048`) and the 9 voice
  bytes copied as they are into the chip's channel packet follow DV3000
  programs.
- **An analog radio plays D-Star, and only plays it.** With D-Star selected on
  a node with an analog radio, a reflector call is decoded (by the chip or in
  software), leveled and transmitted like a call of any other mode, and Listen
  hears what goes on the air. The analog radio's audio never goes to the
  reflector: keying it does nothing. The decoder plays 12 dB under a call's
  level, and the node makes up for it, in the mode AGC or, with that off, as
  gain. Where the node makes the pre-emphasis for the radio, hissy sounds are
  held down before it.
- **No other radio plays it.** With a DMR (or YSF, NXDN, P25) hat, or no
  radio, D-Star is for the browser's Listen and PTT: nothing keys or plays on
  the hat. Listen gets the calls decoded for it alone, only while someone
  listens, tagged with the timeslot the mode is selected on in Split.
- **The vocoder never stops D-Star PTT.** A chip that stopped answering is
  tried again in the background (at least every 10 seconds), so a stick
  plugged back in works again with no restart.
- **Nothing reaches the reflector until a frame is coded.** The
  transmission's header waits for its first coded frame. A frame the chip
  fails to code before then (no answer in time) is dropped, not sent as
  silence: the header still waits. Once the call has started, a frame that
  fails goes out as D-Star's silent frame, which keeps the stream's timing.
  A chip that refuses the D-Star rate (it answers the rate change with an
  error status) is asked once per link, not once per frame, and the refusal
  neither resets it nor puts it down, so DMR on the same chip goes on
  working. In Split the refused frames leave the chip's pin as they found it,
  so DMR on the other timeslot keeps the chip at once.
- **A call goes to the link it was keyed on.** A retune or an unlink ends
  that link's session: the call's frames still waiting for the chip are not
  coded, and nothing of the call reaches the new module, not even its held
  header when the chip codes its first frame only after the retune. The
  session is over from the moment the unlink is sent: a call whose first
  frame is coded while the node waits for the unlink's answer ends there,
  and is not started again on the next link. Browser PTT belongs to the
  link it keyed up on, from the key-up, not from its first frame: a retune
  before its first frame went out ends it too, and the audio it had
  buffered goes nowhere. A radio's call (from the hat) belongs to the link
  it keyed up on as well: queued behind a slow encode until after the
  retune, its header, frames and end go nowhere. With PTT still held, PTT
  ends with `mode`; the next key-up goes to the new module. Nothing starts
  while the node waits for the answer to its unlink, and from the moment
  the unlink is sent no frame and no end of the old call goes out.
- **No link, no PTT.** On every protocol (DExtra, DCS, DPlus) browser PTT
  is refused at once (`mode`) while the link is not up: before the
  reflector answers the link (or the DPlus login), after a NAK or a refused
  login, and while an unlink waits for its answer; nothing is coded.
- **A lost link ends the call too,** on every protocol. The reflector's own
  unlink, a link that goes quiet past the watchdog, a NAK and a refused
  login each end the link's session the same way: the call's waiting frames are not coded,
  browser PTT ends with `mode`, and a radio's call goes nowhere. This holds
  when the watchdog's new login succeeds: the call keyed on the old link
  does not go on over the new one; the next key-up does, and is refused
  (`readonly`) if the new login only allows receiving.
- **Links from the radio.** A call with a link command in UR (`REF001CL`;
  REF, XRF, XLX and DCS) or the unlink command (seven spaces and `U`) is not
  passed on: the node does it when the radio unkeys, so that nothing it hears
  goes out over the radio's own signal. MY must be the station callsign or that
  of a DMR ID in **Also allowed to switch**. A command in a header with a bad
  CRC is ignored. From the Parrot, a link goes back to the D-Star mode. There is no
  reply on the air.
- **Caller names on the radio** (`caller_text` in the mode's settings, on by
  default). The caller's first name and state, province or country
  (radioid.net, then the hamdb.org cache) go out as the D-Star message, 20
  ASCII characters in four slow data blocks, about every 4 seconds. They are
  written over the caller's own message, and else over filler and the
  repeated header; blocks of any other type (GPS, data) are not touched, and
  the voice never is. A caller who is not known at the start is looked up
  again for 10 seconds. With no name found, or with the setting off, the call
  goes out as it came.
- **Both directions.** Calls from the radio go to the
  reflector and reflector calls go to the radio, once the callsign, DMR ID and
  frequencies are set and the RF power is above 0. Start at the lowest RF power
  into a dummy load.

## How to turn it on

1. For a D-Star radio: **Settings, Radio, Channel**, turn on **Experimental
   modes** and set **MMDVM mode** to D-Star (`"experimentalModes": true,
   "hatMode": "dstar"`; `dstarRxOffsetHz` is the receive offset, set by hand:
   the receive tuner does not do D-Star). Steps 2 and 3 are enough for the
   browser.
2. Add the **D-Star** mode in the Dashboard's mode row, check the callsign
   (required, at most 7 characters) and, under advanced, the **Node module**
   (default B: the module letter of the node's own "repeater" callsign).
3. Tune a reflector and module, for example `XRF757 A` or `REF001 C`, picked
   from the list or typed (`REF001C` works too). The address comes from the
   D-Star host lists (below).
4. Program the radio for a hotspot: RPT1 is your callsign padded to 7 and the
   node module (`N0CALL  B`), RPT2 the same with G (`N0CALL  G`), UR `CQCQCQ`.
   The node accepts any module letter in RPT1 and uses it for its replies.

## Host lists

Three Pi-Star lists, downloaded like the others while digital modes are on:

| List | File | Holds |
|---|---|---|
| `dplus` | `DPlus_Hosts.txt` | REF reflectors (other names in it are ignored) |
| `dextra` | `DExtra_Hosts.txt` | XRF reflectors |
| `dcs` | `DCS_Hosts.txt` | DCS and XLX reflectors (some marked with a trailing `L`, ignored) |

Each line is the reflector name and its address, tab separated; neither has a
port. The node uses DExtra port 30001 for XRF and XLX (XLX reflectors are in
the DCS list but are reached over DExtra), 30051 for DCS and 20001 for REF
(DPlus). The D-Star picker shows the three lists.

The names in the picker ("XLX038 – USA, Ohio") come from the public XLX
directory (`http://xlxapi.rlx.lu/`, no https), kept as `XLX_Reflectors.xml`.
A name is used only when both the number and the address are the same, because
REF001 and XLX001 are different reflectors; the other reflectors, most of
REF001 to REF097 among them, show their number alone. The directory is used for display text
only, never for an address, and nothing else fails when it cannot be
downloaded. It has no names of modules. A reflector that is in neither list cannot be
tuned: the node has no address for it and says so.

## What was built

| Piece | Where |
|---|---|
| Commands `DSTAR_HEADER` 0x10, `DSTAR_DATA` 0x11, `DSTAR_LOST` 0x12, `DSTAR_EOT` 0x13, SET_CONFIG mode bit 0x01, the D-Star free space of GET_STATUS (a header costs 4, a frame 1) | `internal/native/radio/mmdvm/command.go`, `hatframes.go`, `driver.go` |
| The hat mode: header in, frames in, the transmit header and frame numbering | `internal/native/radio/mmdvm/hat_dstar.go` |
| Header layout, CRC (CRC-CCITT, X.25), callsigns, sync, targets | `internal/dv/dstar` |
| The reflector client (DExtra, DCS, DPlus) | `internal/dv/network/dstar` |
| Link commands from the radio | `internal/dv/dstar/command.go`, `internal/native/node/dstarcmd.go` |
| Caller names in the slow data | `internal/dv/dstar/text.go`, `internal/native/node/dstartext.go` |
| The D-Star mode and its targets | `internal/native/mode/dv/spec.go` |
| The software vocoder | `internal/dv/ambe2400` |
| Host lists | `internal/hostlists` |
| Fake modem with D-Star | `internal/native/radio/mmdvm/fake` |

## Implementation choices and the reason for each

1. **A radio's frames are never recoded.** Passing them through keeps the
   radio's own audio. Only the browser's Listen and PTT need a vocoder: an
   AMBE-3000 chip when one is set, as it is the codec the radios have, else
   the software one.
2. **The radio header decides what is passed on.** A call is passed only when
   RPT1 is the station callsign (any module), UR is `CQCQCQ` and the header is
   not a data header (UR may also be a link command, see 3). Each refusal is logged with its reason. A header with a
   bad CRC is still taken (logged at debug), because some radios get it wrong
   and the callsigns are what matters.
3. **Link and unlink are the only commands from the radio.** Any other UR
   (a callsign to route to, the echo and info commands) is refused and logged.
4. **No late entry.** A call whose header was missed is not passed on; the
   next key-up is.
5. **Transmit.** The header sent to the radio
   has the repeater flag, RPT1 and RPT2 the node callsign and module, UR
   `CQCQCQ` and MY the caller. Frames are renumbered in 21-frame superframes,
   with the sync pattern at the start of each.
6. **Hat gain is not applied to D-Star** (it only changes DMR, YSF and NXDN
   AMBE frames).
7. **Received frames in either firmware layout.** A header is 41 bytes and a
   frame 12, or 43 and 14 on firmware built to send RSSI (two RSSI bytes
   after the frame). The driver strips the RSSI where the frame comes in
   (`hatRXFrame` in `hatrx.go`) and drops a frame of any other length.
8. **A reflector's reply is checked against what the node asked.** Each tune
   is a session with its own UDP socket (the new one opened before the old
   one closes, so it gets another port): whatever the reflector still sends
   for the old module after a retune (a late ACK or NAK, a voice stream, the
   unlink's echo) goes to the old, closed socket, and can neither link,
   refuse, play as, nor drop the new module, whatever order it comes in. On
   the session's own socket an ACK or NAK echoes the node's callsign and
   module and the reflector module it was asked for: a reply for another
   callsign or module is ignored. A reply with a blank module answers the
   unlink (xlxd answers a DCS unlink with such a NAK) and ends the unlink's
   wait. A DCS disconnect is the 19-byte packet in one of three layouts, and
   it must name this node and this reflector: the node's head with the
   reflector at byte 10 (xlxd) or byte 11 (the node's own unlink echoed), or
   the reflector's head with the node's callsign at byte 11. One for another
   client, or from another reflector, is ignored. While linked it ends the
   link ("disconnected by" the reflector), and right after the node's own
   unlink it is that unlink's answer. An 11-byte unlink (DExtra's; xlxd
   sends it on DCS too) counts only when it names this node (its callsign
   and module: its own unlink echoed), the reflector (with its module or a
   blank), or no one: xlxd's ten spaces and a zero, which it sends only to
   the client it drops. One that names another client is ignored.
9. **DPlus.** The connect (`05 00 18 00 01`) must be echoed before the
   28-byte login goes out, and only the 8-byte login answer links: `OKRW`
   read/write, `OKRO` receive only (enforced, though some programs transmit
   anyway), anything else refused, and the unlink (`05 00 18 00 00`) is
   sent. A late answer after a refusal or a retune is ignored. Voice is the
   DSVT header and frames behind a 2-byte DPlus length (`3A 80`, `1D 80`);
   the end is sent in the 32-byte form and taken in the 32 or 29-byte form
   (xlxd). The header goes out 5 times, as DPlus gateways send it. The
   keepalive is the 3-byte poll (`03 60 00`) every second; a link that
   hears nothing for the watchdog's time logs in again from the connect.
   The header CRC is not checked on the way in (the callsigns decide).

## What the tests prove and what they do not

Proved, with the fake modem and an in-process fake reflector: the command
bytes, the modem's free-space accounting, header parsing and CRC, the
refusals, a radio call reaching the network with its callsign, suffix and
target, a lost signal ending the call, the transmit header and superframe
numbering, DExtra and DCS link, keepalive, relink and unlink, and the host
list parsing and lookup. Also: both receive layouts (with and without RSSI),
a late ACK, NAK or unlink echo for the old module after a retune (DExtra and
DCS) leaving the new module connecting and then linking on its own ACK, an
unlink echo for the old module before or after the new module's ACK leaving
it linked while the reflector's own disconnect still ends it, a DCS voice
stream for the old module neither linking the new one nor playing, a
blank-module NAK ending the unlink's wait, the DCS disconnect layouts ending
a link while one for another client or reflector is ignored, an 11-byte
unlink for another client ignored on DExtra and DCS while xlxd's anonymous
one and the node's own still end the link, nothing started in an ended
session or during the unlink's wait (a call keyed on the link that is
going told its session ended), session numbers never shared by two
networks, a call played on an analog radio at the level of the other modes
while that radio's audio never reaches the reflector, D-Star audio never
keying or playing on a DMR hat, nothing decoded there with no listener, Listen tagged with the mode's slot. Without a chip: Listen decoded in software, with a new codec for
each call, and PTT reaching the fake reflector. With the AMBE-3000 emulator: a
chip that refuses the D-Star rate asked once and never reset for it while DMR
frames work in between, and with the mode and node stand-ins, the software
taking over a call when the chip is down, pinned to the other timeslot or does
not take the D-Star rate; a failed frame before the first coded one sending
nothing, and mid-call sending silence and going on.
With the real D-Star client, a fake DExtra reflector and the emulator:
a retune from A to B while the first frame is being coded (PTT let go)
sending nothing to B, the next call going to B; a retune mid-call (PTT
held) leaving the queued frames uncoded, nothing reaching B and PTT ending
with `mode`; a first frame coded while the retune's unlink waits for its
answer ending the call with nothing reaching A or B however long PTT is
held, the next call going to B; frames keyed on A that reach the mode
after the retune not coded and sending nothing; a radio's whole call
queued behind a slow encode and the retune sending nothing to B, the
radio's next call going to B; and a chip that stops answering, before or
during a call, followed by the software with nothing refused.
With the engine as well: browser PTT keyed on A with its
prebuffer full and retuned to B before its first frame ending with `mode`,
nothing coded or sent, the next key-up going to B.

DPlus, against a fake REF reflector on loopback with packets written by
hand from the protocol (not made by the node's own encoder): the connect,
its echo and the login; `OKRW` linking read/write and `OKRO` receive only,
with PTT and the network's transmit refused and nothing sent; `BUSY`,
`FAIL` and an unknown answer refusing with the reason and sending the
unlink, and a late `OKRW` after a refusal ignored; no link without a login
answer; only the linked module played or passed on; the watchdog logging in
again from the connect; a retune and an unlink; and the transmit framing
byte for byte (5 headers with their CRC, the frames, the 32-byte end).
The reflector's unlink, the watchdog (even when the new login answers
`OKRO`, which then refuses the transmit as receive only), a NAK and a
refused login ending the link's session, and the same for XRF and DCS (the
reflector's unlink, the watchdog with the relink, a NAK); and no frame or
end reaching the old XRF, DCS or REF reflector while a retune's unlink
waits for its answer.
With the engine, the real mode, client and the chip emulator: `REF050C`
typed, shown as `REF050 C · read/write`, browser Listen playing module C
and nothing of module B, and PTT refused on a receive only link; PTT
refused (`mode`) with nothing coded or sent after `FAIL`, after `BUSY` and
before the login is answered; and PTT held through the reflector's unlink
or a watchdog relogin ending with `mode`, nothing more coded or sent, and
the next key-up refused (`mode` while unlinked, `readonly` after an `OKRO`
relogin). The same for `XRF757 A` and `DCS001 A` against a fake DExtra
and DCS reflector: PTT refused (`mode`) with nothing coded or sent after a
NAK and before the link is answered, and PTT held through the reflector's
unlink or a watchdog relink ending with `mode`, nothing more coded or sent,
the next key-up refused while unlinked and going out on the new link.

Not proved: that every MMDVM hat takes these frames (one was tried), that all real XRF, XLX, DCS and REF
reflectors accept the link and the callsign form and reply in the forms
expected (the DCS NAK to an unlink, the 19-byte disconnect, the DExtra
echo, the 11-byte unlinks, the DPlus login answers and which callsigns a
REF reflector lets in), how the headers of other radios look, how a real
chip fails and comes back in the middle of a D-Star call (only the
emulator's silence was tried), how the software
vocoder sounds on a real D-Star radio (browser push-to-talk).

## How to test it

1. With a D-Star radio near the hat, enable the mode and link a
   quiet reflector module, or an echo module if it has one. For a REF
   reflector, note the access the Dashboard shows after the link
   (`read/write` or `receive only`) and any refusal it reports.
2. Key up. The log should show the call; the reflector's dashboard should show
   your callsign. If not, the log says why the call was refused.
3. Transmit: set the lowest RF power, use a dummy load, and have someone key
   the reflector. The radio should show the caller and play the audio.
4. Report what the log shows.

### The AMBE-3000 chip's log lines

For testers with a chip, the node log has (at Info, nothing per frame):

- `AMBE vocoder ready`: how the chip is reached (`transport`: the serial
  device and baud, or the UDP server), its product ID and version, and how
  long its reset took (`reset_ms`).
- `AMBE vocoder takes the D-Star rate`, once per link, or `AMBE vocoder
  refuses the rate; it is not used for it` with the chip's answer.
- `AMBE vocoder call summary`, 2 s after the chip was last used: the encodes,
  decodes, timeouts, damaged and late answers, the average and longest
  answer time and the rate switches of that call.
- `AMBE vocoder answer timed out`, `AMBE vocoder answer damaged` (with the
  packet's first bytes in hex) and `AMBE vocoder late or stray answer`, as
  they happen: at most one line of each kind every 10 s, with the count
  since the last line.

With `-debug` each rate change and each of these problems is logged as it
happens, with its timings. When the software takes over a call being sent, the
node logs `the software vocoder codes this call` with the reason.

## Not done yet

- Late entry, a reply on the air to a link command, the receive tuner in
  D-Star mode, positions (GPS) from slow data.
