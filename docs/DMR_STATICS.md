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

### States per timeslot

| State | Entered by | Plays | A keyup with no talkgroup (analog radio) goes to |
| --- | --- | --- | --- |
| **Open** | nothing tuned, no hang | the statics (every group call when the statics are not known), one call at a time | the only static when there is exactly one (the keyup tunes it), else nowhere: refused, "Tune a talkgroup to talk" |
| **Hang** (call) | a group call with speech on talkgroup X ended while Open | only X, for H seconds; another call on X restarts the H seconds | X, and the keyup tunes X |
| **Hang** (connected, "hang 14 min") | a keyup on a talkgroup, or a tap on its pin, favorite or the Connect button of its row in the tuner | only the tuned talkgroup | the tuned talkgroup |

- Private calls play in every state (they still wait for a call that is playing).
- **H** is a setting of each of those modes (**Call hang**, seconds, default 10, 0 turns the hang off).
- **When the hang starts.** On a hat the H seconds count from the end of what the node played on the air (the leveler holds a new station for about a second and paces the audio, so this is a few seconds after the network's stream ended). With a sound-chip radio or without a radio they count from the end of the network's stream.
- **No hang without speech.** A call with less than 0.2 s of speech (a kerchunk, or a stream of only silence) starts no hang; a running hang is kept as it was.
- **A tune** (the connected hang, "hang N min" on the tile; "tuned N min" before 1.7.3) **ends** at once on a keyup to TG 4000 or the X in the web UI. It also ends by itself, after a time that depends on what is tuned (since 1.7.15):
  - **A static** on BrandMeister over Homebrew or DMR+ is held by voice: it ends after **T** minutes with no keyup and no call with speech on it (a kerchunk, by the call hang's test, does not count). A net you only listen to keeps it however long the gaps between your keyups are. **T** is the **Tune hold** setting of those two modes (minutes, Advanced, default 15, 0 keeps the tune until you change it).
  - **A dynamic** on BrandMeister over Homebrew or DMR+ ends 15 minutes after the last keyup or tune on that timeslot, whatever is heard: the master drops it then.
  - When a tune ends, every static plays again: missing another static's traffic is worse than having to key up on a net again. An expiry keeps a running call hang: the talkgroup heard last still holds the timeslot until its hang runs out, then the timeslot is Open (a tune itself, a TG 4000 or X clears the hang). An expired tune is forgotten quietly (nothing is sent to the master, like an RF TG 4000 handled by the BrandMeister expiry check); ending a tune of a static only untunes it: the static stays.
  - **A TGIF tune** never times out: it lasts until another tune, TG 4000 or the X, and mutes the statics while it lasts.
- A keyup on another talkgroup during either hang tunes that talkgroup: the radio's choice wins.
- A keyup includes the browser's push-to-talk: during Hang it goes to X and tunes X, like a radio keyup.
- The tile says which state a timeslot is in, so an analog user knows where a keyup goes. With nobody talking it lists the statics ("91, 93" over "Static"). While a call on a static or on X plays it shows the talkgroup with "receiving" ("91" over "World-wide · receiving"), during the call hang it counts down ("World-wide · hang 10 s"), after a connect it shows the minutes left in blue ("World-wide · hang 14 min") and the favorite pill of X pulses blue; the status carries the hang (`hang`: talkgroup, slot, end time) so the browser counts down without a status each second.
- **Start.** BrandMeister over Homebrew and DMR+ start Open: activating the mode (a restart, an install, a mode switch) does not tune the talkgroups remembered from before. They stay on the tile for display and Reconnect. TGIF and every other mode reconnect their remembered targets as before.

### Decisions

- No talkgroup stickiness beyond the hang (owner first did not want a hang timer, then chose a short configurable one so analog keyups have a target).
- The hang lives in each Homebrew mode's settings, not in Settings > Station ("no better place", owner).
- A static tune ends like a dynamic one after 15 minutes without a keyup; the alternative "a static stays until TG 4000 or X" was rejected. Changed in 1.7.15: a static tune is held by voice (any call with speech on it restarts its time, kerchunks do not), since a net you listen to can go more than 15 minutes between your keyups; the time is a setting (Tune hold, default 15 minutes). A dynamic still ends 15 minutes after the last keyup, as the master drops it.
- TGIF is treated as auto-static until TGIF says otherwise: TGIF keeps a link until it is changed or unlinked, with no timeout (it calls it dynamic, but it does not expire). So a TGIF tune never times out: it ends with another tune, TG 4000 or the X, and it mutes the statics while it lasts. 1.7.15 kept this when it added the voice hold for statics elsewhere: what TGIF does with a link the node stops muting is not known.
- Tunes that time out do not come back after a restart: BrandMeister over Homebrew and DMR+ start Open, so the node does not come up muting its statics for 15 minutes with an old tune. The node already drops BrandMeister's dynamics on a clean stop (an install restarts the service cleanly) and at login on a slot with nothing tuned. A dynamic you want back is one tap (Reconnect) or a keyup.
- Ending a tune of a BrandMeister static with the X no longer removes the static through the API (it did before 1.6.7, when the X was the only way to stop hearing a static); the lock removes it.
- Static rows in the tuner get a Tune action, so "only this talkgroup" can be chosen there.
- With exactly one static (on that timeslot with a talkgroup per slot), a keyup with nothing tuned and no call hang goes to it and tunes it, instead of being refused (1.7.15). With two or more it is still refused: the node does not guess. TGIF's statics are known only with a TGIF API token (the TGIF card); without one the keyup is refused as before.

## Upgrade note

A node with a talkgroup tuned plus statics heard both before 1.6.7; afterwards it hears only the tuned talkgroup until the tune ends: 15 minutes after the last keyup or tune (not on TGIF), TG 4000 or X. Since 1.7.15 a tuned static ends after the Tune hold with no voice on it instead. After the upgrade, BrandMeister over Homebrew and DMR+ start with nothing tuned.

## Open

- Settled in 1.8.12: an analog radio's keyup while the timeslot is Open still goes nowhere, but the node then says "Not linked, last talkgroup 9 1", the last one with a call in the past 15 minutes. When the sentence ends the call hang of that talkgroup starts again, once per call heard, so the next keyup within it goes there. With the call hang off it only names the talkgroup. AllStar's monitored nodes work the same way ([ASL_MONITOR.md](ASL_MONITOR.md)).
