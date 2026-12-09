# Digital modes (DV)

> Removed: this describes a feature of the archived aslcp 2.x that needed Asterisk. nodespot runs its own node; see [NATIVE_NODE.md](NATIVE_NODE.md). Kept for reference.

Digital modes (DMR, YSF, P25, NXDN) run on the nodespot engine, `nodespot-dv`, a small service that ships in the nodespot package. aslcp 2.0 replaces the previous third-party digital voice stack with it: that stack is no longer installed, configured or restarted by nodespot.

> **You have to redo the digital-modes configuration in 2.0.** The BrandMeister, TGIF, DMR - Other, YSF, P25 and NXDN settings and your identity (callsign and DMR ID) are not carried over from the previous stack, and nothing is imported from its ini files. The previous stack is removed on upgrade, except the software AMBE vocoder. See "Upgrading from 1.x" below.

Status in 2.0.0: the engine, the control socket, the vocoder link, the **Echo test** (`LOOP`, a local audio test), **BrandMeister** (`BM`, a native Rewind client), **TGIF** and **DMR - Other** (native Homebrew clients), **NXDN**, **YSF** and **P25** (native reflector clients) are all in. YSF carries voice in DN (V/D mode 2) and Voice FR (VW); P25 carries IMBE. All modes are available.

## Parts

```
browser  <-- REST + SSE -->  nodespot (user nodespot)
                               |-- ctl socket /run/nodespot-dv/ctl.sock --> nodespot-dv (user nodespot-dv)
                               |-- helper socket /run/nodespot/helper.sock --> nodespot-helper (root)
nodespot-dv <-- USRP UDP 34001/32001 --> Asterisk chan_usrp (the bridge node)
nodespot-dv <-- UDP 127.0.0.1:2470 --> software AMBE vocoder
```

- `nodespot-dv` reads `/var/lib/nodespot-dv/config.json`. The root helper renders it (`dv-config`); nodespot never writes it itself.
- The control contract (newline-delimited JSON, ops `status`, `reload`, `mode`, `tune`, `unlink`, `subscribe`) is in `internal/dv/ctl/types.go`.
- The server keeps one subscription to the engine's event stream, only while digital modes are enabled, with a reconnect backoff of 1 s doubling to 15 s. It builds the snapshot (`GET /api/dv`), the `dv` SSE event and the Now Calling strip from it.

## Enable and disable

`nodespot dv enable` (as root) or the Enable button of the digital modes page runs one job, `nodespot-dv-enable`:

1. apt installs the software AMBE vocoder. Nothing else is installed on purpose; qemu-user-static comes along only because the vocoder package depends on it (the vocoder is an ARM binary). On arm64 that package ships its own emulator binary and its service runs that directly.
2. The previous stack that nodespot installed is removed (see "Upgrading from 1.x"); this step is also the retry if the removal after the upgrade failed.
3. The engine config is rendered and `nodespot-dv` is enabled and started.

If the vocoder repository becomes unavailable, OS updates still work, with a warning, and digital modes keep running with the software AMBE vocoder already installed.

`nodespot dv status [--json]` shows the state; `nodespot dv disable` stops the engine and keeps its settings. The command and the installer variable of 1.x keep working as aliases. In the installer, `NODESPOT_DV=1` runs it.

Supported: Debian bookworm and trixie on amd64 and arm64. On a **32-bit (armhf) board** (for example a Raspberry Pi Zero W) nodespot runs as a hotspot and network node only: the software AMBE vocoder is not supported there, the status is `supported: false` with a reason that says so, and installing it is refused with `409 not_supported`. A Raspberry Pi Zero 2 W or newer should use the 64-bit OS.

## Modes

| Mode | Id | In 2.0.0 | Tune value | Unlink |
|---|---|---|---|---|
| Echo test | `LOOP` | available, always on | none (started from setup, not tuned) | none |
| BrandMeister | `BM` | available | talkgroup (a trailing `#` makes a private call) | `4000` |
| TGIF, DMR - Other | `TGIF`, `DMR` | available | talkgroup | `4000` |
| Beacon (QSO One) | `BEACON` | available | room number (a talkgroup, 38001 to 40999) | `4000` |
| YSF | `YSF` | available (DN, VW) | reflector id or `host:port` | `disconnect` |
| P25 | `P25` | available | talkgroup | `9999` |
| NXDN | `NXDN` | available | talkgroup | `9999` |

Availability comes from the engine (which modes the running build implements); while the engine is down the page falls back to a fixed list (Echo test, BrandMeister, TGIF, DMR - Other, YSF, P25 and NXDN). A mode that is not available answers `409 not_available` to mode and tune; an available one that is not set up answers `409 mode_disabled`. The Echo test is described below.

## The setup page

Digital Modes is one scrolling page in Settings (`#/settings/digital-modes`, no tabs) with these cards: *Engine* (status, services, Refresh, Disable, the *Resume after restart* switch, and the last enable job with a *Show log* toggle), *Identity*, *Bridge node* (a summary line with *Edit* once a node exists), *Audio* (the echo test and the AGC and gain settings), *User list (radioid.net)* (its switch, a summary and *Download now*) and *Callsign lookup (hamdb.org)*. The setup cards (Identity, Bridge node, Audio) appear once the engine is enabled; User list and Callsign lookup sit inside the Engine card then. The old `#/digital` link and the flat `#/settings/dv-engine`, `dv-identity`, `dv-bridge`, `dv-audio`, `dv-user-list` and `dv-callsigns` links redirect to this page. The networks are not there: each mode's Enable switch and settings are on the DV page (`#/dv`), where an admin clicks a mode button to open its panel. The switch saves the enabled state at once; if something is missing (the password, the NXDN ID, the identity) the panel opens, says what, and the switch stays off. Fields are saved with the panel's *Save*.

## Echo test

> The native node has its own `echotest` mode (see docs/NATIVE_NODE.md) and the engine's `LOOP` mode described here is gone from the node.

The Echo test is a local test with no network and no account: the engine records one transmission, waits about a second and plays it back through the bridge node as a received call from the pseudo callsign "ECHO TEST" (no talkgroup, no DMR ID). It proves the audio path of the node, USRP, the engine and the software AMBE vocoder in both directions. Its engine mode id is `LOOP`; it is always enabled while digital modes are enabled, so it has no Enable card, and a `LOOP` entry in an older `networks.json` is ignored. Not to be confused with the **BrandMeister Parrot** (TG 9990 on BrandMeister), a service of the real network that is called from the BrandMeister mode on the dashboard.

**Using it.** Settings, Digital Modes, *Audio*: press *Start echo test*, key up, talk, unkey, and you hear yourself back a second later. While it runs the dashboard card says "Echo test running" (it has no mode button there) and *Now calling* and *Last heard* show the playback as "Echo test". *Stop* switches back to the mode that was in effect before you started (the page remembers it; failing that, the last mode from `GET /api/dv/resume`, then the first enabled mode), and that mode's remembered talkgroup or reflector is tuned again, as when you switch modes on the dashboard. The Echo test is never remembered as the last mode, so a restart does not come back in it. Starting and stopping use `POST /api/dv/mode` (operator or admin).

## BrandMeister

