# nodespot audio tune plan: one guided page, one level control per direction

Status: **draft**, nothing built. Items marked **to verify** were not checked against the code or on a node and must be before work starts.

Target release: 1.1.5, possibly split in three steps (section 9).

## 1. Goal

Make audio setup as painless as possible on any radio.

Today it is two confusing layers. First the user tunes the sound card (capture level, with Auto-set). Then the AGC is still a bit hot. On top of that there are per-mode and per-direction settings that most users should never see.

The goal:

- A guided **Audio Tuning** page, run once per radio, a few minutes. While testing it lives on its own page, separate from the Audio tab (section 5).
- One level control per direction: "Your radio on the network" and "Network on your radio". Each is centered on "Normal".
- Defaults that sound right out of the box.
- No per-mode settings in the user's view.

## 2. Field results

From the owner's own node, with the default AGC target of -22 dBFS both ways:

- Network to radio sounded harsh. The radio's transmit audio clips on peaks.
- Radio to network: the AMBE-encoded parrots on digital networks reported "a bit too loud".

The owner then set -25 for both directions:

- Network to radio and radio to network on the digital networks were fine.
- Radio to network on analog (ASL, EchoLink) was reported a little low by the owner's ASL parrot. Not critical.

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

- **Vocoder paths** (AMBE, IMBE, Codec2) distort on hot input. Target -26 dBov (P.56 active speech level), about -25 as our voiced RMS.
- **Analog paths** (ASL, EchoLink, plain, ulaw) do not. Target -23.
- **EchoLink (GSM)** counts as analog (-23). Internally it is its own path, so it can get its own value later with no change the user can see. Whether the AGC runs before or after GSM is **to verify**.
- **Network to radio**: -26 dBov (P.56) in every mode.

The node picks the target internally from the active mode's path, the way it already picks a codec. The user never sees the path.

The user sees one control per direction:

- "Your radio on the network"
- "Network on your radio"

Each is centered on "Normal" and offsets the internal per-path targets together. At most a line in a collapsed Details, such as "Target now: -25 dBFS (vocoder)".

New defaults, proposed:

| Setting | Today | Proposed |
|---|---|---|
| Radio to network, vocoder paths | -22 | -26 P.56 (about -25 voiced RMS) |
| Radio to network, analog paths (ASL, EchoLink) | -22 | -23 |
| Network to radio, all paths | -22 | -26 P.56 |
| AGC max gain | 18 dB | measured per radio; 18 until measured (open question 1) |

Why a lower max gain can help: 18 dB of gain lifts word tails and pauses. Audio sounds denser and hotter, and the room noise comes up between words. We know of no basis for 18 dB. The guided page measures the noise floor between words and sets the max gain from it. 18 stays the default until a radio is measured.

### Where the numbers come from

- -22 dBFS, today's default in `internal/native/audio/agc.go`, is not a standard. It is a common rule of thumb for speech (about 16 dB from average to peaks). It was never measured on air.
- ITU-T P.56 active speech level, -26 dBov, is the standard level for testing speech codecs, vocoders included. It is measured over speech only, like our voiced RMS. The owner's AMBE parrot result (fine at -25, "a bit too loud" at -22) matches it.
- EBU R128 -23 LUFS is broadcast program loudness (K-weighted, whole program). It is a different measure, cited only for context. -18 and -20 dBFS are studio alignment levels for tones, not speech.
- Our voiced RMS is not computed exactly like P.56, which uses a specific threshold method. They can differ by a dB or two.
- The analog target of -23 is our choice, a few dB hotter than the vocoder target. It rests on the owner's report and analog practice, not on a standard. The owner's ASL parrot said "a little low" at -25. We do not know how that parrot measures. Some average the whole transmission including pauses, some use peaks, some use speech-only RMS like ours. An average that includes pauses reads a few dB lower than voiced RMS for the same audio, so its verdict is not a direct comparison. A report from a real ASL listener counts more than the parrot.
- Proposal: measure the P.56 active speech level in the node (in `audio.Report` and `RxSummary`, section 3) so the vocoder target is a real standard number. Vocoder paths and network to radio use -26 dBov. Analog uses -23.
- **To verify:** how `audio.Report` and `RxSummary` compute voiced RMS today, and the P.56 method (threshold and hangover) to implement.

