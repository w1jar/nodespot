# MMDVM hat: NXDN

Status: implemented in software, **not tested on the air** beyond a first
reception (see "Receive offset"), disabled by default.
Part of [MMDVM.md](MMDVM.md); see also [MMDVM-YSF.md](MMDVM-YSF.md) and
[MMDVM-P25.md](MMDVM-P25.md).

An NXDN radio also reaches the other modes except D-Star: see "Other hats to every
mode" in [MMDVM.md](MMDVM.md).

**NXDN 4800 (6.25 kHz) only.** The MMDVM_HS firmware has no NXDN 9600 (12.5 kHz)
mode, so set the radio's channel to 4800, also called NXDN48, 6.25 kHz or "very
narrow". Some radios start on the other one: a DM-32UV on the Open25-DM32
firmware sets new NXDN channels to 9600.

## How to turn it on

In the web app: **Settings, Station, Radio**, MMDVM hat card, tick
**Experimental modes** under **Hat mode**, choose **NXDN** and press **Save**.
The setting is `experimentalModes` in `station.radio.mmdvm` of `node.json`
(default off); without it the hat mode shows "NXDN (Not tested yet)" as a
disabled choice. Unticking it switches the hat back to DMR. The same in
`node.json`:

```json
"mmdvm": { "hatMode": "nxdn", "experimentalModes": true, "nxdnRan": 1, "rxFreqHz": 441000000 }
```

The backend refuses `hatMode: "nxdn"` without the experimental setting, and a
node that loads such a file anyway runs DMR.

### Receive offset

NXDN 4800 has narrow deviation (±1050 Hz at the outer symbols) and the firmware
does not correct the frequency for it by default, so it takes less frequency
error than DMR or YSF. A radio that works in those modes can be silent in NXDN:
the hat's receive (COS) LED stays dark, and the node hears nothing. The LED
lights on the NXDN sync word, before the RAN matters.

**NXDN receive offset (Hz)**, next to **NXDN RAN** (`nxdnRxOffsetHz`, ±100000),
is used instead of **Receive offset** while the hat runs NXDN. Empty uses the
receive offset; 0 means no offset. The receive tuner and `nodespot-node
calibrate` measure DMR and set only the receive offset, so find this one by hand:
change it in 100 Hz steps, key the radio at each, and use the middle of the range
that works. First on-air result (2026-12-22, one DM-32UV on Open25-DM32): nothing
at +150 Hz, received at +500 Hz.

## What was built

| Piece | Where |
|---|---|
| `NXDN_DATA` 0x40, `NXDN_LOST` 0x41, SET_CONFIG bit 0x10, SET_MODE 5, NXDN space field and TX level | `mmdvm/command.go`, `hatframes.go` |
| 48-byte air frame to and from the 33-byte network payload | `mmdvm/hat_nxdn.go`, using `internal/dv/nxdn` |
| Call logic | `hat_nxdn.go` (mirrors the NXDN network client) |
| Frames to the NXDN client | `hatrx.go`, `internal/native/rf`, `Engine.syncRF` |

## Implementation choices and the reason for each

1. **The host builds the 48-byte air frame** (frame sync word, LICH, SACCH and
   two 144-bit halves), scrambled, and the modem only modulates. Reason: the
   modem does no NXDN framing; the repo already encodes and decodes these
   fields for the network side. Received frames come with one byte in front (1
   when the modem found the sync, 0 when not) and, on firmware built to send
   RSSI, two RSSI bytes after; the driver strips both where the frame comes in
   (`hatRXFrame`) and drops any other length. Transmit sends a 0 byte and then
   the 48 bytes, as MMDVMHost does: MMDVM_HS (`CNXDNTX::writeData`) skips that
   byte and refuses any length but 49. Before 1.8.0 the byte was missing.
2. **Conversion to the network's 33-byte payload and back**
   (`rfToPayload`, `payloadToRF`), then the same `ParsePayload` the NXDN client
   uses. Reason: one call-state machine (voice call header, voice, TX release)
   for the network and the radio.
3. **Voice halves reuse the DMR AMBE+2 FEC and interleave** (`dmr.EncodeAMBE`
   and `dmr.DecodeAMBE`): 2 voice codewords of 72 bits per half. Reason: both
   systems use the same vocoder frame with the same protection in the sources
   available, and it avoids a second implementation. **This is the largest
   unverified assumption** on this page.