BrandMeister is a native client of the Rewind protocol: the engine logs in to a BrandMeister master with your DMR ID and a hotspot password, and carries the audio between the bridge node and the network. There is no separate bridge program and no ini file to edit.

**Settings** (Identity in Settings, Digital Modes, the network settings on the DV page; docs/API.md "Digital modes networks and identity"):

- *Identity*: callsign and DMR ID. The DMR networks log in with it. Clearing it disables them. All DMR modes (BrandMeister Homebrew, DMR+ and TGIF) share one station *ESSID*, set in Settings > Station next to the DMR ID (there is no ESSID field in the modes' own settings). It is two digits, 01 to 99, added to the DMR ID to give this hotspot its own ID, and it is used for every DMR login whatever the Timeslots setting. The login ID is the DMR ID times 100 plus the ESSID (DMR ID 1234567 with ESSID 02 logs in as 123456702), as other hotspot software does; empty (the default) uses the plain DMR ID. A config saved by an earlier version is migrated when it loads: the station ESSID takes BrandMeister's ESSID, else the first one set in TGIF then DMR+, and a station ESSID that is already set is never overwritten. The log notes once when the modes had different ESSIDs. A Hotspot ID saved by an earlier version (DMR ID plus two digits) is converted into the ESSID the same way and the plain DMR ID is dropped; any other saved Hotspot ID keeps working and is noted once in the log. BrandMeister over Rewind (an Open DMR Terminal) logs in with the plain DMR ID and has no ESSID. To run a second device on BrandMeister, use the BrandMeister mode with an MMDVM hat on Homebrew, or the DMR+ mode pointed at a BrandMeister master on port 62031, with an ESSID. Two DMR modes on the same network at once (Split with BrandMeister on TS1 and DMR+ pointed at a BrandMeister master on TS2) would share one login ID, so the node refuses to connect or select the second one: "BrandMeister already uses this hotspot ID on TS1; DMR+ to a BrandMeister master can't log in to BrandMeister with the same ID. Stop BrandMeister first." Stop the first mode, or use a mode on another network. If a login stays pending, the card's message asks whether another device is logged in with the same DMR ID (BrandMeister keeps the first login).
- *Master*: picked from a dropdown of the BrandMeister masters (entries named `BM_<id>_<Country>` in the DMR host list the node downloads daily, shown as "3104 – United States", sorted by id); pick the one closest to you. Rewind always uses 54006 unless you type host:port (the port in the host list is the Homebrew port and is not used); the Homebrew connection uses 62031 on the same master host. If the list has not been downloaded yet, the card says so and shows an *Other address* field instead; *Other…* in the dropdown does the same for a master that is not in the list.
- *Password*: the password set in your BrandMeister SelfCare (hotspot security). It is write-only; the page shows only "Password set" and a Change button, and the password is never logged or returned.
- *Stay logged in when not in BrandMeister mode* (checkbox, off by default; the option `stay_logged_in` in the network's options): see "Login only while BrandMeister is the active mode" below.
- *Options*: the rest are under "advanced": the client version and the keep-alive, timeout and back-off timers. A blank option uses the engine default.
- *Enable* needs the address, the password and the identity; the page says which one is missing. Saving renders the engine config and reloads the engine, so a login attempt starts at once; the card shows the login state (pending, logged in, or refused with the master's reason).

**Login.** The engine logs in to BrandMeister as an Open DMR Terminal with your DMR ID and your BrandMeister password; no application ID is needed. A refusal (wrong password) shows on the card as "Login failed".

**Login only while BrandMeister is the active mode.** BrandMeister allows one Open DMR Terminal session per DMR ID, so a session that stays up locks your ID out of every other BrandMeister terminal app (a phone app, say). The engine therefore keeps the session only while BrandMeister is the active mode:

- Entering BrandMeister (a mode switch, a tune, a pin, or a resume after a restart that lands in it) starts the session and waits for the login, up to 12 seconds, before it tunes. If the master refuses the login or does not answer in time, the request fails with `502 login_failed` and the master's reason (engine error code `login_failed`), the session is stopped again and the engine is in no mode. The dashboard shows the message and the card shows the login state.
- Leaving it (switching to another mode, or tuning another mode) tunes TG 4000 (unlink), then ends the session with the Rewind close packet, so the master sees the terminal go away and the ID is free. While another mode is active BrandMeister never reconnects by itself.
- Until it is entered, the card and the status strip say "Not in use" (engine login state `idle`, gray). That is not a failure: the overview raises no alert for it.
- After a restart, "Resume after restart" follows the resumed mode: BrandMeister is logged in only if it is the mode that comes back (the tracker's mode switch or tune logs in like any other).
- The mode switch into BrandMeister takes as long as the login (normally a second or two) instead of being instant.

Turn on *Stay logged in when not in BrandMeister mode* to keep the old behavior (a session from the start of the engine, in every mode); it costs you the free ID. TGIF and DMR - Other always stay logged in. Changing the option re-renders the engine config and reloads the engine, like any other setting. In the engine config (`/var/lib/nodespot-dv/config.json`) this is the per-network flag `onDemand`; when it is absent it defaults to true for `BM` unless the option `stay_logged_in` is `"true"`, and to false for the other networks.

**Using it.** On the dashboard, choose BrandMeister, type a talkgroup and press Tune, or pick a favorite. The *Private call* switch (or a trailing `#`) calls the number as a private call. The dashboard's **Parrot** button (BrandMeister's Parrot, not the Echo test) calls 9990 as a private call: key up, release, and the master plays your transmission back as a private call from 9990 to you. For a private call or the Parrot the mode subscribes to private calls to your own DMR ID (Rewind subscription type 5), which is how the playback reaches it; a talkgroup is a group subscription (type 7). That tests the whole path over the real network without disturbing a talkgroup. **Unlink** tunes TG 4000, BrandMeister's disconnect talkgroup. Over Homebrew with an API key set, tuning another talkgroup and Disconnect instead clear the old slot's dynamic talkgroups through the API, with no TG 4000 kerchunk (see [MMDVM.md](MMDVM.md)).

**Upgrade from 1.x.** Nothing of the old bridge program is imported: pick the master and enter the password once on the BrandMeister card.

### BrandMeister connection with an MMDVM hat

With an MMDVM hat fitted, the BrandMeister mode has a *Connection* setting, *Homebrew* or *Rewind* (stored as `connection`). Left on Automatic, a hat, simplex or duplex, uses Homebrew, so static talkgroups and the Talkgroups list work on a simplex hat too. Without a hat the setting is hidden and ignored, and the mode always uses Rewind: BrandMeister restricts Homebrew logins from nodes without an MMDVM hat, and audio can stop after the first transmission.

- *Homebrew (hotspot)*: logs in like an MMDVM hotspot. Both timeslots work, two talkgroups at once, and static talkgroups set in BrandMeister SelfCare stay. A talkgroup you key up is dynamic: BrandMeister drops it about 15 minutes after your last transmission; key up again to bring it back. Needs the hotspot security password from SelfCare.
- *Rewind (terminal)*: nodespot subscribes to one talkgroup on one timeslot; it stays until you change it, with no SelfCare setup and no timeout.
- *Timeslot.* On the Homebrew connection of a duplex hat the input row has a TS1/TS2 toggle (default: the slot last used, else TS2), and a favorite can carry a slot (list rows read "TG 91 · TS1"). The status line follows the current target's slot ("TG 91 · TS1"). Rewind, a simplex hat and no hat have one slot, so the toggle is not shown and a slot in the request is ignored.
- *A talkgroup on each slot.* On a duplex hat with Timeslots set to Both (BrandMeister over Homebrew, TGIF and DMR+), the mode holds one group talkgroup per slot: tuning TS1 leaves TS2's talkgroup linked, network calls on both slots play at once, Disconnect can name one slot, both are remembered for Reconnect and restarts, and a schedule can carry a slot. Your own transmissions still go out one at a time. Details in [MMDVM.md](MMDVM.md) "One talkgroup per slot".
- *Timeslots* (BrandMeister, TGIF and DMR+, duplex hat only; `timeslots`: Both, TS1 only or TS2 only). With one slot chosen the mode shows only that slot, targets use it, a key-up from the radio on the other slot is refused with a log line and the note "TS2 is off (Timeslots: TS1 only)", and network audio on the other slot is not passed to the radio. The login stays duplex (slots byte `3`). The older *Slot* setting is still the network slot used with no hat or a simplex hat; on a duplex hat Timeslots is the one that applies.
- On a simplex hat the choice makes little difference.

The Homebrew connection uses the same master as Rewind (the *Master server* picker of BrandMeister masters), on port 62031 instead of 54006; a host:port you type other than :54006 is used as typed. The login ID is the DMR ID times 100 plus the station ESSID, the password is the hotspot security password (there is no `passw0rd` fallback: the mode shows "Set the hotspot security password from BrandMeister SelfCare" until it is set), and the login carries the hat's frequencies, color code, power and the duplex slots byte, as for TGIF and DMR - Other. A tune keys up a short kerchunk that creates the dynamic talkgroup, and a call from the radio goes straight through, on its own slot when both slots of a duplex hat go to BrandMeister. Rewind is one slot only.

The mode's status line names the connection ("Homebrew" or "Rewind") when a hat is fitted. On a Homebrew connection to a BrandMeister master (this mode, or the DMR+ mode with a BrandMeister master) it shows the talkgroup plain ("TG 91"), with no "dynamic" or "auto-static" wording and no countdown: the last talkgroup keyed on BrandMeister is auto-static anyway. With a recent profile (see below) that lists it as a static, the line says "TG 91 (static in SelfCare)".

The DMR+ mode pointed at a BrandMeister master with no MMDVM hat shows the warning "BrandMeister limits Homebrew logins from nodes without an MMDVM hat: audio can stop after the first transmission. Use the BrandMeister mode instead." It does not block the mode.

### BrandMeister talkgroups list and the API key

BrandMeister's own profile is the truth about static talkgroups. Connecting, favorites and schedules stay dynamic. On the Modes page the BrandMeister mode has one *Talkgroups* list: your favorites plus the hotspot's statics, one row per slot and talkgroup (with the slot, TS1 or TS2, only on a duplex hat with Timeslots set to Both). Each row has `TG N`, a state badge, a lock, a star, and Connect (an accent-outlined button; on the dynamic row that is linked now it turns into Disconnect). A Static row has no Connect button (an empty cell keeps the columns aligned), and clicking it does nothing. The linked talkgroup that is not a static shows Disconnect: it drops the talkgroup and BrandMeister's auto-static group with it (TG 4000, or *Drop dynamics* through the API with a key). A Static row never has Disconnect. Clicking anywhere else on an unlinked non-static row does the same as its Connect button (the button stays the keyboard path); clicking a linked row does nothing, so only the Disconnect button disconnects. The badge reads *Static* (BrandMeister lists it as static, whoever set it); any other row, linked or not, has no badge. BrandMeister's auto-static talkgroup is not listed on its own: it shows only while it is the linked talkgroup. The lock adds the talkgroup as a static on that slot ("Make TG 91 static on TS1") or removes it ("Remove static TG 91 from TS1"; no slot on a simplex hat). It needs an API key; without one the locks are disabled and the list says "Set a BrandMeister API key to change static talkgroups." If BrandMeister refuses (a TAC cannot be static, for example), its message shows on the list. Over Rewind there are no locks: the list holds favorites only. The slot rows of the mode card (Modes and Dashboard) follow the same statics: "TS1 · Static TG 91" with a green *Listening* note and no Reconnect, "TS2 · TG 92 · Static TG 93" with the Disconnect (X) button, tooltip *Disconnect TG 92*, several statics shortened to "Static TG 91, TG 93 +2", and "Not connected · TS1" only with no statics and nothing tuned. A static that is tuned shows as Static and has no Disconnect: remove it with its lock. A tuned talkgroup that is not a static has *Disconnect TG N*. *Reconnect* is offered unless the last talkgroup is a static. Disconnecting a non-static talkgroup leaves the statics alone.

*Drop dynamics* is in the list header (with an API key, always available). With an API key set, the node also drops the dynamic talkgroups, quietly, when the BrandMeister mode stops (Stop, a switch to another mode, a clean shutdown) and at login on a slot with nothing tuned; a Timeslots switch drops once. Without a key it sends a call to 4000 at those points instead (see "Call to 4000"). Static talkgroups stay. The list manages the hotspot's talkgroups through BrandMeister API v2, so you do not need SelfCare for every change.

- The hotspot's device ID is the DMR ID times 100 plus the station ESSID (the DMR ID alone when it is empty), the same ID the Homebrew login uses. It is always this mode's own hotspot; the browser never sends a device ID.
- Each slot (TS1 and TS2 on a duplex hat; "simplex" on a simplex hat) lists its static talkgroups (the lock removes one, the input row plus the lock adds one), and the header has a *Drop dynamics* button (with an API key, always available); when it clears a slot the node is tuned to, that slot disconnects quietly (no TG 4000, the target stays for *Last* and Reconnect; with a talkgroup on each slot the other slot stays linked), and a slot that is not tuned changes nothing and no list of the dynamic talkgroups, because BrandMeister's profile lags behind changes by several seconds. BrandMeister's auto-static group (the last talkgroup used) is cleared by Disconnect on its linked row or slot line. A talkgroup is 1 to 16777215; TG 4000 (which clears groups) and TG 9990 (the parrot) cannot be added as statics.
- The mode's status line follows the profile only for statics. While a profile fetched in the last 2 minutes is at hand and lists the current talkgroup as a static on that slot, the line says "static in SelfCare"; otherwise it shows the plain talkgroup (BrandMeister's profile lags a tune or key-up by several seconds, and its dynamic and auto-static entries are not shown). A successful *Drop dynamics* makes the line read "dropped; key up to bring it back" until the next key-up on that talkgroup or the next tune to that slot (connecting or retuning clears "dropped"). When the profile is older than 2 minutes the line goes back to the plain talkgroup. This adds no BrandMeister requests: the 60 second cache is unchanged.
- **Expiry check.** While the BrandMeister mode is connected over Homebrew (duplex or simplex hat, no API key needed) to a group talkgroup, the node works out when BrandMeister drops it: its own expiry from the last profile, else 15 minutes after your last key-up or tune. About 30 seconds after that it reads a fresh profile. If the talkgroup is listed nowhere on the slot (static, dynamic or auto-static) and you have not keyed up since, the mode is set to not connected, as after TG 4000 from the radio, but nothing is sent to BrandMeister. The tune stays as *Last* and for Reconnect. With a talkgroup on each slot, each slot is checked on its own and only the expired slot is set to not connected. A talkgroup that is still listed is checked again at its new expiry (at least a minute later), a failed read is tried again after a minute, and a static is never disconnected. It does nothing over Rewind, with another mode active or when the mode is not logged in.
- **Statics stay known.** While the BrandMeister mode runs over Homebrew on a duplex hat or in Split timeslots, the node reads the hotspot profile in the background, with no API key: when the mode starts or logs in, every 5 minutes after that (a failed read is tried again after 1 minute), at once after a successful add, remove or drop, about 20 seconds after an RF key-up on the connected talkgroup (a burst shares one read, and BrandMeister's own change has caught up by then). After a tune (Connect, a favorite, Reconnect) the profile is read at once, on a simplex hat too, and again every 10 seconds until BrandMeister lists the talkgroup (BrandMeister can take a minute to list it), for at most 2 minutes; a newer tune replaces that follow-up. These tune reads skip the 1 minute cache and refresh it, so the list shows the same answer. The other background reads share the list's cache and its once-a-minute limit. The periodic read is not done with no hat, over Rewind or on a simplex hat, and the reads stop when the mode stops. Static talkgroups from the last successful read count as known for 15 minutes; the dynamic facts keep the 2 minute limit above.
- **Wrong slot.** If a talkgroup is static on one slot and a call or tune targets it on the other, nodespot refuses it. A key-up from the radio is consumed: no retune, nothing sent to BrandMeister, the log says "TG 91 is static on TS1; not sent on TS2", and the mode shows "TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1." until the next successful call or tune. The tune box, a favorite, `/api/select` and `/api/connect` with a slot answer the same message as an error. When the statics are not known the call is allowed.
- The simplex slot number is 0 (`bmapi.SimplexSlot`), confirmed on a live simplex hotspot (2026-12-09). BrandMeister keeps a simplex hotspot's statics on slot 0 and a duplex one's on slots 1 and 2, and does not deliver statics stored on the other kind's slots; nodespot moves them when the login type changes (see docs/MANUAL.md).
- The list asks the node every 15 seconds while it is on screen, so it shows new data about once a minute (the node asks BrandMeister at most that often), and it loads again at once after any change made in the list. The node keeps the last answer for 60 seconds, so several browsers share one request; a change drops that answer. If BrandMeister cannot be reached, the list says so inline and tries again after about 10 seconds.

**Statics follow the login type.** BrandMeister stores a duplex hotspot's statics per slot (1 and 2) and a simplex hotspot's on `bmapi.SimplexSlot` (0), and does not deliver statics stored on the other kind's slots (confirmed live: TG 91 static on TS1 was silent while the node was logged in as simplex, with BrandMeister on TS1 or TS2). The login is simplex on a simplex hat and in Split (`bmTarget.duplex` is false when the hat's TX and RX frequencies are equal, which `hatFor` forces in Split). `internal/native/node/bmstatics.go` keeps a memory of each static's duplex timeslots, per device ID, in `bmstatics.json` next to `node.json` (`{"version":1,"devices":{"123456701":[{"tg":91,"slots":[1,2]},{"tg":3100,"slots":[2]}]}}`, mode 0600, not in backups: it is relearned from the next duplex read). It is learned from every profile or static read while the login is duplex (skipped while slot 0 statics are listed, and for two minutes after a move, because the profile lags), and updated by the card's add and remove (duplex: add or drop that slot; simplex: a removed talkgroup is forgotten, an added one is not remembered). After each login (`bmStaticsStep`, on the keep loop), and when an API key appears while logged in, `bmStaticsSync` reads the real-time static list and, with an API key, moves: simplex, every static on slot 1 or 2 is added on slot 0 (once) and removed from 1 and 2, the memory keeping the slots; duplex, every static on slot 0 is added on its remembered slots (TS2 when none) and removed from slot 0, and the memory becomes the duplex list. It adds before it removes, stops at the first error, and finds nothing to do on a second run. A failure is logged once at Warn, keeps the memory and is retried after 5 minutes and at each login. A move logs one Info line ("BrandMeister: moved 2 statics to the simplex slot: TG 91 (TS1), TG 3100 (TS2)", or "back to the duplex timeslots") and sets `staticsNote` on `GET /api/bm` for a day. Without a key nothing is moved; `wrongSlot` marks the statics on a slot the login does not use.

**API key.** The key is set in the BrandMeister settings, under Advanced (Homebrew connection only); it saves at once with its own button, not with the other settings. Without a key the locks are disabled and the list says to set one; the key is entered in those settings. Create a key in BrandMeister SelfCare: Profile settings, API keys, and paste it there. The key gives full access to your BrandMeister account, not only this hotspot. nodespot stores it on this node, in the same place as the mode's other secrets (the node configuration file, readable only by the node's account), and uses it only to call BrandMeister for this hotspot. It is never sent back to the browser (the page only learns that a key is set), never written to the log or the audit trail, and removed with the *Remove* button in the same place. Saving or removing the key does not restart the mode. If BrandMeister refuses the key, the list shows "API key refused": create a new one in SelfCare and save it again. Use a key you can revoke, and revoke it in SelfCare if you retire the node.


### TGIF static talkgroups and the API token

TGIF has an optional Static Talkgroups API. Set a TGIF API token (created in your TGIF account) in the TGIF settings, under Advanced, and the TGIF *Talkgroups* list works like BrandMeister's: the hotspot's statics are listed as locked rows (with the slot, TS1 or TS2, on a duplex hat or in Split), and the lock adds a talkgroup as a static ("Make TG 91 static on TS1") or removes it. Without a token nothing changes: the list holds favorites only and the statics stay a matter for the TGIF website.

- The device the node asks about is the hotspot's login ID: the DMR ID times 100 plus the station ESSID, or the plain DMR ID when there is no ESSID. The calls go to `https://api.tgif.network/v1/static-talkgroups/{device}` with `Authorization: Bearer <token>`.
- **No polling.** The node reads the list once after each TGIF login and keeps it. Opening the TGIF page, or the Refresh link, reads it again (at most every 30 seconds). A write happens only when you press a lock, and its answer replaces the list. When TGIF answers 429 or 503, or cannot be reached, the node tries again later with a growing, randomized wait (30 seconds up to 15 minutes, or what TGIF asks for); it never runs a timer against TGIF.
- TGIF must be logged in: while it is not, the locks are off ("TGIF must be logged in to change static talkgroups."). A simplex hotspot is TS2 only, and a slot TGIF says it does not support is refused. TGIF refuses the service talkgroups 9, 777, 4000, 9990 and 31000 as statics.
- A refusal shows in plain words on the list: the static limit reached, the hotspot offline or static talkgroups switched off in TGIF, a bad token, too many requests.
- The token is saved with the mode's other secrets (the node configuration file, readable only by the node's account), is never sent back to the browser (the page only learns that a token is set), never written to the log or the audit trail, and is left out of diagnostic bundles. Saving or changing it does not restart the mode. The token gives access to your TGIF account's static talkgroups, so use one you can revoke.
- The call to 4000 that TGIF gets on stop and at login is unchanged.

