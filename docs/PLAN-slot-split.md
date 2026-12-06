# Plan: two networks on a DMR hat (split timeslots)

Status: **design, not built.** Nothing here is in the code. The open questions at the end are for the owner.

## 1. Background

Today one mode owns the hat. On a duplex hat a DMR network gets both slots (see "What a duplex hat gives the selected mode" in docs/MMDVM.md). Other hotspot software can run several networks at once, using gateway-style talkgroup prefixes and rewrite rules. The owner used talkgroup standby that way and spent days debugging the rules. nodespot must stay simple, so this plan gets the useful part (two networks at once) without those rules.

## 2. Decided

### 2.1 Two hat setups

A setting on the hat chooses the setup. The wording is to be decided.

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

In split mode the node runs a second copy of the software vocoder on 127.0.0.1, next to the package's own on 2470. There is one copy per slot, so each slot gets its own CPU core. Each slot's mode, its leveler decode, its announcements and Play sample use that slot's copy. Duplex mode uses one copy, as today. Section 4.2 explains why this is headroom and not strictly needed.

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

## 5. Open questions (for the owner)

1. **Where the choice lives.** Settings > Radio or the Modes page? What happens to the active mode when switching (for example the old mode stays on TS2 and TS1 starts empty), and when switching back?
2. **Same network on both slots.** For example two BrandMeister logins in split mode: refuse and point to Duplex?
3. **Login IDs.** For two simultaneous logins, the station's DMR ID for both, or an ID suffix for one?
4. **Slot translation.** Always automatic, or a per-network override for a master that wants TS1?
5. **BrandMeister statics, expiry checks and profile reads.** Run once per slot's network using the existing simplex logic?
6. **Dial plan.** A mode code keyed on a slot changes only that slot? The same allowed IDs for both slots? Unlink and talk-through talkgroups: one value each, acting per slot?
7. **Announcements.** On the caller's slot? A schedule switch announced on the slot it changes?
8. **Active mode per slot.** The remembered tune, Make active and Reconnect per slot. What does `slot` mean in `/api/select` and `/api/connect` (the talkgroup slot or the slot whose mode is meant)?
9. **Schedules.** Does a window name a slot? What do old schedules do in split mode?
10. **Dashboard and Modes page.** Two mode cards, or the existing two-half TS1/TS2 card with a mode name per half? A network tag in Last heard and Now calling?
11. **Leveler, memory, speech gate.** Already per call and slot. Anything to change?
12. **Backup, restore and config migration.** How is split mode stored? Older backups load as Duplex.

## 6. Next steps

After the owner answers section 5, split the work in this order:

1. The hat setting and the Duplex/Split storage, with migration.
2. Two mode hosts on one modem with slot translation (test with fake modems and fake networks first).
3. The second vocoder copy (helper unit, port choice, node client pick by slot, fallback and log).
4. UI, dial plan and schedule changes.
5. An on-air test with a handheld.
