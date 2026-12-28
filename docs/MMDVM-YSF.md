# MMDVM hat: YSF

Status: works. Voice in both directions, Wires-X and the not-linked warning were
used on the air with **one radio** (a DM-32UV, in DN); the measurements of the
on-air test plan below have not been made.
This page says what was built and why, what the tests prove, what they do not,
and the exact plan for the on-air test. It is part of
[MMDVM.md](MMDVM.md); the NXDN and P25 pages are [MMDVM-NXDN.md](MMDVM-NXDN.md)
and [MMDVM-P25.md](MMDVM-P25.md).

A YSF radio also reaches the other modes except D-Star: see "Other hats to every
mode" in [MMDVM.md](MMDVM.md).

## How to turn it on

In the web app: **Settings, Radio, Channel**, Hat mode card, choose
**YSF** under **Mode of the hat** and press **Save**. The same in `station.radio.mmdvm` of `node.json`:

```json
"mmdvm": { "hatMode": "ysf", "rxFreqHz": 441000000 }
```

## DG-ID

Some reflectors have several rooms, each a DG-ID from 1 to 99. A YSF target
may name one with `#`: `12345#22`, `ysf.example.net:42000#22` or `Name#22`, in
a favorite, a schedule or typed in the tune box. Without `#` there is none.

- The node sends the DG-ID to the reflector when the link comes up and with
  every poll, so it hears that room without transmitting, and puts it in the
  FICH of what it sends.
- A radio on the hat that sends its own DG-ID (1 to 99) has that one used in
  place of the target's.
- The hat always transmits to the radio with DG-ID 0.
- A caller shown by the reflector as `22/N0CALL` appears as `N0CALL`.
- From the radio with Wires-X, a favorite with a DG-ID whose reflector has a
  number is listed under a stand-in room number from 80000 up (80000 plus the
  last four digits of the reflector number, or the next free one). Its
  description is the target, such as `12345#22`.

## What was built

| Piece | Where |
|---|---|
| Commands `YSF_DATA` 0x20, `YSF_LOST` 0x21, SET_CONFIG mode bit 0x04, SET_MODE 3, free-space field of GET_STATUS, low-deviation flag | `internal/native/radio/mmdvm/command.go`, `hatframes.go` |
| Air frame to network voice and back | `internal/native/radio/mmdvm/hat_ysf.go`, using `internal/dv/ysf` |
| Hat frames to the RF endpoint and the YSF client | `hatrx.go`, `internal/native/rf` (`Config.Codec`), `Engine.syncRF` |
| Fake modem with YSF | `internal/native/radio/mmdvm/fake` |

The driver is native Go written from the protocol; nothing is copied from other
projects.

## Implementation choices and the reason for each

1. **The host builds the whole 120-byte air frame; the modem only modulates.**
   `YSF_DATA` carries sync (5 bytes), FICH (25 bytes) and the 90-byte payload.
   Reason: the modem firmware does no YSF framing for transmit, and the repo
   already has the encoders (`internal/dv/ysf`) that the network client uses, so
   one code path serves both. **Received** frames come in the firmware's layout:
   one byte in front (1 when the modem found the sync, 0 when it did not) and,
   on firmware built to send RSSI, two RSSI bytes after the frame. The driver
   strips both where the frame comes in (`hatRXFrame` in `hatrx.go`) and drops a
   frame of any other length. On transmit the frame goes out with a 0 byte in
   front, 121 bytes in all, as MMDVMHost sends it: MMDVM_HS (`CYSFTX::writeData`)
   skips that byte and refuses any other length. Before 1.8.0 it was sent
   without the byte, which the firmware would have refused.
2. **DN (V/D mode 2) and V/D mode 1 voice is received, DN is sent.** Both carry
   five AMBE+2 frames per 100 ms, which is what the YSF network client sends and
   receives (`CodecAMBE`, 7 bytes); only the error protection around them
   differs. So a mode 1 call goes on as DN with its voice bits unchanged, with
   no transcoding and no vocoder. The network client also takes mode 1 from a
   reflector. Reason: the node's RF path moves one codec per radio (AMBE for
   DMR, YSF and NXDN), and DN is what most radios use, so everybody can hear it.
   A mode 1 frame with more than 20 corrected or failed bits in its voice
   (`ysfVD1MaxErrs`) is not voice: anything else read as mode 1 gives 23 or more.