## Private bridge node and USRP

The engine talks to Asterisk through a **bridge node**: a private node with a USRP channel in `rpt.conf` (chan_usrp loaded in `modules.conf`). The page sets it up (`PUT /api/dv/private-node`) as a plan that can be previewed with `dryRun`, then applied in this order:

1. `disconnect`: drop the node's links.
2. `asterisk_config`: write the node stanza, the `[nodes]` line and chan_usrp, with a history copy of each file.
3. `engine_config`: render the engine config with the node's USRP ports (defaults 34001 receive, 32001 transmit).
4. `asterisk_restart`: only when Asterisk must be restarted for chan_usrp.
5. `engine_reload`: `reload` on the control socket; if it does not answer, the helper restarts `nodespot-dv`.
6. `health`: the node is registered and the engine reports the USRP peer.

nodespot keeps a record of what it changed (`privatenode.json`, root only), so Remove and Rollback undo exactly that; a node that already existed can be adopted without being owned. The default display name of the bridge node is "Digital modes linked node". The link between a local node and the bridge node is on demand (connected when you tune) or permanent, with an optional "disconnect other links first". There is no setup write for identity, networks or credentials in 2.0.

`GET /api/dv/setup` is read-only: `bridgeNode` and the files `rpt_conf` and `modules_conf` with `present`, `writable`, `sha256` and `history` (the number of config history commits that touch the file).