## 5. The Audio Tuning page

A guided page, run once per radio, a few minutes. Admin only.

**One Audio tab.** The page was first tried out on its own tab, Settings > Audio Tuning; it is now merged into Settings > Station > Audio, and `#/settings/station/audio-tuning` redirects there (`MOVED` in `web/src/lib/sysnav.ts`). Order: the linked warning, the guided test (analog radio only), the box Network on your radio, the box Your radio on the network (each with a row for each group of modes: DMR, YSF, NXDN, passed through, on a hat only; AllStar, EchoLink, P25, M17 on a hat, or All modes on an analog radio), the live receive meter and last transmission, the sound chip (analog radio only), and a folded Advanced.

The two controls are named "Your radio on the network" and "Network on your radio". Each is a slider from Quieter to Louder with Normal in the middle. Wording to be adjusted after the owner sees it.

**0. Set up your handheld.** "Set your handheld's volume to about half." This is a fixed listening reference with room both ways. If a level only sounds right at full volume, it is too low, and the page says so.

**1. Talk.** "Key up, say your callsign and count to ten." After each transmission the node analyzes level, peaks, noise between words and clipping. It sets the sound card capture level and the static gain itself (this folds in Auto-set). If the transmissions disagree it asks again, with a reason: "That one was quieter than the last. Once more, the way you normally talk." It stops when 2 to 3 transmissions agree.

**2. The node analyzes on its own.** No user action. It runs the recordings through the AGC at several targets and through each codec path, by encode and decode as the echo test already does:

- analog, as sent to ASL and EchoLink;
- the software AMBE vocoder;
- Codec 2 and IMBE, as applicable.

It measures loudness, clipping and vocoder distortion on hot input (what the parrot caught) and picks the best target per path. It also measures the noise floor between words and sets the max gain from it, per radio. Measurements decide the radio to network settings, not the ear. What the user hears on the handheld also passed through the node's transmitter. The owner accepts that: the transmitter matters, and it is what we have.

**3. Listen to how you sound.** The node transmits the user's own recording to the handheld, as analog listeners hear it and then through the vocoder. The user can nudge louder or quieter.

**4. Network on your radio.** The node plays a reference clip at the current level and the user says how loud it is: comfortable, too quiet or too loud. Each too-quiet or too-loud answer changes the level a step, smaller each time, and the clip is played again until it is comfortable. This is the only part the node cannot measure.

**5. Check every mode with a reference message.** A short clip at a known fixed level, for example a generated voice saying "This is a nodespot level check". No recorded person, no callsign. It is generated with known parameters, reproducibly, with the same generated voice as the node's spoken mode clips (`internal/native/prompts/`, 8 kHz s16le mono, produced as its `README.md` describes). It is stored the way those clips are: raw PCM beside them, built into the node. It is played as it would arrive in each path (analog, AMBE vocoder, Codec 2, and so on). At 50% handheld volume, which the user does not change during this step, one answer covers all the clips: comfortable, too quiet or too loud. Too loud or too quiet moves the single network-to-radio level a step, and the user plays a clip again until it is comfortable. Known level in and verdict out is a real measurement. If a path comes out louder or quieter (vocoders shift level), the node corrects that path internally so all modes sound alike.

**6. Summary.** A card: "Your radio: good. Network on your radio: -26." Saved, with **Redo**.

### Hat level check (DMR radio on an MMDVM hat)

