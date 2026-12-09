# Plan: two networks on a DMR hat (split timeslots)

Status: **built on branch try/slot-split, not yet released.** The owner has answered the earlier questions (section 2.5). A few points stay open in section 5.

## 1. Background

Today one mode owns the hat. On a duplex hat a DMR network gets both slots (see "What a duplex hat gives the selected mode" in docs/MMDVM.md). Other hotspot software can run several networks at once, using gateway-style talkgroup prefixes and rewrite rules. The owner used talkgroup standby that way and spent days debugging the rules. nodespot must stay simple, so this plan gets the useful part (two networks at once) without those rules.

## 2. Decided

### 2.1 Two hat setups

A setting in Settings > Radio chooses the setup (see 2.5). The wording is to be decided.

- **Duplex** (the default, and today's behavior). One mode runs on both slots and logs in as a duplex hotspot exactly as today. Nothing changes.
- **Split.** TS1 runs one mode and TS2 runs another. Both are active at once. Each network sees a simplex hotspot (one frequency).

Details of split:

- DMR+ masters behave normally with a simplex login. With a duplex login they require the correct slot, which is why other software leans on rewriting.
- The existing single-slot code paths and UI (the simplex hat) handle a slot as a single-slot mode.
- The radio picks the network by the channel's timeslot. Turning off dual watch on the radio makes it listen to one slot only.

### 2.2 Slot translation, automatic and invisible

A simplex hotspot's traffic is normally on TS2 at the network. So the network on radio TS1 is carried as network TS2, and back. There are no user-facing rewrite rules, ever.

### 2.3 Any mode on either slot

- DMR networks: BrandMeister, TGIF, DMR+.
- YSF and NXDN reflectors (repacked, cheap).
- ASL, EchoLink, P25 and M17 (through the software vocoder).
- Parrot and the echo test.

The radio side of a slot always carries DMR.

### 2.4 Two software vocoder copies, silently

In split mode the node runs a second copy of the software vocoder on 127.0.0.1, next to the package's own on 2470. There is one copy per slot, so each slot gets its own CPU core. Each slot's mode, its leveler decode, its announcements and Play sample use that slot's copy. Duplex mode used one copy when this was planned; a duplex hat now also runs the second copy all the time, so the two timeslots never share a decoder. Section 4.2 explains why this is headroom and not strictly needed.

Implementation:

- The root helper installs our own systemd unit. It runs the same program from the vocoder package on the second port (see Ports below).
- The unit has the same localhost-only restriction the existing drop-in applies (`IPAddressDeny=any`, `IPAddressAllow=localhost`; see `vocoderDropinText` in `internal/helper/vocoder.go`).
- It is started when split mode is on and stopped otherwise.
- It follows package upgrades, because it runs the package's files.
- On the node side the shared vocoder client is in `internal/native/node/rfroute.go`, built from the configured address. Split mode needs a second client on the chosen port and a pick by slot.

**Nothing about this is shown to the user.** No setting, no status line, no manual text, no UI. Logs only (the journal). If the second copy fails to start, the node falls back to sharing one copy and logs a warning.

Ports:

- Port 2470 stays fixed. It is the existing package's service. A preflight check confirms it answers.
- Our second copy tries 2471, then the next free port in 2471-2479.
- The chosen port is written to a runtime file that the node reads.
- The check runs at every start (when split is turned on and at boot), not only at install.
- If no port is free, fall back to one shared copy and log a warning.
- Nothing about this appears in the UI.

### 2.5 Owner decisions

Setup and networks:

- **Where.** The Duplex/Split choice lives in Settings > Radio (built: one Simplex / Duplex / Split choice in the Interface card, see Built deviations). Switching either way disconnects every mode. The user picks modes again.
- **Same network twice: not allowed.** One slot, one mode. The two slots always run different modes. One DMR network on both slots is Duplex.
- **Login IDs.** One login per network, with the station's DMR ID as today.
- **Slot translation.** Always automatic. The network always sees TS2, the usual simplex hotspot convention. There is no per-network override. In Split, DMR is essentially simplex: everything goes to network TS2, and the UI shows whichever radio slot runs the mode.
- **BrandMeister statics, expiry checks, profile reads.** The plan: the slot running BrandMeister uses the existing simplex logic (all on TS2 at the network side). To confirm while building.
- **Leveler, memory, speech gate.** No changes. They already work per call and slot.
- **Backup and restore.** A backup restores the setup it was taken with. Older backups have no split setting and load as Duplex.

Dial plan, announcements, API and schedules:

- **Dial plan.** A mode code changes only the slot it was dialed on; a mode that runs on the other slot moves to the dialed slot. Allowed IDs are shared by both slots. Unlink and talk-through talkgroups: one value each, acting per slot.
- **Announcements.** On the caller's slot. A schedule switch is announced on the slot it changes.
- **API.** `slot` in `/api/select` and `/api/connect` has one meaning: the radio slot. In Duplex it picks the talkgroup slot. In Split it picks the slot and therefore its mode. No API change.
- **Schedules.** A window names a slot. Old windows saved without a slot keep working in Duplex. In Split they apply to TS2. The user can edit them.

Dashboard, Modes page and favorites (good for now, to refine when building):

- Duplex keeps today's single card unchanged.
- Split shows two separate cards, one per slot, headed TS1 and TS2. Each is like today's single-slot mode card.
- Last heard and Now calling get a small network tag only in Split.
- Favorites are stored per mode with a slot field (1 or 2, default 2), used only for a DMR mode on both slots.
  - Each split card shows the favorites of the mode on that slot. A mode is never on both slots, so a favorite never shows on both cards.
  - In Split the stored slot is ignored, because the mode has one slot. It is kept, so switching back to Duplex restores each favorite's TS1/TS2.
  - Adding or editing a favorite on a split card doesn't show the slot field.
  - No storage, API or backup change.
- Tapping a favorite whose mode isn't running:
  1. The mode is already on a slot: connect there, no question (that only changes its talkgroup).
  2. Otherwise always ask, with a small picker, for example "Run YSF on: TS1 (now BrandMeister) / TS2 (empty) / Cancel". Picking replaces that slot's mode. The other slot keeps running.
  3. A slot with a call in progress is labeled so in the picker but can still be picked.
- Only the UI asks. Dial plan mode codes and schedule windows already name their slot.
- Favorites of modes not running stay where they are today (Modes page) and follow the tap rules.

## 3. Rejected, with reasons

These stay rejected unless there is a new idea.

- **Talkgroup standby across networks.**
  - On one radio you can't listen to one call while talking to someone else.
  - An automatic switch risks routing your call to the wrong network.
  - Calls from another network take the slot in the pauses of a net (the owner saw this happen).
  - No good solution is known.
- **Several modes on the radio side** (the hat switching between DMR, YSF and so on on activity).
  - It never worked well in the owner's experience.
  - Hang times and different traffic mean another mode grabs the hat in the silent period of a net you are listening to.
  - A DMR radio already reaches the other modes through repacking or the vocoder.
- **Free-form talkgroup rewrite rules and prefixes.** Too hard to understand and debug.
- **Running the vocoder program without its emulator** (native 32-bit on a 64-bit Pi). It crashes immediately with a segmentation fault, also with address randomization off.
- **Hardware USB vocoders.** The owner does not plan to support them.

## 4. Vocoder capacity measurements

These are one-time numbers from a throwaway bench tool that is not kept in the repo. They ran on a Raspberry Pi 3 Model B Rev 1.2 (4 cores) with the node stopped. One stream is 50 frames per second. A pass is at least 99% of frames within 20 ms and p99 under 20 ms.

One copy, encode:

| Streams | Median (ms) | p99 (ms) | Frames met | Vocoder CPU | Result |
| --- | --- | --- | --- | --- | --- |
| 1 | 6.05 | 8.70 | 100% | 31% | pass |
| 2 | 8.16 | 15.78 | 100% | 73% | pass |
| 3 | 15.24 | 24.27 | 66.7% | 93% | fail |

One copy, decode:

| Streams | Median (ms) | p99 (ms) | Frames met | Vocoder CPU | Result |
| --- | --- | --- | --- | --- | --- |
| 1 | 2.33 | 3.30 | 100% | 10% | pass |
| 2 | 3.35 | 5.08 | 100% | 20% | pass |
| 3 | 4.29 | 7.61 | 100% | 30% | pass |
| 4 | 5.05 | 9.42 | 100% | 40% | pass |

One copy, mixed (alternating encode and decode):

| Streams | Median (ms) | p95 (ms) | p99 (ms) | Max (ms) | Frames met | Vocoder CPU | Result |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 6.52 | 7.86 | 7.99 | 9.71 | 100% | 31.6% | pass |
| 2 | 7.82 | 10.23 | 10.47 | 11.74 | 100% | 45.7% | pass |
| 3 | 15.19 | 17.68 | 18.53 | 20.28 | 99.2% | 85.1% | pass |
| 4 | 10.31 | 19.62 | 20.22 | 25.01 | 90.0% | 85.1% | fail |

Verdict: one copy handles 2 encode, 4 decode or 3 mixed streams. It is CPU-bound on one core (about 6 ms of CPU per encoded frame) while the Pi's load stays under 1 of 4 cores.

### 4.1 Two copies at once

Two copies (ports 2470 and 2472) ran at the same time on the same Pi 3B.

Main result. This matches the real split-mode worst case: one encode stream per slot, each on its own copy.

| Copy | Frames met | Median (ms) | p99 (ms) | Max (ms) | CPU |
| --- | --- | --- | --- | --- | --- |
| 2470 | 100% | 6.79 | 9.14 | 12.66 | 33.5% |
| 2472 | 100% | 6.94 | 8.89 | 11.40 | 33.7% |

System load was 0.38 out of 4 cores.

Extra headroom. Each copy ran 2 encode streams at once:

| Copy | Frames met | p99 (ms) | CPU |
| --- | --- | --- | --- |
| 2470 | 99.7% | 17.02 | 77.6% |
| 2472 | 99.8% | 16.92 | 77.0% |

The copies are independent. Each uses its own core.

### 4.2 Why two copies

Per slot, only one call runs at a time. So per slot the vocoder work is at most one stream:

- Network audio from a non-DMR network going to the radio: 1 encode.
- You talking to such a network: 1 decode.
- A DMR network with the leveler on: 1 decode.
- A DMR network with the leveler off: none.

The worst case in split mode is 2 encodes at once (one per slot). One copy handles that, at 100% of frames on time and about 73% of one core. So the second copy is headroom, not strictly needed. Two copies run at about a third of a core each. That leaves room for the node, the web UI and busy moments.

What uses the vocoder:

- The leveler decodes each leveled network call.
- A bridge mode encodes network audio for the radio and decodes the radio while you talk.
- Announcements and Play sample are short encode bursts.

### 4.3 Supported boards

The Pi 3B+ is the lowest board we test on. The measurement ran on a Pi 3B, which is slightly slower. Boards below the Pi 3B+ don't get the software vocoder anyway. The Pi Zero 2 W is expected to handle split mode but was not measured. We don't block it.

## 5. Still open

1. **BrandMeister logic.** Confirm while building that the existing simplex logic (statics, expiry checks, profile reads) works for the slot running BrandMeister.
2. **Split cards and favorites UI.** The design in 2.5 is good for now. Refine it when building.

## 6. Next steps

Section 5 can be settled during the build. Split the work in this order:

1. The hat setting and the Duplex/Split storage, with migration.
2. Two mode hosts on one modem with slot translation (test with fake modems and fake networks first).
3. The second vocoder copy (helper unit, port choice, node client pick by slot, fallback and log).
4. UI, dial plan and schedule changes.
5. An on-air test with a handheld.

## Built deviations

- The Timeslots control is one Simplex / Duplex / Split choice in the Settings > Radio Interface card (shown for a DMR hat), replacing the Duplex checkbox and the Duplex / Split switch in the Channel card. It saves the same two fields (`duplex`, `split`). When `duplex` is unset the form starts on Simplex for a board known to be simplex, else Duplex. While the hat does not transmit (RF power 0, or after a restore) it listens in simplex on slot 2 whatever the choice.
- Step-mode audio is off in Split.
- Whole-hat tools (audio tune, hat out-tune, Play sample, test tone) stay on TS2 or the shared vocoder copy.
- A dial plan code for a mode that is running on the other slot moves it: the mode stops on the other slot (which goes idle) and starts on the dialed slot, with the normal confirmation.
- Favorites always ask which slot (picker lines "TS1 (empty)" or "TS1 (now <Mode>)") unless the favorite's mode is already running on a slot, where it only changes the talkgroup. Connect and Make active on the Modes page follow the same rule.
- In Split a manual action follows the configured setting as in Duplex. "Pause" and "pause today" are global and pause every schedule. Only "cancel" is limited to the windows of the slot that changed.
- The Duplex/Split confirm appears at Save.
- The Dashboard in Split has the radio card as a compact strip on top and the TS1 and TS2 cards side by side below it (stacked on narrow screens). A card whose slot runs BrandMeister shows its static talkgroups and the drop button, as the Duplex card does.
