# MMDVM hat: P25

Status: experimental, disabled by default. **Tried on the air with one radio**
(a Baofeng DM-32UV with the Open25-DM32 firmware, 2026-12-22): voice works from
the hat to the radio, and the radio is received once its frequency error is
corrected (see "Frequency error"). The rest of the test plan is open.
Part of [MMDVM.md](MMDVM.md); see also [MMDVM-YSF.md](MMDVM-YSF.md) and
[MMDVM-NXDN.md](MMDVM-NXDN.md).

A P25 radio also reaches the other modes except D-Star: see "Other hats to every
mode" in [MMDVM.md](MMDVM.md).

## How to turn it on

In the web app: **Settings, Station, Radio**, MMDVM hat card, tick
**Experimental modes** under **Hat mode**, choose **P25** and press **Save**.
The setting is `experimentalModes` in `station.radio.mmdvm` of `node.json`
(default off); without it the hat mode shows "P25 (Not tested yet)" as a
disabled choice. Unticking it switches the hat back to DMR. The same in
`node.json`:

```json
"mmdvm": { "hatMode": "p25", "experimentalModes": true, "p25Nac": 659, "rxFreqHz": 441000000 }
```

The web app shows and takes the NAC in hex, as radios do (**P25 NAC (hex)**,
usually 293); `node.json` keeps it as a decimal number: 293 hex is 659, and F7E
hex (receive any NAC) is 3966.

The backend refuses `hatMode: "p25"` without the experimental setting, and a
node that loads such a file anyway runs DMR.

## Frequency error

P25 needs the radio and the hat close to the same frequency. A radio a few
hundred Hz off may light nothing in nodespot although it hears the hat well.
On the radio above, the P25 transmit carrier was about 500 Hz high, while its
YSF was not. What worked: `P25 TX offset` at -500 Hz in the radio (Settings,
Advanced in that firmware) and the hat's usual RX offset (150 Hz on that hat)
in nodespot. If the radio has no such setting, change the RX offset in nodespot
instead, by the same amount the other way (650 there); not both.

The `nodespot-node` log tells what happens to a transmission that shows no
call:

- `P25 frame received and ignored: NAC 123, this hat is set to 293`: set the
  same NAC on both.
- `P25 frame received and ignored: too many bit errors to read its NAC`: the
  hat hears P25, but badly; change the RX offset.
- nothing: the modem found no P25 frame at all. Check the receive frequency and
  the radio's mode, then the RX offset.

Each received transmission ends with a line with the bit error rate of its
voice (`P25 transmission received`, `ber`): the best RX offset is the one with
the lowest rate.

## What was built

| Piece | Where |
|---|---|
| `P25_HDR` 0x30, `P25_LDU` 0x31, `P25_LOST` 0x32, SET_CONFIG bit 0x08, SET_MODE 4, P25 space field and TX level | `mmdvm/command.go`, `hatframes.go` |
| P25 Phase 1 air frames (sync, NID, status symbols, link control, low speed data, IMBE voice) | new package `internal/dv/p25air` |
| Call logic and NAC filter | `mmdvm/hat_p25.go` |
| IMBE interleave for the air | `internal/dv/ysf` (`InterleaveIMBE`, shared with YSF Voice FR) |
| RF endpoint with an IMBE codec | `internal/native/rf` (`Config.Codec`) |

## Implementation choices and the reason for each

1. **The host builds the air frame.** An LDU1 or LDU2 is 216 bytes (1728 bits:
   1680 data bits plus a 2-bit status symbol after every 70 data bits). The modem
   only modulates. Reason: same as for YSF and NXDN. Received frames come
   with one byte in front (1 when the modem found the sync in that frame, 0
   when it carries on without) and, on firmware built with SEND_RSSI_DATA,
   two RSSI bytes after; the driver strips them where the frame comes in
   (`hatRXFrame`). MMDVM_HS sends every frame of a call as 216 bytes, a
   terminator too (P25RX.cpp). Transmitted frames also get a byte in front
   (0, as MMDVMHost sends): MMDVM_HS's CP25TX skips it and refuses a frame
   shorter than 1 + 18 bytes, so without it the first sync byte was lost.