The guided test records from a sound card, which a hat does not have, and a DMR radio's AMBE frames pass to BrandMeister, TGIF, DMR+, YSF and NXDN untouched, so there is no AGC to tune. On a hat the page shows a simple Radio level check instead (`web/src/components/settings/HatLevelCard.svelte`): "Key up on the Parrot and talk for a few seconds", then the level of each transmission and what to do ("about 5 dB louder than the networks expect, lower the radio's mic gain one step"), with the last five results so the user can change the gain and try again. The node cannot change this level for those networks; ASL, EchoLink, P25 and M17 are leveled by the bridge's AGC anyway, and the card says so.

- **Measurement only.** `rf.Endpoint.SetTap` hands a copy of each RF frame to `hatMeter` (`internal/native/node/hatlevel.go`), which only does a non-blocking send into a 128-frame queue. One goroutine decodes with the software AMBE vocoder (`ambeVocoder()`), feeds `audio.RxAccum` and keeps `lastRx` and a short history. The frames to the network are not touched or delayed. A full queue drops the copy; a call that lost more than a tenth of its frames is not judged. After three failed decodes in a row the decoding pauses for 30 s, so a missing vocoder costs nothing.
- **Rules.** Level is the P.56 active speech level of the decoded audio. Target is the vocoder path's (-25 dBFS, -26 dBov P.56, plus `rxLevelDb`; `rxAgcTargetDb` wins). Within 3 dB is good. A transmission needs 2 s of active speech to count, as in the guided test. The AMBE codec trim is not applied: nothing is re-encoded.
- **Trend.** If the last three judged transmissions were all hot, or all quiet, the Dashboard shows a dismissible hint linking to Settings > Audio Tuning.
- **CPU.** One UDP round trip to the vocoder per 20 ms frame, only while the radio transmits, so about 50 small requests a second during a call and none otherwise; with ASL, EchoLink, P25 or M17 selected the bridge decodes the same frames a second time.

### Rework after the first trial (1.1.5)

- Order: 0 Set volume, 1 **Listen** (reference clip, picks the level to the radio), 2 **Talk**, 3 Results, 4 Summary. Results Play uses the level chosen in Listen.
- Takes: two usable takes, averaged. Rejected only for under 2 s of P.56-active speech, clipping, or too quiet for the AGC. More than 6 dB apart shows a note ("one take may have been off-mic") with Talk again; the test may continue. The "agree within 2 dB" rule is gone. The talk step shows "Take 1 of 2", the speech heard so far and the take list.
- Radio audio is held back from the active mode only while a take is recorded and while the test plays audio to the radio. Leaving the page cancels the test (`DELETE /api/radio/tune`, `fetch` with `keepalive`); the idle limit is 5 minutes. The dashboard shows a notice with Cancel while a test runs (`radio.tuneRunning`).
- Two boxes, one per direction, each with the total and the slider of its row, and one Save and Revert for the two sliders. Under Advanced > Level details: the per-mode breakdown (target, your change, the fix, the total, per group of modes), the target the node uses and `advanced.levelTunedAt` (when the test was last applied); and "Reset to defaults" with Undo. "Use one fixed level in every mode" in Advanced (a checkbox and a value per direction, saved as `rxAgcTargetDb` and `txAgcTargetDb`) replaces the AGC target fields; the matching slider then shows "Fixed in Advanced at X dB" and is off. The page has one live meter; the guided test keeps its own inside the test. Reset is one config write by the page (no endpoint of its own; the config write is already audited) and leaves the fixed levels alone.
- Plain wording: no dBov, P.56, AGC or codec in the main text, only "dB"; the technical numbers are under Details. The guided test comes first; the sliders sit in the Levels box next to each total.

## 6. Hardware notes

- **SHARI** uses an SA818 radio module with an identical audio path on every unit. A measured preset can cover network to radio for all SHARI nodes. Step 4 may then be skipped or prefilled. Preset values: **to measure**.
- **USB interfaces** with arbitrary radios need the full page.
- **MMDVM hat**: see the end of section 3. DMR network calls pass as digital frames with no AGC. Only calls bridged through the vocoder use it, so the page applies to those paths only. **To verify.**

## 7. Later, separate step: passive learning

Not part of the first release.

