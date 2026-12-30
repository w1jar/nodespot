# IAX2 clients and app_rpt (reference)

Research notes, 2026-12-18. How a phone app, DVSwitch Mobile in particular, connects to a stock ASL3 node over IAX2 and controls it, and what our native node does with each piece today. This describes the far side (Asterisk and app\_rpt), not our node; our node's own IAX2 is in [NATIVE_NODE.md](NATIVE_NODE.md) ("Incoming ASL connections") and `internal/native/iax2`.

Sources: the AllStarLink ASL3 manual (allstarlink.github.io), community.allstarlink.org threads (linked below) and the app\_rpt source (github.com/AllStarLink/app_rpt, `apps/app_rpt.c` and `apps/app_rpt/rpt_functions.c`, read on 2026-12-18). Items marked **unverified** were not found in any source.

## Summary

DVSwitch Mobile does not register with the node: it places an ordinary IAX2 call, like the old iaxRpt PC client. `iax.conf` picks the context from the username the app sends and checks its MD5 password; a line in `extensions.conf` then hands the call to `rpt()`, and the option on that line decides how much the caller can control. Control is DTMF commands run from app\_rpt's function tables; PTT keys the node.

## DVSwitch Mobile login modes

From https://allstarlink.github.io/user-guide/externalapps:

- **Web Transceiver:** the AllStarLink portal login. The app dials the node's public `allstar-public` user, and the node checks the caller with AllStarLink's App Authentication service.
- **IAXRpt:** a username and password the node owner adds to `iax.conf`. This is the mode for connecting to and controlling your own node.
- **Node:** the app registers as an AllStar node of its own and links out (outbound only).

The app has a codec setting: ulaw, ADPCM, SLIN and "Server Selected". Its exact server fields (host, port 4569, node number) are **unverified**; no DVSwitch document listing them was found.

## ASL3 node setup (IAXRpt mode)

