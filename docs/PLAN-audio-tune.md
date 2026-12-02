# nodespot audio tune plan: one guided page, one level control per direction

Status: **draft**, nothing built. Items marked **to verify** were not checked against the code or on a node and must be before work starts.

Target release: 1.1.5, possibly split in three steps (section 9).

## 1. Goal

Make audio setup as painless as possible on any radio.

Today it is two confusing layers. First the user tunes the sound card (capture level, with Auto-set). Then the AGC is still a bit hot. On top of that there are per-mode and per-direction settings that most users should never see.

The goal:

- A guided **Audio Tune** page, run once per radio, a few minutes.
- One level control per direction: "Your radio on the network" and "Network on your radio". Each is centered on "Normal".
- Defaults that sound right out of the box.
- No per-mode settings in the user's view.

## 2. Field results

From the owner's own node, with the default AGC target of -22 dBFS both ways:

- Network to radio sounded harsh. The radio's transmit audio clips on peaks.
- Radio to network: the AMBE-encoded parrots on digital networks reported "a bit too loud".

The owner then set -25 for both directions:

- Network to radio and radio to network on the digital networks were fine.
- Radio to network on analog (ASL, EchoLink) was reported a little low. Not critical.

So one target does not fit every path. See section 4.

## 3. What exists

Checked in the repo at the time of writing.

**AGC.** `internal/native/audio/agc.go`. `AGCParams` has `TargetDb` and `MaxGainDb`. Defaults: target -22 dBFS (`DefaultTargetDb`), max gain 18 dB (`DefaultMaxGainDb`). Allowed: target -40 to -6, max gain 0 to 30. Params are read on every frame.

**Config.** `internal/native/node/config.go`, `Advanced.AGC()` returns the rx and tx params and the two on/off switches. The settings are:

- `advanced.rxAgcTargetDb` and `advanced.txAgcTargetDb`: one target per direction, default -22.
- `advanced.agcMaxDb`: one maximum gain for both directions, default 18.
- `advanced.radioAgc` (radio to network) and `advanced.modeAgc` (network to radio): on by default.
- `advanced.rxGainDb` (radio to network) and `advanced.txGainDb` (network to radio): static gain, -20 to +20 dB, applied before the AGC and soft-limited.

**Receive auto-set.** `internal/native/node/autoset.go`. The user talks for about five seconds. The node measures the raw capture before the PL filter, any gain and the AGC. It picks the lowest sound card capture step that reaches the AGC floor without clipping, using the control's dB per step. API: `GET`, `POST` and `DELETE /api/radio/autoset` (`internal/api/handlers_node.go`, admin). There is no transmit counterpart, because the node cannot hear what it sends.

**Last transmission.** The node publishes `radio.lastRx` (an `audio.RxSummary`, `internal/native/audio/rxsummary.go`) per transmission, measured after the static gain and before the AGC. Kerchunks under 0.5 s of speech do not replace it. It is also on `GET /api/radio/input`. The Audio tab shows it as the held "Last transmission" card.

**Echo test mode.** `internal/native/mode/echotest/`. It records what the radio receives (up to 60 s, after the receive AGC), waits about a second and plays it back. The `codec` setting (`codec.go`) is one of plain, ambe, imbe, codec2, gsm, ulaw. Each frame goes through encode and decode. Only AMBE needs the software AMBE vocoder. Each recording gets a level report (`audio.Report`: peak, voiced RMS, clipped samples, duration, warnings) in the mode status and node status (`EchoTest` in `internal/native/node/ops.go`).

**Which mode uses which codec**, from the comments in `echotest/codec.go`:

| Codec | Used by |
|---|---|
| plain | AllStar sends 8 kHz linear in the node |
| ulaw | AllStar |
| gsm | EchoLink |
| ambe | DMR (BrandMeister, TGIF, other masters), YSF, NXDN |
| imbe | P25 |
| codec2 | M17 (3200 mode) |

Whether the AGC runs before or after each codec in the real mode code is **to verify** (`internal/native/mode/dv/codec.go`, `internal/native/node/step.go`).

**Web.** `web/src/components/settings/AudioTune.svelte` (the Tuning card), `RadioTune.svelte`, `web/src/lib/tuning.ts`, `web/src/lib/levels.ts`, `web/src/lib/audio.ts`, API calls in `web/src/lib/api.ts`. The user manual describes the two-step tuning in `docs/MANUAL.md` under "Tuning the audio and levels" and "Checking with Parrot".

**MMDVM hat.** The CHANGELOG (1.1.x) says AGC and the static gains apply to every call through an analog radio, in any mode, and never to DMR network calls on the hat, which pass as digital frames. They apply to calls the hat bridges through the software AMBE vocoder (ASL, EchoLink, P25, M17). The page therefore applies to those paths only on a hat. **To verify** against `internal/native/node/rfroute.go` before wording the hat text.

## 4. Key insight: the right level depends on the path

The right radio to network level depends on where the audio goes, not only on the radio.

- **Vocoder paths** (AMBE, IMBE, Codec2) distort on hot input. Target about -25.
- **Analog paths** (ASL, EchoLink, plain, ulaw; GSM for EchoLink **to verify**) do not. Target about -22 or -23.
- **Network to radio**: about -25 in every mode.

The node picks the target internally from the active mode's path, the way it already picks a codec. The user never sees the path.

The user sees one control per direction:

- "Your radio on the network"
- "Network on your radio"

Each is centered on "Normal" and offsets the internal per-path targets together. At most a line in a collapsed Details, such as "Target now: -25 dBFS (vocoder)".

New defaults, proposed:

| Setting | Today | Proposed |
|---|---|---|
| Radio to network, vocoder paths | -22 | -25 |
| Radio to network, analog paths | -22 | -22 or -23 (open question 1) |
| Network to radio, all paths | -22 | -25 |
| AGC max gain | 18 dB | **to measure**, about 12 dB |

Why a lower max gain: 18 dB of gain lifts word tails and pauses. Audio sounds denser and hotter, and the room noise comes up between words. A lower cap keeps the AGC working near its middle.

## 5. The Audio Tune page

A guided page, run once per radio, a few minutes. Admin only.

**0. Set up your handheld.** "Set your handheld's volume to about half." This is a fixed listening reference with room both ways. If a level only sounds right at full volume, it is too low, and the page says so.

**1. Talk.** "Key up, say your callsign and count to ten." After each transmission the node analyzes level, peaks, noise between words and clipping. It sets the sound card capture level and the static gain itself (this folds in Auto-set). If the transmissions disagree it asks again, with a reason: "That one was quieter than the last. Once more, the way you normally talk." It stops when 2 to 3 transmissions agree.

**2. The node analyzes on its own.** No user action. It runs the recordings through the AGC at several targets and through each codec path, by encode and decode as the echo test already does:

- analog, as sent to ASL and EchoLink;
- the software AMBE vocoder;
- Codec 2 and IMBE, as applicable.

It measures loudness, clipping and vocoder distortion on hot input (what the parrot caught) and picks the best target per path. Measurements decide the radio to network settings, not the ear. What the user hears on the handheld also passed through the node's transmitter. The owner accepts that: the transmitter matters, and it is what we have.

**3. Listen to how you sound.** The node transmits the user's own recording to the handheld, as analog listeners hear it and then through the vocoder. The user can nudge louder or quieter.

**4. Network on your radio.** The node transmits a reference clip at three levels. The user picks the one that is not harsh. It repeats once or twice around the pick, a short bisection. This is the only part the node cannot measure.

**5. Check every mode with a reference message.** A short pre-generated clip at a known fixed level, for example a generated voice saying "This is a nodespot level check". No real person and no callsign. It is played as it would arrive in each path (analog, AMBE vocoder, Codec 2, and so on). At 50% handheld volume the user answers per clip: comfortable, too quiet or too loud. Known level in and verdict out is a real measurement. If a path comes out louder or quieter (vocoders shift level), the node corrects that path internally so all modes sound alike.

**6. Summary.** A card: "Your radio: good. Network on your radio: -25." Saved, with **Redo**.

## 6. Hardware notes

- **SHARI** uses an SA818 radio module with an identical audio path on every unit. A measured preset can cover network to radio for all SHARI nodes. Step 4 may then be skipped or prefilled. Preset values: **to measure**.
- **USB interfaces** with arbitrary radios need the full page.
- **MMDVM hat**: see the end of section 3. DMR network calls pass as digital frames with no AGC. Only calls bridged through the vocoder use it, so the page applies to those paths only. **To verify.**

## 7. Later, separate step: passive learning

Not part of the first release.

- Learn the receive static gain from normal transmissions, in small steps, so the AGC works near its middle.
- Cap the AGC max gain from the measured noise floor, so hiss and hum are not lifted.
- Shown on the Audio tab, with **Undo** and an off switch.

## 8. Config and API (proposal)

Config:

- Per-path internal targets, not user settings.
- One user offset per direction, for example `advanced.rxLevelOffsetDb` and `advanced.txLevelOffsetDb` (names **to verify**).
- Migration from `rxAgcTargetDb`, `txAgcTargetDb` and `agcMaxDb`. Derive the offset from an existing user-set target, so an owner who set -25 keeps the sound. A target left at the old default maps to offset 0. A user-set max gain is kept.
- The old fields stay in the file; whether they stay visible is open question 4.

API, admin only, reusing the echo test recording and codec round trips (`echotest/codec.go`):

- `POST /api/radio/tune`: start a session.
- `POST /api/radio/tune/step`: answer or advance a step.
- `GET /api/radio/tune`: status (step, last result, reason for asking again).
- `POST /api/radio/tune/apply`: save the result.
- `DELETE /api/radio/tune`: cancel.

If a call comes in mid-test, the session aborts cleanly: playback stops, PTT is released, the old settings stay, and the page says why. Nothing is applied until the user presses apply. The audit log records start and apply.

## 9. Releases

Target 1.1.5. If it is too large, split:

1. Defaults, per-path internal targets and the single level control per direction, with migration.
2. The guided Audio Tune page.
3. Passive learning.

Each step is tested on a node before the next.

## 10. Testing

- Unit tests with synthetic and recorded-style PCM generated inside the tests. Never commit `*.pcm` files.
- AGC and path target selection: table tests per mode.
- Migration from old settings: table tests.
- Tune session state machine: abort on an incoming call, repeat on disagreement.
- Codec round trips, with the AMBE case skipped when the vocoder is absent, as the echo test does.
- Mock-mode screenshots of each page step for the manual.
- Real-node check of the defaults and of a full run on a SHARI and on a USB interface.

## 11. Decisions already made

- No per-mode settings in the user's view.
- One level control per direction, centered on "Normal".
- The node picks the target by the active path.
- Radio to network settings come from measurements, not the ear.
- Auto-set folds into the page.
- Passive learning is a later, separate step.

## 12. Open questions for the owner

1. Analog radio to network target: -22 or -23? Which network reported "a little low"?
2. Exact wording of the two controls and of the step texts.
3. The reference clip: generate it at build time or ship it as a file? How do we make it without a third-party voice, and keep the repo free of `*.pcm`?
4. Keep the old advanced fields visible under Advanced, or hide them?
5. New default max gain: 12 dB, or another value after measuring?
6. Should EchoLink's GSM path count as analog or as a vocoder path?