- Learn the receive static gain from normal transmissions, in small steps, so the AGC works near its middle.
- Keep the AGC max gain tracking the measured noise floor, so hiss and hum are not lifted. The guided page sets it once; this keeps it current.
- Shown on the Audio tab, with **Undo** and an off switch.

## 8. Config and API (proposal)

Config:

- Per-path internal targets, not user settings.
- One user offset per direction, for example `advanced.rxLevelOffsetDb` and `advanced.txLevelOffsetDb` (names **to verify**).
- Migration from `rxAgcTargetDb`, `txAgcTargetDb` and `agcMaxDb`. Derive the offset from an existing user-set target, so an owner who set -25 keeps the sound. A target left at the old default maps to offset 0. A user-set max gain is kept.
- The old fields stay in the file and stay visible on the existing Audio tab for now (section 11).

API, admin only, reusing the echo test recording and codec round trips (`echotest/codec.go`):

- `POST /api/radio/tune`: start a session.
- `POST /api/radio/tune/step`: answer or advance a step.
- `GET /api/radio/tune`: status (step, last result, reason for asking again).
- `POST /api/radio/tune/apply`: save the result.
- `DELETE /api/radio/tune`: cancel.

If a call comes in mid-test, the session aborts cleanly: playback stops, PTT is released, the old settings stay, and the page says why. Nothing is applied until the user presses apply. The audit log records start and apply.

## 9. Releases

Target 1.1.5. If it is too large, split:

1. Defaults, per-path internal targets (EchoLink GSM as its own analog path), P.56 active speech level in `audio.Report` and `RxSummary`, and the single level control per direction, with migration. Built on the separate Audio Tuning page.
2. The guided steps, also on the separate Audio Tuning page. **Built.** Differences from the plan: one row per codec (AMBE, IMBE, Codec 2, GSM, u-law) rather than per mode; the per-codec correction is `advanced.levelTrimDb` (-6 to 6); the receive offset is kept as it is and only the network-to-radio offset follows the listening answers; "hear yourself" plays the take as sent, before the correction; at most 8 takes (5 usable); a session ends after 30 minutes idle; having no mode is a blocker; the reference step is skipped when the level to the radio is not automatic; the quiet-take limit comes from the AGC's target and maximum gain.
3. Passive learning.

The Audio Tuning page was folded into the Audio tab (see section 5).

Each step is tested on a node before the next.

## 10. Testing

- Unit tests with synthetic and recorded-style PCM generated inside the tests. Never commit `*.pcm` files.
- AGC and path target selection: table tests per mode, including EchoLink GSM as an analog path.
- P.56 active speech level: table tests against known signals (a tone or noise at a known level, speech-like bursts with pauses). Check the result against the voiced RMS and note the difference.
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
- Analog (ASL, EchoLink) radio to network target: -23. Vocoder paths and network to radio: -26 dBov (P.56). Section 4 has the reasons.
- Control wording: "Your radio on the network" and "Network on your radio", each a slider from Quieter to Louder with Normal in the middle. To be adjusted after the owner sees it.
- Reference clip: generated with known parameters, with the same generated voice as the node's other spoken clips. No recorded person.
- The new work is on the Audio tab. The old advanced fields (`rxAgcTargetDb`, `txAgcTargetDb`, `agcMaxDb`, `rxGainDb`, `txGainDb`, `radioAgc`, `modeAgc`) are kept and live under Advanced.
- Max gain: the guided page measures the noise floor between words and sets it per radio. 18 dB stays the default until measured.
- EchoLink (GSM) counts as analog (-23), and is its own path internally.
- Default max gain before a radio is measured: 18 dB, unchanged. The lower targets already make the AGC use about 3 to 4 dB less gain, and changing one thing at a time keeps the comparison with the owner's field results clear. Revisit once real radios have been measured.
- The reference clip is stored as raw PCM beside the spoken mode clips in `internal/native/prompts/` and built into the node, like them. The no-`*.pcm` rule in section 10 is only for test fixtures.

## 12. Open questions for the owner

None at the moment.
