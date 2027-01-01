# Opus audio on AllStar links (48 kHz)

Since 1.9.10 (issue 200). An AllStar link between two nodes that support it carries Opus at 48 kHz instead of µ-law at 8 kHz. Every other link works as before.

## On the link

- **Offer.** Our NEW offers Opus alone. Opus is bit 34 of Asterisk's formats, so it exists only in the 64-bit elements: FORMAT2 and CAPABILITY2 are opus, CODEC_PREFS is `f` (Opus) and FORMAT is 0, all as Asterisk sends them; CAPABILITY is ulaw. A node that knows no 64-bit formats sees an ordinary ulaw call.
- **Why alone.** With both offered, Asterisk picks by its own list, not by what the caller asks for (`codecpriority=host`, as AllStar sets it). That list usually has ulaw first, so a node that has Opus would still pick ulaw, whatever order of preference the caller sends.
- **Answer.** ACCEPT names the codec. For an incoming call we pick Opus when the caller offers it, else ulaw.
- **Refused for the codec.** An Asterisk without Opus rejects the call with "Unable to negotiate codec". The node then calls again at once with ulaw, as 1.9.9 does, and logs `allstar: no Opus at the far node, calling again with ulaw`.
- **Voice frames.** A full voice frame has the subclass byte `0xa2`; full and mini frames carry one raw Opus packet each. We send 20 ms packets, mono, at 64 kbit/s, which is what µ-law takes. We play packets of 10 to 120 ms (multiples of 10 ms), in any Opus mode (SILK, hybrid, CELT). When a long packet comes too late for its first part, the rest of it is still played.
- **What we play** goes by the subclass of the last full voice frame, so a far node may change the codec during a call.
- **Lost packets** are concealed by the decoder, fading, for up to 100 ms, then silence.

The setting is "Opus audio (48 kHz)" under AllStar, Advanced (`opus`, on by default). It is saved only while it is off: a node older than 1.9.10 does not start with a configuration that has it (`unknown setting "opus"`), so turn Opus on again before going back to an older version. The dashboard tile of a node linked with Opus shows HD, left of the gear; see "Turning HD off". The log says which codec a link got (`allstar: codec`), for a call we placed, whether we offered Opus and the format the far node answered (0x4 is ulaw, 0x400000000 Opus), and so does `link.codec` in the mode's status.

**Turning HD off.** Click HD on the tile. "HD connections" is the same setting as `opus`, for all nodes. A change is taken while the mode runs (`mode.LiveSetter`): registration and the listener for incoming links stay up. The codec is settled when a call starts, so a link we made is called again, unless it has the codec it would get anyway (the far node has no Opus). An incoming link is the far node's call and stays as it is; the change counts from the next one. While the setting is off the tile shows a grey HD to turn it on again. "HD in Listen" is for Listen in that browser only, see below.

The codec is `github.com/pion/opus`, in pure Go, as the packages are built without cgo. On a server CPU 20 ms take about 0.12 ms to encode and 0.03 ms to decode, with no allocations. TX audio above Standard adds about 0.06 ms to a call the radio transmits.

## In the node

The node works on 20 ms frames at 8 kHz, and still does: nearly every call starts and ends there. An Opus call has the same 20 ms at 48 kHz beside each of them. Both travel as one value (`audio.Sound`), so there is one path: the same queues, timeouts, gain and AGC calls for every call, and a fix there is a fix for both rates.