3. **VW (Voice FR, full-rate IMBE) frames are dropped, counted and logged.** The
   driver counts them (`Driver.HatDropped`) and logs once per call at Info:
   `mmdvm: YSF Voice FR (VW) frame dropped: ...`. Reason:
   silently losing audio would look like a broken radio; one line per call does
   not flood the log. The call itself stays up, so DN frames that follow still
   pass. The other direction is guarded in the RF endpoint: a network voice frame
   whose codec is not the radio's is dropped and logged once per call.
   A transmission that gives no voice for any other reason (data,
   frames whose FICH does not decode, only headers) is logged once when it ends,
   at Info: `mmdvm: YSF transmission received without usable voice`, with the
   number of frames of each kind, the bit errors of the sync, and its first six
   frames in hex, sync first (`TestYSFRXNoVoiceLogged`). The modem writes the
   sync of the first frame itself and gives up on a sync with more than 4 of 40
   bits wrong, so the sync figure never goes above 10%. Reason: the tile goes off
   after a second while COS stays on, and nothing else says why.
4. **A header frame starts the call, a terminator or YSF_LOST ends it.** The
   source callsign comes from the CSD1 field of the header (the second 10 bytes).
   Reason: that is where YSF puts it. A communications frame with no header
   before it (late entry) starts a call with an empty source.
5. **The destination field is written as `ALL`, the source as the station
   callsign (upper case, padded to 10).** Reason: the network client does the
   same; receivers show the source.
6. **FICH on transmit: CS 2, FT 6, FN counting 0 to 6, DT 2 (V/D mode 2).** The
   low-deviation bit of the FICH is not set. Reason: these are the values the
   network client already puts in its frames; the bit belongs to the radio's own
   deviation setting and is unverified.
7. **A frame whose FICH does not decode is taken as DN only when the call's
   last good communications frame was DN and the frame itself looks like DN**:
   its data channel passes its CRC, or at most a third of the repetition
   triplets of its five voice channels disagree (a DN frame with 5% bit errors
   disagrees in about 14%, a VW frame read as DN in about 75%). Otherwise it is
   dropped (after a VW or data frame, before any communications frame, or when
   the radio has just switched from DN to VW). Reason: dropping a DN frame for
   a damaged FICH would cut audio, but taking a VW frame as DN would send VW
   bits to the network as AMBE, which is noise. Before 1.8.0 every such frame
   was taken as DN.
8. **A hat mode runs simplex, enables only its own mode in SET_CONFIG and sets
   it with SET_MODE.** Reason: a dual-chip hat needs the chip set to one mode;
   enabling other modes lets the firmware switch away mid-call. The abort path
   sends SET_MODE idle then YSF again, so a stale transmit is cleared.
9. **Transmit follows the same rules as DMR**: it is on once the callsign, DMR
   ID and frequencies are set and the RF power is above 0 (`AllowTX` in
   `cmd/nodespot-node/modem.go`). A call is cut after the TX timeout, and
   dropped when the modem takes no frames for the stall timeout. One radio (a
   DM-32UV) has received it on the air; level and audio quality are not measured.
10. **The transmit level is `txLevel` in `node.json`** (default 50). It is the
    deviation, not the power: 50 is the firmware's nominal deviation and 0 is a
    carrier with no modulation. `YSFLowDeviation` is a driver setting only; the
    on-air test decides whether the node needs it.
11. **"Now calling" follows the air, as on DMR.** The driver works out when each
    frame plays from the hat's buffer, so a call shows from its first frame on
    the air until the hat has played its last one, plus the *Radio delay*
    (`hatFrameTime`, `Driver.ReportsAir`). The same holds for NXDN, P25 and
    D-Star. Reason: the hat holds a second or more of audio, and the tile used
    to go off while the radio still played.

## Verified on the air

With one hat and one DM-32UV on Open25-DM32 firmware:

- The modem takes the YSF configuration and mode, receives and transmits.
- DN voice both ways between the radio and a reflector.

V/D mode 1 was seen on the air as raw frames in the log: one of them, from that
radio, decodes in a test (`TestVD1RadioFrame`). A mode 1 call through the node
has not been tried on the air yet.

## Verified in software only

- Frame builders and parsers: lengths, command bytes, rejection of short frames.
- SET_CONFIG sets only the YSF bit; SET_MODE 3 is sent at start-up.
- RX: a generated header, DN frames and terminator reach the sink as one call
  with the right source and the exact AMBE bytes; `YSF_LOST` ends a call.
- VW: frames are dropped, counted, logged once per call, and DN after them still
  passes.
- A frame with a damaged FICH: in a DN call it passes as DN, also with 5% bit
  errors in its payload; in a VW-only call, after a VW frame, before any
  communications frame, or as the first VW frames after DN it gives no voice;
  after a VW to DN change it passes again (`TestYSFRXLostFICH`).
