# DMR statics and timeslot arbitration (1.6.7)

How a DMR timeslot decides which received call plays when a master sends more than one talkgroup on it: statics, a tuned talkgroup and private calls. Owner decisions of 2026-12-12; this file is the record.

## Scope

The Homebrew client (`internal/dv/network/homebrew`) on:

- **DMR+** (`ctl.ModeDMR`), statics from the mode's settings;
- **BrandMeister over Homebrew** (also `ctl.ModeDMR`), statics from the BrandMeister profile;
- **TGIF** (`ctl.ModeTGIF`), whose statics the client does not know.

Not on **Beacon** (a room has no statics) and not on **BrandMeister over Rewind** (the terminal subscribes to one talkgroup on one timeslot, so the master never sends two).

## The problem

Before 1.6.7 a new stream on a timeslot replaced the call playing there. Two statics talking at the same time on one timeslot interleave their packets, so the call flipped between them on every packet: chopped audio on the radio and a run of very short calls on the tile and in Last heard. Separately, a tuned talkgroup and the statics all played, so there was no way to follow one talkgroup while the statics were busy, and an analog radio's keyup went to the tuned talkgroup whatever had just been heard.

## What Pi-Star does (for reference)

- **MMDVMHost** (`DMRSlot.cpp`): a network voice header is ignored while a network call plays on the timeslot (first call wins); the slot is idle again as soon as the call ends or 1.5 s pass without packets. No talkgroup check, no hold after the call. `CallHang` only sets the number of end frames sent on the air.
- **DMRGateway**: a timeslot belongs to one network (not one talkgroup) until `Timeout` (default 10 s) after its last packet; another network is refused meanwhile, another talkgroup of the same network is not.

## The design

### First call wins

A call holds its timeslot until its terminator or the receive timeout (`rx_timeout_ms`, 1.5 s). Packets of any other stream on that timeslot are dropped meanwhile, private calls included. The next call can start at once afterwards.

### Three states per timeslot

| State | Entered by | Plays | A keyup with no talkgroup (analog radio) goes to |
| --- | --- | --- | --- |
| **Open** | nothing tuned, no hang | the statics (every group call when the statics are not known), one call at a time | nowhere: refused, "Tune a talkgroup to talk" |
| **Hang** | a group call on talkgroup X ended while Open | only X, for H seconds; another call on X restarts the H seconds | X, and the keyup tunes X |
| **Tuned** | a keyup on a talkgroup, or a tap on its pin, favorite or Tune dialog row | only the tuned talkgroup | the tuned talkgroup |

- Private calls play in every state (they still wait for a call that is playing).
- **H** is a setting of each of those modes (**Call hang**, seconds, default 10, 0 turns the hang off).
- **A tune ends** 15 minutes after the last keyup or tune on that timeslot, dynamic and static talkgroups alike, or at once on a keyup to TG 4000 or the X in the web UI. An expiry keeps a running call hang: the talkgroup heard last still holds the timeslot until its hang runs out, then the timeslot is Open (a tune itself, a TG 4000 or X clears the hang). An expired tune is forgotten quietly (nothing is sent to the master, like an RF TG 4000 handled by the BrandMeister expiry check). Ending a tune of a static only untunes it: the static stays.
- A keyup on another talkgroup during Hang or Tuned tunes that talkgroup: the radio's choice wins.
- The tile says which state a timeslot is in, so an analog user knows where a keyup goes.

### Decisions

- No talkgroup stickiness beyond the hang (owner first did not want a hang timer, then chose a short configurable one so analog keyups have a target).
- The hang lives in each Homebrew mode's settings, not in Settings > Station ("no better place", owner).
- A static tune ends like a dynamic one after 15 minutes without a keyup; the alternative "a static stays until TG 4000 or X" was rejected.
- Ending a tune of a BrandMeister static with the X no longer removes the static through the API (it did before 1.6.7, when the X was the only way to stop hearing a static); the lock removes it.
- Static rows in the Tune dialog get a Tune action, so "only this talkgroup" can be chosen there.

## Upgrade note

A node with a talkgroup tuned plus statics heard both before 1.6.7; afterwards it hears only the tuned talkgroup until the tune ends (15 minutes after the last keyup or tune), TG 4000 or X.

## Open

- An analog radio's keyup while the timeslot is Open has nowhere to go; a UI to choose it is not designed yet.