- The 8 kHz frame is made from the 48 kHz one with the filter the sound chip's audio always went through. Levels, squelch of silence, DTMF and the meters are taken from it.
- The 48 kHz frame gets the same gain and AGC (each side keeps its own AGC level, as the 8 kHz side may have been through the radio's filters), and goes only to what can use it.
- An 8 kHz call has no 48 kHz frame, and nothing is converted for it unless a USB sound device runs at 48 kHz.

`TestBothRatesOneBehaviour` plays the same calls with and without the 48 kHz frame (late audio, bursts, timeouts, a local station that cuts in, keypad commands) and expects the same 8 kHz audio, PTT and drops both times.

| Where | Audio of an Opus call |
|---|---|
| Listen in the browser | 48 kHz |
| Push-to-talk from the browser | 48 kHz |
| USB sound device with no radio behind it | 48 kHz both ways, when it is picked as the radio interface |
| SHARI, SA818 and K4H818 radio boards | 8 kHz; to the radio up to 5, 5.5 or 6 kHz of audio, when picked |
| Any other analog radio | 8 kHz |
| MMDVM hats, digital modes, recordings | 8 kHz |

**Radios.** Unless more TX audio is picked, the bandwidth on the air does not change. A transmitter gets the 8 kHz audio, with the filters, pre-emphasis and levels it always had; `TestOpusChangesNothingOnTheRadio` checks that it is the same sample for sample as from an 8 kHz call. It still gains from the cleaner source.

**TX audio.** Since 1.9.12 the Channel page of an SA818 or K4H818 board has "TX audio" (`radio.fmAudioHz`: 5000, 5500 or 6000, unset by default) for the highest sound of an Opus call it transmits. It is for a 25 kHz channel, so not with `radio.narrow` on an SA818 or with no frequency set there (the node then does not program the module), and not for a radio on a USB interface, of which the node knows neither the channel width nor the filters. Only the way to the radio changes; what it receives is sent as before. With it set (`internal/native/node/fmwide.go`):

- the module's own low-pass (the K4H818's voice low-pass) is programmed off, whatever its switch says, and back to its switch when the pick is undone;
- the 48 kHz side of the call goes through a low-pass at the limit, the software pre-emphasis when that is on, and the AGC, as the 8 kHz side does;
- then everything for the radio (the call, tones, the ID, and 8 kHz calls raised to 48 kHz, which sound as before) goes through a last low-pass at the limit, 60 dB down from there on. Nothing clips after it: audio over full scale is turned down instead, so a loud call cannot make the signal wider. The filters delay a call by 15 ms. They run at 16 kHz, as nothing above 6 kHz is left, which takes a third of the time it would at 48 kHz.

The signal takes more spectrum. By Carson's rule at 5 kHz deviation it is about 18 kHz wide with the usual audio and 20, 21 and 22 kHz with 5, 5.5 and 6 kHz. These are estimates for the loudest audio. Measured with an RTL-SDR, speech with TX audio at 6 kHz: on a K4H818 (3.3 kHz peak deviation) the audio reaches 5.8 kHz, 99% of the power is within 8.9 kHz in the widest 85 ms, and the power outside the 25 kHz channel is 57 dB down; on an SA818 (2.9 kHz) the audio reaches 5.8 kHz, the power is within 9.5 kHz, and outside the channel it is 58 dB down. Full 5 kHz deviation has not been measured.

A node older than 1.9.12 does not start with a configuration that has the pick, so set it back to Standard before going back.

**USB sound device with no radio.** In the list of radio interfaces this is "USB sound device (no radio)" (until 1.9.11 a switch in Settings, Sound, Levels, Advanced). It is saved as the `uri` interface with `advanced.wideAudio`, as that switch was, so older versions load it. With it picked:

- the device plays and records at 48 kHz (it always ran at that rate; the node converted);
- the node never keys the device's PTT line, so a radio left connected does not transmit;
- the software emphasis and the PL filter, which are for a radio, are off;
- as a last guard, no 48 kHz audio is played while the PTT line is keyed for any reason.

**Listen.** The page asks for 48 kHz with `rate=48000`; the messages are in [API.md](API.md), "Listen in the browser". While an Opus call plays, Listen takes about 0.8 Mbit/s between the node and the browser instead of 0.13, as the audio is sent as PCM. It is not brightened (`advanced.listenEmphasis`): it has its treble already. With "HD in Listen" off (HD on the tile, or the Listen audio panel; saved in the browser) the page leaves `rate` out and gets 8 kHz audio; the radio, the link and push-to-talk do not change.

**Push-to-talk.** The state message says `"rate":48000` when the link takes it. The page then sends 48 kHz audio, else 8 kHz.

## Tested

- Against libopus 1.x (ffmpeg), both ways: voip, audio and low delay, 12 to 64 kbit/s, packets of 20 and 60 ms. Tones at 440, 3000 and 9000 Hz come through within 0.1 dB at 24 kbit/s and up.
- Calls to real AllStar nodes (2027-01-01): 55553 (a parrot), 506310 and 506316 link with Opus. Nodes without it answer ulaw on the first call, or refuse and link with ulaw on the second, 0.16 s later. A real Asterisk 20.6 with ulaw first or Opus first in its list gives Opus.
- Not tested yet: an incoming call from a real node, the CPU load on a Raspberry Pi with the present filters, a USB sound device with no radio, and the width of the signal with more TX audio at full deviation.
