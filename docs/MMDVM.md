# Running nodespot on an MMDVM hat

Design notes, 2026-11-27. Nothing here is built yet. The MMDVM serial protocol section was checked against the MMDVM and MMDVM_HS firmware sources and the usual hotspot host software. Remaining open items are listed in the Research list.

## Origin

This document supersedes the aslcp plan on branch `try/mmdvm-hybrid` (`docs/PLAN-mmdvm-hybrid.md`). Most of the research there still holds: the hotspot software gap list, the modem protocol notes, routing and contention, regulatory and safety rules, the test plan and the research list. The architecture does not, because **nodespot** is no longer an Asterisk add-on. The differences:

- **No Asterisk, USRP or bridge node.** The old plan put the hat behind an Asterisk node and a DV bridge. **nodespot** has a native node (`nodespot-node`), so the hat becomes the node's radio.
- **No split between an ASL mode and a hotspot mode.** **nodespot** already has modes (ASL, EchoLink, BrandMeister, DMR+, TGIF, Beacon, YSF, P25, NXDN, M17, D-Star, Parrot). The hat is a new kind of radio, not a new product mode.
- **No second product.** The old plan sold a separate hotspot product under its own name. Here it is one **nodespot** install with a different radio preset.
- **No separate DV engine.** The old aslcp-dv engine is now `nodespot-node` plus `internal/native/mode/dv` and `internal/dv/...`, which already speak the networks.
- **Milestones restarted.** The old M0 to M19 list is replaced by the phases below, ordered so the owner's gear can test each one.
- **Dropped:** radio control of the node by DMR private call (it may come back later as an ASL control feature), the engine rename, the release shape and the old product questions, which are all settled.

## Goal

Run **nodespot** on a Raspberry Pi with an MMDVM hat and use it the way people use other hotspot software: a DMR handheld talks to the hat, the hat talks to the active network. Setup stays the **nodespot** way: one Station page, modes that apply live, a backup that restores the whole node.

### Scope

- A pure-Go MMDVM serial driver for DMR first, then the other digital modes.
- The hat as a node radio: DMR over RF to and from the existing DV modes (BrandMeister, TGIF, other Homebrew masters).
- Duplex hats with two slots, simplex hats with one.
- Same-codec calls pass AMBE straight through. Cross-mode calls (DMR RF to ASL, EchoLink, YSF and so on) go through the software AMBE vocoder.
- Pi setup done by the installer and the helper.

### Non-goals

- No DMRGateway, YSFGateway or any other hotspot software component (see Decision).
- No firmware builds in **nodespot**. Flashing, if it ever comes, uses a vendor image the owner supplies.
- No bridging of two networks. The rule stays one active mode per slot, and RF is always the local end.
- No analog FM on the hat. An analog node keeps the SHARI or URI.
- No clone of another hotspot's web UI. The features map onto **nodespot** pages.

## Decision: our own Go driver

**Decided by the owner:** the MMDVM modem driver is written natively in Go inside **nodespot**. The hotspot has no external project dependencies at runtime or build time: no DMRGateway, YSFGateway or other hotspot software parts. The only external piece is the existing software AMBE vocoder, and only cross-mode calls need it.

The reasons:

- **One binary.** It stays `CGO_ENABLED=0` and ships in the same `.deb` for arm64 and amd64.
- **Nothing extra to install or update.** No C++ toolchain, no second GPL program, no rendered `MMDVM.ini`, and no second sandboxed service.
- **Our own routing.** One state machine in the node owns slots, hang time, timeouts and TX inhibit. The DMR framing already exists in `internal/dv/dmr`, and `internal/native/radio/sa818` shows how to drive a serial port in pure Go (termios via `golang.org/x/sys/unix`).

The MMDVM firmware source and the usual hotspot host software are protocol references only: we read them to check frame layouts, and we may run them on a bench to compare captures. Neither is ever shipped or called.

## Feature parity with other hotspot software

Status: **have** means **nodespot** already has it, **M*n*** is the milestone below, **later** is planned with no milestone yet, and **never** is out of scope.