2. **The `p25air` package was written from the standard as remembered and is
   now checked against MMDVMHost.** It holds the sync word, the NID (12-bit NAC
   and 4-bit DUID protected by BCH(63,16), then a last bit that is 1 for LDU1
   and LDU2 and 0 for the other data units, as MMDVMHost's P25NID.cpp sets
   it; receive does not check that bit; up to 8 wrong bits of the 63 are
   corrected), the nine IMBE frames, the link
   control words and the low speed data (both words together, before the
   ninth voice block). Whole LDU1 and LDU2 frames made with MMDVMHost's code
   (`internal/dv/p25air/testdata`) decode here, and the encoder gives the
   same bits apart from the status symbols. A review found three mismatches,
   now fixed: the NID last bit was an even parity (half the NACs of each data
   unit refused), the fourth Hamming (10,6,3) check used the wrong data bits
   (a single bit error could break the link control), and voice block 9 sat
   between the two low speed data words.
   The sync word of a received frame is not compared: the modem has already
   found it, accepts it with some bit errors and passes the bits on as they
   came. Before this, one wrong bit in the sync or the NID dropped the frame.
3. **Link control is Reed-Solomon (24,12,13) over GF(64)** in an LDU1 (9 bytes:
   LCF, manufacturer, service options, destination, source) and **encryption sync
   RS(24,16,9)** in an LDU2 (12 bytes: message indicator, algorithm, key ID). Each
   6-bit word gets a Hamming (10,6,3) code. Reason: that is the standard's layout.
   **On receive, RS errors are only flagged, not corrected.** Reason: a first
   version needs to show if real frames decode at all before it earns a corrector.
4. **IMBE, 11 bytes per 20 ms, nine per LDU.** The network client's P25 codec is
   IMBE (`CodecIMBE`). Reason: the RF endpoint is codec-aware
   (`rf.Config.Codec`), so a P25 hat links to the P25 reflector with no
   vocoder. DMR, YSF and NXDN need one through this hat (see the badge matrix in
   MMDVM.md).
5. **No header data unit (HDU) is sent on transmit.** Receivers join on the
   first LDU1. Reason: an HDU adds message-indicator and key state for a first
   test that sends clear voice only. If radios fail to open on LDU1 alone, add the
   HDU (the frame builder and the 99-byte `P25_HDR` command exist).
6. **The call ends with a terminator data unit (TDU).** If the call stops in the
   middle of an LDU pair, the last LDU is padded with IMBE silence and the pair
   finished. Reason: radios expect LDU1 and LDU2 in pairs.
7. **NAC filter on receive.** Frames whose NAC differs from `p25Nac` (default
   0x293, 659, when the setting is left out) are ignored; NAC 0xF7E means
   "receive any". Transmit uses `p25Nac`. An explicit `"p25Nac": 0` is NAC 0,
   not the default: before 1.8.0 the driver turned 0 into 0x293. Reason: the standard's usual default and the way to keep a busy
   channel out of the node.
