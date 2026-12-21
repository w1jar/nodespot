# IPSC3 servers (1.7.17)

How the DMR+ client works with IPSC3 servers (VKDMR and its sister networks): what the research found, how IPSC3 differs from DMR+ IPSC2, what the owner decided and how the code does it. Research and owner decisions of 2026-12-20; this file is the record. The user-facing description is in [DV.md](DV.md), "IPSC3 servers", and the API in [API.md](API.md), `GET /api/ipsc3`.

## Sources

- The IPSC3 wiki: https://wiki.ipsc3.net, the pages `dmr/hotspot-configuration` and `dmr/talkgroup-routing`.
- VKDMR's dashboard: https://vkdmr.com/dashboard/content/hotspot-configuration and its FAQ.
- The directory of servers: https://api.ipsc3.net/ (schema `master-ipsc.servers.v1`). Each server has an ID, a host name, MMDVM addresses with ports, the password, and its talkgroups.
- Each server's own API: `https://<host>/api/ipsc3view`. It lists each talkgroup's `camp_timeout_seconds`, `default_slot`, `routing_mode` and `listen_only`, and each logged-in hotspot's simplex, force-DMO and camp state.
- Pi-Star's host list. It has `DMR+_IPSC3-UK`, `-US`, `-VKDMR-HAMNET` and `-ZL-HAMNET`, with the password `PASSWORD`.