| Hotspot feature | **nodespot** status |
| --- | --- |
| DMR to BrandMeister | have (bm mode); RF side M3 (receive) and M4 (transmit, tested on the owner's hat with the Parrot) |
| DMR to TGIF | have (tgif mode); RF side M3 (receive) and M4 (transmit, tested on the owner's hat with the Parrot) |
| DMR to other Homebrew masters | have (dmr mode); RF side M3 (receive) and M4 (transmit, tested on the owner's hat with the Parrot) |
| Duplex hat, two slots | M4, tested on the owner's hat: duplex wake-up, receive, and the Parrot reply; second slot M5 |
| One network per slot (DMRGateway style) | M5 (fixed one network per slot); rewrite rules later |
| DMR talkgroup changes from the radio (group call to a TG) | have for BrandMeister, TGIF and DMR+ (see "Talkgroup changes from the radio"); tested on air with the owner's hat on BrandMeister, TGIF and DMR+ (Homebrew/DMR+): retune, linking talkgroups, and for BrandMeister also TG 4000 unlink and no retune while a network call plays; a group call from the network to a TG in the RX group list is not tested yet |
| BrandMeister Parrot (TG 9990) | have; M4 tested on air: a private call to Parrot 9990 was answered and heard on the handheld, in simplex and in duplex |
| Last heard, now calling | have; "via RF" tag M3 |
| Dashboard modem status (version, state, overflows) | M2, M6 |
| Modem detection and info | M2 |
| Host files (DMR_Hosts.txt and others) | have (Host lists) |
| Caller lookup | have |
| Station ID | have for analog; DMR carries the ID in the LC (see Regulatory) |
| Backup and restore | have; RF settings M6 |
| Hotspot backup import | later |
| Cross-mode (DMR RF to ASL, EchoLink) | M7 |
| RF to Parrot, any hat mode | have (on NXDN and P25 hats not tested on the air): the radio's frames are recorded and replayed as they came, no vocoder (see "Hat radio to Parrot") |
| DMR RF to YSF or NXDN through AMBE repack | M8 (done: see "DMR radio to a YSF or NXDN reflector") |
| YSF on RF | have: used on the air with one radio |
| NXDN on RF | have: tried on the air with one radio, both directions (see [MMDVM-NXDN.md](MMDVM-NXDN.md)) |
| P25 on RF | have: tried on the air with one radio (see [MMDVM-P25.md](MMDVM-P25.md), "Frequency error") |
| YSF, NXDN and P25 RF to every other mode | have: tried on the air with a YSF radio on DMR networks only (see "Other hats to every mode") |
| M17 on RF | later |
| D-Star on RF | off in 1.8 (see [MMDVM-DSTAR.md](MMDVM-DSTAR.md)) |
| BrandMeister static talkgroups and API | later |
| POCSAG / DAPNET | never for now |
| Nextion and OLED displays | never for now |
| Firmware flashing from the UI | never for now |
| Wires-X: linking from a YSF radio | have: used on the air with one radio (see "YSF radio: Wires-X"). The Wires-X network itself: never |
| Remote web SSH | have (Terminal, through the helper) |
| WiFi setup | have |
| Expert editors for MMDVM.ini and friends | never (there are no such files) |

## Hardware

### The owner's gear

- **Pi:** Raspberry Pi 3B+.
- **Hat:** one dual-slot (duplex) MMDVM hat. M2 read it: GET_VERSION describes it as an `MMDVM_HS` board with dual ADF7021 RF chips and a 14.7456 MHz TCXO, so it can run duplex. The description string carries no other hardware info; the board is named from that string alone.
- **Modem firmware:** 1.6.1, protocol version 1 (the 14-byte GET_STATUS layout), from a fork build dated 2023-11-15. It answered at 115200 baud on `/dev/serial0`. Upstream MMDVM_HS tops out at 1.6.0, so 1.6.1 is that fork's build. The driver supports protocols 1 and 2.
- **Radio:** Anytone AT-D868UV (DMR and analog handheld).

All of the first milestones (M1 to M6) can be tested with that set and a dummy load. The AT-D868UV needs a codeplug with a hotspot channel: the hat's frequency, a color code matching the hat, the slot (slot 2 for simplex use, either for duplex), and a receive group list with the test talkgroups and Parrot (9990). This document never records the owner's frequencies, callsign or IDs; tests use placeholders such as N0CALL and DMR ID 1234567.

### What can't be tested yet

- M17 on RF, and most of the NXDN and P25 test plans: YSF, NXDN and P25 were tried with one radio each; see [MMDVM-YSF.md](MMDVM-YSF.md), [MMDVM-NXDN.md](MMDVM-NXDN.md) and [MMDVM-P25.md](MMDVM-P25.md).
- D-Star on RF: no D-Star radio. The D-Star hat mode is written and software-tested, but the node refuses it in 1.8; see [MMDVM-DSTAR.md](MMDVM-DSTAR.md).
- A second simultaneous DMR station on the other slot: there is one handheld. M5 tests the second slot from the network side and by switching the radio between slots.
- Other hat models, the full-size MMDVM board and other Pi models.

### No-RF alternatives

- **Fake modem:** a Go implementation of the modem side of the serial protocol on a pty or pipe. It ACKs commands, reports version and status, and loops TX frames back as RX when asked. All of M1 runs on it, in CI.
- **Recorded frames:** captures of the serial stream from the real hat (RX from the AT-D868UV, TX of a Parrot reply) saved as test fixtures and replayed through the fake modem.
- **Unit vectors:** the existing `internal/dv/dmr` vectors (checked against the usual hotspot host software) cover bursts, LC, EMB, slot type and the FEC. New vectors cover the serial framing.
- **Bench reference:** an SD card with other hotspot software on the same Pi and hat, to compare what the hat does under a known-good host. Bench only.

## Where the modem fits in nodespot

### Today

`nodespot-node` has one radio and one active mode. The radio (`internal/native/radio`, interface `radio.Radio`) is analog: it captures and plays 8 kHz PCM in 20 ms `audio.Frame`s and has PTT and COS. Every mode, including the DV modes in `internal/native/mode/dv`, sends and receives PCM. The DV mode wraps a `network.Network` and runs encoder and decoder goroutines, so every DV call is decoded to PCM because the radio is analog. The engine Step runs every 20 ms with the simplex logic: COS and PTT, hang (`advanced.hangMs`), TX timeout (`advanced.txTimeoutS`), AGCs, prebuffer and the receiver priority.

### The hat as a digital radio

The hat is not PCM, so it does not fit `radio.Radio`. It gets a new interface beside it, a digital radio that carries codec frames and call headers per slot, reusing the network types:

```go
// package radio (sketch)
type DigitalRadio interface {
	Slots() int                                  // 1 simplex, 2 duplex
	Run(ctx context.Context, sink network.Sink) error // RF RX: Header, Voice, End per slot
	StartTX(h network.CallHeader) error          // h.Slot picks the slot
	WriteVoice(f network.VoiceFrame) error       // 7-byte AMBE for DMR
	EndTX(slot int) error
	Abort()                                      // stop TX now, all slots
	Status() ModemStatus                         // version, mode, flags, buffer space
	Close() error
}
```

- `network.CallHeader` (Src, SrcID, TG, Slot, Private) and `network.VoiceFrame` (Seq, Codec, Data) are already what every DV network uses, so RF and network calls look the same to the node.
- `ctl.Target` stays the tune target. An RF group call to TG *n* on slot *s* becomes `ctl.Target{TG: n, Slot: s}` for the slot's network.

### Packages

- `internal/native/radio/mmdvm`: the serial protocol (framing, commands, ACK and NAK, status polling, buffer flow control) and `DigitalRadio` for DMR. It uses `internal/dv/dmr` for bursts (`dmr.NewTX` with `MSSync: false` for a duplex downlink, `dmr.NewRX` for the handheld's uplink; BS-sourced sync for a duplex hat's downlink and MS-sourced sync for a simplex hat, or the direct mode TS1 or TS2 sync of the mode's Timeslot with `DirectSlot` 1 or 2; the uplink is always MS-sourced). The serial port reuses the sa818 approach (termios, no CGO).
- `internal/native/radio/mmdvm/fake`: the fake modem.
- `internal/native/rf`: the node's RF endpoint. It owns the slots, routes calls between the `DigitalRadio` and the modes, and runs contention, hang, timeouts and the loop guard.
- A new radio preset, `mmdvm`, next to `shari`, `uri` and `none`. With it the node builds the RF endpoint instead of the PCM radio path.

### Data flow

**Same codec (DMR RF and the bm, tgif or dmr modes).** AMBE goes straight through with no vocoder:

```
handheld -> hat -> mmdvm (burst -> 3x AMBE + LC) -> rf endpoint -> network.Network (DMRD / Rewind)
network.Network -> rf endpoint -> mmdvm (AMBE -> bursts, LC, EMB) -> hat -> handheld
```

This needs a pass-through hook in `mode/dv`: an optional interface the node prefers when the radio is digital and the codec matches. It is declared in `internal/native/mode` (`mode.FrameMode`, a `Mode` with these methods) so the RF endpoint does not depend on `mode/dv`; `*dv.Mode` implements it:

```go
type FrameMode interface {
	Mode
	FrameCodec() (network.Codec, bool) // the network's codec, once started
	SetFrames(on bool)                 // received calls as frames (RecvFrames) or decoded audio (Recv)
	SendHeader(h network.CallHeader) error
	SendFrame(f network.VoiceFrame) error
	EndFrames() error
	RecvFrames() <-chan FrameEvent // header, voice or end
}
```

The DV mode then skips its encoder and decoder goroutines and hands frames to `network.Network` (`StartTX`, `WriteVoice`, `EndTX`) and back from its `Sink`.

**Cross-mode (DMR RF and ASL, EchoLink, P25, M17).** `rf.Bridge` decodes RF AMBE to PCM with the software AMBE vocoder and feeds the mode's normal PCM path (`Send`, `Recv`). The other way, mode PCM is encoded to AMBE and sent as DMR. Without the vocoder installed there is no voice, and the UI shows the existing vocoder banner. See "DMR radio to ASL, EchoLink, P25 or M17". The other hats use the same bridge (see "Other hats to every mode").

**Repack.** YSF DN and NXDN also carry AMBE+2, so calls between them and DMR are repacked without the vocoder (`rf.Reflector`, `rf.Readdress`).

### Modes and slots

The node rule is one active mode, and it owns the radio. A simplex hat has one slot. On a duplex hat the active DMR network gets both slots (BrandMeister only on its Homebrew connection), and its targets have a timeslot; see "Both slots and the timeslot of a target". Networks are never bridged with each other.

Notes on the networks:

- The Homebrew client (`internal/dv/network/homebrew`) logs in once for both slots on a duplex hat and transmits on the slot of each call. The timeslot of a target is chosen in the input row.
- BrandMeister has two connections, chosen by the BrandMeister mode's *Connection* setting when a hat is fitted (verified on air). *Rewind* (Open DMR Terminal) is one talkgroup on one slot with an explicit subscription and no timeout. *Homebrew* is a login to the BrandMeister master on port 62031 with the SelfCare hotspot security password and the hat's details, like TGIF and DMR - Other: both slots, static talkgroups from SelfCare, and dynamic ones created by a local key-up that BrandMeister drops about 15 minutes after the last one on a duplex hotspot. Left on Automatic, a hat (simplex or duplex) uses Homebrew. Without a hat the mode always uses Rewind, because BrandMeister reserves Homebrew for repeaters and hotspots with a radio ([BrandMeister wiki: Homebrew repeater protocol](https://wiki.brandmeister.network/index.php/Homebrew_repeater_protocol)) and refuses a login with no frequencies; the DMR+ mode on a BrandMeister master with no hat shows a warning that says so. The status line counts the dynamic talkgroup down from the last local key-up. See docs/DV.md, "BrandMeister connection with an MMDVM hat".

## MMDVM serial protocol, first subset

Checked against the MMDVM and MMDVM_HS `SerialPort.cpp` and the host's `Modem.cpp`. Byte layouts and source citations are in the implementer's notes kept with the design work.

### Link

- UART at 115200 baud, 8N1, no flow control. MMDVM_HS and hats are fixed at 115200; full MMDVM repeater boards default to 460800, so the speed is a setting.
- The modem only speaks when spoken to, except for unsolicited RX data and debug messages.

### Frame layout

```
byte 0     0xE0              frame start
byte 1     length            whole frame, including these 3 bytes
byte 2     command
byte 3..   payload
```

Frames of 256 bytes or more use a long form: `E0 00 L cmd payload`, with total length L + 255 and a 4-byte header. MMDVM_HS does not support it, and DMR frames never need it.

### Commands needed first

| Command | Value | Direction | Payload |
| --- | --- | --- | --- |
| GET_VERSION | 0x00 | host to modem, reply | Reply v1 (MMDVM_HS): protocol byte 1, then the description string. Reply v2 (MMDVM): protocol byte 2, capability bytes, CPU type, 16 bytes of unique ID, then the description |
| GET_STATUS | 0x01 | host to modem, reply | Reply v1 is 14 bytes: enabled modes, current mode, flags, then free space per mode (D-Star, DMR slot 1, DMR slot 2, YSF, P25, NXDN, POCSAG, M17). Reply v2 is 20 bytes: current mode, flags (TX, ADC overflow, RX overflow, TX overflow, lockout, DAC overflow, carrier detect), then free space per mode. Space is in whole frames |
| SET_CONFIG | 0x02 | host to modem, ACK | v1 is 26 bytes, v2 is 40. Flags (RX, TX and PTT invert, debug, simplex), enabled modes, TX delay in 10 ms units, initial mode, levels, DMR color code (0 to 15), DMR delay, DC offsets, hang times. The offsets are in the implementer's notes. NAK 4 if TX delay is over 50 or the initial mode is not enabled |
| SET_MODE | 0x03 | host to modem, ACK | Mode byte: idle 0, D-Star 1, DMR 2, YSF 3, P25 4, NXDN 5, POCSAG 6, FM 10. The host does not send it at start-up; SET_CONFIG carries the initial mode, and the firmware switches to DMR itself when DMR data arrives |
| SET_FREQ | 0x04 | host to modem, ACK | 17 bytes: a reserved zero, RX and TX frequency in Hz (32-bit little endian each), RF power (0 to 255), POCSAG frequency. Hotspot boards only; the full MMDVM firmware ACKs and ignores it. MMDVM_HS range-checks it, see SET_FREQ rules below |
| DMR_DATA1 / DMR_DATA2 | 0x18 / 0x1A | both | 1 control byte plus the 33-byte burst (frame length 37). Modem to host, the control byte is 0x20 for voice sync, 1 to 5 for voice bursts B to F, and 0x40 plus the data type for data sync (terminator is 0x42). Host to modem, the firmware ignores it and the host sends 0x00. No ACK on success; NAK 5 when the FIFO is full |
| DMR_LOST1 / DMR_LOST2 | 0x19 / 0x1B | modem to host | Sync lost on that slot (after 13 lost frames); the call ended without a terminator |
| DMR_SHORTLC | 0x1C | host to modem | 9 bytes of short LC for the CACH, telling radios which slots are busy (duplex only). No ACK on success |
| DMR_START | 0x1D | host to modem | 1 byte: 1 starts the duplex TDMA downlink, 0 stops it. No ACK on success; NAK 4 if the modem is not in DMR mode |
| DMR_ABORT | 0x1E | host to modem | 1 byte slot number (1 or 2): drop that slot's queued TX. No ACK on success |
| ACK | 0x70 | modem to host | The acknowledged command byte. Sent only for SET_CONFIG, SET_MODE, SET_FREQ and calibration |
| NAK | 0x7F | modem to host | The command byte and a reason: 1 unknown command, 2 wrong state, 4 bad length or data, 5 no FIFO space, 6 duplex not supported by this build |
| DEBUG1 to DEBUG5 | 0xF1 to 0xF5 | modem to host | Text and values; logged, never parsed |

#### SET_FREQ rules (verified on a dual ADF7021 hat, firmware 1.6.1)

A SET_FREQ with a bad frequency is NAKed with reason 4 (bad length or data). The rules are in the MMDVM_HS source, `CIO::setFreq` and `CIO::checkZUMspot` in `IO.cpp` (band and ban limits in `IO.h`, payload parsing in `CSerialPort::setFreq` in `SerialPort.cpp`):

- **Bands.** In 144 to 148 MHz, 219 to 225 MHz, 420 to 475 MHz or 842 to 950 MHz, minimum inclusive, maximum exclusive. RX and TX pass if either one is in a band. The POCSAG frequency must itself be in a band.
- **Banned ranges.** 145.8 to 146.0 MHz and 435 to 438 MHz, both ends inclusive. RX, TX and the POCSAG frequency must all be outside them.
- **POCSAG field is checked, and 0 is refused.** The 17-byte form always carries it, so a host that has no POCSAG frequency must still send a valid one. **nodespot** sends TX there when `Freq.POCSAG` is 0.
- **Short form.** If the POCSAG field is omitted, the firmware uses TX as the POCSAG frequency. **nodespot** always sends the 17-byte form.
- **Duplex board.** On a dual ADF7021 duplex board (not dual band), RX or TX below 420 MHz is also refused, so only UHF works. A dual-band board takes VHF or UHF.
- **As built.** `mmdvm.SetFreq` sends TX in the POCSAG field when `Freq.POCSAG` is 0. The fake modem (`internal/native/radio/mmdvm/fake`) applies these checks by default and NAKs reason 4 like the hat (`Options.AnyFrequency` turns them off, `Options.DualBand` allows VHF); its tests use placeholder UHF frequencies outside the banned range. The node's own sanity range (`MinMMDVMFreqHz` to `MaxMMDVMFreqHz`, 100 to 1000 MHz) is still checked first. M3 added a frequency-check helper, `mmdvm.CheckFreq(rx, tx, FreqRules)` (`freqcheck.go`), which says in plain words why the firmware would NAK: a banned range, a TX frequency in no band (the POCSAG field carries TX), or, with `UHFOnly`, a frequency below 420 MHz. `mmdvm.Accepts` is the firmware's own test, and the fake modem uses it, so a grid test keeps `CheckFreq` and the fake in step. The node applies `UHFOnly` when the `duplex` setting is on (the default, for a dual-chip hat), and saving settings with a frequency the helper rejects fails with that message. A dual-chip hat set to simplex with a VHF frequency passes the check and is still NAKed by the modem; the modem card then shows the NAK with the band hint. The same rules are mirrored in `web/src/lib/mmdvm.ts` and shown in the settings form as messages only. The helper pre-checks nothing on the wire: the driver still sends what the node tells it, and a NAK of SET_FREQ is reported with the band hint.

The 33-byte DMR burst inside DMR_DATA is the same burst `internal/dv/dmr` builds and parses (`dmr.Burst`), so no new air-interface code is needed for DMR.

### Duplex slot handling

- On a duplex hat the host sends DMR_START 1 before the first TX and DMR_START 0 after the last slot goes idle plus the hang time. While started, the modem sends the TDMA downlink continuously and fills an idle slot itself with an idle data burst carrying the color code. The host never sends idle bursts. The host also stops the stream by itself after its DMR TX hang timer (4 seconds in the usual hotspot software).
- The host sends DMR_SHORTLC whenever a slot changes between idle, group and private, so radios see which slot is busy. (M1 has the command builder only; the driver sends it from M5.)
- Each slot has its own TX queue (DMR_DATA1, DMR_DATA2) and its own free-space count in GET_STATUS.
- A simplex hat (simplex flag in SET_CONFIG) uses DMR_DATA2 only, whatever the call's slot, and no DMR_START or DMR_SHORTLC. RX is also reported on DMR_DATA2, GET_STATUS shows slot 1 space as a fixed 10, and the host must send MS-sourced sync (a duplex hat takes BS-sourced).

#### Receive: duplex versus simplex (verified on the owner's hat)

The firmware decides what it reports to the host from the duplex bit of SET_CONFIG, and the two cases differ a great deal:

- **Duplex, hat not transmitting: nothing is received from a handheld.** With the duplex bit set, the main loop (`MMDVM_HS.cpp`, `loop()`) runs `CDMRIdleRX` while the hat is idle (`CIO::process()` in `IO.cpp` selects by state), and `CDMRIdleRX` (`DMRIdleRX.cpp`) reports only a data-sync CSBK wake-up that is MS-sourced and carries a matching color code. A voice call is decoded by `CDMRRX` only while the hat is transmitting its own downlink (DMR_START 1 and the TDMA stream running). So a duplex hat receives voice only after the host has answered the radio's wake-up by starting TX.
- **Simplex: `CDMRDMORX` runs all the time.** With the simplex bit (0x80 in the SET_CONFIG flags byte) the main loop runs `CDMRDMORX`, which decodes MS-sourced voice, data and terminators at any time and reports them on DMR_DATA2, slot 2 only.

Verified on the owner's dual ADF7021 hat, firmware 1.6.1, protocol 1: in duplex with the hat not transmitting, a handheld's call produced nothing on the serial port. In simplex a group call (placeholders: source 1234567, talkgroup 1) from the handheld on slot 2 reported:

- 3 voice LC headers (control byte 0x41);
- voice bursts with control 0x20 (voice sync, burst A), then 0x01 to 0x05 (bursts B to F), repeating;
- a terminator with LC (control 0x42);
- 118 bursts in 7.0 s, 60 ms apart;
- 0 DMR_LOST, 0 RX buffer overflows, and 241 of 241 GET_STATUS requests answered;
- at most 5 FEC bit errors in a burst, and the embedded LC decoded as a group call, FLCO 0, FID 0, service options 0.

That is the exact shape `internal/dv/dmr` already produces and parses, so no new air-interface code was needed. The fake modem's `PlayCall` (`fake/rx.go`) replays a call in this shape, and like the firmware it hears nothing in duplex unless the host is transmitting.

### Timing

- A DMR burst covers 30 ms of air time per slot, one burst every 60 ms per slot; a voice superframe is 6 bursts (360 ms) carrying 18 AMBE frames of 20 ms.
- The modem buffers TX. The host polls GET_STATUS every 250 ms (as the usual hotspot software does), writes at most one frame per mode every 10 ms, and only while the reported free space is above 1, counting it down per frame written until the next status reply. A full FIFO gives NAK 5. **nodespot** also subtracts the frames written after a GET_STATUS was sent from the space its reply reports, so a reply in flight cannot overstate the space.
- Network jitter is absorbed in the RF endpoint, not the modem: it waits for a short prebuffer before the header goes out and fills gaps with `dmr.SilenceAMBE`.
- The host reads continuously. The usual hotspot software waits for an ACK or NAK for up to 30 reads of 10 ms. If no status reply arrives for 2 seconds, the modem is treated as gone: close and reopen.

### Start-up sequence

1. Open the UART and drain it.
2. Wait about 2 s, then GET_VERSION, with up to 6 attempts spaced 1.5 s apart (the modem may still be booting after a reset). Record the protocol version, description and hardware info.
3. SET_FREQ (hotspot boards), then SET_CONFIG with DMR only, and nothing else (SET_CONFIG has no TX-off flag, so TX inhibit is the host's: with TX not allowed the driver never sends DMR_START or DMR data, see Regulatory): the modem starts idle and switches to DMR when the first DMR frame arrives.
4. Poll GET_STATUS.

## Routing and contention

- **One network per slot.** Each slot has at most one linked network (one mode until M5). An RF call on a slot goes only to that slot's network; a network call goes only to its slot.
- **First come, first served, RF wins ties.** If a slot is idle, the first call (RF or network) takes it. While a local station transmits on a slot, network audio for that slot is dropped, matching today's receiver priority. A network call already being transmitted is not cut by an RF key-up on the same slot (the handheld cannot hear it then anyway); the RF call is dropped and logged as busy.
- **Hang time.** After a call ends the slot stays reserved for the same source for `advanced.hangMs` (default 500 ms). A network call that starts during the RF hang (a parrot or echo reply) is not dropped: it waits for the hang to end, then goes on the air with the frames it buffered; an RF key-up in that wait takes the slot. The node's own calls (the spoken mode announcement and the switch notice) wait for the hang plus a 1 s guard (`rf.NoticeGuard`) after the radio's call, so the radio is back in receive and the hat has left receive for the slot; the hat announcement also starts with 360 ms of silence so the radio can lock on. A longer, DMR-only hang option may be added later.
- **Timeouts.** An RF call longer than `advanced.txTimeoutS` (default 180 s) is cut on the network side. A network call longer than the TX timeout is cut on RF and the slot is held off until the network call ends. Missing frames for 300 ms (the DV `DefaultTxTimeout`) end a call; DMR_LOST ends an RF call at once.
- **Loop prevention.** Calls carry a source tag (rf or net) and the source ID. Frames the node just sent to RF are never taken back from RF; a network call whose source ID matches an RF call that ended within 2 s on the same slot is dropped. Two slots are never linked to the same network target. The guard is off while the active mode is linked to a parrot (a target named like one, or "echo" on Beacon, YSF reflector 22022, or talkgroup 10 on NXDN and P25), because a parrot's reply to a DMR radio carries the radio's own ID by design, and the radio's next call after it is accepted too.
- **TX and RX priority.** On a duplex hat RX and TX run at once on different slots, and network calls on both slots go to the radio at once. On a simplex hat, RX always beats TX.
- **Two network calls at once.** On a duplex hat a network call on each slot is transmitted at the same time; each slot keeps the rules above (first come, RF wins ties, hang, timeouts) on its own, and ending one call ends only that slot. DMR_START 0 is sent only once both slots are idle and the hang time has passed.
- **No short LC.** The driver never sends DMR_SHORTLC, so the CACH does not tell radios which slots are busy. The modem fills an idle slot with its own idle burst. Radios still receive both slots.
- **Mode switching.** Selecting a mode gives it the radio (both slots on a duplex hat) and waits for the current call to end, up to the hang time, then switches. A switch from the radio (group call to a talkgroup) tunes the slot's network to that talkgroup, as hotspot users expect (see "Talkgroup changes from the radio").
- **Schedules.** Schedules work through the Linker (Connect, Disconnect, Linked), which selects a mode. A schedule has an optional `slot` (1 or 2). With a slot, it tunes and later drops only that slot; with none, the target gets the slot last used on the mode (else TS2). Two windows of the same mode on different slots do not conflict when the mode runs on both slots. Ending a window on BrandMeister (Homebrew, API key set) drops that slot quietly, with TG 4000 as the fallback. A manual change pauses or cancels the schedule as today.
- **Now calling and Last heard.** RF talkers show with a "via RF" tag and the slot (`ctl.Talk` has a `Slot` field). Network talkers keep their source. With a mode that takes the radio through the software AMBE vocoder (ASL, EchoLink, P25, M17; `rf.Bridge`), the Bridge reports the RF call as a talker of that mode (callsign, DMR ID, talkgroup, slot, "via RF") when the call starts and ends it with the call; DMR networks, YSF and NXDN (`dv.Mode`) and the Parrot (`rf.Parrot`) report it themselves, and with no mode selected the endpoint reports it as "rf".

### Talkgroup changes from the radio

A group call keyed on the hat to a talkgroup the DMR+ mode is not tuned to retunes the mode to that talkgroup first, then passes the call on, as other hotspot software does. It applies to BrandMeister, TGIF, Beacon and DMR+. On Beacon, keying TG 9 (where a hotspot radio talks) does not retune: the room stays, and the voice goes out on the room's number; keying another room's number picks that room with a short key-up (also while a call is being received; that first call is then sent in the new room), and 4000 unlinks. The retune goes through the same path as a tune from the UI (`Connect`), so the dashboard target, the status and the remembered tune (`tune.json`) change the same way, and the log has one Info line, "retuned from RF", with the from and to talkgroup. Beacon runs on timeslot 2 only, on a duplex hat too: a radio on TS1 does not reach it, and it never takes both slots.

Status: **tested on air with BrandMeister, TGIF and DMR+ (Homebrew/DMR+)** on the owner's hat. Keying TG 3100 retuned the mode, the dashboard target switched, BrandMeister did not answer "Talkgroup Blocked", and replies on that talkgroup were heard. Keying up again on the same talkgroup did not retune. A private call to Parrot 9990 was answered and did not retune. TG 4000 unlinked the mode, and the call was not passed on. A key-up while a network call was playing did not retune, and the network call kept playing. On TGIF and DMR+ masters the owner tested retuning to a talkgroup keyed on the radio and linking talkgroups on air, and both work; the TG 4000 unlink and the no-retune-during-a-network-call cases were checked on BrandMeister only and are covered by fake-network tests for the others.

On the dashboard, the station card reads "MMDVM hat" and the modem state (ready, not responding or not found) instead of "No radio". Its PTT badge is on while a network call is on the air over the hat (or the modem reports TX) and its COS badge while the hat receives an RF call from a handheld. The RF endpoint ends both with its hang time and TX timeouts. The node checks both after every 20 ms step and publishes a PTT or COS event (and an Rx event, the Dashboard shows your callsign, while an RF call is passed on to the active mode) only when the combined value changes, so the badges follow the hat live; the status reads the same values. The sound-card level rows are not shown.

- **Order on BrandMeister.** The subscription is sent before the voice header. The tune (CANCELLING, then SUBSCRIPTION) is written synchronously, before the header is queued for the encoder, and both go out on the one Rewind socket, so the master sees them in that order and answers no "Talkgroup Blocked". The node does not wait for the master's echo of the subscription (the client ignores it); there is no timer in the path.
- **TGIF and DMR+.** TGIF links a talkgroup dynamically, so the retune sets the target (and sends the usual short link burst, option `tune_kerchunk`) and the call itself carries the talkgroup. A DMR master that keeps a dynamic talkgroup for a while (DMR+) is logged in to again on a retune, as for a UI tune; the call's header waits behind that (at most 3 s) and the call's frames queue behind the header. If the login does not finish in time the call goes out anyway and may be lost. Tested on air with TGIF and DMR+: retune and linking talkgroups work. Still open, deferred for later: the sticky-talkgroup behavior on DMR+ masters, and the frame queue (about 1.28 s) being shorter than the 3 s re-login wait.
- **Tuning and disconnecting on BrandMeister (Homebrew, API key set).** When the mode is linked and you switch to another talkgroup or slot from the web app, the API or a schedule, the node first clears the old slot's dynamic talkgroups through the BrandMeister API (the same as the Talkgroups list's *Drop dynamics*; on a simplex hat the hotspot's one slot) and waits up to 10 s for the answer. When the mode runs on both slots, only the slot being retuned is dropped, and only when it is linked to another talkgroup; a tune on the other slot leaves the first one linked. It sends no TG 4000 kerchunk, so BrandMeister does not announce "not linked". Disconnect does the same drop and then forgets the target without a kerchunk; with a `slot` it drops only that slot. Pressing the list's *Drop dynamics* on a slot the node is tuned to also disconnects that slot quietly (shown as not connected, target kept for *Last* and Reconnect); a slot that is not tuned changes nothing. If the API call fails, the tune goes on and Disconnect falls back to TG 4000. Without a key, over Rewind, or with nothing linked, nothing changes. Key-ups from the radio, including TG 4000, work as before.
- **TG 4000** unlinks, as the UI's unlink does (the log says "unlinked from RF"). The call itself is not passed on, and no talker is shown. On an IPSC3 server it also unlinks while a network call is pending, before it is on the air (see [DV.md](DV.md), "IPSC3 servers"); once a network call is on the air the slot is busy and every key-up is refused, 4000 included.
- **Never a retune** for a private call (the BrandMeister Parrot, TG 9990, stays as it was, also when keyed as a group call), while a network call is playing or the slot is busy with network audio (the call then keeps the old behavior), or while the mode is not logged in yet.
- **No return timer.** The mode stays on the last talkgroup keyed. A restart comes back to it, as for a UI tune.

## Both slots and the timeslot of a target

Status: **implemented and covered by unit tests; not tested on the air yet.**

The selected mode owns the radio. There are no per-slot destinations: a slot is never sent to another network or to nothing. (An earlier development build had Radio-tab settings for that, `station.radio.mmdvm.slot1` and `slot2`. They are gone. An old config that still has the keys loads without an error, the keys are ignored, and the next save drops them.) Nothing is bridged between two networks.

### What a duplex hat gives the selected mode

- **A DMR network on a duplex hat gets both slots.** The mode is built for both slots (`mode.Env.RFBothSlots`), logs in with slots byte `3` (and the Homebrew options `rf_slots=3`, `rptc_slots=3`), and the node links one view of the connection to each slot of the hat (`rf.Share`). RF calls go out on the slot they came in on, and network calls come down on the slot they arrive on. Network to RF runs on both slots at once. RF to network is still one call at a time: the connection's `FrameMode` carries one TX, so an RF call on the other slot is refused while one is going out (`ErrSlotBusy`).
- **BrandMeister** only on its Homebrew connection. Over Rewind it has one talkgroup on one slot, so it keeps one slot.
- **TGIF and DMR - Other** (Homebrew masters) both slots on a duplex hat.
- **A mode on one slot hears the radio on either slot.** A mode that runs on one slot of a duplex hat is Beacon (TS2 only), a DMR network limited by its Timeslots setting (TS1 only or TS2 only), and YSF, NXDN, P25, M17, ASL and EchoLink (their Timeslot setting, default 2). The node links one view of the mode to each slot of the hat (`rf.ShareAny`). A radio call on either slot goes to the mode as a call on the mode's slot: the header's `Slot` is rewritten before the mode sees it, so retunes, the slot block and the Homebrew TX slot behave as for the mode's own slot. The radio's channel can be on TS1 or TS2 whatever the mode's slot. The mode carries one call at a time: while a call from one slot is going out, a call on the other slot is refused (`ErrSlotBusy`, logged as "the mode refused the RF call") and dropped, and so is an RF call while a network call is being delivered to the other slot. Network calls, announcements and the unlink notice go back to the radio on the slot it last transmitted on during this mode run (the mode's slot until it transmits; `Engine.radioLast`), reset when the mode changes. The Parrot (per call), the modes on both slots and Split are unchanged.
- **A simplex hat** has one slot, slot 2. The mode uses it, and nothing about a timeslot shows.
- **A hat mode that does not carry the selected mode's frames** (for example a YSF hat with ASL or EchoLink selected) reaches it repacked or as audio (see "Other hats to every mode"). Only the D-Star mode takes no RF calls; the modem card says "RF calls are not passed to X: it does not carry ... frames". With no mode selected, an RF call is shown as heard but not passed on.
- **Login slots byte.** As in the usual hotspot format: `3` when the network has both slots of a duplex hat, `4` otherwise.

### Keeping statics known, the wrong slot and Timeslots

- **Expiry check.** `bmExpiryStep` in `internal/native/node/bmkeep.go` runs on the same 5 second loop, on a simplex hat too (the periodic read stays duplex-only). `dv.Mode.BMExpiry` gives the expiry of the connected group talkgroup: BrandMeister's own from the last profile when it is newer than the last key-up, else 15 minutes (`dv.DynamicHold`) after the last key-up or tune; none for a static or without a known key-up. 30 seconds after it the node drops the cache and reads a fresh profile (no API key). When the read worked, the talkgroup is listed nowhere on the slot (the simplex slot on a simplex hat), the mode still targets it and nothing was keyed since, the node calls `DisconnectQuiet` under the operation lock and saves the tune as unlinked, like an RF TG 4000 unlink, with nothing sent to BrandMeister. It logs "BrandMeister: TG 91 expired on TS2; disconnected". When the mode holds a talkgroup on each slot (`dv.Mode.BMExpiries`), each slot has its own expiry, one profile read covers all slots that are due, and an expired slot is disconnected alone (`DisconnectQuietSlot`); the other slot stays linked. Otherwise it waits for the next expiry, at least a minute later; a failed read is retried after a minute.
- **Background profile read.** While BrandMeister runs over Homebrew on a duplex hat, `internal/native/node/bmkeep.go` reads the device profile (no API key needed) at start or login, every 5 minutes, and right after a successful add-static, remove-static or drop. It uses the list's cache and its rate rules (60 s cache, 10 s after an error, never more than one request a minute), and each success calls `BMFacts`. A failed read is tried again after 1 minute. Static facts are trusted for 15 minutes (`dv.StaticFactsFresh`); dynamic facts keep the 2 minute `BMFactsFresh`. Nothing runs with no hat, over Rewind or on a simplex hat.
- **Wrong slot.** When a talkgroup is static on one slot and a call or tune targets it on the other, an RF key-up is consumed (`mode.ErrCallConsumed`): no retune, nothing sent, an Info log "TG 91 is static on TS1; not sent on TS2", and `Status.Note` reads "TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1." until the next successful call or tune. The tune box, favorites, `/api/select` and `/api/connect` get `409 node_refused` with the same message (`mode.SlotBlockedError`). Unknown statics allow the call.
- **Timeslots setting** (`timeslots`: `both`, `1`, `2`; hat only; BrandMeister, TGIF, DMR). It sets `mode.Env.RFSlot`. With one slot: `GET /api/modes` lists only that slot, targets use it, the radio's calls on either slot of the hat are passed on as calls on the chosen slot (`rf.ShareAny`, see "A mode on one slot hears the radio on either slot"), and network headers on the other slot are dropped. The login stays duplex: the RPTC slots byte remains `3` and only the network `slot` option follows the chosen slot. `slot` stays the network slot for no hat or a simplex hat. With one slot chosen the mode holds one talkgroup, as before; only `both` gives a talkgroup per slot. The wrong-slot check above is made per slot: a tune on one slot is checked against the statics of the other.

### The timeslot of a target

On a mode that runs on both slots, a target (a talkgroup) has a timeslot, TS1 or TS2.

- `GET /api/modes` gives such a mode `slots: [1, 2]` and `slot`, the slot a target gets when it names none: the slot last used on that mode (from its remembered tune), else TS2. A mode on a single-slot connection has neither.
- `POST /api/select` and `POST /api/connect` take an optional `slot` (1 or 2). With none, the default slot above is used. A single-slot connection (a simplex hat, BrandMeister over Rewind, no hat) ignores `slot`, and the target keeps none.
- The slot is part of the remembered tune, so a restart and "Reconnect" come back to the same talkgroup on the same slot.
- The BrandMeister dynamic timer and its facts (docs/DV.md) are kept per talkgroup and slot, and count from the current target's slot.
- The status line names the slot when both slots are in use ("TG 91 · TS1"), and so do the talker line and Now calling.
- A talkgroup keyed on the radio retunes the mode to that talkgroup on the slot it was keyed on, as before (see "Talkgroup changes from the radio"). On a mode that runs on both slots it retunes only that slot.

### One talkgroup per slot

Status: **implemented and covered by unit tests; not tested on the air yet.**

A DMR mode (BrandMeister over Homebrew, TGIF, DMR) on a duplex hat with Timeslots set to Both, logged in, holds one group talkgroup per slot. A single-slot connection (simplex hat, Rewind, no hat, Timeslots set to one slot) and a private call keep one target, as before.

- **Tuning.** `POST /api/select` and `POST /api/connect` with a `slot` tune only that slot; the other slot keeps its talkgroup. The mode's `target` is the one tuned last; `status.slots` lists both slots, each with its `target` (absent when not linked), `state`, `detail` and `talker`.
- **Disconnect.** `POST /api/disconnect` takes an optional `{"slot": 1|2}`. With a slot only that slot is dropped (BrandMeister quiet drop through the API when a key is set, else TG 4000); with none, or `0`, both slots are dropped. On a mode with one target, a slot that is not the target's slot is refused (`409 node_refused`).
- **Remembered tune.** `tune.json` keeps the other slot's talkgroup in `slots` beside `target` (`{"target":{"id":"91","slot":1},"slots":[{"id":"3100","slot":2}]}`), so activation, a restart and Reconnect bring back both slots. Both slots' talkgroups stay remembered after a disconnect of either slot or of both (and when one slot is tuned again), and a slot you disconnected on purpose is not linked again on activation (`off`). `GET /api/modes` gives it as `lastSlots`. Files without `slots` load as before.
- **Talkers.** With a call on each slot, `status.talkers` lists both (ordered by slot) and `status.talker` is the one that started last. Last heard keeps one row per slot, and Now calling gives `calls` with both current calls.
- **Expiry.** The BrandMeister expiry check runs per slot (see "Expiry check").

In the web app the input row of such a mode has a TS1/TS2 toggle beside the target field. Favorites carry an optional slot (see docs/API.md). The dashboard's tile always shows both rows, TS1 and TS2, while the mode is active. A linked slot shows its talkgroup, its own Disconnect, expiry line and Now talking box; an unlinked slot shows "Not connected · Last: <talkgroup> · TSn" with a Reconnect that links only that slot (just "Not connected" when it has no remembered talkgroup). The Now calling bar on such a mode is always two fixed halves of equal width, TS1 left and TS2 right (stacked, TS1 on top, on a narrow screen), each showing its slot's call or "Nobody is talking", so nothing moves when a call starts or ends (each live caller's name is a button that opens the caller details sheet for that slot's call; if the talker changes while it is open the sheet keeps the clicked caller and marks it ended); and a schedule can name the slot (Timeslot in the editor). In Split timeslots the bar is the same two halves, but each half has its own mode: its source line names the mode and network ("BrandMeister · TG 91", "YSF · US-WolfDen"), it links to that timeslot's mode in the tuner, and a timeslot that runs no mode says "Nothing runs on TS2." and is not a link.

### Cross-mode

The air-format repacks (`internal/dv/xmode`, both directions, with round-trip tests) and `hostlists.LookupFile` are used by the YSF and NXDN modes on a hat of another mode; see the next sections. The `-hostlists` flag of `nodespot-node` is back for that. The per-slot options stay gone.

### DMR radio to a YSF or NXDN reflector

This section is about a DMR hat with YSF or NXDN selected; for the other hats see "Other hats to every mode". The unlink talkgroup it uses is in the DMR dial plan (see Shortcuts).

- **RF to the reflector.** A DMR group call goes to the reflector the mode is linked to (or, if it is to a number, links that reflector first, see Shortcuts). The voice is not decoded: the 49-bit AMBE+2 frames of the DMR call go to the YSF or NXDN client as they are (the modem driver and the clients do the air-format repack, `xmode` maps the call header). The caller is named by callsign, looked up from the DMR ID.
- **Reflector to the radio.** Reflector calls reach the radio as DMR group calls on the mode's slot: slot 2 by default (the one slot of a simplex hat), from the caller's DMR ID when the user list knows the callsign, else the station's, on the linked reflector's number as the talkgroup (YSF or NXDN reflector 12345 is TG 12345), whether it was linked from the radio or the web app and from the first call. A reflector with no number of its own, or a number of 0 or over 24 bits, is heard on TG 99 (`mode.FallbackTG`) and the log says so.
- **Shortcuts.** There is no dial prefix. A group call to a number of up to five digits links that reflector (found in the downloaded host lists) and talks on it, so TG 12345 links reflector 12345 and TG 10 is reflector 10; if it is already linked the call just talks. A number that is not in the list, or is 0, is refused and logged, and the call is not passed on. A private call to the unlink talkgroup (default 4000) unlinks; a group call to 4000 is reflector 4000. A group call to the talk-through talkgroup (7 by default, set in the dial plan) talks on whatever reflector is linked now, whether linked from the radio or the web app, and never relinks; with nothing linked it is not passed on and the log says why. With none linked, a private call to the unlink talkgroup does nothing and the log says to link one. The unlink talkgroup is set in the node-wide DMR dial plan, not per mode (see DMR dial plan below).
- **Not routed.** Other private calls and the echo test (TG 9990) are logged and dropped, except a private call to a mode code, which switches modes (see DMR dial plan below), and a private call to the unlink talkgroup.
- **Not repacked.** Frames that are not AMBE+2 cannot be repacked without a vocoder, and no per-frame vocoder path exists: a YSF Voice FR call carries IMBE, so it is skipped with a log line ("not AMBE+2"), and a reflector call with no AMBE+2 frame never reaches the radio. YSF DN (V/D mode 2) and NXDN calls are AMBE+2 and pass.
- **Status.** The Modes card says "Radio: DMR, repacked" under YSF and NXDN (`ModeInfo.radio`). The "RF call not passed on: ... is selected but cannot carry it" refusal no longer applies to them.
- **Slot.** On a duplex hat a call keyed on either slot is passed on as a call on the mode's slot (see "A mode on one slot hears the radio on either slot").

### DMR dial plan

A sound-chip radio uses the same codes as DTMF (`*` then the code): see "Switching modes and dialing by DTMF" in docs/NATIVE_NODE.md.

One plan for the whole node, in Settings > Radio > Dial plan, in the "DMR dial plan" card. The card shows when the hat runs DMR, and as "Wires-X dial plan" when it runs YSF. It replaces the per-mode dial prefix and unlink talkgroup settings; the dial prefix no longer exists. Saving applies at once: the active mode uses the new numbers without a restart.

- **Unlink talkgroup.** One for every mode (default 4000). In YSF, NXDN, P25, M17, ASL and EchoLink a private call to it unlinks the active mode's target (a group call to it is an ordinary number). In BrandMeister, TGIF and DMR+ a group call or a private call to it unlinks. BrandMeister, TGIF and DMR+ always use 4000 for this.
- **Talk-through talkgroup.** One for every mode (default 7, 0 is off). In YSF, NXDN, P25, M17, ASL and EchoLink a group call to it talks on whatever is linked now, whether it was linked from the radio or the web app, and never relinks, so you can link from the web app and talk from any radio channel whatever its talkgroup. With nothing linked the call is not passed on and the log says so. Every other group call still dials its number, and with the talk-through talkgroup off (0) TG 7 is an ordinary number (reflector 7, node 7). In BrandMeister, TGIF and DMR+ it has no special meaning: a group call to it tunes that talkgroup like any other. Network calls to the radio still arrive on the linked target's number. It cannot equal the unlink talkgroup or the echo test (9990).
- **Mode code.** One private-call number per mode. The defaults:

  | Mode | Code | Most digits | Example group call |
  | --- | --- | --- | --- |
  | BrandMeister | 9001 | not dialed | |
  | TGIF | 9002 | not dialed | |
  | DMR+ | 9003 | not dialed | |
  | YSF | 9004 | 5 | TG 12345 links reflector 12345 |
  | NXDN | 9005 | 5 | TG 12345 links reflector 12345 |
  | P25 | 9006 | 5 | TG 12345 links talkgroup 12345 |
  | M17 | 9007 | 5 | TG 12302 links reflector 123, module 02 (B) |
  | ASL | 9008 | 6 | TG 123456 links node 123456 |
  | EchoLink | 9009 | 6 | TG 123456 links node 123456 |
  | Beacon | 9010 | not dialed | |
  | Parrot | 9999 | not dialed | |

  The Parrot's code is 9999 (9990 stays BrandMeister's echo test and is never a mode code). New DMR+ connections start at 9011. A saved plan that still holds the old Parrot code 9010 loads with the new default.

  The card shows the same hint on each row. An empty box means the default.
- **Validation.** Saving is refused, with the message on the row it belongs to, when: a code is not 1 to 16777215, two modes have the same code, or a code is 9990 (the echo test) or equals the unlink talkgroup; the unlink talkgroup is not 1 to 16777215, is 9990, or equals a code; the talk-through talkgroup is above 16777215, is 9990, or equals the unlink talkgroup (0 is allowed: it is off); or an ID in the switch list is not 1 to 16777215. A number to dial is checked when it is dialed, not when the plan is saved.
- **Switching modes by private call.** With "Switch modes from the radio" on (the default) and a DMR hat, a DMR private call to a mode's code makes that mode the active one, the same as a tap on the mode in the row in the web app (the mode connects to the target it remembers, unless it was disconnected on purpose). The call is read at its header and goes no further: it is not passed to the active mode or to any network, and the rest of the call is swallowed. The log says `rf: mode switch to <mode> by <id>`. A mode that is already active is left alone and only confirmed.
- **Who may switch.** The station's own DMR ID and the IDs in "Also allowed to switch". A code call from any other ID is dropped and logged as `rf: mode switch refused for ID <id>: not allowed`. With the switch off, a private call to a code is handled like any other private call.
- **Confirmation.** The node answers with a short silent private call from the code to the caller's ID, on the slot the caller used, so the radio shows the code. If that slot is busy for a few seconds the confirmation is skipped.
- **Spoken mode name.** With "Announce mode changes" on (the default), the node says the new mode's name on the air after a switch from a radio (a private call here, DTMF on a sound-chip radio) or by a schedule. a tap on the mode in the row in the web app and other API switches say nothing. A switch from the radio is answered by a private call from the code to the caller, on the caller's slot, with the spoken name in place of the silence, so the radio hears the mode. A schedule switch goes out on the mode's Timeslot as a group call to the talkgroup the mode is linked to (from the station's DMR ID), or, for a mode with no talkgroup, as a private call from the code to the station's DMR ID. The clip goes through the software AMBE vocoder; if that fails, a switch from the radio gets the silent confirmation instead. It waits up to 5 seconds for the slot to be free and is skipped, with a log line, if it is not: it never cuts into a call. Link announcements ("linked to talkgroup 9 1", "unlinked") are for analog radios only: on a hat they never play, not after a group call to a number, a talkgroup call, the unlink talkgroup, a mode switch or a schedule, because the radio's display shows the talkgroup. Only the mode name is spoken. Nothing is said when the mode did not change, when the switch failed, or at startup. On a YSF, NXDN or P25 hat it is not said. The clips are built in; to use your own, put raw s16le, 8000 Hz, mono files named like the built-in ones in `/etc/nodespot/prompts/` (see `internal/native/prompts/README.md`); the link words are in `/etc/nodespot/prompts/words/` (see `words/README.md` there).
- **Untouched.** Group calls (a group call to a code number is an ordinary number to dial), the echo test (a private call to 9990) and every other private call are handled as described for each mode. A schedule window that changes the mode still wins: at its next start it makes its own mode active.
- **Migration.** A node.json from an earlier build kept `dmr_dial_prefix` and `dmr_unlink_tg` in the settings of each mode, and the dial plan kept `prefixes`. When the config loads, the prefixes are dropped (the dial prefix is gone: numbers are now dialed directly, so a radio that dialed 712345 now dials 12345) and the old keys are removed from the file at the next save. The unlink talkgroup is the first value that differs from 4000, going through the modes in alphabetical order of their names, and that the plan accepts. A node that had different unlink talkgroups for different modes now has one for all.
- **node.json.** `dialPlan` at the top level: `modeSwitch` (bool, default true), `announce` (bool, default true: the spoken mode name), `switchIds` (list of DMR IDs), `unlinkTg`, `talkTg` (default 7, 0 is off; a plan saved without it has 7) and `codes` (by mode name: `bm`, `tgif`, `dmr`, `ysf`, `nxdn`, `p25`, `m17`, `allstar`, `echolink`, `echotest`). Values that equal the defaults are not saved; a saved `prefixes` is ignored. See [API.md](API.md) for `GET`/`PUT /api/dialplan`.

### Hat radio to Parrot

This applies when Parrot is the active mode, whatever mode the hat runs. It is described for DMR; the other hat modes are below. The Parrot needs no vocoder on a hat: `rf.Parrot` records the radio's call as it arrives, the DMR AMBE frames in order, and after the call ends and the playback delay has passed it plays the same frames back as a DMR call at the frame rate (one frame per 20 ms).

- **Where it plays.** On the talkgroup and slot the radio used (on a duplex hat the slot the call came in on). The playback comes from the node's own DMR ID, the ID it uses for network calls it transmits on the hat (the radio's ID when the station has none). The Parrot is exempt from the endpoint's loop guard, so the station ID may be the radio's own, and a key-up right after the playback is accepted.
- **Limits.** The Parrot's own: a recording is at most 60 s (3000 frames; the rest of a longer call is not recorded), and the playback starts after its *Playback delay* setting (default 1000 ms).
- **No codec choice.** The frames are replayed byte for byte, and the tile says so with the hat's mode, for example "DMR (passthrough)". The Parrot's codec setting is for analog radios only: one that is saved is kept but not used on a hat.
- **Key-up during playback.** A key-up while the playback runs is ignored: the call is not recorded and the playback goes on. A key-up while the recording waits for its delay replaces it, as with an analog radio.
- **Now talking and status.** While the radio talks to the Parrot, the Now talking panel shows the radio's talker, as for any RF call. During the playback it shows a network talker named Parrot (callsign PARROT). The Parrot's status line reads "recording…", then "recorded N s", then "playing back", then "talk to hear yourself", the same phrases as the analog Parrot.
- **YSF, NXDN and P25 hats.** The same Parrot takes that hat's own frames (AMBE on YSF and NXDN, IMBE on P25) and replays them as a call of that hat, from the station's callsign (YSF), NXDN ID (NXDN) or DMR ID (P25). The browser's push-to-talk to the Parrot is coded for the radio with the AMBE vocoder on DMR, YSF and NXDN and by the node itself on P25.
- **Modes card.** It says "Radio: DMR" (the hat's mode), shows no "RF calls not passed" badge, and never asks for the vocoder.

### DMR radio to ASL, EchoLink, P25 or M17

This section is about a DMR hat with ASL (native IAX2), EchoLink (the native client, not through ASL), P25 or M17 selected; for the other hats see "Other hats to every mode". These modes carry audio, not DMR frames, so the call goes through the software AMBE vocoder (`rf.Bridge`, one client shared by the bridges, at the Advanced vocoder address). Install the vocoder from the mode's settings popup the same way as for YSF on an analog radio.

- **RF to the mode.** A DMR group call goes to what the mode is linked to (a group call to a number links that target first; a group call to the talk-through talkgroup, 7 by default, only talks on what is linked now). The radio's AMBE+2 frames are decoded to 8 kHz audio and sent to the mode paced at one frame per 20 ms; the end of the call ends the transmission.
- **Mode to the radio.** The mode's audio is encoded to AMBE+2 and sent as a DMR group call on the mode's slot (slot 2 of a duplex hat unless the mode's Timeslot says 1, the one slot of a simplex hat; the radio's calls on the other slot are heard too, as for YSF and NXDN), from the caller's DMR ID when the user list knows the callsign, else the station's, on the linked target's number as the talkgroup (ASL or EchoLink node number, P25 talkgroup, M17 keypad code and module, as in the table below), whether it was linked from the radio or the web app and from the first call; a target with no number, or one that is 0 or over 24 bits, is heard on TG 99 and logged. A call from the mode starts with its first audio frame and ends after a short gap.
- **Quality.** ASL and EchoLink pass the audio through one vocoder pair (the Modes card says "Radio: DMR, via vocoder"). P25 and M17 code the audio again inside the mode (IMBE and Codec2), so the call goes AMBE, audio, IMBE or Codec2 and back: two vocoders, and the Modes card says "Radio: DMR, transcoded" with a warning, "A DMR radio reaches P25 through two vocoders, which loses audio quality. Use a P25 radio for the best audio." (M17 the same, with an M17 radio). The path is allowed but discouraged; use a P25 or M17 radio on a hat of that mode for the best audio.
- **Shortcuts.** There is no prefix. A group call to a number links that target and talks on it (already linked: it just talks). A group call to the talk-through talkgroup (default 7, see DMR dial plan below) never links: it talks on whatever is linked now, from the radio or the web app, and with nothing linked it is not passed on. The unlink talkgroup comes from the node-wide DMR dial plan (see DMR dial plan below) and only a private call to it unlinks. The number has a width limit per mode:

  | Mode | Number | Example group call | Links |
  | --- | --- | --- | --- |
  | ASL | node number, up to 6 digits (4 or more) | TG 1999 | node 1999 |
  | EchoLink | node number, up to 6 digits | TG 123456 | node 123456 |
  | P25 | talkgroup, up to 5 digits | TG 10100 | talkgroup 10100 |
  | M17 | reflector code (3 digits; letters dial as phone-keypad digits) and module (2 digits, 01 is A to 26 is Z) | TG 12302 | M17-123 module B |

  A P25 or M17 target takes its address from the mode's reflector list or the downloaded host lists (an M17 reflector is looked up by its name without the module). Each letter of an M17 reflector's name dials as its phone-keypad digit (ABC is 2, DEF 3, GHI 4, JKL 5, MNO 6, PQRS 7, TUV 8, WXYZ 9), so M17-XOR module B is 96702; the code is matched against the known reflector names, and when two share a code (M17-ABC and M17-BAC are both 222) the node says so, logs both names and links neither (see KNOWN_ISSUES.md). A P25 talkgroup above 65535, a number of 0 or with more digits than the mode takes, an M17 module outside 01 to 26 (so 4000 cannot be dialed in M17) and an ASL number under 1000 are refused: the log says why and the call is not passed on. With nothing linked, a private call to the unlink talkgroup does nothing.
- **Not routed.** Other private calls and the echo test (TG 9990) are logged and dropped, except a private call to a mode code, which switches modes (see DMR dial plan below).
- **Limits.** An ASL node of seven digits cannot be dialed: link it in the web app or from a favorite. The vocoder frame goes through one request each way per 20 ms, so a slow or missing vocoder gives silence for a frame that fails in the middle of a call, logged once and then every hundredth failure. When the vocoder fails on the first frames of a call from the mode, the call is not keyed on the radio and the log says the software AMBE vocoder is not answering. Only one slot is linked on a duplex hat, so a call keyed on slot 1 is not passed on.

### Other hats to every mode

Tried on the air: DMR networks from a YSF hat. From NXDN and P25 hats, the other modes were not. A YSF, NXDN or P25 hat reaches every mode except D-Star, the same two ways as a DMR hat: repacked when the voice frames are the same, as audio when they are not. The Modes card shows which ("YSF, repacked", "YSF, via vocoder", "YSF, transcoded").

| Mode | YSF hat | NXDN hat | P25 hat |
|---|---|---|---|
| DMR networks | repacked | repacked | transcoded, needs the AMBE vocoder |
| YSF | as is | repacked | transcoded, needs the AMBE vocoder |
| NXDN | repacked | as is | transcoded, needs the AMBE vocoder |
| P25 | transcoded, needs the AMBE vocoder | transcoded, needs the AMBE vocoder | as is |
| M17 | transcoded, needs the AMBE vocoder | transcoded, needs the AMBE vocoder | transcoded |
| ASL, EchoLink | audio, needs the AMBE vocoder | audio, needs the AMBE vocoder | audio |
| D-Star | no | no | no |

- **Quality.** A transcoded call passes two vocoders and loses some quality. P25's own coder is built into the node, so a P25 hat needs the AMBE vocoder only for the modes that use AMBE.
- **YSF radio.** It sends no talkgroup, so it talks on what is linked. It links with Wires-X: see the next section.
- **NXDN and P25 radios.** They dial with a group call, as a DMR radio does in the two sections above, and with the same talk-through (7) and unlink (4000) talkgroups; a change of these numbers in the DMR dial plan counts here too. A group call to the unlink talkgroup unlinks as well, because not every radio can make a private call to a number. One exception: an NXDN radio's calls on a DMR network go out as dialed, these two numbers included, and the node links nothing.
- **Large talkgroups.** NXDN and P25 talkgroups end at 65535. A call on a larger one reaches the radio on the talk-through talkgroup, and an answer on that goes to the talkgroup tuned now.
- **Who is calling.** The network gets the DMR ID of the radio's callsign, or the node's own. The radio gets the caller's callsign (YSF) or ID (NXDN, P25), or the node's when the caller's is not known. An NXDN ID is never sent as a DMR ID, nor the other way round.
- **Switching modes from the radio** works on a DMR hat (a private call to a code) and on a YSF hat (Wires-X), not on NXDN and P25 hats.

### YSF radio: not linked

A YSF radio does not say where its call is to go, so with nothing linked its transmission goes nowhere. The node then does what it does on an analog radio:

- While you transmit, the Dashboard tile turns amber and says "Not linked, transmission was not sent" (`rxNotLinked` in the status, the `notlinked` event).
- After you unkey, the node says the same sentence on the air, about 1.5 seconds later (the hang time plus the 1 s guard). The caller's callsign is `NOT LINKED`, which the radio may show. It needs the vocoder.

It is not said after a transmission shorter than a second or after a Wires-X command, when something was linked or the radio keyed up again in the meantime, or with "Announce mode changes" off. After three in a row it stays silent until a transmission goes through or none went nowhere for a minute. On DMR, NXDN and P25 hats there is no such notice.

### YSF radio: Wires-X

A YSF radio has no talkgroup to dial with; it links with its Wires-X menu, and on a YSF hat the node answers it (used on the air with one radio; written after YSFGateway and the open DM-32 firmware). Room numbers have five digits. Connecting to one does, in this order:

- **A mode's code** (`09001` BrandMeister, `09004` YSF and so on, the same codes as in the DMR dial plan) makes that mode the active one. Only a radio with the station's callsign, or the callsign of a DMR ID in "Also allowed to switch", may do this: YSF sends a callsign, not an ID, so the callsign is looked up in the RadioID list. A code from any other radio is refused, and the log says so. With "Switch modes from the radio" off a code is a room like any other.
- **The unlink talkgroup** (`04000`) unlinks, as Disconnect does.
- **Any other number** links it in the active mode, for any radio: a YSF or NXDN reflector, a P25 or DMR network talkgroup, an ASL or EchoLink node, an M17 reflector and module by keypad digits. The talk-through talkgroup means nothing here: `00007` is YSF reflector 7.

**Rooms and Search.** The radio's list has the favorites of the active mode, then the codes of the modes that are set up (only for a radio that may switch), then the mode's own reflectors and its downloaded list. A list ends at 999 rooms; Search looks through all of it, by name, description or number.

**Favorites with long numbers.** A favorite over 99999, or one whose number is a code or the unlink talkgroup, gets a room number of its own: 80000 plus its last four digits (talkgroup 310997 is `80997`), or the next free one when two share them. The room's description shows the real talkgroup. Adding or removing a favorite can move the number of another only when they share the last four digits. Other targets over 99999 can only be linked in the web app; Find node then shows the mode's code with the talkgroup as the name.

**Answers.** The node answers about a second after the command. A refused or failed link is answered as refused. A link that is not up after about 4 seconds is not answered; the radio then asks the node what it is linked to (Find node), and gets the room once the link is up. Nothing is spoken after a switch by Wires-X.

The settings are in the "Wires-X dial plan" card in Settings > Radio > Dial plan, and are the same as those of the DMR dial plan. The node reads the favorites from `/var/lib/nodespot/favorites.json`, a copy the web app writes (`-favorites` of `nodespot-node`).

## Pi setup

The installer and the helper do the root work. `nodespot-node` stays a sandboxed user service.

### UART on the Pi 3B+

The 3B+ has two UARTs: the full PL011 and the mini UART, whose baud rate follows the core clock. By default Bluetooth has the PL011 and the GPIO pins get the mini UART, which is unreliable for the modem. The hat needs the PL011 on GPIO 14 and 15.

- `enable_uart=1` in `config.txt`.
- `dtoverlay=disable-bt` (current Raspberry Pi OS; older guides, MMDVM_HS's among them, call it `pi3-disable-bt`) to give the PL011 to the GPIO pins and turn Bluetooth off, or `dtoverlay=miniuart-bt` to keep Bluetooth on the mini UART. `rf-prepare` sets `disable-bt` and accepts either.
- Raspberry Pi 5: the header UART is `/dev/ttyAMA0` (`serial0` is the debug UART there), and it needs `dtparam=uart0=on` instead of `enable_uart=1` and `disable-bt`. With the serial port unset the node opens `/dev/ttyAMA0` on a Pi 5, and `rf-prepare` and `rf-device-check` use the same rules as the SA818 PiHat setup. The boot-file edits of `rf-prepare`, `i2c-prepare` and `sa818-serial-prepare` share one code path (`internal/helper/sys_bootcfg.go`), including the `.nodespot-orig` backup.
- `systemctl disable serial-getty@ttyAMA0.service` so no login prompt runs on the port, and `systemctl disable bluetooth.service` (and `hciuart` where present) when Bluetooth is off.
- Remove `console=serial0,115200` from `cmdline.txt` so the kernel console does not talk to the modem.
- A reboot is needed. The UI says so and offers it.
- Then `/dev/serial0` links to `/dev/ttyAMA0` (to verify on the current Raspberry Pi OS).

### Device access

- A udev rule in `packaging/udev/60-nodespot-node.rules` gives `ttyAMA0` group `nodespot-node`.
- `nodespot-node.service` gets `DeviceAllow=char-ttyAMA rw` (major name to verify; some kernels name the PL011 under `ttyS` or another class). Today it allows `char-alsa`, `char-hidraw` and `char-ttyUSB`. USB hats and boards (for example an MMDVM on a USB serial adapter) are already covered by `char-ttyUSB`, plus `char-ttyACM` for STM32 USB boards.

### GPIO reset

Many hats wire the STM32 boot and reset pins to Pi GPIO. The MMDVM_HS flash scripts use GPIO 20 for boot and GPIO 21 for reset on the MMDVM_HS hats and dual hat; other boards differ (for example 200 and 3 on one hotspot, 66 and 67 on another), so the pins are a per-board setting. A helper op pulses reset to recover a stuck modem. The node never touches GPIO itself.

### Firmware

- Detection only: GET_VERSION gives the protocol version, the firmware version and the board description, shown in Settings > Radio > Channel.
- No flashing in **nodespot** for now. If the firmware is too old for the driver, the UI says which minimum is needed. Flashing could come later as a helper op that runs a vendor image through the STM32 serial bootloader, never by default.

### Helper ops

| Op | Does |
| --- | --- |
| `rf-prepare` | Edits `config.txt` and `cmdline.txt` as above, disables `hciuart`, reports whether a reboot is needed. Idempotent. Refuses on non-Pi hardware |
| `rf-device-check` | Reports the UART state, the overlay, whether the console is on it and the device permissions |
| `rf-reset` | Pulses the modem reset GPIO for the chosen board |

The installer does not run `rf-prepare` on its own; the user picks the `mmdvm` preset and the UI asks. The Pi 3B+ runs 64-bit Raspberry Pi OS, which `install.sh` already requires.

## Config and UI

### Settings

All RF settings live in `node.json` under `station.radio` when the preset is `mmdvm`:

| Setting | Notes |
| --- | --- |
| Preset `mmdvm` and the serial port | `/dev/serial0` by default |
| RX and TX frequency | Validated against the band table (see Regulatory) |
| Receive offset | One per hat mode, in Hz, for the frequency error between hat and radio (see "Calibrate"). There is no TX offset: the hat transmits on the TX frequency |
| RX and TX level, TX invert | `rxLevel`, `txLevel` (default 50), `txInvert` (default on); in `node.json`, kept by the settings page. TX delay is fixed at 100 ms |
| RF power | `rfPower`, default 100 (a common hotspot default): set a low value before the first test |
| Duplex | From the board, overridable |
| Color code | 0 to 15, default 1 |
| Timeslot of a mode | The mode's own `slot` setting (default 2); see "Timeslot of a mode on the hat" below |
| Slots | Default slot for simplex use and mode selection |
| DMR ID and ESSID | DMR ID from Station; the station ESSID (two digits, 01 to 99) makes the hotspot ID; it is in Settings > Station > Callsign and ID |
| Network per slot | M5: which mode and target each slot links to |
| Transmit | No switch: a DMR hat transmits once callsign, DMR ID and frequencies are set and `rfPower` is above 0; `txHold` pauses it after a restore; see Regulatory |
| Radio volume | `voiceLevelDb`, -24 to 0 dB, default 0; on Settings > Sound > Levels; see below |
| Outgoing level | `outLevelDb`, -12 to +6 dB in 0.5 steps, default 0; on the Radio level check card; set by the guided test or by hand; see below |
| Source ID on the air for non-DMR callers | `station.fallbackId` (`station` or `zero`, default `station`; not in `radio.mmdvm`); DMR hat only; the source ID a caller with no DMR ID carries to the radio; Settings > Radio, MMDVM card |
| CW ID on the hat | `cwId`, off by default; applied live. The modem sends `station.callsign` (upper case; letters, digits and `/`) in Morse with SEND_CWID (0x0A), as Pi-Star's CW Id does. An ID is owed after each hat transmission and sent within the station ID interval (`station.id.intervalS`, 10 minutes when unset), at the first quiet moment in the last part of the interval (the tail window), or at the first quiet moment after the deadline passed while busy, and once more after activity ends. It never cuts into a call and is not sent while the hat transmits, receives from the radio or is in the hang. Only when the hat transmits at all (a DMR hat with frequencies set, RF power above 0, no restore hold). It does not follow the analog "Identify the station" switch. The modem only takes it when idle, so a simplex hat is put idle for the ID and back into its mode afterwards; a call that arrives meanwhile waits and goes out when the modem is back (status 98, "cw", is not an error). The log has `mmdvm: CW ID sent` (reason deadline, tail or end), and a warning if the modem refuses it. A DMR radio does not decode CW. The tone's level is `cwIdLevel` (0 to 100 percent, default 50; unset takes 50 and 0 is a real setting, silent), sent in SET_CONFIG, so saving a change reopens the modem (the on/off switch does not). The settings page shows "CW ID level" while the switch is on. |
| Gap between calls | `callGapMs`, 0 to 2000 ms in steps of 50, default 300; under Advanced timing; applied live; see "Pacing and order" below |
| Radio delay | `radioDelayMs`, 0 to 3000 ms in steps of 50, default 500; under Advanced timing; applied live; see "Pacing and order" below |

#### Hat details in the Homebrew login

TGIF and DMR - Other tell the master about the hat in the login config packet: the configured RX and TX frequency (without the offsets; a simplex hat sends its one frequency twice), the color code and, when `rfPower` is set, the power as 0 to 99 percent. Without a hat nothing is sent and the fields stay 0. A master that validates these (BrandMeister refuses an empty packet with MSTNAK) then accepts the login; if it still refuses, the card names the step ("master refused the hotspot details"). See docs/DV.md.

#### Timeslot of a mode on the hat

The Timeslot setting (`slot`, 1 or 2, default 2: the hotspot convention) says which slot a DMR radio uses for a mode. TGIF and DMR+ already had it. It is now also an advanced, hat-only setting of YSF, NXDN, ASL, EchoLink, P25, M17 and Parrot, which a DMR radio reaches through the hat (it matters only while the hat runs DMR: the other hat modes have one channel). BrandMeister has no such setting and uses TS2.

- **Duplex hat.** The reflector (YSF, NXDN) and the bridged modes (ASL, EchoLink, P25, M17) are linked to the mode's Timeslot: set the radio channel to that slot. The DMR networks keep their own slot logic (both slots, or the one the Timeslots setting names), and Parrot answers on the slot each call came in on.
- **Simplex hat.** The hat has one slot and its sync pattern is the only thing that says which timeslot a call is on. Calls were sent with the MS-sourced sync, which has none, so most radios showed TS1. They are now sent with the direct mode (TDMA) sync of the active mode's Timeslot (ETSI TS 102 361-1, sync patterns table): TS2 by default, TS1 when the mode's Timeslot is 1. The TS voice sync goes on the first burst of each superframe and the TS data sync on the voice headers and terminator; this holds for every mode, BrandMeister, TGIF and DMR+ included. The slot is pushed to the modem each time a mode is selected or its settings are saved, and applies from the next call; no restart is needed. A duplex hat is not affected (it keeps the BS sync).
- **Receive.** The receiver accepts the BS, MS and direct mode syncs alike, so what the hat hears does not depend on the setting. On a simplex hat the status, Now calling and Last heard keep showing the hat's one slot (2); the Timeslot only changes what is on the air.

#### Radio volume

Some handhelds are too loud on what the hat sends them, even at their lowest volume. The radio volume (`voiceLevelDb`, "Radio volume (all modes)" at the top of Network on your radio on Settings > Sound > Levels, saved when you let go of the slider) lowers everything the hat sends to your radio, in every mode, including the calls of AllStar, EchoLink, P25 and M17: 0 dB (the default) sends them as received, and the steps go down to -24 dB. It is shown on a DMR or P25 hat; a YSF or NXDN hat does not apply it. On a P25 hat it rewrites the gain index of each IMBE frame. A change applies at once, even to a call in progress. It is the one knob: set your radio's own volume to about half, then set this once so it sounds right. Every mode is leveled to the same point (the leveler's target loudness, -38 dBov at your radio by default), so no other adjustment is needed. The row of the transcoded modes below it is only a small trim around that point.

Stations on the networks also differ a lot in loudness. The leveler (`levelerOn`, a switch under Network on your radio, in the DMR, YSF, NXDN row of Settings > Sound > Levels, on by default) evens them out on DMR (BrandMeister, TGIF and DMR+), on a YSF, NXDN or P25 hat and, on a DMR hat, for the calls of the YSF or NXDN reflector you listen to. It is one slow level follower plus a fast limiter, and nothing else. It needs the software AMBE vocoder: without it the leveler is off (the node checks at startup, at every settings change and every minute while it is missing; `hat.vocoderMissing`), and the switch is disabled with "Needs the software vocoder." A P25 hat is the exception: the node decodes P25 itself, so the leveler works there without the vocoder. With the leveler off, network calls go to the radio untouched: no speech gate, hold, limiter or silence dropping.

**The target loudness.** The level the leveler brings each call to is `levelerTargetDb` ("Target loudness", the slider under the leveler switch): a whole number from -44 to -30 dBov, -38 by default, and left out of the config at the default. It applies live, from the next call. The follower, the limiter's reference before it has its own, the start of a held call and the start of a remembered station all use it. A higher target means more boost for quiet stations and harder limiting of loud ones, since the limiter cuts what stands out above the call's own level and a call raised further has more to cut near the top of the codec's gain table. The radio level check's target for your own transmissions stays at -38 dBov whatever this is set to; the two are separate settings in the code (`HatCheckTargetDb` and `levelerTargetDb`) and on the page. Play sample (next to the slider) and the guided Listen test (docs/MANUAL.md, Guided test) send a sample voice to the radio, brought to this target and lowered by the radio volume, so you hear what a leveled call sounds like before you keep a setting.

**The follower.** The node decodes a copy of each call and measures the call's active speech (the ITU-T P.56 reading, silence excluded) over a sliding window of about 2 s of speech. The wanted correction is the target loudness minus that level, limited to 24 dB down and 6 dB up, and never a boost for a call below -50 dBov (a kerchunk, an open mic or noise). The meter publishes it to the radio side through a small mutex-protected cell that the radio side polls without ever waiting, and the radio side moves the applied correction toward it at 0.12 dB per 20 ms frame (6 dB per second), so the level glides instead of stepping. With under half a second of speech the correction stays where the call started. When the vocoder is missing or failing, or the meter falls behind and loses frames of the call, there is no fallback: the leveler stops for that call and changes nothing. The call keeps the gain it already had (a remembered station's level, else 0 dB for a new station), the limiter stops too, and nothing from the call is saved to the memory. The node logs a warning (`hat leveler: vocoder failed, call not leveled`, with `slot`, `src` and `reason`) and the hat card shows "Leveler: the vocoder failed, the last call was not leveled" (`hat.levelerError`, see docs/API.md) until a later call is leveled, or for 10 minutes. The gain index never sets a level; it is only the speech gate below and the limiter's reference.

**The limiter.** A loud word cannot wait for the slow follower, so the radio side also checks every frame against the call's running speech level from the gain index (the median of the last 100 speech frames; before about 10 frames, the level implied by the starting correction and the target loudness). A frame more than 6 dB above it is cut by the excess, up to 18 dB, with no latency; the cut is released over about 15 frames (0.3 s). The limiter works on every frame that is played, including the frames released from a hold, and Bridge calls are not leveled. The final per-frame gain is the follower's correction plus the limiter's cut, limited to the range the modem driver accepts (-24 dB to +6 dB).

**How a call starts.** Every leveled call passes a speech gate first: frames before the first one whose gain-index level is over the speech floor (the gain index's own speech test, which reads only that frame's bits, so it adds no delay) are dropped, so the radio keys on the first word instead of on the caller's leading silence. At the end of the call, silent frames after the last word are dropped too; pauses inside the speech are never shortened. A call with no speech at all never keys the radio; it is listed in Last heard as "no audio". A station the memory (below) knows starts at its remembered level, from its first word, and is not held. A station it does not know is held: from the first speech frame the speech is queued until the node has decoded about 1 s of it, with no time limit, and then plays from its first frame at the follower's level, with no ramp, so the call plays later by the time it was held. If the call ends before that, it plays at the level decoded so far, or at 0 dB when nothing was decoded. If the vocoder fails on the call, the hold ends at once and the call plays at 0 dB, not leveled (`start=none`, see The follower).

**Pacing and order.** Held audio goes to the hat at the real-time rate (one 60 ms burst per 60 ms) and never more than six bursts (360 ms) ahead of what is on the air, so the hat's buffer never fills. On each slot one call plays at a time: a call that arrives while another is playing waits, and its header goes on the air after the first call's terminator. The two slots of a duplex hat are independent, and nothing is cut or mixed. The node works out when each burst is on the air from the hat's buffer: a burst written when the slot's queue ends at time T plays from max(T, now) for 60 ms. The YSF, NXDN, P25 and D-Star hat modes have the same timing with their own frame lengths (100, 80, 180 and 20 ms), but not the six-burst lead: their frames go out as fast as the hat takes them. "Now calling" (the dashboard, the strip, Last heard, the API) follows that: a call shows from its first burst on the air until the buffer has played out after its terminator, and a call waiting behind another shows once the first has finished.

**Gap between calls.** A call that would follow the previous one on its slot sooner than `callGapMs` (default 300 ms) goes on the air that long after the first call's audio has played out on the hat. This covers a call queued behind the previous one, a call that starts while the hat still plays the previous one (even after all of its bursts were written, for example a call held until its first word), and a call that starts just after the hat reported the slot empty (it waits the rest of the gap). Some radios keep the previous caller on screen when a new header follows a terminator at once; the gap gives them time to drop it. The driver only holds back the waiting call's first burst: no keying or unkeying command is sent, and on a duplex hat the modem sends idle bursts on that slot during the gap. A call that starts on a slot idle for longer than the gap gets no gap. The gap counts from when the hat reports the slot's buffer empty (below), or from the node's own air timing when the hat does not report it, and it is part of that air timing. The gap is for DMR only.

**Real air end and radio delay.** This holds in every hat mode. The node learns each slot's buffer size as the largest free space the hat has reported. After a call's last burst, the slot is drained once a status reply to a request sent after that burst reports the full free space again. The call's air end is that moment (never before the node's own estimate) plus `radioDelayMs` (default 500 ms), the time the radio takes to play the audio it receives; its air start is its first burst on the air plus the same delay. When no status reply reports the drain within 1 s of the estimated end, the estimate is used. A call waiting behind another shows only after the first one's air end. The status poll runs about every 250 ms, so the hat's report can come up to that much late.

**Following the hat's fill.** The node's own estimate starts each burst as soon as it is written, the earliest it can play. A duplex hat keys its downlink some time after the first burst, so it can hold far more than that estimate says: an idle hat reporting 24 free bursts went down to 11 free during a call (13 held) while the estimate allowed six. Once the slot's empty size is known, every status reply therefore moves the slot's estimated end out to the hat's own fill: it holds `spaceCap - space` bursts (the free space less the bursts written since the request), so its buffer plays out that many 60 ms bursts from now. The estimate is only ever moved later this way, never earlier (an empty slot is the drain report's to say). Pacing (the six-burst lead), the air end fallback, the gap and the air end fallback all use that end, so a hat that starts late gets no more than about six bursts ahead and the dashboard does not drop a call while the hat still plays it. A hat whose fill stops moving (it neither falls nor takes new bursts) is not waited on forever: the gap and the air end go by the estimate after `DrainWait` (1 s), and a slot it keeps holding back is cut as stuck after the stall timeout (2 s). The comment on `fillSyncLocked` in internal/native/radio/mmdvm/driver.go has the details.

The YSF and NXDN parrots (reflector 22022, NXDN talkgroup 10) and the node's own callsign or NXDN ID are left alone. On the DMR networks a call under the radio's own DMR ID is the radio heard back and is left alone too, except on Beacon (QSO One), which sends its app users' calls under your ID as well: there it is skipped only in an echo room (a room listed in the Beacon setting `echo_rooms`, or a target named like "Echo" or "Parrot"), and leveled like any other station elsewhere. A reflector call on a DMR hat is a real station's AMBE+2 frames repacked as a DMR group call, so it is leveled like a DMR network call (the DMR ID shown for it is only a lookup and is not used): the station is remembered by its YSF callsign or NXDN ID. On DMR the correction adds to the radio volume above; on YSF and NXDN, which have no such level, it is the only shift.

On Beacon (QSO One), two Advanced settings change only the header your radio gets from the network. **ID for app callers** set to **0 (none)** sends a call under your own DMR ID that is not an echo (an app user's call) with source ID 0; the leveler and the loop guard still see the real ID, and an echo in an echo room keeps it. **Show calls on** set to **The room number** shows a call to TG 9 as a call on the room you are tuned to (such as 38306); the radio's RX group list must then hold your rooms, since most radios only unmute for talkgroups in the list. Your radio's own call on that room still goes out on TG 9 (or the room, per **Talk on**).

The leveler can also remember each station's level (`levelerMemoryOn`, on by default, a checkbox on the same card). It keeps a running average (weight 0.3) per station for the last 500 stations (a DMR ID, an NXDN ID or a YSF callsign, kept apart so the same number in two modes is two stations), in memory only, and starts a remembered station at the correction for its remembered level (and does not hold it); the follower then keeps adjusting from there. What it stores is the level the call settled at: the average of the follower's window over the call's speech; a call the leveler could not level stores nothing. It stores levels, not corrections: a remembered station starts at the target loudness minus its level. So when you change the target loudness, every remembered station moves with it at once, by the same amount, and nothing in the memory has to be rewritten or forgotten. The Clear memory button on the card (`POST /api/radio/hat/leveler/forget`) forgets them all, and a restart does too. See docs/API.md.

Each leveled call writes one log line at the end of the call: `hat leveler` with `slot`, `mode`, `caller` (the DMR ID, YSF callsign or NXDN ID; empty for a transcoded mode), `start` (`memory`, `held` or `none`), `heldMs` (how long the speech was held, from its first word; 0 when not held), `startDb` (the correction the call started at), `avgGainDb`, `minGainDb`, `maxGainDb` (the final per-frame gain, follower plus limiter, over the call), `limitedMs` (how long the limiter was cutting), `limitMaxDb` (its deepest cut), `callDbov` (the P.56 level of the whole call as the audio arrived), and `outDbov` (the level of the call as played, with the gain frame by frame). A call with too little speech, and a call of a transcoded mode, has no `callDbov` and `outDbov`. For example: `hat leveler slot=2 mode=dmr caller=1234567 start=held heldMs=1020 startDb=-14.2 avgGainDb=-14.6 minGainDb=-17.8 maxGainDb=-13.9 limitedMs=120 limitMaxDb=3.6 callDbov=-24.2 outDbov=-38.7`. Calls that were left alone are logged at debug level only.

Calls that reach the hat through the transcoding bridge (AllStar, EchoLink, P25, M17; on a P25 hat every mode but P25) are not leveled by the hat leveler: the audio AGC upstream (Network to radio, -25 dBFS by default, plus the slider of the transcoded modes under Network on your radio, `txLevelDb`) and the fixed makeup of 13 dB bring them to the same point before they are encoded. They are not gated, held or limited, and never use or write the station memory. The hat leveler does not measure them at all. Calls to a parrot are skipped.

### Outgoing level

Your own transmissions pass to BrandMeister, TGIF, DMR+, YSF and NXDN as your radio made them, so a radio that is too quiet or too loud stays that way. The outgoing level (`outLevelDb`, the Outgoing level slider under Your radio on the network, in the DMR, YSF, NXDN row of Settings > Sound > Levels) shifts them by one fixed amount, -12 to +6 dB in 0.5 steps, so they land near the check's target (-38 dBov). 0 (the default, shown as Unchanged) leaves the frames byte for byte as they are. The shift is the same for the whole call (nothing adjusts during a call), is saved like the other hat settings, and applies from the next transmission, with no restart.

It applies where the frames go on as they are: DMR networks (BrandMeister, DMR+ and TGIF, the echo talkgroup 9990 included), YSF and NXDN, on a DMR, YSF or NXDN hat, and the Parrot, so you can hear what you set. It does not apply to the Bridge or any mode the node transcodes (AllStar, EchoLink, P25, M17), which level your audio themselves, nor to a P25 hat. A boost is limited by the top of the codec's gain table, so a loud radio cannot be raised by the full amount; a cut never goes near the 24 dB limit of the other levels, as none of them applies to your own frames.

The level check measures your frames before the shift, so changing the outgoing level does not change what the card reports about your radio, nor how the leveler calibrates the radio's own calls.

**The guided test** (Settings > Sound > Levels, at the top) works out the setting for you, in its Talk and Results steps, after Listen (Set volume, Listen, Talk, Results, Summary). When Listen is done and the user continues, the node switches to the Parrot (if it is configured and not already active), remembering the mode and target it was on. Then talk three times, about 5 seconds each, in your normal voice. Each call of your radio is a take, measured exactly as the level check measures a call (the P.56 level of the decoded frames, before the shift), so the test needs the software vocoder. A take with less than 2 s of speech is rejected ("Too short: I heard X s of speech and need 2."). If the three usable takes differ by more than 6 dB, the test asks for one more, up to five usable takes, and then uses the median. The Results are your level on the target scale, the difference to -38 dBov, and the outgoing level that closes it (the difference, rounded to 0.5 dB, limited to -12 to +6). When you are more than 6 dB off it says to change your radio's mic gain one step and talk again. The Summary lists the target loudness, the Radio volume and the outgoing level, and Apply saves all three in one config write, so one Undo puts all three back. Because the takes are measured before the shift, the suggestion does not depend on the level set now: talking again gives the same answer. The node puts back the previous mode and target when the test ends (Done after Apply, Cancel, or no request for 5 minutes; after Apply it stays on the Parrot so you can hear the new level). The leveler's calibration may still record the same calls. The routes are in docs/API.md.

It does this without decoding any audio. Each AMBE+2 voice frame carries a 5-bit gain index, and the receiving decoder works out the loudness from it (the gain of a frame is its table value plus half the gain of the frame before). The node rewrites only that index in each frame, choosing the value that makes the radio's decoder land on the original level minus the setting, and tracks both decoders' state so the error does not build up. The other 44 bits of the frame stay as they were, and the frame is then protected and sent as usual. Erasure and tone frames are passed through untouched.

Only calls that a DMR or P25 hat transmits to your radio are changed. Calls the hat hears from your radio and sends to the network are not touched, and the YSF and NXDN hat modes and your other channels are not affected. Very quiet talkers cannot be lowered below the codec's minimum gain, so a faint call may be a little louder than the setting says. The setting is applied live; no restart is needed. Tested on air: -9 dB is a subtle drop; -12 to -24 dB lowers calls more clearly.

On a node with the MMDVM hat, the Levels page shows this setting, and the radio level check, in place of the analog sound chip and test tone, and the guided test runs on the hat itself (Listen on the hat, Talk measured from the hat's own receive audio). AGC works on audio. It is used for every call through an analog radio (SHARI or a USB interface), in any mode, and, on an MMDVM hat, for the calls the node bridges as audio (ASL, EchoLink, P25 and M17; on a P25 hat every mode but P25): the Levels page then shows, under Advanced, the AGC switches, the fixed level, the static gains and the AGC maximum gain. For the bridge, Network to radio (`advanced.modeAgc`, target `txAgcTargetDb`) levels the mode's audio before it is encoded for the radio, then the static transmit gain (`txGainDb`) is applied; Radio to network (`advanced.radioAgc`, target `rxAgcTargetDb`) levels the radio's decoded audio before it goes to the mode, then the static receive gain (`rxGainDb`) is applied. The AGC maximum gain (`agcMaxDb`) is shared. Changes apply live. The AGC is not used for DMR network calls, which pass as digital frames: use the radio volume for those.

The software vocoder path matters only when a mode needs it: calls in the hat's own mode (DMR on the default hat) are passed as raw frames, and the AGC never touches them. Calls through the software vocoder (the bridged modes) use the AGC and gains of the Levels page, as described above.

### Pages

- **Settings > Station > Callsign and ID:** callsign and DMR ID (already there). The ESSID is here too, next to the DMR ID.
- **Settings > Radio > Interface and Channel:** the `mmdvm` preset; the modem card (board, firmware, protocol version, state, overflows); frequencies, offsets, power, color code, duplex and slots; "Prepare the Pi" (runs `rf-prepare`) and "Reset modem".
- **Mode settings popup (Dashboard):** the existing BrandMeister, TGIF and DMR+ settings. With a duplex hat, a slot choice per mode (M5). Modes the hat's radio reaches through the software AMBE vocoder (ASL, EchoLink, P25, M17; on a P25 hat the DMR networks, YSF and NXDN) show "Needs vocoder" until it is installed and running, a "Radio:" line, and for a mode reached through two vocoders the quality warning.
- **Settings > Radio > Display:** an OLED or a Nextion screen on the hat; see [DISPLAY.md](DISPLAY.md).
- **Dashboard:** per-slot status (idle, RF RX, network TX, hang), the linked network and target per slot, and Now calling and Last heard with "via RF".

### API

- `GET /api/radio/modem`: board, firmware, protocol version, state, flags, buffer space.
- `POST /api/radio/modem/reset` and `POST /api/radio/prepare`: through the helper.
- `GET /api/display`, `POST /api/display/test` and `POST /api/display/prepare`: the status display, see [DISPLAY.md](DISPLAY.md).
- `/api/station` gains the ESSID (`essid`) and `/api/modes/{mode}` the slot per mode; `/api/modes/{mode}` has no ESSID. Document them in `docs/API.md` when built.

### Backup and restore

- RF settings are part of `node.json`, so they are already in the backup.
- After a restore, `txHold` is set: the hat listens only until the user checks the settings and saves them in Settings > Radio on that Pi.
- `rf-prepare` state is not in the backup; restoring to a new Pi asks to prepare it.

### Hotspot backup import (later)

Read a hotspot software backup zip: its modem host config for frequencies, color code, duplex, offsets and power; the DMRGateway config for which network is on which slot; and the BrandMeister and TGIF settings. Map them into the Station page and modes and show a preview before apply, the same way as a **nodespot** backup. Passwords are optional, as in our backups. `txHold` is set after an import too, so the hat transmits only after the user saves.

## Split timeslots

Split runs one mode per timeslot on a duplex DMR hat. The design and the owner's decisions are in docs/PLAN-slot-split.md; this section describes what is built.

### How it works

- **Config.** `MMDVMConfig.Split` (`split`) is set with the Timeslots choice (Simplex, Duplex, Split) in Settings > Radio > Interface. `Resolved().Split` is true only on a duplex DMR hat. `Station.ActiveTS1` (`activeTs1`) remembers the mode on TS1.
- **Two hosts.** The engine keeps `active` (TS2, and the only host in Duplex) and `active1` (TS1). A mode cannot be on both slots: asking for it on the other slot fails with `ErrOtherSlot`. Through the control socket that is `Code: "on_other_slot"`, and the API answers `409 on_other_slot`.
- **Simplex per mode.** Each host builds its mode with a simplex environment (`RFSplit`), so every network sees a simplex hotspot. Slot 0 means "the slot the mode is on, else TS2". `Select("")` with slot 0 idles both slots.
- **Slot translation.** The network side is always slot 2. The rf link translates between the radio slot and network slot 2, in both directions. There are no rewrite rules.
- **Control socket.** `select`, `connect` and `disconnect` take an optional `slot` (1 or 2, Split only; `node.Client.SelectSlot` and `ConnectSlot`).
- **Status.** `Status.split` is true in Split. `Status.slots` is `[{slot, active, since, mode}, ...]` for slots 1 and 2. The legacy `active`, `since` and `mode` mirror TS2. `ModeInfo.onSlot` is 1 or 2 in Split and 0 otherwise. `NowCalling.calls` holds one call per slot; the call's `mode` is the network tag. `Talker.Slot` is the radio slot.
- **Dial plan.** A mode code dialed on a slot always wins: a mode that runs on the other slot moves to the dialed slot (it is stopped on the other slot, which goes idle, then started on the dialed one), and the dialed slot gets the normal confirmation.
- **Whole-hat tools** (audio tune, hat out-tune, Play sample, test tone) and step-mode audio stay on TS2 or the shared copy. 
- **Schedules.** A window's slot is the radio slot, and 0 counts as TS2. Two windows on different slots do not conflict when their modes differ (`ConflictsSplit`); the same mode on both clashes. A manual action follows the configured setting as in Duplex: "pause" and "pause today" are global; only "cancel" is limited to the windows of the slot that changed (`ManualActionSlot`).
- **Switching.** Turning Split on or off disconnects every mode. The confirm dialog appears at Save.

### The second vocoder copy

In Split and on a duplex hat each slot gets its own software vocoder copy, so each slot has its own CPU core. Nothing about it is shown to the user. Logs only.

- **Helper ops.** `vocoder2-start` picks the first free UDP port in 2471-2479 (never 2470, which is the package's own copy), writes `nodespot-vocoder2.service`, starts it and waits up to about 5 s for an answer. `vocoder2-stop` stops the unit and removes the runtime file, and is idempotent. Both return `{ok, reason?, addr?}`.
- **Unit.** `/etc/systemd/system/nodespot-vocoder2.service` runs the package's files with `-S <port>`, with the same localhost-only restriction as the package's drop-in. It is not enabled at boot.
- **Runtime file.** `/run/nodespot/vocoder2` holds `127.0.0.1:<port>`. The node only reads it, every 3 s while Split is on or the hat is duplex. A copy that comes up late is used within 3 s.
- **When it runs.** In Split, and always on a duplex DMR hat (two timeslots), so each timeslot has its own stateful decoder. The server starts it when the node's status says `split` or `radio.duplex`, and stops it when neither is true.
- **Use.** TS1 calls use the second copy (`vocoderFor(slot)`); TS2 and everything else use the shared copy.
- **Fallback.** If the file is missing, TS1 shares the main copy and the node logs `second vocoder copy is not running, TS1 shares the main copy` once per Split or duplex session.
- **Sync.** The API starts or stops the copy whenever it sees the Split state change in the node status, and at boot when the config is Split.

## Regulatory and safety

- **TX inhibit until configured.** The Allow transmit switch is gone. A hat, in any mode, transmits once the station callsign and DMR ID and the receive frequency are set, the frequencies pass the modem's rules, `rfPower` is above 0 and `txHold` is off. Otherwise the modem is configured receive only (`ModemInfo.txOff` says why: `nofreq`, `nocallsign`, `nodmrid`, `restore` or `power0`). `rfPower` 0 means listen only. `txHold` is set by a backup restore and a hotspot import, and cleared by the next save of the radio settings from the UI (the form never sends it; a restore writes node.json itself and is not a save). Older configs with `allowTx` still load: the key is ignored and dropped at the next save, so a hat that has frequencies set transmits on upgrade.
- **Frequency plan checks.** A built-in band table (the amateur bands the hat can cover, typically 2 m and 70 cm) rejects frequencies outside them. A warning, not a block, for frequencies inside satellite subbands and other segments where hotspots are discouraged. Region differences are an open item; the table is a sanity check, not legal advice.
- **Timeouts.** The TX timeout is hard: network audio stops going to RF after `advanced.txTimeoutS`. A watchdog in the RF endpoint aborts TX if no frame has arrived from the network for 300 ms.
- **Abort on failure.** On SIGTERM, a panic, a lost network or a serial error, the driver sends DMR_ABORT for both slots and DMR_START 0, and drops to idle mode.
- **Low power.** The default RF power is 100 (a common hotspot default), so set `rfPower` low before the first transmit test, into a dummy load.
- **ID.** DMR transmissions carry the source DMR ID in the LC for every call. The hat can also send a CW ID (Morse) of the station callsign, off by default: see "CW ID on the hat" in the settings table. Whether one is needed depends on the region and is a decision for the owner; the analog station ID stays as it is for analog radios.
- **No unattended TX on setup.** Test tones and calibration never key up without a dummy load warning.

## Milestones

Each milestone ends with a test on the owner's gear (Pi 3B+, the dual-slot hat, the AT-D868UV) or on no hardware. M1 and M2 can start right away.

### M1: fake modem and RF endpoint (no hardware)

- `radio/mmdvm` framing, commands, ACK and NAK, status parsing for protocol 1 and 2.
- The fake modem on a pty.
- `DigitalRadio`, the `rf` endpoint, the `FrameMode` hook in `mode/dv`, contention, hang, timeouts and the loop guard.
- **Test:** unit tests plus an end-to-end test in CI: fake modem RX burst stream to a fake network and back, with AMBE bytes compared exactly; two calls on one slot (busy); RF wins; timeout; loop guard; abort on context cancel.
- **As built:** `internal/native/radio` (`DigitalRadio`, `ModemStatus`), `internal/native/radio/mmdvm` (protocol, driver), `internal/native/radio/mmdvm/fake` (fake modem over an in-memory link or a pty), `internal/native/rf` (endpoint) and `mode.FrameMode` with `*dv.Mode` implementing it. Not wired into the config, UI, helper or packaging yet (no `mmdvm` preset). Routing details settled in M1: the hang is reserved per side (RF after an RF call, the network after a network call); an RF key-up takes a slot from a network call that is still in its prebuffer (3 frames) but not from one on the air; the loop guard applies after a call ends (while it is up the other side is busy anyway); TX timeout and frame timeout as above, with silence fill once the network falls behind the air by more than the prebuffer.

### M2: detect the hat, read version and status

- Helper ops `rf-prepare` and `rf-device-check`, the udev rule and `DeviceAllow`.
- GET_VERSION and GET_STATUS on the real hat; the board is identified from the description string and hardware info.
- The modem card in Settings > Radio > Channel.
- **Test:** on the Pi 3B+: prepare, reboot, see the board name, firmware 1.6.1 and its protocol version, mode and flags in the UI. Record the serial stream as a fixture. This settles which hat it is and whether it speaks protocol 1 or 2.
- **As built:**
  - **Preset and config.** The radio preset `mmdvm` ("MMDVM hat") has its settings in `station.radio.mmdvm` (`internal/native/node/mmdvm.go`): `device` (`/dev/serial0`), `baud` (115200; 38400 to 460800), `duplex` (on), `rxFreqHz`, `txFreqHz` (100 to 1000 MHz when set), `dmrRxOffsetHz`, `ysfRxOffsetHz`, `nxdnRxOffsetHz`, `p25RxOffsetHz` (±100 kHz; the receive offset in that hat mode, unset is 0), `rfPower` (0 to 100), `colorCode` (1), `txHold` (off; set by a restore) and `resetGpio` (optional, 0 to 1023). Any change to them, or to the preset, restarts the node daemon (the wiring-change path).
  - **Detection.** With the preset, `cmd/nodespot-node` (`modem.go`) builds the mmdvm driver with `DetectOnly` and an `rf.Endpoint` on it in place of the sound-chip path; the engine keeps the fake radio for audio. `DetectOnly` sends GET_VERSION (retrying until the hat answers) and then only GET_STATUS polls: no SET_FREQ, SET_CONFIG, SET_MODE or DMR frames, transmit stays inhibited whatever the settings say, and Abort sends nothing. The driver parses the description (`ParseBoard`: name, version, build date and tag, TCXO, RF chip, dual, GitID; duplex capable when dual, or a non-hotspot board with no RF chip named) and the status (state name, enabled modes, flags, rising-edge RX and TX overflow counts). `Reopen` closes the port and opens it again at once.
  - **Fixtures.** `internal/native/radio/mmdvm/testdata/hs-dual-v1.6.1-version.hex` (the captured GET_VERSION, author callsigns scrubbed, the unique ID replaced with zeros) and `hs-dual-v1.6.1-status.hex` (the exact GET_STATUS, idle, all modes enabled, the fixed 10 for slot 1 before any duplex config). The fake modem answers with this version and protocol 1 by default. A replay test checks that a detect-only driver on them sends nothing but GET_VERSION and GET_STATUS.
  - **Node and API.** Control ops `modem_status` and `modem_reset`; `GET /api/radio/modem`, `POST /api/radio/modem/reset`, `GET /api/radio/device-check` and `POST /api/radio/prepare` (see `docs/API.md`). The unique ID is never stored in the status, so neither the API nor the UI can show it.
  - **Helper** (`internal/helper/sys_rf.go`). `rf-prepare` refuses unless `/proc/device-tree/model` starts with "Raspberry Pi"; removes `console=serial0,…` (and `console=ttyAMA0,…`) from `/boot/firmware/cmdline.txt`; makes sure `enable_uart=1` and `dtoverlay=disable-bt` (or `pi3-disable-bt`) apply under `[all]` in `config.txt`, changing an `enable_uart=0` there in place and otherwise appending (after a new `[all]` line when the file ends in another section); writes only on change, atomically, keeping the first original as `<name>.nodespot-orig`; stops and disables `serial-getty@ttyAMA0` and `hciuart` when present and running or enabled (a missing unit, as `hciuart` on Debian 13, is skipped); and reports `rebootNeeded` with reasons (a boot file changed, the running kernel still has the serial console, or `/dev/serial0` does not point at `ttyAMA0` yet; on a Pi 5, `/dev/ttyAMA0` does not exist yet). `rf-device-check` reports the link target, whether it is a character device, owner, group, mode, whether the node's group can open it, the boot settings and problems. `bluetooth.service` is left alone: `disable-bt` already takes the radio off the UART.
  - **Packaging.** `60-nodespot-node.rules` gives `ttyAMA0` group `nodespot-node`, mode 0660 (with `:=`, since Raspberry Pi OS's `99-com.rules` sets `dialout` later); `nodespot-node.service` adds `DeviceAllow=char-ttyAMA rw`. `char-ttyACM` is not added yet.
  - **UI.** Settings > Radio > Channel with the preset has the modem settings (frequencies in MHz, saved as Hz) and the modem card shows the state, board, firmware, protocol, modes, flags, overflow counts, reopens and the last error, polled every 3 s, plus the Pi's serial setup; admins get "Prepare the Pi" and "Reset modem".
  - **Backup.** The settings are in `node.json`; a restore sets `txHold` to true.
  - **Not yet:** `rf-reset` (the GPIO pulse; `resetGpio` is stored only), a reboot button, RF receive (M3) and transmit (M4), the band table for frequencies and slot settings.

### M3: DMR RX on one slot, in simplex (receive only)

The hat cannot hear a handheld in duplex until it transmits (see "Receive: duplex versus simplex"), so M3 sets the hat up in simplex and receives only. Duplex moves to M4, together with transmit.

- SET_FREQ (power 0), SET_CONFIG with the simplex bit and SET_MODE DMR, with TX off; RF RX on slot 2 to the active DMR network.
- **Test:** AT-D868UV on the hotspot channel (placeholder frequency, matching color code, slot 2), group call to a test talkgroup. The call reaches BrandMeister or TGIF (seen on the network's own last-heard page) and shows in **nodespot**'s Last heard as N0CALL 1234567 via RF. Record RX fixtures.
- **As built:**
  - **Driver.** `mmdvm.Settings.RXOnly` makes the driver configure and listen but never transmit: it forces `AllowTX` off, `Modem.Duplex` off and `Freq.Power` 0, sends SET_FREQ (the transmit frequency included), SET_CONFIG with the simplex bit and then SET_MODE DMR, and starts the status poll. `DetectOnly` (the M2 mode) clears `RXOnly`. `Driver.StartTX` returns `ErrTXInhibited`, and the serial writer drops any DMR_DATA1, DMR_DATA2, DMR_START or DMR_SHORTLC frame with a warning and counts it (`BlockedTX()`); tests assert the counter stays 0 and that the fake modem saw no such frame. A NAK of SET_FREQ (a frequency the board refuses) is reported with the band hint and the driver reopens the port as before.
  - **RX path.** `ModemStatus` gains `Receive` and `RXCall` (slot, source, destination, private, since). The driver decodes the burst stream into a call as before: header, voice, terminator, or DMR_LOST (the call ends as lost), and the AMBE frames go to the sink unchanged.
  - **Endpoint.** `rf.Config.ReceiveOnly` ignores a call from the network: the call is dropped and counted (`NetSkipped`), nothing is queued for the modem. An RF call with no mode linked is counted (`NoMode`) and logged.
  - **Engine.** `node.Options.RF` takes an `RFLink` (`Slots()` and `Link(slot, FrameMode)`), which `cmd/nodespot-node` fills with the endpoint. `Engine.syncRF` links the slots of the hat (both on a duplex hat, slot 2 on a simplex hat) to the active mode when it is a `mode.FrameMode` that carries AMBE (BrandMeister, TGIF and DMR+ networks, `*dv.Mode`), and unlinks it whenever the active mode changes. The Parrot on a DMR hat is wrapped in `rf.Parrot`, which records and replays the frames. With any other active mode (none, or with a YSF, NXDN or P25 hat, the modes that cannot carry that hat's frames; with a YSF or NXDN hat the YSF and NXDN modes also pass, with a P25 hat only P25 does) RF calls are not passed on: the modem card says "RF calls are not passed to <mode>: ..." and the endpoint logs the call. Cross-mode bridging is M7.

    - **RF before login.** `SendHeader` on a login network (BrandMeister, TGIF, DMR) with no target tuned refuses the RF call with `ErrNotLoggedIn` ("dv: not logged in yet") until the master has accepted the login, so the call is no longer shown as talking and then lost. The rf log line says "not logged in yet"; `ErrNotLinked` stays for the other cases. A DV mode whose network has not taken the target it shows (a tune under way, or one that failed and may have left the network on the old link) refuses the RF call with `ErrNotLinked` until a tune succeeds.
    - **Vocoder badges.** With the mmdvm preset (`radio.preset` in the node status) the UI never shows "Needs vocoder" or the "no voice" toast: BrandMeister, TGIF and DMR+ pass frames as they are, YSF repacks DN and the Parrot echoes frames, and ASL, EchoLink, P25 and M17 on a DMR hat reach the radio through the software AMBE vocoder (`ModeInfo.hatVocoder`), so they show "Needs vocoder" until it runs, and every other mode shows a muted "RF calls not passed in this preview" badge. Without the mmdvm preset the badges are unchanged.
  - **Talker.** `dv.Mode` raises a talker for an RF call (`Via: "rf"`, `Slot`, the radio ID, the target talkgroup), so Now calling, Last heard and the API show it with a "via RF" tag. The callsign is left empty and filled in from the DMR ID by the existing radioid lookup.
  - **Frequencies.** `ModemFreq()` applies the offsets (TX defaults to RX), and `CheckFreq()` runs when settings are saved (see "SET_FREQ rules").
  - **UI.** The modem card shows the receive state (configured, listening on slot 2, or receiving a call on slot 2 with source and destination) and the duplex note ("Duplex receive needs transmit, which comes in a later release. For now the modem listens in simplex on slot 2."), and the notes the node adds (no frequency set, a UHF-only board, RF not passed to the active mode). The settings form shows the frequency rules as live messages.
  - **Network checks and gaps (read from the code, not yet tried against a live network).**
    - BrandMeister (Rewind): `StartTX` takes the call's TG, private flag and source from the header, needs a logged-in session, and ignores the slot (always real-time 1; whether BrandMeister maps slot 2 to this is unverified).
    - Homebrew (TGIF and DMR+ networks): `StartTX` uses the network's own configured slot, not the RF slot.
    - `dv.Mode.SendHeader` sends the RF call's talkgroup whether or not the node is subscribed to it. On BrandMeister and TGIF the talkgroup should be a static or dynamic subscription of the account for return traffic, which M3 does not play to RF in any case.
    - Network-to-RF is off in M3 (`ReceiveOnly`).
    - A dual-chip hat set to simplex with a VHF frequency is only caught by the modem's own NAK.

  - **Calibrate.** `sudo nodespot-node calibrate` tunes the hat mode's receive offset against a handheld; see "Calibrate (receive offset)" below.

### Retuning the radio

`SET_FREQ` only stores the frequency: `CIO::setFreq` (IO.cpp) sets `m_frequency_rx` and `m_frequency_tx`. The ADF7021 is programmed only by `CIO::ifConf` (ADF7021.cpp), which also sets `m_modemState_prev`. `ifConf` runs from `CSerialPort::setConfig` (SerialPort.cpp, always, for the first enabled mode unless in a calibration state) and from `CSerialPort::setMode` only when the new mode is not idle and differs from `m_modemState_prev`. Going to idle does not call `ifConf` and does not reset `m_modemState_prev`, so idle then DMR after a DMR session does not reprogram the chip. To change frequency, send SET_FREQ followed by SET_CONFIG (the driver's startup and `Reopen` already do, in that order). The fake modem models this (`Tuned` in `fake.State`, `TunedRXFreq`).

## Calibrate (receive offset)

Hotspot crystals drift, so a handheld on the exact channel can sound clean on one hat and break up on another.

### Receive offset per mode

A radio can be off frequency by another amount in each mode, so every hat mode has its own receive offset, next to **Hat mode** (`dmrRxOffsetHz`, `ysfRxOffsetHz`, `nxdnRxOffsetHz`, `p25RxOffsetHz`). It is used while the hat runs that mode; unset is 0. The transmit frequency does not change. The receive tuner and `nodespot-node calibrate` measure the mode the hat is set to and save to that mode's offset only.

Up to 1.7.21 there was one receive offset for every mode, `rxOffsetHz`. A config that has it is read with that value for every mode that has no offset of its own (since 1.8.9; 1.8.0 to 1.8.8 gave it to DMR only). It was measured in DMR, so another mode may still need its own calibration. `rxOffsetHz` is gone from the file at the next save.

What differs per mode (`calib/mode.go`):

| Mode | Frame | Voice bits checked per frame | Tuner range | Voice frames per offset | Unusable from |
|---|---|---|---|---|---|
| DMR | 60 ms burst | 141 | ±500 Hz in 50 Hz steps | 25 | 21% |
| YSF | 100 ms | 405 (V/D mode 2), 235 (V/D mode 1), 685 (Voice FR) | ±1000 Hz in 100 Hz steps | 15 | 21% |
| NXDN | 80 ms | 188 | ±1000 Hz in 100 Hz steps | 19 | 21% |
| P25 | 180 ms LDU | 1233 | ±1000 Hz in 100 Hz steps | 8 | 8% |

The codes differ, so BER figures are for comparing offsets within one mode, not modes with each other. A YSF radio may use any DG-ID and an NXDN radio any RAN; a P25 radio needs the NAC set for the hat. A frame whose header the node cannot read (FICH, LICH, NID) is not reported, so it counts as missing. The YSF, NXDN and P25 measurements are tested against the fake modem only, not yet on the air.

### The receive tuner (web app)

Since 1.7.14 the web app finds the receive offset without any step-by-step work, since 1.8.0 in every hat mode (Settings › Radio, under the modem card; `GET`/`POST /api/radio/modem/rxtune`, control op `rx_tune`).

- **Tuning mode.** The modem belongs to the driver opened at start, and the RF endpoint cannot be stopped under a running engine, so the tuner restarts the node. Start writes `<StateDir>/rxtune` (an RFC 3339 time) and restarts (exit 75, as after a wiring change). At start the node takes the marker (it is deleted at once, so a crash comes back normal; one older than 2 minutes is ignored) and, on the `mmdvm` preset, opens a `calib.Session` instead of the driver: the station's modem settings with `TXOff` hold, in the hat's saved mode, so receive only, RF power 0, AllowTX off. The engine runs with no modem (`ModemInfo.tuning`), as just after switching to the preset. Save writes the offset of the mode that was measured into the config and restarts; Close (discard) and the 15-minute limit restart without saving.
- **Search** (`calib.Auto`). The operator keys once and holds PTT for about 50 s. The range is fixed: in DMR -500 to +500 Hz around 0 in 50 Hz steps, in the other modes ±1000 Hz in 100 Hz steps (`Span`, `Step`; 21 offsets, less any the frequency check refuses), whatever the saved offset, so every run covers the same ground and the progress is known. Owner's tests on 2026-12-18: searches that moved with the saved offset or stepped outward until the errors grew wandered (-25, +375 and +175 Hz on three runs); the fixed grid picks the same offset each time. Find: the grid nearest the saved offset first, 1.4 s on each, until a burst is heard (state `listening`). Then that offset is scored, then the rest from low to high. At each offset: `Retune`, ignore bursts for 200 ms (a burst read just after the retune may be from before it), then score 25 DMR voice bursts, or about as much air time of the other modes' frames (BER as below). The node log has a line per offset scored and per failed retune.
- **Deaf or let go.** An offset with no burst within 1.2 s (after the 200 ms) is either too far off to decode or the operator let go. The tuner goes back to the offset that heard best and listens 1.2 s: a burst there means the handheld is still keyed, so the offset is recorded as deaf (BER 1, a × on the chart); none means the handheld stopped, and the tuner waits there (state `waiting`) for the next key-up and then measures the offset again. While it waits it retunes the hat to the same offset every 5 s, in case the modem stopped listening. A pause in the middle of an offset's bursts is `waiting` too; the count carries on.
- **Result.** `Analyze` over every scored offset, as for the sweep: the middle of the good run, `edge` (the good run reaches the end of the range: the command line can look further) and `flat`. The hat is left on the suggestion until Save or Close. Search again runs the same range again.

### RF call quality (BER and loss)

Since 1.7.14 the driver measures every DMR call it receives (`rfquality.go`), as Pi-Star shows it. BER is the bits the FEC corrected over the bits it protects, 141 per voice burst (the three AMBE+2 frames' 24-bit and 23-bit Golay-protected parts). Loss is (unusable + missing) / (voice + missing): a burst with 30 or more corrected errors is unusable, and missing bursts are counted from gaps in the A to F voice sequence (a voice LC header sets the next expected burst to A), or from the time for a gap longer than a superframe. The live figures are in `rxCall.quality` and the node status's `radio.rfQuality` (refreshed once a second during the call); at the call's end the driver keeps it as `lastRxCall`, the node writes BER and loss into the matching Last heard row (via `rf`, same source ID, start within 3 s), logs one line and sends the node event `rfquality`. Calls in the YSF, NXDN and P25 hat modes have no quality yet: their FEC counts are used by the receive tuner and `calibrate` only.

### The command line

`nodespot-node calibrate` measures how many bit errors the modem corrects while a handheld talks, and helps pick the receive offset that gives the fewest. It only receives: RF power stays 0, simplex is forced, and nothing is sent to the network.

```
sudo nodespot-node calibrate [-sweep] [-from -2000 -to 2000 -step 250] [-config path] [-dev path] [-yes]
sudo nodespot-node calibrate -rxfreq 433500000 [-mode dmr] [-txfreq Hz] [-offset Hz] [-cc 1] [-nac 293] [-baud 115200] [-dev /dev/serial0] [-sweep ...]
```

- **Standalone form.** With `-rxfreq` (Hz, for example 433500000) no config is read, so it works on a Pi with no **nodespot** installed, only the hat on `/dev/serial0`. The modem is set up in simplex on that frequency (`-txfreq` defaults to it, and is checked with the same frequency rules), RF power 0, receive only, hat mode `-mode` (`dmr`, `ysf`, `nxdn` or `p25`, default `dmr`), color code `-cc` (DMR, default 1), NAC `-nac` (P25, hex, default 293), `-baud` (default 115200), starting at `-offset` Hz (default 0). It still needs root for the serial port. The service is stopped only if `nodespot-node.service` exists and is running; with no unit (or no systemctl) nothing is stopped or started. Saving is off: `s` and the end of a sweep print `standalone: set the DMR receive offset to N Hz in Settings > Radio > Channel` (with the mode's name) instead of writing a file, and a sweep never asks to save. `-txfreq`, `-offset`, `-mode`, `-cc`, `-nac` and `-baud` without `-rxfreq` are refused.

- **Setup.** The `mmdvm` preset with a receive frequency (for example 433.500 MHz), the hat mode to calibrate saved, and a handheld of that mode on the hotspot channel (DMR: the same color code, slot 2; P25: the same NAC). It must run as root because it stops `nodespot-node.service` (the node owns the serial port) and rewrites the config. The service is started again on exit, on every path except SIGKILL, and only if the command stopped it. The modem is put back to idle before the service starts.
- **Manual mode** (default). Key up the handheld and watch the live BER (the last second), the call BER and the offset. Keys: `+` and `-` (or `=` and `_`) change the offset by 50 Hz, `]` and `[` by 500 Hz, `0` returns to the saved offset, `s` saves, `l` lists, `?` or `h` shows help, `q` or Ctrl-C quits. Each change retunes the modem at once.
- **Sweep mode** (`-sweep`). The command steps the offset from `-from` to `-to` in `-step` Hz, asks you to key up for about 3 seconds at each point, and prints a table of BER, bursts and lost fraction. It then suggests an offset and asks whether to save it. With `-yes` the result is saved without a prompt, but only when the minimum is not at an edge of the sweep and the curve is not flat; otherwise nothing is saved. Ctrl-C once ends the sweep early and still shows the table and the prompt; a second Ctrl-C, SIGTERM or SIGHUP stops at once.
- **Relative to the saved offset.** The sweep range is added to the hat mode's offset in the config, so `-from -2000 -to 2000` covers 4 kHz around where you are. Points that the frequency check rejects (a banned range, a band edge) or that would put the offset beyond plus or minus 100000 Hz are skipped.
- **BER.** Corrected bit errors in the FEC-protected voice bits of each frame, divided by the bits checked (the table above). In DMR that is 141 per burst (3 frames of 24 + 23 protected bits). The 25 unprotected bits per frame are not counted. A frame whose first code word cannot be corrected counts as 10 errors, so the figure saturates and is a relative measure, not a true channel BER. A burst with 30 or more errors is unusable and a call that is mostly lost or unusable is not scored. Lost bursts are found from timestamp gaps (60 ms per DMR burst, the frame's length in the other modes). Calls shorter than the minimum are ignored.
- **Suggestion.** The lowest-BER point, then its contiguous neighbors within max(1 percentage point, 25% of the minimum); the suggestion is the middle of that run, rounded away from zero. It is flagged "edge" when the run touches the end of the sweep (widen the range) and "flat" when every point is good (any offset in the range works; nothing to tune).
- **Retune.** `mmdvm.Driver.Retune` sends SET_MODE idle, SET_FREQ (power 0, the new RX and the same TX frequency), SET_CONFIG (the same simplex RX-only config as setup) and SET_MODE with the hat's mode inside the driver's session, without closing the port. Each must be ACKed; a NAK is reported and the driver stays up. SET_CONFIG is what reaches the chip; idle then DMR alone left the old frequency (BER stayed flat on a real hat), see "Retuning the radio".

- **Not included.** TX calibration and the firmware's own calibration modes (carrier, BER and RSSI tests) are not used. Saving an RX offset does not move the TX frequency: it is the transmit frequency (the receive frequency when unset).

### M4: DMR TX and duplex

Status: **built and tested on the owner's hat.** Everything below is also covered by tests against the fake modem. Verified on the air:

- Simplex: a private call to Parrot 9990 was answered and heard on the handheld.
- The TX timeout cut the call. This only took effect after a restart following a change of `txTimeoutS`; that is fixed, and tested on air: lowering `advanced.txTimeoutS` without a restart cut a long call at the new value.
- Stopping the service in the middle of a reply unkeyed the hat.
- Duplex works: the wake-up, receive, and the Parrot reply.
- No mode selected: an RF call showed as "via RF" in Now calling, with the note "No mode selected: this call is not passed on", and appeared in Last heard (tested on air with BrandMeister).

**Not tested yet:** a group call from the network to a talkgroup that is in the RX group list.

- **Transmit.** With no transmit (`MMDVMSettings.TXOff` not empty: no callsign or DMR ID, `rfPower` 0, the restore hold) or no receive frequency, the node behaves exactly as in M3: RF power 0, simplex, the write filter that drops any transmit frame, and the endpoint receives only. Otherwise the driver is the full one (`Settings.AllowTX`, set by the node from `TXOff`; `RXOnly` off) and `ModemInfo.transmit` is true. Calibrate always runs receive only.
- **TX path.** A network call for slot 2 is written as DMR_DATA2: the header (LC and slot type), the voice bursts with the AMBE bytes unchanged, and the terminator, after SET_MODE DMR and DMR_START 1 in duplex. Each slot has a queue and a playout tick. The driver writes to the hat only while GET_STATUS reports space for that slot (more than one free, counting down, minus the frames written since the poll), so the hat's FIFO never overflows and no NAK 5 is expected. The rf endpoint's prebuffer fills gaps with silence.
- **End of a call.** The terminator is queued after the last burst; after the hang (`TXHang`) the driver sends DMR_START 0 and SET_MODE idle, so the idle hat can report the next wake-up.
- **TX timeout.** The endpoint stops network audio to RF after `advanced.txTimeoutS`. The driver has its own backstop, `Settings.TXTimeout` (default 180 s; the node sets it to the endpoint's timeout plus 2 s): when a call runs past it the driver queues the terminator, drops the rest of that call's audio, counts it (`txTimeouts` in the status) and logs a warning. A cut call never leaves the hat keyed.
- **Stall and stuck-open cutoffs.** If a slot has queued bursts and the modem takes none for 2 s (`StallTimeout`, for example its reported space stays at 0 or 1), the driver logs a warning, drops that slot's transmission as `AbortSlot` does (DMR_ABORT for the slot on a duplex hat, then the terminator) and lets the downlink go idle. On a duplex hat, a transmission that was started and never ended, with no burst written on either slot for `TXHang` plus 2 s, is ended the same way, so the hat does not stay keyed. A call that keeps writing bursts, and a call being received, are not affected. Each change of the duplex transmitter is logged as `mmdvm: duplex tx on` and `mmdvm: duplex tx off` (reason `idle`, `abort` or `stall`).
- **Transmission summary.** When a DMR transmission is fully written, aborted, cut or replaced, the driver logs one line `mmdvm: tx done` with `slot`, `src`, `dst`, `private`, `bursts` (queued, headers and terminator included), `written` (sent to the modem), `dur` (ms from StartTX to the last burst written), and `reason` (`ended`, `aborted`, `cut` by the TX timeout, `replaced`, `timeout` for a stuck-open call, or `stall`). `written` below `bursts` means the modem did not take them all.
- **Abort.** `Abort` (service stop, serial error, panic path) sends DMR_ABORT for both slots, DMR_START 0 and SET_MODE idle. `AbortSlot(slot)` cuts one slot short (DMR_ABORT for that slot, then the terminator) and leaves the other alone. The rf endpoint uses it when a slot is unlinked mid network call (a mode change), and falls back to the normal end of transmission for a radio without it. A mode change during a call therefore stops the transmission at once instead of playing out the queue.
- **Contention.** As in "Routing and contention": an RF call wins over a network call that has not started, a network call on the air is not cut by RF on the same slot, and the loop guard and hang apply unchanged.
- **Duplex.** The hat is set up in duplex (SET_CONFIG with the duplex bit). A duplex hat hears nothing but the radio's wake-up CSBK while idle; the driver answers the first burst it hears with SET_MODE DMR and DMR_START 1, then receives while the hat transmits its downlink, and stops the downlink after the hang. Simplex still works: a simplex hat is put in DMR mode at start-up, and transmits on its one slot without DMR_START.
- **Defaults** (used only where a setting is unset; saved values are never overridden): duplex on, `txInvert` on, RF power 100, `rxLevel` and `txLevel` 50, 115200 baud, `/dev/serial0`. TX delay is 100 ms in transmit mode. `txInvert`, `rxLevel` and `txLevel` are set in `node.json` (0 to 100 for the levels); the settings page keeps them when it saves.
- **Calibrate and TX.** Saving an RX offset changes only the receive offset of the mode that was measured. The TX frequency stays the transmit frequency (receive frequency when unset) with no offset: `txOffsetHz` (up to 1.7.x) is read and ignored. There is no TX calibration.

Still to check on air:

- The duplex wake-up: that the first burst the idle hat reports is the handheld's CSBK and that DMR_START 1 is answered in time for the handheld to send its voice.
- That the handheld accepts the downlink: slot 2, color code, and the reply timing (no early clipping of the Parrot reply).
- Which slot and talkgroup the network sends calls on (BrandMeister slot mapping) and the talkgroup subscription for the group-call test.
- TX delay 100 ms and TX/RX levels 50 on this board.
- The abort on a mode change during a network call (the stop on service stop and the TX timeout cut are confirmed on air).

**Hardware test (owner).** Dummy load on the hat's antenna port, no antenna. Set `rfPower` to a low value (for example 5) in Settings > Radio > Channel first: the default is 100. Handheld close by, on the hat's frequency and color code, slot 2, receive group list with the test talkgroups and Parrot.

1. Set the callsign, DMR ID and frequencies, press Save, and wait for the node to restart. The modem card should say "Transmit is on".
2. Private call to Parrot 9990. Speak a few seconds, release. The Parrot reply should play on the handheld. In the log: the wake-up, DMR_START 1, the header, the bursts and the terminator, with no NAK.
3. A group call from the network side to a talkgroup in the handheld's receive group list (key up another station or use the network's test tool). The call should be heard on the handheld, and the dashboard should show it.
4. Long call: hold the PTT on a group call longer than the TX timeout. Network audio to RF must stop at the timeout (the log shows the timeout), the hat must unkey, and the next call must work.
5. Stop the service (`sudo systemctl stop nodespot-node`) while a call is playing to the handheld. The hat must unkey at once (the carrier detect LED or a spectrum view goes quiet) and the log shows the abort.
6. Set `rfPower` to 0, save, and repeat step 2: nothing should be sent, and the node should behave as in M3.

Stop at once and check the wiring and the settings if the hat stays keyed, the handheld hears nothing, or the log shows NAKs.

### M5: second slot

- DMR_START and short LC; per-slot routing; both slots belong to the selected mode.
- **Test:** a DMR network connected on both slots, a talkgroup on each (TS1 and TS2). Network traffic on both slots at once heard by switching the handheld between slot channels; RF on one slot while the other plays.

### M6: UI, Dashboard, API and backup

- Per-slot dashboard, modem card, API, backup and restore with transmit paused (`txHold`).
- **Test:** back up, restore on the same Pi, see TX off, turn it on, run the M4 Parrot test again.

### Later

- **M7 cross-mode:** DMR RF to ASL, EchoLink, P25 and M17 through the software AMBE vocoder. Done in software (see "DMR radio to ASL, EchoLink, P25 or M17"), with fake-vocoder tests; not yet verified on air. Test: handheld to an ASL test node (placeholder node 1999). The Parrot is not bridged.
- **M8 AMBE repack:** DMR RF to YSF and NXDN without the vocoder. Done for AMBE+2 frames (see "DMR radio to a YSF or NXDN reflector"); YSF Voice FR (IMBE) is skipped.
- **M9 and later:** YSF, NXDN, P25 and M17 on RF (needs another radio), hotspot backup import, BrandMeister static talkgroups, DMRGateway-style rewrite rules, D-Star, then perhaps POCSAG and displays.
- **Two networks on one hat (split timeslots):** one mode per slot, with automatic slot translation and no rewrite rules. Built on branch try/slot-split, not yet released; see "Split timeslots" below and docs/PLAN-slot-split.md.
- **Leveler tools on YSF and NXDN hats (with M9):** Play sample and the guided test (Listen and Talk) work on a DMR hat only, because the sample goes out through the announcement call, which sends DMR only (YSF and NXDN hats get no mode announcements either; only "not linked" is said on a YSF hat, see "YSF radio: not linked"). Both radios use AMBE, and the hat already sends network calls in YSF and NXDN frames, so send the sample (and announcements) as a YSF or NXDN call, with no DMR ID needed, when those modes leave experimental. The guided test stays blocked on those hats until then; the radio level check works on them.

## Test plan

- **Unit:** serial framing round trips, every command builder against hand-checked bytes, GET_VERSION and GET_STATUS for protocol 1 and 2, the DMR_DATA control byte, and the existing `internal/dv/dmr` vectors.
- **Fake modem:** RX, TX, busy, hang, timeouts, loop guard, flow control against reported free space, a modem that stops answering, NAK handling.
- **Fixtures:** serial captures recorded in M2 to M4 replayed in CI. Fixtures are cleaned of IDs and callsigns (replaced with 1234567 and N0CALL) before commit.
- **On air (owner's gear):** the M2 to M6 tests above, always into a dummy load at low power, with the AT-D868UV codeplug set to the hotspot channel.
- **Bench comparison:** the same hat under other hotspot software, for captures when our results differ. Bench only.
- **Regression:** analog presets (`shari`, `uri`, `none`) unchanged; DV modes still work with PCM radios.

## Research list (still open)

- What a "1.6.1" modem speaks. Upstream MMDVM_HS ends at 1.6.0 and protocol 1; M2 settles it on the real hat.
- Raspberry Pi OS overlay names (`disable-bt` against `pi3-disable-bt`, `miniuart-bt`), the `serial0` link and the device class name for `DeviceAllow`.
- Boot and reset GPIO pins for the owner's hat and other common hats (only the MMDVM_HS flash scripts' pins are known).
- Whether Rewind can serve an RF hotspot well, or a Homebrew login to BrandMeister is better.
- Band table per region.

## Owner decisions

1. **Networks:** all of the DMR networks **nodespot** already has: BrandMeister, TGIF and DMR - Other (Homebrew masters, including DMR+). Each slot can be linked to any of them.
2. **Duplex:** the dual-slot hat runs duplex, with both slots in use. Because a duplex hat hears nothing from a handheld until it transmits, M3 receives in simplex and duplex arrives with transmit in M4 (built, to test on air).

Smaller design choices (a CW ID on RF, a separate DMR hang time) are noted where they arise and decided when the milestone is built.