## Host lists

nodespot downloads the DMR, YSF, P25, NXDN and M17 host lists itself (the lists the pickers show), once a day with a random jitter, only while digital modes are enabled, with conditional requests. It also downloads the BrandMeister and TGIF talkgroup name lists (from the two networks' public APIs) the same way; they name talkgroups in the status line ("TG 91 World-wide"), Now calling, the Talkgroups list, the connect box suggestions and the default label of a new favorite, and a tune to a number the list does not know still works (docs/NATIVE_NODE.md "Host lists and master pickers"). They are kept in `<datadir>/hostlists`. `GET /api/dv/lists?mode=ysf` returns them with an `ETag`; `POST /api/dv/lists/refresh` forces a check (at most once a minute). A YSF, P25, NXDN or M17 tune is resolved against these lists on the server; a value that is not in the list is `422 unknown_target`. The M17 list (`M17_Hosts.txt`, tab separated `M17-XXX`, host, port) has no modules: the tune is the reflector and a module, `M17-XXX C`.

The YSF, P25, NXDN and M17 lists are reflector data provided by DVRef (https://dvref.com/) under CC BY 4.0. nodespot downloads and caches them as above, does not change them, and is not affiliated with or endorsed by DVRef. The DMR list is not DVRef data.

Callsign-only modes (YSF, P25, NXDN, M17): when the radioid.net list has no entry for a heard callsign, the *Look up callsigns on hamdb.org* switch under Settings, Station, Caller lookup (on by default; turn it off there to stop) asks hamdb.org for the name and place. It sends the callsigns heard on this node to hamdb.org, only real-looking amateur callsigns that were actually heard, one at a time, at least 10 s apart and at most 500 a day, and keeps the answers on the node (30 days, 7 days when not found). After 5 failures in a row or a 429/503 it backs off (at most 1 h). The name shows in Now Calling and under the callsign in Last heard; see docs/API.md "hamdb.org lookup".

The DMR user list (`DMRIds.dat`) is **not** downloaded: nodespot shows names and callsigns from the radioid.net list it already keeps for Now Calling.

## Resume after restart

With "Resume after restart" on, a tracker re-sends the last mode and tune after the engine restarts. It reads the engine over the control socket, not from a file. The "boot mode" hook of 1.x is gone: there is no file to write, the engine keeps its own state.

The tracker remembers the last tune of each mode and the last mode used. A disconnect (an unlink value, or the Unlink button) erases the tune of that mode but keeps the mode: after a restart the engine comes back in that mode with nothing linked (the log says "dv resume: YSF selected, nothing linked"). This is a plain mode switch, nothing is linked on the network (BrandMeister still logs in, since it is the active mode), and a disconnected target is never linked again. A mode that is switched off is skipped, and nothing is resumed more than a few minutes after the engine started.

A tune, a mode switch or an unlink made on the dashboard is remembered at once; changes made elsewhere are picked up by the tracker's next poll.

## When the bridge node is unlinked

The engine reaches the radio through the bridge node, so a target left tuned after the node was unlinked would only keep a network connection open. nodespot acts on its own link commands, at once and without a grace period. When nodespot drops the link of the bridge node (Unlink on a Dashboard tile or on the ASL page, the AllStar link panel of the DV card, a schedule, an exclusive connect that drops it, Disconnect all, or a change of the link settings that removes the permanent link) and no other local node is still linked to it, the DV target is dropped: the network is unlinked the way a mode switch leaves it, and BrandMeister logs out unless *Stay logged in* is on. The mode stays and the target is remembered. When nodespot links the bridge node to a local node again (the same panels, a schedule, a DV pin) and the engine has a mode but no target, the remembered tune is sent again, a second after the link command so that a tune sent by the same request (a DV pin) comes first. Pressing Unlink on the DV card is different: it forgets the target, so nothing comes back. Nothing happens when digital modes are off, when nothing is tuned (the echo test is no target), or when the link state is not known. Links made outside nodespot (DTMF from a radio, another node, Allmon) are not seen: the DV target is left as it is. A problem with the engine never fails the unlink or connect itself; it is logged. Each action is audited as `dv.bridge.released` and `dv.bridge.retuned` by the user who made the request (`schedule` for a schedule, `system` for the permanent link). The control request `unlink` takes `"release": true` for this; an engine older than the field refuses it, and the server then sends a plain unlink (the target is dropped, a BrandMeister session stays until the next mode switch).

## Upgrading from 1.x

**You have to redo the digital-modes configuration in 2.0.** Settings of the previous stack (BrandMeister, TGIF, DMR - Other, YSF, P25 and NXDN, and the identity) are not carried over and nothing is imported from its ini files, or from the ini files in a 1.x backup. Whatever the 1.4.0 panel itself stored in its own `networks.json` (enable switches, TGIF and DMR - Other address, port and password) is still read, so cards may show it filled in: check every card.

On upgrade from a version before 2.0.0 the package starts the transient unit `nodespot-dv-purge` once the upgrade has finished (`journalctl -u nodespot-dv-purge`; `nodespot dv enable` repeats it). It acts only on what nodespot installed, which the root-only install marker in `/var/lib/nodespot-dvstate` records, and does nothing on a node where nodespot did not install the old stack:

1. It deletes nodespot's own ini history copies of the old stack (`/var/lib/nodespot-dvstate-history` and the 1.x name of that directory).
2. It waits until dpkg is idle, then stops and disables the old bridge stack's programs and services that exist.
3. It marks the software AMBE vocoder and qemu-user-static as manually installed, simulates `apt-get purge` of the old stack's packages recorded in the marker, and refuses (removing nothing) if the simulation would remove anything else.
4. It purges those packages, checks that the software AMBE vocoder is still installed, and drops the purged names from the marker.
5. The apt source and keyring stay, because the software AMBE vocoder is installed from that repository and keeps getting its updates. It stays installed and working.

Nothing is removed that nodespot did not install, and the software AMBE vocoder is never touched. A backup made on 1.x still restores (its ini files are ignored, see docs/BACKUP.md).

## Audit

Writes are audited as `dv.enable`, `dv.disable`, `dv.mode`, `dv.tune`, `dv.unlink`, `dv.favorite.*`, `dv.network`, `dv.identity`, `dv.private.*`, `dv.node_name`, `dv.link`, `dv.resume` and `dv.lists.refresh`; the two that follow a link command are `dv.bridge.released` and `dv.bridge.retuned` (the user who made the request, `schedule` or `system`). Audit lines never contain a password, key or token.

REST paths, the SSE event name and the settings keys keep their 1.x names for now; see docs/API.md.

## TGIF

TGIF is a native Homebrew (MMDVM) client: the engine logs in to a TGIF master with your DMR ID and the hotspot security password of your TGIF profile.

- *Master server* (advanced): empty uses the TGIF master, `tgif.network` port 62031. Type a host or host:port to use another master (port 62031 when none is given). The password is never taken from a list.
- *Password*: write-only, like the BrandMeister password; the page shows only "Password set" and a Change button.
- *Advanced*: the repeater ID, color code, link by short key-up, unlink talkgroup, frequencies, location, description, URL and the keep-alive, timeout and back-off timers. A blank value uses the engine default. There is no *Extra network options* field for TGIF (or BrandMeister): one saved by an earlier version is ignored. The *Timeslot* setting (default 2) is hidden on a duplex hat, where the hat's *Timeslots* setting picks the slot.
- *Enable* needs the password and the identity (callsign and DMR ID). The card shows the login state.

On the dashboard, choose TGIF, type a talkgroup and press Tune, or pick a favorite. With *link by short key-up* on (the default), a short key-up on a talkgroup is enough for the master to link it.

- *Call to 4000*: TGIF keeps the last link per ID and slot across logins, so the dashboard can show nothing while TGIF still has a talkgroup linked. To avoid that, when TGIF stops (Stop, a mode or Timeslots switch, a clean shutdown) the node sends a short group call to 4000 (the unlink talkgroup, the same call Disconnect sends) on each network slot of the login before it logs out: both slots on a duplex hat, one in simplex or Split. At login it sends the same call only on a slot with nothing tuned or restored. Each send is logged at Info, for example "tgif: unlink: 4000 on TS2 (login, nothing to tune)" or "(stop)". BrandMeister does the same as a fallback when there is no API key (the BrandMeister mode on Homebrew, and DMR+ pointed at a BrandMeister master, which has no key): 4000 before the logout and at login on idle slots. With an API key it sends no 4000 and drops the dynamic talkgroups through the API instead (on stop, and at login on idle slots, in the background; a tune of the slot cancels the drop first). BrandMeister over Rewind and DMR+ on another master do nothing. Statics on BrandMeister are not affected by 4000 or by Drop dynamics.

## Beacon (QSO One)

Beacon is a native Homebrew (MMDVM) client for [QSO One](https://qso1.net) Beacon rooms. The engine logs in with your DMR ID and the hotspot key made under *My hotspots* on qso1.net (one key per node). The server address and port are per user and shown on that page: there is no built-in server, so the mode does not start until *Server address*, *Server port* (62031 to begin with) and the key are set.

- *Timeslot 2 only.* Beacon has no `slot` or `timeslots` setting. It always logs in on slot 2 and never runs on both slots of a duplex hat (no `rf_slots`); saved `slot` or `timeslots` values from before are ignored.
- *Rooms* are numbered talkgroups on timeslot 2 (public rooms 38001 to 40999; look a number up at https://qso1.net/guides/beacon-rooms). Picking a room sends a short key-up on it (a voice header, a few frames of silence and the terminator, `keyup_frames`, 6 by default) and the node then talks on TG 9 (`talk_tg`, assumed from QSO One's hotspot guides, to confirm). The *Talk on* setting (Advanced) can send talk to the room number instead (`talk_tg=0`). Beacon receives on either slot and sends on slot 2. A call to 4000 stops Beacon sending. A DMR radio on a hat that keys up a group call on another room's number moves there first (the same tune and key-up as from the web UI, also while a call is received), and the call itself goes out on TG 9 (or on the room with `talk_tg=0`); TG 9, no talkgroup, or the current room just talk. The key-up goes through the same path as TGIF's link by short key-up (`tune_kerchunk`), and again after every new login.
- The hotspot key is a write-only secret (`neverBackup`): never returned by the control API, never in the audit log, logs or diagnostics (removed by its exact value), and never in a backup.

## DMR - Other (Homebrew master)

DMR - Other connects to any Homebrew (MMDVM) master, for example a FreeDMR, DMR+ or hblink3 server. It has the same settings as TGIF plus the *Master options* string (sent to the master after login) and the *Timeslot* (default 2), but there is no default master. Pick one from the *Master* list (the DMR host list, without the BrandMeister and TGIF entries, which have their own cards); the address and port are filled in, and so is the list's password when the password field is empty and none is stored. Choose *Other...* to type the address and port (default 62031) yourself. The dashboard card names the master in its status line ("Logged in to <name>", or "Master <name>" before the login succeeds): the host list name when the saved address is on the list, else the address as typed; BrandMeister shows its master the same way, TGIF has a single master and shows none. On Homebrew masters the caller's DMR ID is not a callsign: *Now calling* and *Last heard* take the callsign from the radioid.net list and show the DMR ID when the list has no entry. A master address you saved earlier selects its list entry, or *Other...* when it is not in the list. When no password is set, `passw0rd` is used to log in (the field shows it as a hint); a password you type always wins. *Enable* needs the address and the identity. TGIF and DMR - Other can be enabled at the same time; each has its own login.

### DMR+ connections

DMR+ is a list of named connections, each a mode of its own with its own master, password, options, static talkgroups and favorites. **Add connection** on the Modes page offers presets (a preset fills the master and the options format; for FreeSTAR no API key is needed). IDs: the first is `dmr`, others `dmr:<random>` (for example `dmr:k3x9q2`); an ID never changes when the connection is renamed. BrandMeister and TGIF stay single modes.

- **Options format** (advanced): `dmrplus` writes `TS1_1=11;TS2_1=21`; `freedmr` writes `TS1=91,3100;TS2=23426,2350` (a slot without statics is left out, RelinkTime becomes TIMER). Use `freedmr` for FreeDMR and SystemX masters.
- **FreeSTAR Selfcare** passwords are not supported. A FreeDMR / SystemX master reads `PASS=<password>` only when it is the whole login options, which cannot go together with static talkgroups, so `PASS=` typed into *Options* is refused. Static talkgroups work as usual, through the Talkgroups list or `TS1=`/`TS2=` in *Options*. Every Homebrew login logs its options at Info, for example `dmr:xyz: login options: TS2=23426;TIMER=30`, with the value of any `PASS=` replaced by `<redacted>`.
- **Dial plan:** `dmr` keeps 9003, the next connections take the next free code from 9011.
- **Same network twice:** in Split, two connections on the same master host are refused with a message naming both connections.
- **Statics:** `POST /api/modes/{id}/statics` and `DELETE /api/modes/{id}/statics/{slot}/{group}` (the older `/api/dmr/static*` is an alias for `dmr`).
- **Remove:** deletes the connection's favorites, disables its schedules and removes it from the hidden modes. The config version is 2; back up before going back to an older build.

### Hotspot details sent at login (TGIF and DMR - Other)

After the password, a Homebrew client sends the master a config packet (RPTC) that describes the hotspot. Some masters, BrandMeister among them, refuse a login whose packet is empty.

- With an MMDVM hat (radio preset mmdvm and a receive frequency set), nodespot sends the hat's configured receive and transmit frequencies in Hz, as you typed them (the board trim offsets are not added; other hotspot software reports its configured frequencies the same way), the hat's color code (it replaces the DMR+ mode's own color code), and, when the hat has an RF power setting, the power as 0 to 99 percent (100 is sent as 99). A simplex hat sends its one frequency as both. Without a hat these stay 0 (power 1, color code from the DMR+ mode's setting).
- Location, description, URL, latitude, longitude and height: the station has no such settings, so they are sent blank (zero position). The DMR+ mode's extra network options `location`, `description`, `url`, `latitude`, `longitude` and `height` set them if you want to.
- Software is the build date and `_nodespot` (for example `20261129_nodespot`), and the package is `MMDVM_nodespot`. BrandMeister refuses the hotspot details unless the software starts with a YYYYMMDD date and the package starts with `MMDVM` (the protocol family). The rest of both fields names nodespot; it does not present itself as DMRGateway or any other software.
- A duplex MMDVM hat (different receive and transmit frequencies) sends the duplex slots byte `3`, as other hotspot software does; a simplex hat or no hat sends `4`. An empty description is sent as `nodespot`.
- When the master answers a login step with MSTNAK, the card says which step: "master refused the ID", "master refused the password", "master refused the hotspot details" or "master refused the options" (shown as "login refused: ...").
- BrandMeister master on the DMR+ mode: when the master is an entry named `BM_...` of the DMR host list and no password is set, the mode is not set up and says "Set the hotspot security password from BrandMeister SelfCare"; the generic `passw0rd` is not tried. Other masters keep the `passw0rd` fallback.

**DMR+ masters** (`DMR+_IPSC2-...` entries on port 55555 in the host list): one dynamic talkgroup is tuned at a time, by the short key-up that the tune sends (static talkgroups are set through the login options, see *DMR+ static talkgroups* below). The master moves the talkgroup to its own timeslot (TG 759 sent on slot 2 can come back on slot 1), so DMR - Other receives calls on both slots (option `rx_any_slot`, default on for DMR - Other, off for TGIF); while a call is in progress, packets of the other slot are ignored. Your own transmissions stay on the card's slot. Now calling and Last heard show the slot (TS1, TS2). The master drops a key-up talkgroup after about 15 minutes without traffic (yours included); after 15 minutes without a call on it the dashboard card says so and offers a *Retune* button, which sends the same tune again. It never retunes by itself.

**DMR+ static talkgroups.** A Homebrew master has no API, so the node keeps the static talkgroups in the DMR+ mode's settings (`statics`, entries `slot:talkgroup` such as `1:11,2:21`) and sends them in the login OPTIONS string (the Homebrew RPTO packet) every time it logs in: `TS1_1=11;TS1_2=12;TS2_1=21`. On a duplex hat (both slots go to DMR+) each talkgroup keeps its own slot and each slot is numbered from 1, because a DMR+ master takes a talkgroup only on the right slot. With a simplex hat, or no hat, every static is sent as `TS2_1`, `TS2_2` and so on and the master puts it on the right slot. Other master options typed in *Extra network options* as `options=Key=value;Key2=value2` are sent after the talkgroups. Talkgroups typed there by hand (`TS1_1=11`, alone or inside `options=`) are not sent twice: they move into the static list the next time you save the DMR+ settings, and until then they are merged without duplicates. On the Modes page the DMR+ mode has the same *Talkgroups* list as BrandMeister: favorites plus the statics, each static with a *Static* badge and a closed lock with the tooltip "Remove static TG 91 from TS1" (no slot on a simplex hat), each other row with an open lock with the tooltip "Make TG 91 static on TS1" (administrators only). The lock's tooltip says DMR+ logs in again, so the link drops briefly, and the list says the same under it. A lock saves the settings and logs in again so the master hears the new options, so the link drops for a moment. The slot rows show the statics as described for BrandMeister ("TS1 · Static TG 91", Listening). There is no countdown: DMR+ has no API to ask. The *Timeslot* setting stays visible for DMR+ on a duplex hat; it is the slot a target gets when none is named.

> **On an analog node.** A sound-chip radio sends no talkgroup, so a key-up goes only to the talkgroup the mode is tuned to (`Send` in `internal/native/mode/dv/dv.go` uses the tuned target), never to a static one you only heard. Statics are listen-only there, and the node does not route a reply to the last call heard. With nothing tuned a key-up is sent nowhere, and the mode card says "Nothing tuned: your transmissions are not sent". Prefer at most one static: with two or more the talkgroup list warns that they are receive-only. Tune a talkgroup to talk on it, in the web page or by DTMF (`*91#` tunes TG 91). A node with an MMDVM hat is not affected: the DMR radio sends its own talkgroup in every call.

## NXDN

NXDN is a native reflector client. It has no password and no login: the engine registers with the reflector by sending polls, using the callsign of the identity. Set your *NXDN ID* (1-65535) in Options; it is required to enable NXDN, and erasing it turns NXDN off. Under "advanced" are the RAN, the local listen address and the poll and back-off timers. *Enable* needs the identity and the NXDN ID. Clearing a field and saving clears it (an empty option is dropped and its default applies). On the dashboard, tune a reflector talkgroup; unlink is `9999`.

With a DMR MMDVM hat, a DMR radio makes a group call to a five-digit reflector number to link that reflector and talk on it, and a private call to the unlink talkgroup to unlink it. A group call to the talk-through talkgroup (7 by default) talks on the reflector linked now without relinking. Both are set in the node-wide DMR dial plan, not per mode. See [MMDVM.md](MMDVM.md), "DMR dial plan".

## M17 (reflector client)

M17 is a native client for M17 reflectors (mrefd, urfd style) over UDP, default port 17000, carrying Codec2 3200 voice. The engine encodes and decodes Codec2 itself in pure Go (no extra service). Config (`NetConfig`): the node callsign comes from the identity; `address`/`port` (optional, a tune can give them), and the options `module` (A-Z), `reflector` (`M17-XXX`, used as the destination of your transmissions), `can` (0..15, default 0) and `suffix` (appended to the callsign, for example `N0CALL B`). A tune target is `M17-XXX C` (reflector, space, module).

- Link: CONN, wait for ACKN, resent with growing delays; a NACK (module missing or callsign refused) or a kick by the reflector (DISC) shows as a failed login and is not retried until the next tune. A new module or reflector sends DISC to the old link first. Every PING is answered with a PONG; 30 s without a PING or PONG relinks.
- RX: stream packets, two Codec2 frames each, grouped by stream id; the call ends at the last-frame flag or after 1.5 s of silence. Packets with a bad CRC are counted and still played. Encrypted streams are ignored.
- TX: a new random stream id per call, destination `M17-XXX C`, source your callsign, no META, no encryption or signature.

Tested against an in-process fake reflector and an echo reflector through the bridge; the protocol layer is checked against the mrefd sources. Not verified without a live reflector: acceptance of your callsign, suffix and destination form by real mrefd/urfd builds, the TYPE/CAN bits against live traffic, voice level and quality of the Go Codec2, behavior behind NAT and on busy modules. The dashboard panel, the host list and the settings card for M17 are not part of this stage.

## YSF (System Fusion)

YSF is a native reflector client for System Fusion reflectors (YSFReflector style). It has no password and no login: the engine polls the reflector to keep the link up and uses the callsign of the identity as the node callsign, so *Enable* needs the identity.

- The card is enable/disable only: there is no address or port. Enable it, then tune a reflector on the dashboard, picked from the YSF list. Nothing is linked when the engine starts. An address or port stored by an earlier 2.0 build is ignored and dropped.
- Under "advanced": the poll period, the link timeout and the call end timeout. How a DMR radio on an MMDVM hat links and unlinks a reflector (a group call to the reflector's number, so TG 12345 links reflector 12345, a group call to the talk-through talkgroup, default 7, which talks on what is linked, and a private call to the unlink talkgroup, default 4000) follows the node-wide DMR dial plan. See [MMDVM.md](MMDVM.md), "DMR dial plan".
- Voice is received in **DN (V/D mode 2)** and in **Voice FR (VW)**; a call may use either. Your transmissions are always sent in DN. Wires-X is not supported.
- VW is IMBE-coded and decoded by the built-in pure-Go IMBE codec (see "Voice codecs"); DN uses the software AMBE vocoder.

On the dashboard, choose YSF, pick a reflector from the list (or type a 5-digit id or `host:port`) and press Tune; unlink is `disconnect`. The card shows "Reflector not answering" (a warning) when the reflector has sent nothing back, not even a poll reply, for the link timeout (15 s by default), and clears it as soon as anything arrives.

## P25

P25 is a native reflector client for P25Reflector style reflectors (UDP, the link P25Gateway and other hotspot software speak). It has no password and no login: the engine polls the reflector to keep the link up, and the link is "ok" once the reflector answers. The callsign of the identity is the node callsign, so *Enable* needs the identity.

- The card is enable/disable only: there is no address or port. Enable it, then tune a talkgroup on the dashboard, picked from the P25 list, which names the reflector. Nothing is linked when the engine starts. An address, port or P25 unit ID stored by an earlier 2.0 build is ignored and dropped.
- The DMR ID of the identity is always the P25 unit ID sent with your transmissions.
- Under "advanced": the poll period, the link timeout and the call end timeout.
- Voice is IMBE (full-rate Phase 1), carried in both directions. The source callsign is not sent on P25, so a received call shows the unit ID.

On the dashboard, choose P25, pick a talkgroup from the list (or type up to five digits) and press Tune; unlink is `9999`. The card shows "Reflector not answering" in the same way.

## Audio level and AGC

The bridge sees the audio of both directions: from your node to the network ("Node audio") and from the network to your node ("Network audio"). In the Audio card of Digital modes setup, under the echo test:

- **Node audio AGC (to network)** and **Network audio AGC (to node)** are always shown: automatic gain control. The network audio AGC (to node) is on by default and the node audio AGC (to network) is off. It evens out the level of speech toward the target and never boosts silence or noise. It has no delay, and a limiter keeps loud audio from clipping.

Press Show advanced audio settings for the levels and fixed gains:

- **AGC target level (dBFS)**: the speech level the AGC aims for, -40 to -6, default -22.
- **AGC maximum gain (dB)**: the most it may raise a quiet voice, 0 to 30, default 18.
- **Node audio gain (dB)** and **Network audio gain (dB)**: a fixed gain of -20 to 20 dB, default 0. It is applied before the AGC.

The DV engine's AGC is separate from the node's: the node's AGC (Settings > Station > Audio) works on audio through an analog radio and, on an MMDVM hat in DMR mode, on the calls the hat bridges through the software AMBE vocoder (ASL, EchoLink, P25 and M17). It is not used for DMR network calls, which the hat passes as digital frames.

With the defaults the audio from your node is not changed, and the audio from the network is levelled by the AGC; switch Network audio AGC (to node) off to pass it through unchanged. Changes apply at once, without a restart.

The Digital modes card shows two small level meters, "To network" and "From network", and a summary of the last transmission in each direction: the speech level, the peak, and a verdict. The verdict is Low when the speech is more than 10 dB under the target, High when it is more than 8 dB over it, and Clipping when any frame clipped; otherwise OK. The verdict uses the configured target even with the AGC off. With the AGC on, the summary also shows the level after it.

This is not the Audio levels meter: that one reads the radio receive level of the sound card on the node, while these meters read the audio inside the bridge, after the gain and the codec path of the digital modes.

To check your own level, tune the echo test (LOOP), transmit a few words, and read "To network" when it ends: a speech level near the target is right. The echo test plays your audio back, so you hear what others hear.

## Voice codecs

DMR, NXDN and YSF DN use AMBE+2 through the software AMBE vocoder; P25 and YSF Voice FR use IMBE, which the engine encodes and decodes itself in pure Go (no extra service). Every frame a network hands the bridge carries its codec, so one YSF call may be DN and the next VW. The bridge encodes your transmissions with the codec of the active network (P25: IMBE; everything else AMBE). A frame of the wrong length for its codec is dropped. IMBE is computed on the CPU of the node: a 20 ms frame (encode plus decode) takes well under a millisecond on a current x86 core. Measured on a Raspberry Pi 3B+ (arm64, Go build): encode plus decode about 2.4 ms per 20 ms frame (about 12% of one core), encode alone about 3.0 ms, decode alone about 0.85 ms, and barely changed (+3%) while also receiving DMR. The engine runs at most one IMBE encoder and one IMBE decoder at a time.

Codec2 3200 (used by M17) is also built in, in pure Go with no extra service. It works on the same 8 kHz, 20 ms frames as the USRP side (8 bytes per frame), so the bridge needs no resampling. A network that carries Codec2 reports `CodecC2`; the bridge encodes your transmissions to it and decodes what it receives to the node's audio, one encoder and one decoder at a time. Frames pass through PCM, so a Codec2 network works with the same node audio as any other. Measured on a Raspberry Pi 3B+ (arm64, Go build): encode about 314 microseconds and decode about 394 microseconds per 20 ms frame, that is about 1.6% plus 2.0% of one core per stream. `nodespot-dv bench -codec codec2` measures it on your machine (the default `-codec ambe` measures the software AMBE vocoder).

Reference check: the Go Codec2 has a manual comparison against libcodec2 (c2enc/c2dec, speech samples from the Codec2 project). It is not part of normal CI. To run it, open the Actions tab, pick "Codec2 reference check" and use Run workflow. It reports bit-exact frames, differing parameter fields, decode SNR and a cross decode, to the job summary, and fails below 30 dB decode SNR or under 90% bit-exact frames (thresholds at the top of `cmd/c2check/main.go`).