Nothing here was tested on the air. See [Open](#open).

## What IPSC3 is

IPSC3 is a DMR server by VK2FLY, written in Rust, that replaces DMR+ IPSC2 on these networks. A hotspot logs in with the same Homebrew (MMDVM) protocol as on DMR+, so a DMR+ connection logs in to it unchanged. The directory lists five servers:

| ID | Name in nodespot | Host | Ports | Address | Call channel (TS2) |
|---|---|---|---|---|---|
| `ipsc3-vkdmr` | VKDMR | `ipsc3.vkdmr.com` | 55555 | 44.136.160.146 | 505 |
| `ipsc3-zl` | IPSC3 ZL | `zl.ipsc3.net` | 55555, 62031 | 44.136.160.151 | 530 |
| `ipsc3-uk` | IPSC3 UK | `uk.ipsc3.net` | 62031, 55555 | 172.237.116.153 | 235 |
| `ipsc3-us` | IPSC3 US | `us.ipsc3.net` | 62031, 55555 | 62.146.230.148 | 3100 |
| `ipsc3-freedmr-uk` | FreeDMR-UK IPSC3 | `ipsc3.freedmr.uk` | 62031, 55555 | | 2350 |

The VK and ZL addresses are HAMNET (44/8); the node knows a server by its host name or its address.

## How it differs from DMR+ IPSC2

- **Linking ("camping").** The first stream a hotspot sends to a dynamic talkgroup it is not linked to only links it. That stream is not routed, however long it is. The server then announces "<tg> now linked". Later streams to that talkgroup are routed.
- **Link timeout.** A link drops after the talkgroup's idle timeout, counted from the last voice sent or received on it. The servers' views give 90 s for most talkgroups, 30 s on ZL, and 300 s or 43200 s for a few. VKDMR's page says 30 s. On IPSC2 a key-up talkgroup lasts about 15 minutes.
- **One link at a time.** Keying another talkgroup replaces the link; there is no need to log in again. A private call also clears it. A duplex hotspot holds one link per slot, a simplex one holds a single link.
- **Unlink is TG 400.** TG 4000 is answered with "not a valid talkgroup".
- **Statics.** Each network has one static call channel on TS2, which needs no link; the other talkgroups are dynamic on TS1. The server ignores `TS1_n` and `TS2_n` login options ("Options Ignored"), so a hotspot cannot set statics.
- **Simplex** is inferred from the hotspot's RX and TX frequencies being the same. A login without a hat sends 0 and 0, so it counts as simplex, and everything comes back on TS2.
- **Server talkgroups:** 777 is scan (several talkgroups are heard, and a reply goes to the last active one), 9990 is the parrot and 9998 is data.
- **Login options** the server reads: `ForceDMO`, `ScanInclude`, `ScanExclude`, `TalkerAlias` and `DashboardToken`. `DashboardToken` is a secret: it ties the hotspot to the operator's dashboard account.

## Owner decisions

1. **Several named connections, one per server.** IPSC3 servers are DMR+ connections like any other, added with **IPSC3 connection** in **Add mode**, which picks the server, so an operator can add several and name them (16 connections at most, as for DMR+). A node never has two connections to the same IPSC3 server: the picker greys out a server that has one, and the node refuses a second one when it is added or when a connection's master is changed to that server's address (any of its host names or addresses, any port).
2. **Linking is done by the node, so everything works as on DMR+.** The node sends the link key-up itself. It does not wait for the server's "now linked" announcement, which would add too much delay before the operator talks.
3. **No background relinking.** Each link replays "now linked", so the node never relinks on a timer to keep a link up.
4. **TG 777 scan is left for later**, and so are `ScanInclude` and `ScanExclude`.
5. **The core, the API and the talkgroup list ship together** in one commit.

## Design

### Which connections are IPSC3

The DMR+ advanced setting *Server software* (`server`) is `""` (Automatic), `ipsc3` or `ipsc2`.

- *Automatic*: the connection is IPSC3 when its master's host is one of a known server's hosts, by name or by HAMNET address. The server list is downloaded; until then the built-in list is used (`mode.KnownIPSC3`).
- `ipsc3`: an IPSC3 server the node does not know. It has no talkgroup list, so nothing is refused.
- `ipsc2`: never IPSC3.

On an IPSC3 connection the Homebrew client runs with the `ipsc3` option: `internal/dv/network/homebrew/ipsc3.go` and the `ipsc3` branches in `network.go` and `rxtx.go`. The mode side is in `internal/native/mode/dv/ipsc3.go`.

### Links in the client

The client keeps its own idea of each link, one per rx index (`camps`, by `rxKey`, so one for a simplex hotspot and one per slot for a duplex one). Each link has a talkgroup and the time voice was last sent or heard on it, or the link key-up was sent. Whether a link is up is worked out from that time and the talkgroup's timeout. The mode gives the timeouts from the server's list (`SetCampTimeouts`).

- **Unknown timeout:** `DefaultCampTimeout`, 30 s, the shortest on the public servers. Thinking a link is down when it is up only costs a needless key-up. Thinking it is up when it is down loses the operator's whole over.
- **Margin:** 2 s is taken off every timeout (`campMargin`). The client counts from when it sent or heard the voice, the server from when it got or sent it.
- **Tune:** a tune to a dynamic talkgroup sends the link key-up at once (a voice header, 6 frames of silence and a terminator), without a new login. The operator hears "now linked", as on DMR+.
- **A call to a talkgroup whose link is down:** the node first sends the link key-up, then starts the call `LinkGap` (100 ms) after the key-up ended, so the server has closed the key-up's stream. The audio waits in the mode's queue meanwhile. A call that starts while a tune's key-up is still going waits for that key-up to end. `claimLocked` counts the link as up from the moment it is claimed, so a tune and a call at the same moment send one key-up between them.
- **A link that has timed out:** the mode stays tuned. The slot plays what the server sends, as if nothing were tuned (in practice the call channel), until the next key-up or tune links the talkgroup again. The card says "Link to TG <n> timed out: the server plays its call channel until your next key-up links it again". The note goes when the link is up again. A tune on an IPSC3 connection never ends on its own: the DMR+ 15-minute dynamic hold and its *Retune* button do not apply, for the call channel too (`holdForLocked` and `minHold` are 0 on IPSC3). Tuning the same talkgroup again while its link is down links it: the engine skips a tune to the target already tuned, unless the mode's `LinkDown` says the link of that target is down.
- **After a login:** a talkgroup whose link the client knew to be up, or one it has never linked (after a restart), is linked again. A talkgroup whose link has timed out is not, because that would say "now linked" for a talkgroup the operator left long ago. One component sends each slot's tune after a login: the client's `relink()`. On IPSC3 the mode's `onLogin` only reports the tunes as linked and sends nothing. A tune the operator asks for while the mode is logging in, private calls included, goes to the client at once. Until `relink()` has run, `Tune` only records the target; this includes the moment between the login and `relink()`. `relink()` runs once per login, takes the targets, and holds the key-up lock until its last key-up, so a tune made after it took them is keyed after them. It keys each slot's target once. A tune made during the login that changes the link is marked `fresh` and keyed as `Tune` keys it: 400 unlinks, a private call is keyed, a talkgroup links. So the talkgroup it replaced is not keyed at all. A target carried over from before the login is keyed by the rule above. A link already keyed or heard on the new session (a call during the login linked it) is not keyed again. Whether the server keeps a link across a new login is not known; see [Open](#open).
- **Call channel:** tuning the call channel sends nothing, except a key-up on TG 400 when a dynamic talkgroup is linked, so the call channel is heard alone.
- **The server's own talkgroups:** a tune to 400 or 777 sends a key-up on it. A tune to 9990 or 9998 sends nothing. A call to any of them goes to the server as it is.
- **Unlink:** TG 400. A call from the radio to 4000 also unlinks, as on the other DMR modes, and the node sends 400 to the server. 4000 is not on the server's list, so the radio path does not refuse it; the web tuner does. On IPSC3 the radio's 4000 unlinks also while a network call is pending (the mode has its header, the hat has not put it on the air yet: the RF call takes the slot from it), which the other DMR networks do not do (there the call is passed on and the master unlinks on 4000 itself). Once the network call is on the air, the RF endpoint refuses the key-up as busy before the mode sees it (`rf.go`), 4000 included, as for every network.
- **No login to retune:** on DMR+ IPSC2 a retune from one talkgroup to another logs in again, because IPSC2 ignores the unlink for an activated talkgroup. On IPSC3 it does not: the key-up on the new talkgroup replaces the link.

### Statics and login options

An IPSC3 connection sends no `TS1_n` or `TS2_n` in its login options. The mode's static list is the server's call channel instead, so the slot rows show it as static, and the static editing in the tuner is replaced by a note. The IPSC3 login options typed in *Extra network options* go to the master, with or without `options=`. The dashboard token is not one of them: it has its own setting, `dashboard_token` (*IPSC3 dashboard token*, advanced), a secret, write-only field, so the settings API never returns it and a backup without passwords leaves it out. It is sent as `DashboardToken=` only to an IPSC3 server, and is shown as `<redacted>` in the login log line, as `PASS=` is. *Extra network options* refuses `DashboardToken=`, so the token is never kept where it is not secret, and the setting refuses spaces, `;` and `,`. A config saved before the setting existed, with the token in *Extra network options*, is not refused: loading it (`Config.Normalize`, which the backup helper also runs) moves the token into the setting (`dv.MigrateDashboardToken`), so the node starts and a backup without passwords leaves the token out.

On a duplex hat the call channel is a static only of TS2 (TS1 for a server whose call channel is on TS1), so an untuned key-up on TS1 does not go to it. A key-up with no talkgroup on a slot with nothing tuned is refused; it never takes the other slot's talkgroup. A tune with no slot takes the talkgroup's slot from the server's list (`TargetSlot`), so the engine does not put a TS1 talkgroup on TS2.

### The server list

The host list `ipsc3` (`internal/hostlists/ipsc3.go`) downloads the directory and, for each server whose host is a public DNS name, its `ipsc3view`. It writes them as `IPSC3_Servers.json`, a list of `mode.IPSC3Server`, with the host lists once a day. The list is optional: a failure never fails a refresh, and a missing view leaves the timeouts unknown. Views are never fetched from an IP address, a local name or a name with a port. A running mode looks its server up again every minute (`srvRefresh`), so a list that arrives after the mode started is used. The mode then:

- names the talkgroups in the tuner;
- marks the call channel and the listen-only talkgroups;
- refuses a group talkgroup that is not on the server ("TG <n> is not a talkgroup on VKDMR"), from the web and from the radio. Private calls and the server's own talkgroups are always allowed;
- puts each talkgroup on its own slot on a duplex hat.

`GET /api/ipsc3` serves the list to the web.

## Not done

- **TG 777 scan**, and the `ScanInclude` and `ScanExclude` options. They can be typed in *Extra network options* already, but the tuner does not know about scanning.
- The slot rows on the dashboard do not name IPSC3 talkgroups.
- Screenshots and the manual do not show IPSC3.

## Open

To check on the air, then record the results here:

- [ ] A key-up with only silence (6 frames) links a talkgroup. If it does not, the link key-up needs voice, or longer.
- [ ] A new login keeps the link. If it does, the relink after a login can be dropped.
- [ ] The servers accept `passw0rd`, as the directory says, and not only `PASSWORD`, as in Pi-Star's list.
- [ ] A TS1 talkgroup keyed on TS2 (a simplex hotspot, or no hat) links and routes.
- [ ] Whether the "now linked" announcement after the link key-up is heard during the operator's transmission, and whether 100 ms (`LinkGap`) is enough for the first words to be routed.