4. **The scrambler is applied on transmit and removed on receive.** Reason: NXDN
   whitens the frame after the sync word.
5. **A half that does not carry voice is read as FACCH1** (CRC-12 checked); a
   failed CRC is passed on as a corrupted message so the call logic ignores it.
6. **Late entry holds the voice until the caller is known, up to 560 ms.**
   A call header starts the call at once, as does a voice frame whose stolen
   FACCH1 half is a voice call (VCALL) message with a good CRC (the other
   half's voice still goes out). A voice frame with neither is held, with
   the frames after it, until a VCALL names the caller: in a FACCH1, or read
   from the SACCH of a whole superframe (parts 1/4 to 4/4 in order, each CRC
   good, one RAN; anything else drops the parts read so far, as does a
   frame that does not decode or a part more than 120 ms after the one
   before, since parts either side of a gap may be two callers'). The call then
   starts with the caller and the held voice goes out at once, so the
   network gets one call. Joining at part 2/4 waits longest, 480 ms; 560 ms
   leaves one frame for the modem and serial link to be late. If the hold
   runs out, or the transmission ends (TX release, `NXDN_LOST`, or no frame
   for longer than the receive timeout, found by the timer or by the next
   frame) first, the call starts as unit 0 to 0 with the held voice. A
   held call's header carries when the radio keyed up (`Keyed`): if the
   link changed since (a tune, an unlink, a restart, another mode on the
   radio's slot), the call goes nowhere, not to the new reflector. After
   its header is taken, a call belongs to the link session it was taken
   in (`network.SessionTX`, as on D-Star): still queued for the network
   when the link changes, it goes nowhere too. A frame that does not
   decode, or a gap between SACCH parts, drops only the SACCH parts read
   so far: the voice stays held. A caller named
   later in a call from unit 0 is given to that call in place: same call
   number and voice, no second header (the network keeps unit 0), and the
   last call shows the caller. A call header while voice is held, or while
   a call from unit 0 runs, is a new transmission: the earlier voice goes
   out as its own call from unit 0, which ends before the new call starts.
   Once the caller is known, a VCALL for another call (another source,
   destination or group/private type) in a header or a FACCH1 ends the call
   and starts the new one, so a call whose TX release was lost does not
   carry its destination into the next; the SACCH (CRC-6) never ends a call.
   Reason: one call with the right caller on the network, no silence added
   mid-call. Before 1.8.0 a late entry with no FACCH1 VCALL was unit 0, a
   FACCH1 VCALL later split it into two calls, and only a new source ended
   a call. A missed TX release between a call from unit 0 and a new caller
   who sends no header cannot be told from a late caller; that voice goes
   to the new caller.
7. **RAN.** Transmitted in the SACCH, 0 to 63 (`nxdnRan`, default 0). On receive
   the RAN is not filtered. Reason: first tests should hear everything; filtering
   is a one-line change once the air shows what radios send.
8. **Codec is AMBE+2, 7 bytes.** Reason: the NXDN network client carries AMBE
   (`CodecAMBE`), so DMR and YSF DN frames pass without a vocoder.
9. **Simplex, one mode in SET_CONFIG, transmit under the same rules as DMR**, as
   in the YSF page. The deviation is `txLevel` in `node.json` (default 50, the
   firmware's nominal deviation); it is not the power.

## Verified in software only

- Command frames, lengths and mode bits.
- `payloadToRF` and `rfToPayload` round-trip header, voice and release payloads,
  and a broken sync word is refused.
- RX of a generated header, voice and release gives one call with the right
  source, destination and exact AMBE bytes, for every layout of lead byte and
  RSSI, and from literal wire bytes (`E0 34 40 01`, `E0 36` with RSSI, `E0 03
  41` for lost; `TestHatRXWireNXDN`).
- Late entry on a voice frame with a VCALL in the first or the second half
  gives a call from 1997 to 2002 with the other half's voice; without a VCALL,
  unit 0 to 0 (`TestNXDNRXLateEntry`).
- Late entry from the SACCH, joining at each of the four parts, gives one call
  with the caller and every frame (`TestNXDNRXLateEntrySACCH`), also at the
  real 80 ms pace from part 2/4 (`TestNXDNRXLateEntrySACCHPaced`); a part
  from another RAN, out of order, with a bad CRC, or a message that is not a
  VCALL gives unit 0 (`TestNXDNRXLateEntrySACCHStrict`). A caller named
  after the hold ran out (FACCH1 or SACCH) keeps the call
  (`TestNXDNRXLateIdentity`); a header during a hold or a call from unit 0
  starts a separate call (`TestNXDNRXHeaderEndsUnnamed`); lost, TX release
  and silence during a hold give a call from unit 0 with all the voice
  (`TestNXDNRXHeldThenEnds`); silence longer than the receive timeout but
  shorter than the hold splits two transmissions, by the timer or the next
  frame (`TestNXDNRXHeldSilence`); SACCH parts either side of frames that
  do not decode or of a gap are not joined (`TestNXDNRXSACCHBroken`). A held
  call carries its key-up time, a call started at once none
  (`TestHatRXKeyed`); a call keyed before a retune, relink or mode change on
  the slot is passed to no one (`TestRFCallKeyedBeforeLinkChange`,
  `TestRFCallKeyedBeforeModeLinked`); a call taken while linked to one
  reflector and still queued after a retune reaches neither, with the real
  network client and two loopback reflectors
  (`TestHatRXRetuneWithQueuedCall`); `StartTXIn` refuses a session that a
  Tune, an Unlink or the end of Run ended (`TestSessionTX`).
- TX of eight AMBE frames gives header, two voice frames and a release frame
  that decode back to the same AMBE bytes and call IDs.

All frames are made with the repo's own encoders, so this only proves they agree
with each other.

## Not verified

- Command bytes 0x40 and 0x41 (before 1.8.0 they were wrongly 0x20 and 0x21,
  YSF's), mode bit 0x10, SET_MODE 5 and the status space position follow
  MMDVMHost's command table but are not checked against a modem.
- The serial layout in both directions (choice 1) is taken from the MMDVM_HS
  and MMDVMHost sources, not from a modem.
- The AMBE+2 FEC and interleave inside NXDN (choice 3).
- The LICH values, FACCH1 and SACCH layouts as real radios send them.
- RAN and the call-start behavior of real radios (does a radio repeat the voice
  call header? does it send a TX release?).
- RX offset and deviation.

## On-air test plan

Equipment: the hat into a dummy load at the lowest power, one NXDN radio
nearby on a UHF channel in the hat's band, and a spectrum display if available.
Use placeholder IDs (unit 1997, group 2002) in shared logs.

1. **Start-up.** Set `hatMode: "nxdn"`, `experimentalModes: true`, a receive
   frequency and `nxdnRan: 1`. Start the node. Expected: no NAK on SET_CONFIG or
   SET_MODE, modem state NXDN.
2. **RX offset.** Key the radio (RAN 1, a known unit ID) repeatedly and sweep
   `nxdnRxOffsetHz` as in the YSF plan, noting where the voice call header decodes with a
   correct source. Choose the centre of the range. Record the range width.
3. **Rate and deviation.** The radio must be on 4800 / 6.25 kHz; the hat cannot
   decode 9600 / 12.5 kHz. With a service monitor, check the radio's deviation:
   ±1050 Hz at the outer symbols, ±350 Hz at the inner ones.
4. **RAN.** Set the radio RAN to 1 (matching), then 2, then 0. Record whether
   each is heard. The node does not filter, so all should pass; a radio that
   needs a RAN match to open its own squelch will show it on transmit.
5. **Voice quality, RX.** Talk 10 seconds with a counted phrase to an NXDN
   reflector (placeholder `nxdn.example.net`) with a second listener. If the audio
   is garbled and the header decodes correctly, the AMBE FEC assumption is wrong:
   save the raw frames from the debug log and compare the voice bits against
   what the radio should send.
6. **Late entry.** Start the node mid-call (key the radio, then restart the
   listener). Expected: a call with unit 0 and audio; no crash.
7. **TX.** Lowest RF power, `txLevel` at 50, into a dummy load, send a
   reflector call. The radio must show the call and play clear audio. Adjust
   `txLevel` in steps with a service monitor and record the
   level for nominal deviation (±1050 Hz at the outer symbols). Record the TX offset by measuring
   the carrier on a frequency counter.
8. **Abort.** Stop the service mid-call; the transmitter must stop within a
   second and the next call must work.
9. Record results here and remove the "Not tested yet" UI label only when steps
   1 to 8 pass.