ASL3 ships an `[iaxrpt]` template in `iax.conf` ("Connect from iaxrpt Username field (PC AllStar Client)", `context = iaxrpt`, `disallow = all` then ulaw, adpcm and gsm allowed). Users go in `custom/iax/iaxrpt-users.conf`, each with their own secret; run `iax2 reload` after a change (https://allstarlink.github.io/config/iax_conf, https://allstarlink.github.io/adv-topics/iax-auth).

A stanza reported working with DVSwitch Mobile (https://community.allstarlink.org/t/iax-clients-disconnect-immediately-after-connection-message/22530):

```
[N0CALL]
type = friend
context = iaxrpt
auth = md5
secret = <strong, one per user>
host = dynamic
disallow = all
allow = ulaw
requirecalltoken = no
```

The shipped `[iaxrpt]` dialplan (https://allstarlink.github.io/config/extensions_conf):

```
exten => ${NODE},1,rpt(${EXTEN},X)
```

Other shipped contexts: `[iax-client]` with `rpt(${NODE},P,${CALLSIGN}-P)` and `[radio-secure]` with `rpt(${EXTEN})`. A custom context reported working (https://community.allstarlink.org/t/troubles-with-iaxrpt-dvsm/23548) answers, plays "connected to node", sets `CALLSIGN` from the caller ID name, refuses a call without one and runs `rpt(${NODE}|P|${CALLSIGN}-N)`. Several ASL3 examples still use pipes; commas are the safe syntax on Asterisk 20.

## How app\_rpt treats the call

The `rpt()` option sets the link's phone mode (https://allstarlink.github.io/adv-topics/apprpt-dialplan and the source).

- **`X` (normal client, no security checks; `iax.conf` already checked the password).** The call becomes a link. Its name is the caller ID number, or the caller ID name (the callsign) when the number starts with `0` and the name is at most 8 characters. Keying follows the IAX2 RADIO\_KEY and RADIO\_UNKEY control frames. DTMF is run through the link function table, so `*3<node>` connects, `*1<node>` disconnects and `*70` reads the status. A link whose name does not start with `0` gets the periodic link list (`L ...`) as IAX2 text.
- **`P` (phone control).** The link is named `0`, or the third `rpt()` argument (for example `N0CALL-P`). DTMF goes through the node's `phone_functions` table in `rpt.conf`; the stock config has `99 = cop,6` ("PTT, phone mode only"), so `*99` keys and `#` (the `endchar`) unkeys. RADIO\_KEY and RADIO\_UNKEY frames also key and unkey. Audio around a DTMF digit is muted.
- **`D` (dumb phone, duplex).** Keyed for the whole call; DTMF commands are not recommended.
- **`S` (dumb phone, simplex).** `*` (the `funcchar`) toggles transmit and `#` turns it off.

**Entering commands.** Type the whole code and press Send. A pause between digits ends the entry (https://community.allstarlink.org/t/iaxrpt-windows-and-dvswitch-mobile-dtmf-commands/18886). A user confirmed `*721` from DVSwitch Mobile in a `P` context.

**What the app shows back.** The app pops up IAX2 text messages (Play Store listing), so it can show "connected to node", the link list and status replies. The exact text it displays is **unverified**.

**On the wire (unverified).** DVSwitch Mobile most likely sends RADIO\_KEY and RADIO\_UNKEY control frames for PTT and IAX2 DTMF frames for digits, as the iaxclient library behind iaxRpt does. No DVSwitch document says so; `*` commands working from the app is consistent with it.

## Known ASL3 problems

| Symptom | Cause and fix | Source |
| --- | --- | --- |
| "Call token failure", "Registration failed" | Asterisk 20 requires IAX2 call tokens; most AllStar apps don't support them. Set `requirecalltoken = no` in the stanza. One user still failed with it set (no answer posted). | [iax-auth](https://allstarlink.github.io/adv-topics/iax-auth), [forum 21954](https://community.allstarlink.org/t/dvswitch-on-an-android-device/21954) |
| "Failure Code (29): Bad password or stanza" | The stanza was `type = user`. Use `type = friend`. | [forum 23548](https://community.allstarlink.org/t/troubles-with-iaxrpt-dvsm/23548) |
| Drops right after "Connected to node" ("Call on IAX2/... is already up") | The username was in use by a hub link; a `friend` username allows one call at a time. Give the app its own stanza. | [forum 22530](https://community.allstarlink.org/t/iax-clients-disconnect-immediately-after-connection-message/22530) |
| "No voice format and no peer format available", high CPU | With ulaw or Server Selected. Set the app to ADPCM or SLIN (SLIN must be allowed on the node). app\_rpt issue #420, not fixed. | [forum 21315](https://community.allstarlink.org/t/asl3-warnings-and-high-cpu-when-dvswitch-mobile-connects-with-ulaw/21315) |
| No audio to the app with `duplex=3` | app\_rpt sends phone and app clients audio only while they hold PTT. app\_rpt issue #938. Workaround: a second linked node with `duplex=0`. | [forum 24287](https://community.allstarlink.org/t/audio-issues-with-dvswitch-mobile-repeaterphone/24287) |

**Security.** UDP 4569 is open to the internet: use a strong, separate secret for each user. `permit`/`deny` for these stanzas is not covered by the sources found.

## What our native node does with each piece (as of 1.7.14)

The native node speaks IAX2 itself (`internal/native/iax2`); it has no Asterisk, `iax.conf`, dialplan, `rpt()` modes or function tables.

- **Web Transceiver login:** accepted when "Accept incoming connections" and "Allow phone apps and Web Transceiver" are on, as the stock `allstar-public` user with AllStarLink's App Authentication check (NATIVE_NODE.md, "Call setup for apps"). That DVSwitch Mobile dials it this way in its Web Transceiver mode is **unverified**.
- **IAXRpt login:** not supported. There are no per-user usernames and secrets; a USERNAME other than `radio` or `allstar-public` is refused.
- **Node login:** the app registered as a node links in like any node, when incoming connections are on.
- **Codec:** ulaw, or Opus when the caller offers it ([OPUS.md](OPUS.md)). Voice in another format is dropped (`voice format not ulaw`), so an app set to ADPCM or SLIN (the ASL3 workaround above) would be silent.
- **Keying:** by the voice it receives; RADIO\_KEY is used only with older peers that send `!NEWKEY!`. RADIO\_UNKEY always ends the key. An app that sends voice only while PTT is held keys and unkeys correctly.
- **DTMF:** acknowledged and ignored; there are no DTMF commands. Links are set from the web UI.
- **Text:** the link list and `!NEWKEY1!` go out as on any link; an app sees what app\_rpt would send to a link.

Supporting IAXRpt logins would mean per-user MD5 accounts on the listener, and DTMF commands would mean a command table (at least connect, disconnect and status). Neither is planned.