- The serial layout: literal wire bytes (`E0 7C 20 01`, then `00` frames, and
  `E0 7E` with two RSSI bytes; `E0 03 21` for lost) give one call
  (`TestHatRXWireYSF`), and every layout of lead byte and RSSI is tested for the
  other RX tests. On transmit each `YSF_DATA` is 121 bytes starting with 0
  (`TestHatTXWire`).
- TX: network AMBE frames come out as header, communications frames with five
  AMBE each (padded with silence), terminator; every frame decodes with the repo's
  own decoder.
- V/D mode 1: a call gives the same AMBE bits as its DN counterpart, from the hat
  and from a reflector (`TestYSFRXLostFICH`, `TestRXVDMode1`).
- The Parrot records and replays the radio's own frames (`TestParrotOnOtherHats`).
- A call's start and end on the air follow the hat's buffer (`TestHatAirEvents`).
- Transmit stays refused on a receive-only driver.
- The RF endpoint drops and logs a foreign-codec frame once per call.

All frames in the tests but the one in `TestVD1RadioFrame` are made with the
repo's own encoders, so such a test can only prove the encoder and decoder agree
with each other.

## Not verified (assumptions that need the air)

- The space field of GET_STATUS, which the timing of "Now calling" uses, follows
  MMDVMHost's table and was not checked by itself.
- Any other radio than the DM-32UV, and any Yaesu radio.
- The RX offset and deviation needed for a clean decode.
- DG-ID on a real reflector: it was built from the source of pYSFReflector3
  and YSFGateway and has not been tried on a DG-ID reflector.
- The hat writes DG-ID 0 on transmit, so radios set to another DG-ID may not
  open their squelch.
- Voice quality of DN through the node (frame boundaries, silence padding).

## On-air test plan

Equipment: the hat on a dummy load first, power at the lowest setting, one YSF
radio (a handheld) close by on a UHF channel inside the hat's band, and a
second receiver or spectrum display if available. Use placeholder identities in
any shared logs (N0CALL). Do each step before the next; stop at the first
failure and record the log.

1. **Start-up.** Set `hatMode: "ysf"` and a receive
   frequency. Start the node and read the modem card and log. Expected: modem
   answers, mode YSF enabled, no NAK on SET_CONFIG or SET_MODE. A NAK means the
   mode bit or mode number is wrong.
2. **RX offset calibration.** With the hat mode saved as YSF, start the receive
   tuner (receive only, power 0) and hold PTT in plain YSF DN until it is done.
   Save its suggestion (`ysfRxOffsetHz`). Repeat on a second frequency.
   Record: the good range, and the callsign error rate at the suggestion.
3. **Low and high deviation.** Receive the same call with the handheld set to
   normal deviation and then to its narrow setting (and the hat's
   `YSFLowDeviation` off, then on). Record which combination decodes cleanly. The
   result decides whether `YSFLowDeviation` needs a setting in the node.
4. **DN and V/D mode 1 voice quality (RX).** Do this in both modes. Link the node to a YSF reflector (placeholder host
   `ysf.example.net`) and a second node (placeholder 1997) listening. Talk 10
   seconds with a counted phrase. Judge intelligibility; count dropped or
   repeated frames in the log. A DN frame is five AMBE frames, so a lost frame
   shows as a 100 ms gap.
5. **VW drop.** Set the handheld to Voice FR (full rate) and key. Expected: the
   call shows, no audio reaches the reflector, one log line "YSF Voice FR (VW)
   frame dropped" per call, and `HatDropped` rises. Then switch back to DN and
   confirm the next call passes.
6. **FICH and DG-ID handling.** Set the handheld DG-ID to 0, then to 5, then to
   99. Record whether the node still receives each. Expected: all pass (the node
   receives any DG-ID, and sends 1 to 99 on to the reflector). Check the FICH fields in a debug log: FI, CS, FN and FT should
   count 0 to 6 in a long call.
7. **TX.** Into a dummy load, at the lowest RF power and with `txLevel` at 50,
   send a call from the reflector side. Watch the handheld: it must open
   squelch, show the source callsign and play intelligible audio. Adjust
   `txLevel` in steps while measuring deviation on a service monitor; record the
   level that gives the radio's nominal deviation. Then check both deviation settings again.
   Finally test the timeout and an abort by stopping the service mid-call: the
   transmitter must drop within a second.
8. **Results.** Record every number above in this page's "Verified" list.