8. **An LDU1 starts a call from its link control, if that is a voice call
   format.** Only a group voice channel user (first byte 0x00: 24-bit source,
   16-bit talkgroup) or a unit to unit voice channel user (0x03: 24-bit source
   and destination, a private call) names the caller, read as MMDVMHost reads
   them (`CP25Data::decodeLDU1`). Any other link control (a channel grant, a
   protected or manufacturer's format) does not start a call with its bytes
   and does not replace the caller of a running call; its voice still
   plays. An LDU1 with no voice call link control (damaged, or another
   format) is held, with the LDUs after it, until an LDU1 names the caller,
   up to 450 ms: link control comes every 360 ms (LDU1, LDU2, LDU1), and 90
   ms is left for the modem and serial link to be late. The call then starts
   with the caller and the held voice (up to 27 frames) goes out at once. If
   the hold runs out, or the transmission ends (TDU, `P25_LOST`, a header
   data unit or terminator reported as `P25_HDR`, or no frame for longer
   than the receive timeout) first, the call starts as unit 0 to 0 with the
   held voice. Its header carries when the radio keyed up (`Keyed`): if the
   link changed since, the call goes nowhere; once its header is taken it
   belongs to that link session (`network.SessionTX`), so a call still
   queued for the network when the link changes goes nowhere too. A
   frame of another NAC (an LDU or a `P25_HDR`) is not activity: it
   neither keeps a call or a hold open past the receive timeout nor ends
   it. A caller named
   later is given to that call in place (same call number and voice, no
   second header, the last call shows the caller). Before 1.8.0 such a call
   started as unit 0 and was split in two when the caller turned up. Before 1.8.0 every format was read as a group call, so a
   channel grant mid-call showed a made-up caller. A voice call link control
   for another call (another source, destination or group/private type) ends
   a running call whose caller is known and starts the new one, so a call whose terminator was
   lost does not carry its destination into the next; before 1.8.0 only a
   new source did. An LDU2 with no LDU1
   before it is ignored. A TDU, TDU with link control or `P25_LOST` ends the
   call, and so does a header data unit: it starts a new transmission, even
   from the same caller. `P25_HDR` (an HDU, or a terminator some firmware
   sends this way) is checked for the NAC and read the same way; before
   1.8.0 it only counted as activity.
9. **Simplex, one mode in SET_CONFIG, transmit under the same rules as DMR**, as
   in the YSF page. The deviation is `txLevel` in `node.json` (default 50, the
   firmware's nominal deviation); it is not the power.

10. **The radio volume lowers P25 voice too** (`voiceLevelDb`, 0 to -24 dB, see
    "Radio volume" in MMDVM.md). Only the 6-bit gain index of each IMBE frame is
    rewritten (`imbe.ShiftGain`); at 0 dB, with the leveler off, frames go out
    as they came.

11. **Calls are leveled as on the other hats** (since 1.8.0; "Radio volume" in
    MMDVM.md). The leveler decodes a copy of each P25 call with the node's own
    IMBE decoder to measure it, so it needs no AMBE vocoder, and changes only
    the gain index of the frames the radio gets. The calls of every other mode
    are leveled as audio by the AGC and encoded 13 dB lower, to the same point.
    There is no level check, outgoing level or guided test on a P25 hat.

## Verified in software only

- Bit errors: an NID with up to 8 wrong bits is read, 9 are refused, and random
  bits are not taken for a NID; a call with 2.5 % of its bits wrong, sync
  included, comes through (`TestP25RXWithBitErrors`). An ignored transmission is
  logged once (`TestP25RXIgnoredIsLogged`).
- The radio volume: decoded IMBE speech drops by the set amount
  (`TestShiftGainLevel`), and the hat applies it, also in mid-call
  (`TestP25VoiceLevel`).
- The leveler: calls from -18 to -43 dBov reach the radio within 4 dB of each
  other, with no vocoder (`TestP25HatLevelsCalls`).
- `p25air` against MMDVMHost vectors: the NID of 7 NACs by 7 data units, all
  64 Hamming (10,6,3) code words with every single bit error corrected, and a
  whole LDU1 and LDU2 (voice, link control, encryption sync, low speed data)
  both ways; every single bit error in an LDU1's link control is corrected.
- `p25air` self round trips: an LDU1 and LDU2, status symbols at their
  positions, a TDU.
- The command frames and the fake modem's P25 handling.
- RX: an LDU1, LDU2 and TDU give one call with the right source and destination
  and 18 exact IMBE frames; a frame with another NAC is ignored. MMDVMHost's
  own LDU1 and LDU2, sent as literal wire bytes (`E0 DC 31 01`, `E0 DE` with
  RSSI, `E0 03 32` for lost), give the same call (`TestHatRXWireP25`).
- Link control formats: a channel grant, a protected and a manufacturer's
  format neither start a call with their bytes nor replace the caller; a
  group talkgroup is read from 16 bits; a unit to unit call stays private in
  the last call after it ends (`TestP25RXOtherLinkControl`,
  `TestP25RXLinkControlFields`).
- Late entry: an LDU1 with a channel grant, its LDU2 and an LDU1 naming the
  caller give one call with all 36 frames, also at the real 180 ms pace
  (`TestP25RXLateEntry`); a caller named after the hold ran out keeps the
  call (`TestP25RXLateIdentity`); lost, TDU and silence during a hold give a
  call from unit 0 with all the voice (`TestP25RXHeldThenEnds`); silence
  longer than the receive timeout but shorter than the hold splits two
  transmissions (`TestP25RXHeldSilence`); an HDU, TDU or TDULC as `P25_HDR`
  splits a held or a running call, one with another NAC does not
  (`TestP25RXHeaderSplits`); a frame of another NAC between two
  transmissions further apart than the receive timeout does not join them
  (`TestP25RXForeignNACSilence`); a held call is passed to no one if the
  link changed after it keyed up (`TestHatRXKeyed`,
  `TestRFCallKeyedBeforeLinkChange`), nor if it was still queued when the
  link changed (`TestHatRXRetuneWithQueuedCall`, `TestSessionTX`).
- An explicit NAC 0 is kept: NAC 0 calls pass, 0x293 calls are filtered and
  transmitted frames carry NAC 0 (`TestP25NACZeroIsKept`).
- TX: 18 IMBE frames give an LDU1, an LDU2 and a TDU that decode back to the same
  voice and link control.
- The RF endpoint carries IMBE both ways and refuses a mode with the other codec.

The MMDVMHost vectors show the frame matches MMDVMHost's; they do not show
that a radio decodes it.

## Not verified (the risks)

- The **values of the status symbols** (the idle value used is 0x2;
  MMDVMHost leaves them to the modem).
- That radios other than the one tried accept a call with no HDU.
- That an LDU1 with errors in its RS words is still worth decoding as voice.
- RX offset and deviation, beyond the one radio and hat tried.
- The new radio volume and the bit error correction, on a real radio.

## On-air test plan

Equipment: the hat into a dummy load at the lowest power, one P25 Phase 1 radio
(conventional, clear voice, no encryption) on a UHF channel in the hat's band,
a spectrum display or service monitor. Use the placeholder NAC 659 and unit
1234567 in shared logs.

1. **Start-up.** `hatMode: "p25"`, `experimentalModes: true`, receive frequency,
   `p25Nac: 659`. Expected: no NAK on SET_CONFIG or SET_MODE; modem mode P25.
2. **NAC.** Set the radio to NAC 659 and key. Expected: a call starts with the
   radio's unit ID. If nothing is heard, set `p25Nac` to 3966 (0xF7E, any NAC) and
   try again; if that works, the NID layout is right but the NAC differs, and if
   it does not, suspect the NID (BCH, parity) or the sync word. Then try NAC 1 on
   the radio with the node at 659: it must be ignored.
3. **RX offset.** Sweep the offset in steps while keying every few seconds and
   record the range where LDU1 decodes (NID ok, link control ok). Use the centre.
4. **Deviation.** Receive with the radio's normal setting, then check the
   modulation with a monitor. P25 Phase 1 is C4FM at fixed deviation, so a
   decode failure at a good offset points to the modem's input level, not a mode
   setting. Record the RX level that decodes best.
5. **Voice quality, RX.** Talk 10 seconds to a P25 reflector (placeholder
   `p25.example.net`) with a second listener. If link control decodes but the
   audio is garbled, suspect the IMBE interleave. Save the raw LDU for comparison.
6. **Link control.** Group call, then a unit-to-unit call. The node must show
   group or private, and the right source and destination.
7. **TX.** Lowest RF power, `txLevel` at 50, into a dummy load; send a
   reflector call. First check the carrier on a spectrum display: modulation
   present, no spurs. The radio must open on the LDU1 (no HDU). If it does not, add an HDU and retest. Adjust `txLevel` in
   steps and measure deviation; record the level that gives the standard C4FM
   deviation (the radio's documentation or a service monitor's P25 mode will say
   which). Record the TX offset by counting the carrier.
8. **Pairing.** Send a call that ends mid-LDU (stop the reflector call at an odd
   moment). The radio must receive the padded last LDU pair and the TDU and
   drop squelch cleanly.
9. **Abort.** Stop the service mid-call; the transmitter must stop within a
   second.
10. Record results here; remove the "Not tested yet" UI label only when steps 1
    to 9 pass.
