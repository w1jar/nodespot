# nodespot HTTP API

Contract between the Go server (`cmd/nodespot`) and the Svelte UI (`web/`). JSON everywhere, UTF-8. All paths are under `/api`. The server also serves the embedded UI at `/` (SPA: unknown non-`/api` paths return `index.html`).

## Conventions

- **Auth:** session cookie `nodespot_session` (HttpOnly, SameSite=Lax, Secure when served over HTTPS). Unauthenticated requests to protected endpoints get `401`.
- **CSRF:** every non-GET request must send header `X-nodespot: 1`; the server also rejects a non-GET whose `Origin` header doesn't match the host. Missing header returns `403`.
- **Errors:** non-2xx responses have body `{"error": "human readable message", "code": "machine_code"}`.
- **One account:** the node has exactly one account and every signed-in session has full access. There are no roles; a protected endpoint needs only a valid session (`401` without one).
- **Live updates:** Server-Sent Events (not WebSocket) at `GET /api/events`. Commands go over REST.
- Durations are integer **seconds**; timestamps are RFC 3339 strings; "never" is `null`.

## Setup and session

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/setup` | | `{"needed": bool, "hotspot": bool}`. `needed` is `true` when no account exists. `hotspot` is `true` when the request arrived through the setup hotspot (local address `10.42.0.1`), so the page can warn that the network is open. Public. |
| POST | `/api/setup` | `{"code", "username", "password"}` | `204`, and logs in. `code` is the one-time setup code the server writes to `<datadir>/setup-code`; at startup it also logs a ready-made link `http://<addr>:<port>/#/setup?code=<code>` (and prints the code in `--dev`). Only allowed while no account exists (a node has one account): afterwards `409 {"code":"setup_done"}`; a wrong code is `403 {"code":"bad_setup_code"}`. |
| POST | `/api/login` | `{"username", "password"}` | `200` `User`. `401` `{"code":"bad_credentials"}`. Rate limited (`429`). |
| POST | `/api/logout` | | `204` |
| GET | `/api/session` | | `200` `User` or `401` |
| POST | `/api/password` | `{"current", "new"}` | `204` |

`nodespot admin setup-code` prints the current setup code (exit 1 once an account exists; it creates the file if missing, and the server always checks against the file). Accounts can also be created out of band with `nodespot admin create` (see `nodespot admin --help`), which removes `<datadir>/setup-code`, after which `GET /api/setup` reports `needed: false`.

`User` = `{"id": int, "username": str}`

There are no endpoints to create, list, change or delete accounts: the account is created once by `POST /api/setup` (or `nodespot admin create`, which refuses when an account exists), and its password is changed with `POST /api/password`. `nodespot admin reset-password` sets a new password from the server.

On upgrade from a release that had several accounts, and when a backup holding several accounts is restored, the node keeps the oldest administrator and deletes every other account and its sessions (logged once at startup). The removed endpoints `GET/POST /api/users` and `PUT/DELETE /api/users/{id}` answer `404`/`405`.

## Nodes and links

`GET /api/nodes` returns `[NodeStatus]` for all local nodes (same objects as the SSE `node` event).

```json
NodeStatus = {
  "node": "2001",
  "info": NodeInfo | null,          // lookup for the local node itself
  "stale": false,                   // true while AMI is disconnected or polls fail
  "rxKeyed": false,                 // signal on the node's receiver (COS)
  "txKeyed": false,                 // node transmitter keyed
  "extTxKeyed": false,
  "numLinks": 159,                  // whole-network count as reported (may include duplicates)
  "links": [Link],                  // directly connected links
  "network": [{"node": "1999", "mode": "T", "kind": "allstar", "info": NodeInfo|null}],
  "flags": {"txDisabled": false, "linkFunsDisabled": false, "parrot": false, "...": "..."},
  "updated": "2026-11-15T12:00:00Z"
}
Link = {
  "node": "50241",
  "kind": "allstar" | "echolink" | "phone" | "client" | "unknown",
  "info": NodeInfo | null,
  "ip": "192.0.2.58" | "",          // "" when unknown
  "direction": "IN" | "OUT",
  "connected": 29,                  // seconds
  "state": "ESTABLISHED" | "CONNECTING",
  "mode": "T" | "R" | "L" | "C",    // transceive, monitor (RX only), local monitor, connecting
  "keyed": false,
  "sinceKey": 12 | null,            // seconds since this link last keyed
  "sinceUnkey": 3 | null
}
NodeInfo = {"node": "50241", "callsign": "N0CALL", "description": "Hub name", "location": "City, ST"}
```

### Link control

| Method | Path | Body | Response |
|---|---|---|---|
| POST | `/api/nodes/{node}/connect` | `{"target": "2000", "mode": "transceive"\|"monitor"\|"localmonitor", "permanent": bool, "exclusive"?: bool}` | `202` (accepted by app_rpt; the link appears via SSE) |
| POST | `/api/nodes/{node}/disconnect` | `{"target": "2000", "permanent": bool}` | `202` |
| POST | `/api/nodes/{node}/disconnect-all` | | `202` |

**`exclusive`** ("disconnect before connect", prevents cross-linking networks) is optional and defaults to `false` when absent. When `true` and `mode` is `transceive` or `monitor`, the server first sends a normal (non-permanent) disconnect (`rpt cmd <node> ilink 1 <link>`) for every current direct link of that local node except `target`, in the order of the latest monitored status (not a fresh poll), and then sends the connect. Permanent links survive because app_rpt ignores a non-permanent disconnect of a permanent link. If `target` is already directly linked it is not disconnected, but the connect is still sent (so a mode change works). Links whose name is not a valid disconnect target are skipped. If any disconnect command fails, that error is returned and the connect is not sent. `localmonitor` ignores `exclusive` (local monitor audio is not passed to other links, so it cannot cross-link).

`400 {"code":"bad_target"}` for invalid input, `404` unknown local node, `503 {"code":"ami_down"}` when AMI is disconnected.

**Manual commands and the schedules.** After a successful connect, disconnect or disconnect-all (any user), the server applies the schedules setting `manualAction` (since 1.1.24): by default it cancels the schedule occurrences running now and switches all schedules off (reason, for example `manual connect 2000 on 1997 by op`); it can instead pause only until midnight, or cancel only the running windows on that node. See Schedules below. The scheduler's own commands do not.

### Node stats

`GET /api/nodes/{node}/stats` runs `Action: RptStatus`, `Command: NodeStat` for a local node and returns the reply's `Key: Value` lines in wire order (`Response`/`ActionID` and any `Node`/`Message` headers are dropped):

```json
{"node": "2001", "stats": [{"key": "IsRemoteBase", "value": "NO"}, {"key": "KeyupsToday", "value": "2"}, {"key": "TxTimeToday", "value": "00:00:33:172"}]}
```

`404 {"code":"unknown_node"}` for a node that is not local, `503 {"code":"ami_down"}` when AMI is disconnected.

## Settings

`Settings = {"favoritesScan": bool, "hiddenModes": [str]}` (`favoritesScan` is read-only here; it is changed with `PUT /api/favorites/scan`). `hiddenModes` lists the modes that were hidden from the Modes row and the favorite and schedule pickers (sorted, lower case; `[]` on a fresh install, never null). Hiding is display only: a hidden mode keeps its settings, can still be the active mode (the UI then shows it anyway), and favorites and schedules that use it keep working. The "Disconnect before Connect" (default on) and "Disconnect before Monitor" (default off) checkboxes are not server settings: every page load starts from those fixed defaults; a change in the connect bar lasts only until the page is reloaded (nothing is saved in the browser). The connect endpoint itself is unaffected; the UI sends `exclusive` accordingly (Connect uses the first, Monitor the second, Local Mon never). The former `exclusiveDefault` / `monitorExclusiveDefault` fields and `PUT /api/settings` were removed in 1.1.17; stored `connect.exclusive_default` / `monitor.exclusive_default` values are ignored.

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/settings` | | `200` `Settings` |
| PUT | `/api/settings/hidden-modes` | `{"hiddenModes": [str]}` | `200` `Settings`. Names are lower-cased, deduplicated and sorted; a missing list, a name that is not a mode name (`[a-z0-9]`, 1–32 characters) or more than 32 names is `400 bad_request`. Unknown but well-formed names are kept (a mode a later version drops stays hidden harmlessly). `[]` shows every mode. Saved in the app's store (setting `modes.hidden`), not in the node config, so nothing is rebuilt. Audit `modes.hidden`; every client gets the SSE event `settings`. |

## Favorites

Favorites are per mode (`mode`, default `allstar`) and may be pinned to the dashboard. For AllStar the target is a node number; for EchoLink it is a node number, a callsign (`N1CALL`, `N1CALL-L`, `N1CALL-R`) or a conference (`*NAME*`: 1 to 14 letters, digits or hyphens between stars), stored uppercase. The Modes page sends the mode and the `ids` of that mode to `POST /api/favorites/reorder`.

`Favorite = {"id": int, "node": "2000", "label": "My hub", "group": "Hubs" | "", "position": int, "pinned": bool, "slot"?: 1|2, "info": NodeInfo|null}` (`slot` is the DMR timeslot, only for a mode that runs on both slots; absent means TS2, and 2 is stored as 2. The same talkgroup on TS1 and TS2 is two favorites; the same target on the same effective slot is `409`; a `slot` other than 0, 1 or 2 is `400`; `PUT` with `slot` 0 clears it. `pinned` favorites show as one-tap buttons on the dashboard overview; it is stored with the favorite on the server, so every browser sees the same pins, and it goes away with the favorite. New favorites are not pinned)

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/favorites` | | `[Favorite]` ordered by group then position |
| POST | `/api/favorites` | `{"node", "label"?, "group"?, "slot"?}` | `201` `Favorite` (label defaults to the node-list callsign/description) |
| PUT | `/api/favorites/{id}` | `{"node"?, "label"?, "group"?, "pinned"?, "slot"?}` | `200` `Favorite` (`pinned` is changed like the other fields) |
| DELETE | `/api/favorites/{id}` | | `204` |
| GET | `/api/favorites/stats` | | `200` `FavStats` snapshot (login required) |
| PUT | `/api/favorites/scan` | `{"enabled": bool}` | `200` `FavStats`. `400` without `enabled`. Stored as setting `favstats.enabled`, default off |
| POST | `/api/favorites/reorder` | `{"ids": [int, ...]}` | `204` (positions follow array order) |
| GET | `/api/favorites/import/allscan` | | `{"found": bool, "path": str, "items": [{"node","label"}]}` preview from an existing AllScan install |
| POST | `/api/favorites/import/allscan` | | `{"imported": int, "skipped": int}` (skips nodes already in favorites) |

## Schedules

Scheduled connects and disconnects (`docs/SCHEDULES.md`). All endpoints answer `503 {"code":"schedules_unavailable"}` when the feature is not wired.

`Schedule = {"id": int, "name": str, "enabled": bool, "node": "1997", "target": "41234", "action": "connect"|"disconnect", "mode": "transceive"|"monitor"|"localmonitor"|"", "permanent": bool, "exclusive": bool, "slot"?: 1|2, "days": [int], "date": "YYYY-MM-DD"|"", "start": "HH:MM", "end": "HH:MM"|"", "lastRun": RFC3339|null, "lastResult": str}`: `days` are 0 = Sunday to 6 = Saturday (weekly), or `date` is set (once); exactly one of the two. Times are node local time. `end` only for `connect`; `end` before `start` crosses midnight. `lastResult` is `""`, `ok`, `skipped: <reason>` or `error: <reason>`. On the native node `slot` is the DMR slot of the target for a mode that holds a talkgroup per slot: a connect tunes only that slot, a disconnect or the end of a window drops only that slot; absent or `0` uses the slot last used, other values are `400 bad_request`. Two windows of such a mode on slots 1 and 2 do not conflict (docs/SCHEDULES.md).

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/schedules` | | `200` `Snapshot` |
| POST | `/api/schedules` | `Schedule` fields without `id`, `lastRun`, `lastResult` (`enabled` defaults to `true`) | `201` `Schedule`. `400 bad_request` with a message (bad target, target equals node, both or neither of `days` / `date`, bad `date`, `HH:MM` or day, `end` on a disconnect, `end` equals `start`, unknown `mode` or `action`, name over 60 characters); `400 unknown_node` when `node` is not a current local node; `409 schedule_conflict` (see below) |
| PUT | `/api/schedules/{id}` | same as POST (full replace; also how a schedule is enabled or disabled) | `200` `Schedule`; `404 not_found`; `409 schedule_conflict` (see below) |
| DELETE | `/api/schedules/{id}` | | `204`; `404 not_found` |
| PUT | `/api/schedules/enabled` | `{"enabled": bool}` | `200` `Snapshot` (the global switch; switching on clears the pause reason). `400` without `enabled` |
| PUT | `/api/schedules/settings` | `{"manualAction": "pause"\|"pause_today"\|"cancel"}` | `200` `Snapshot`. `400 bad_request` for a missing or unknown value. |

**Overlap check** (1.1.24): POST and PUT answer `409 {"code":"schedule_conflict","error":"overlaps \"Tuesday net\" (Tue 19:00–20:30) on node 2006"}` when the schedule being saved is a connect, enabled, on the same node as another enabled connect schedule, at least one of the two has `exclusive: true` and their time spans overlap on some date (midnight crossing and the week wrap included; a connect without `end` is an instant that conflicts only when inside the other's window). The message names the clashing schedules (`#id` when unnamed). Disabled schedules and disconnects never conflict. Details in `docs/SCHEDULES.md`.

**Manual action** (1.1.24): what a manual connect, disconnect or disconnect-all (`/api/nodes/{node}/...`) does to the schedules is set by `manualAction`: `pause` (default: cancel running windows and pause all schedules until switched on), `pause_today` (same, resumes at the next local midnight; `resumeAt` shows when) or `cancel` (cancel only the running windows on that node, schedules stay on; `lastCancel` carries the notice).

`mode` is normalised to `""` and `exclusive` to `false` for a disconnect, and `exclusive` to `false` for `localmonitor`. `permanent` on a disconnect means a permanent disconnect (`ilink 11`); on a window it also applies to the closing disconnect.

```
Snapshot = {
  "enabled": bool,            // global switch
  "pausedReason": str,        // "" when paused from the switch, else e.g. "manual connect 41234 on 2006 by op"
  "pausedAt": RFC3339 | null,
  "resumeAt": RFC3339 | null, // set while paused "for today" (pause_today): schedules switch on again then
  "manualAction": "pause" | "pause_today" | "cancel",
  "lastCancel": {"reason": str, "at": RFC3339, "until": RFC3339, "ids": [int], "names": [str]} | null,  // cancel mode: windows cancelled by a manual action, while they would still be running
  "timezone": "Europe/Berlin",  // IANA name when found, else the abbreviation
  "now": RFC3339,             // node time, with offset
  "schedules": [Schedule],    // sorted by node, start, id
  "active": [{"id": int, "start": RFC3339, "end": RFC3339}],  // windows running now (none while paused)
  "upcoming": [{"at": RFC3339, "id": int, "name": str, "node": str, "target": str, "action": "connect"|"disconnect", "mode": str}]
}
```

`upcoming` lists the next 10 events within 8 days (a window gives a `connect` and a `disconnect` event; `mode` is `""` for a disconnect), also while paused; disabled schedules and cancelled occurrences are left out. Timestamps carry the node's UTC offset. The persisted state lives in the `schedules` table and the settings `schedules.enabled`, `schedules.paused_reason`, `schedules.paused_at`, `schedules.state`, `schedules.manual_action`, `schedules.resume_at` and `schedules.last_cancel`.

## Node lookup

| Method | Path | Response |
|---|---|---|
| GET | `/api/lookup/{node}` | `NodeInfo` or `404` |
| GET | `/api/lookup?q=text&limit=50` | `[NodeInfo]` matching node number prefix, callsign, description or location (case-insensitive) |
| GET | `/api/echolink/search?q=text&limit=50` | The EchoLink directory (not the AllStar list): `{"loaded": bool, "updated"?: RFC3339, "error"?: str, "results": [{"node": int, "callsign": str, "location"?: str, "status"?: "online"\|"busy", "kind": "user"\|"link"\|"repeater"\|"conference"}]}`. Matches an exact callsign or node number first, then callsigns starting with the text, node numbers starting with it (digits only), callsigns containing it and, for three or more characters, locations containing it; case and a conference's asterisks are ignored, an empty `q` matches nothing. `limit` 1–200 (default 50; anything else is `400 bad_request`). The node only has the directory while EchoLink is the active mode and logged in: otherwise `loaded` is false and `results` is `[]` (`error` says why when the download failed). A search never starts a mode and adds no directory traffic: it uses the list the mode already keeps (downloaded again after 5 minutes when needed). Control op `directory_search` `{mode, q, limit}`. `503` when the node is down. |
| GET | `/api/nodelist` | `{"count": int, "updated": RFC3339 \| null, "source": str, "error": str \| null}` |
| POST | `/api/nodelist/refresh` | `202` |

## Host lists

| Method | Path | Response |
|---|---|---|
| GET | `/api/hostlists?mode=dmr\|ysf\|p25\|nxdn\|m17\|bm\|dmr-other\|bmtg\|tgiftg` | `{"mode","items":[{"value","name","detail"?,"address","port","password"?}],"truncated"?,"etag"}` with an `ETag` header and `304` on `If-None-Match`; `503 hostlists_unavailable` when the list is not downloaded yet. `bm` is the BrandMeister masters of the DMR list sorted by id (`value` the host, `name` such as `3104 – United States`, `port` 0: the native client uses 54006); `dmr-other` is the DMR list without the BrandMeister and TGIF entries; `bmtg` and `tgiftg` are the BrandMeister and TGIF talkgroup names (`value` the number, `name` the description, such as `91` and `World-wide`; no address or port), sorted by number |
| GET | `/api/hostlists/status` | `{"busy"?, "lists": {"dmr"\|"ysf"\|"p25"\|"nxdn"\|"m17"\|"bmtg"\|"tgiftg": {"entries", "updated"?, "checked"?, "error"?}}, "nextManual"?, "nodelist"?: {"count", "updated": RFC3339 \| null, "source", "error": str \| null, "busy"?}}`. `nextManual` is when a manual refresh is allowed again (absent: now) |
| POST | `/api/hostlists/refresh` | downloads the host lists, then the AllStar node list, and answers the status document above. `409 hostlists_busy` with the reason when a refresh is running, when the last manual one was less than 10 minutes ago or when digital modes are off (nothing is fetched). A download that fails is not a refusal: the answer is `200` and the list's `error` says why; the two talkgroup lists are optional, so a failure of one never makes the refresh fail. Audit: `hostlists.refresh`, `hostlists.refresh.refused` |
| GET, PUT | `/api/dialplan` | the dial plan. `GET` returns `{plan, modeSwitch, announce, unlinkTg, stationId, dmr, analog, modes}`: `plan` is what is saved (defaults left out), `modeSwitch`, `announce` and `unlinkTg` are the effective values (`announce` is the "Announce mode changes" setting: the node says the new mode's name on the air after a switch from a radio (a private call or DTMF) or by a schedule, never after Make active; it applies to every radio kind, not only DMR), `stationId` is the station's DMR ID (0: not set), `dmr` is true when the hat runs DMR (private calls and dial prefixes have an effect only then), `analog` is true for a sound-chip radio (the switch works as DTMF) and `modes` has one row per mode, `{mode, title, code, defaultCode, digits, prefix}`, with `digits` 0 for a mode that is not dialed. `PUT` takes `{modeSwitch?, announce?, switchIds?, unlinkTg?, codes?, prefixes?}` (`modeSwitch` and `announce` true when left out, `switchIds` a list of DMR IDs, `unlinkTg` 1 to 16777215, `codes` and `prefixes` objects by mode name: `bm`, `tgif`, `dmr`, `ysf`, `nxdn`, `p25`, `m17`, `allstar`, `echolink`, `echotest`; a missing or zero value is the default) and answers the same body as `GET`. A plan with problems is refused with `400 {"code":"invalid","error":"...","fields":{"unlinkTg":"...","codes.ysf":"..."}}`; the field names are `switchIds`, `unlinkTg`, `codes.<mode>` and `prefixes.<mode>`, and nothing is saved. The rules are in MMDVM.md, "DMR dial plan". Saving applies at once. |
| POST | `/api/select`, `/api/connect` | a connect to a YSF, P25, NXDN or M17 target that has to be looked up (no `host` given, and not a literal YSF `host:port`) while that host list has no entries answers `409 {"code":"hostlist_empty","error":"The YSF list hasn't downloaded yet; trying now. Try again in a moment."}` (the mode name is in capitals: YSF, P25, NXDN, M17) and starts a background download of the lists. That download is not a manual refresh (it does not count against the 10 minute limit) and does nothing while a download is already running. Other invalid targets stay `400 bad_target`. On a duplex hat over BrandMeister Homebrew, a `slot` that differs from the slot where the talkgroup is a known static answers `409 node_refused` with "TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1." (the same for a talkgroup keyed on the radio, which is consumed instead). A mode with `timeslots` set to one slot lists only that slot in `slots` and uses it for every target. The dial prefix and unlink talkgroup a DMR radio uses on an MMDVM hat are not mode settings: they are in the node-wide dial plan (`/api/dialplan`). On a fresh install the node also fetches missing lists at once and retries after 30 s, 1, 2, 4, 8 and then every 10 min |
| GET | `/api/vocoder` | `{"installed", "active", "needed", "supported", "reason"?, "job"?: "running"\|"failed"\|"done", "jobLog"?, "jobStarted"?}`. `jobStarted` is when the running or last install job started (RFC 3339, UTC; absent when there is no job or its start is unknown), so a page can show the elapsed time. `POST /api/vocoder/install` answers the same document (`202` with the running job) |

`PUT /api/modes/{mode}` saves a mode's settings `{"values": {key: value}, "favorites"?, "reflectors"?, "clear"?: [key]}`. A password that is empty or absent keeps the stored one. `clear` lists password (secret) fields to delete from the stored settings; a request with no `values` and a `clear` list changes nothing else. A key that is not a password field of the mode, or is also set in `values`, is refused with `409 node_refused`. `DELETE /api/modes/{mode}` forgets all saved settings of the mode, also while it is active (the node drops the mode first), and its remembered target.

A mode field with `"hostList": "bm"` or `"dmr-other"` in `GET /api/modes` is a text field the UI offers that list for (docs/NATIVE_NODE.md "Host lists and master pickers"). A field of kind `"list"` is a text value of several entries (separated by commas, semicolons, spaces or new lines) that the UI shows as a multi-line box. A field with `"showIf": "<key>"` is shown only while the bool field `<key>` is on; its value is still saved.

**Incoming ASL connections.** The ASL mode has the settings `inbound` (bool, default false: "Accept incoming connections"), `inbound_who` ("Anyone", "Anyone except the block list" or "Only the allow list"), `inbound_allow` and `inbound_block` (kind `list`: node numbers for node links, callsigns for app and Web Transceiver logins; node numbers of 4 to 7 digits or callsigns of 3 to 12 letters, digits or slashes, saved in upper case; at most 1000 each), and `inbound_apps` (bool, default false: "Allow phone apps and Web Transceiver"; its field has `"showIf": "inbound"`). A list with a bad entry, or "Only the allow list" with `inbound` on and an empty allow list, is refused with `409 node_refused`. The mode's `status` then carries `inbound`: `{"listening": bool, "port"?: int, "reason"?: str, "lastRefused"?: {"node": str, "name"?: str, "app"?: bool, "callsign"?: str, "addr"?: str, "at": RFC3339, "reason": str, "busy"?: bool}}` (absent while the setting is off). `reason` says why the node is not listening ("ASL is not the active mode", "cannot listen on UDP 4569: the port is in use by another program"); `lastRefused` is the last caller refused (`reason` names the rule and what was checked: `node 2001 is on the block list`, `callsign N0CALL is not on the allow list`, `caller check: ...`, and for apps `phone apps are not allowed`, `bad app password`, `AllStarLink did not confirm the app caller`, `app check failed: ...`) or answered busy (`busy: true`). For a phone app or the Web Transceiver `app` is true, `node` is empty and `callsign` is set once AllStarLink confirmed it. While a link someone else started is up, the mode's `target` has `"incoming": true` and the caller's node number and calling name (for an app, `"app": true` and the callsign as `id` and `name`); it is never redialed or remembered. Design and security review: docs/NATIVE_NODE.md "Incoming ASL connections". The web server opens and closes the firewalld service `nodespot-iax` (UDP 4569) through the helper ops `iax-firewall-open` and `iax-firewall-close` (no arguments) as the node starts and stops listening on 4569.

**Talker and last-heard lookup.** The node reports a talker (`mode.talker` in `GET /api/node`, the SSE event `node` and each mode's `status` in `GET /api/modes`) and the rows of `GET /api/heard` with only what the network sent; a BrandMeister call often has only `id`. The API fills the empty `callsign`, `name` and `place` from the radioid.net list (by DMR ID, then by callsign) and then the cache of hamdb.org, the same lookup as Now calling. It never waits (the radioid.net index caches the IDs it read; a callsign hamdb.org has not answered yet is only queued), never overwrites what the network sent, and skips AllStar and the echo test. `place` is "City, ST" for a US caller and "City, State, Country" otherwise. A talker nobody knows stays as sent (the UI shows "ID …"). A call heard on the node's own radio (the MMDVM hat) carries `via: "rf"` and its DMR `slot` in the talker, in `GET /api/heard` rows and in the Now Calling `Call`; calls from the network have neither.

## System

`GET /api/system` returns `System`; also pushed via SSE every 10 s.

```json
System = {
  "hostname": "node2001",
  "cpuTemp": 48.2 | null,          // °C
  "load": [0.12, 0.10, 0.05],
  "memTotal": 1024000000, "memAvailable": 512000000,   // bytes
  "uptime": 120660,                // host, seconds
  "asterisk": {"connected": true, "version": "22.10.1+asl3-3.10.8-1.deb12", "uptime": 120660, "error": null},
  "version": "0.1.0",              // nodespot version
  "updateAvailable": false,        // a newer package is known (cached; set by the background/manual check)
  "updateVersion": ""              // that version, "" when none
}
```

### Restart Asterisk

`POST /api/system/restart-asterisk` sends the AMI command `core restart gracefully` (Asterisk restarts once active calls end; all links drop and AMI reconnects afterwards). Response `202`. `503 {"code":"ami_down"}` when AMI is disconnected. When AMI is down and configuration editing is available, the restart goes through the root helper (`systemctl restart asterisk`) instead.

`POST /api/system/asterisk/restart` does the same and answers `200 {"ok":true}`. Both are audited (`asterisk.restart`).

## Configuration editing

Non-GET requests need the CSRF header, and `503 {"code":"config_unavailable"}` is returned when the helper is not reachable. Request bodies are limited to 2 MiB. Paths are relative to `/etc/asterisk`, end in `.conf`, are at most 4 levels deep, and new files are only allowed under an existing `custom/` directory. `base` is the `sha256` of the version being edited (`""` for a new file).

| Route | Body | Response |
|---|---|---|
| `GET /api/config/files` | | `[{path,size,mtime,sha256,known,group}]` (`mtime` RFC3339) |
| `GET /api/config/file?path=` | | `{path,content,sha256}` (audited as `config.read`, path only) |
| `POST /api/config/preview` | `{files:[{path,content,base}]}` | `{files:[{path,ok,error?:{line,message},diff,changed,conflict?}],reload:[{command,reason}],restart}` |
| `POST /api/config/apply` | `{files,message,reload}` | `{commit,before,files,reload:[{command,ok,output}]\|null,health:{ok,checks:[{name,ok,detail}]}\|null,restart}` |
| `GET /api/config/history?limit=&offset=` | | `[{commit,date,author,message,files}]`, newest first (`limit` 1-200, default 50) |
| `GET /api/config/history/{commit}?reveal=1` | | `{commit,date,author,message,files:[{path,status,diff}]}`; values of `secret`, `password`, `passwd`, `pass`, `md5secret`, `dbsecret` and the credentials of `register =>` are masked unless `reveal=1` (audited as `config.reveal`) |
| `POST /api/config/history/{commit}/restore` | `{reload}` | like apply, plus `skipped:[path]` |
| `POST /api/system/asterisk/restart` | | `{ok:true}` |

`reload` and `health` are `null` when `reload` was false (or nothing changed). Errors: `409 {"code":"conflict","files":[...]}` (a file changed on disk since it was loaded), `422 {"code":"syntax_error","issues":[{path,line,message}]}`, `400 bad_request`, `404 not_found`, `502 helper_error`. Audit entries (`config.apply`, `config.restore`, `config.read`, `config.reveal`, `asterisk.restart`) contain paths and commit ids only, never file contents, secret values or commit messages.

## Radio tuning

SimpleUSB audio tuning (see [SIMPLEUSB_TUNE.md](SIMPLEUSB_TUNE.md)). Writes need the CSRF header. The commands run through the Asterisk CLI over the AMI connection. `503 {"code":"radio_unavailable"}` is returned when the service is not wired (it never is in a normal install). `{dev}` is the SimpleUSB device name from `simpleusb.conf` (letters, digits, `_` and `-`, at most 32); an unknown one is `404 unknown_device`. Node numbers below are placeholders.

| Route | Body | Response |
|---|---|---|
| `GET /api/radio` | | `{available,reason?,devices:[{name,node?,usbPath?,card,links:[node]}]}`. `node` comes from `rxchannel = SimpleUSB/<dev>` in rpt.conf. `available` is false (and `devices` empty) when no device exists or Asterisk cannot be asked; this never fails |
| `GET /api/radio/{dev}` | | `{device,node?,params,saved,dirty:[field],identity:{device,usbString?,serial?,card?},echoState:{on,expiresAt?}}`. `params` is the running state read with `menu-support 0+4` (exactly 16 fields, otherwise `501 unsupported_version`); `saved` is the baseline (the values of `simpleusb.conf` laid over the running ones when the device was first opened or last saved) and `dirty` the fields that differ from it |
| `PUT /api/radio/{dev}/params` | any of `{rxVoice,txA,txB,rxBoost,preEmphasis,deEmphasis,plFilter,pttInvert,carrierFrom,ctcssFrom,rxOnDelayMs,txOffDelayMs}` | `{applied:[{field,reply}],errors:[{field,message,reply?}],params,dirty}`. Levels are integers 0-999; `carrierFrom`/`ctcssFrom` are `no`, `usb`, `usbinvert`, `pp` or `ppinvert` (the driver's numeric codes are never accepted); delays are milliseconds 0-60000 and are converted to 20 ms frames. `pttInvert` true means the PTT line is "Open". Validation of the whole body happens before any command is sent (`400 invalid`). Each setting is verified against the driver's reply; a refused one is reported in `errors` |
| `GET /api/radio/{dev}/meter` | | `{pk,avg,min,max,clip,at,stale?}`: the last second of receive audio (`menu-support Y`), dBFS. At most one read per 700 ms; faster requests, and requests while another operation holds the interface, get the last reading (`stale` true). Polling it also keeps echo mode on |
| `POST /api/radio/{dev}/echo` | `{on}` | `{on,expiresAt?}`. Echo mode retransmits what the receiver hears. It switches itself off after 10 minutes, 30 seconds after the last meter or read request for the device, before a save, and when nodespot stops. Audited with the linked nodes |
| `POST /api/radio/{dev}/save` | | runs `susb tune save` (echo mode is switched off first), re-reads the device, and records `simpleusb.conf` in the config history through the helper (`config-record`): `{saved,params,changed:[field],commit?,warning?}`. `warning` explains a partial success (the history record failed, or the file does not show a running value) |
| `POST /api/radio/{dev}/revert` | | sets every tuning value back to the baseline (not `susb tune load`, which reads the interface EEPROM): like `PUT params` |

Other errors: `502 radio_unexpected_output` (a reply that is not the expected one, including a device other than the one addressed), `502 device_not_found` (the interface is not plugged in), `502 radio_command_failed`, `503 no_chan_simpleusb` (the module is not loaded), `503 radio_unavailable` (the interface is busy or the radio service is not wired), `503 ami_down`, `504 radio_unavailable` (no answer in time). Writes are audited as `radio.params`, `radio.echo`, `radio.save` and `radio.revert` with the device, the field names and the linked nodes, never reply text. Unsaved changes are lost when `chan_simpleusb` is reloaded or Asterisk restarts.

### Native node radio

The native node's radio (see [NATIVE_NODE.md](NATIVE_NODE.md), "Radio and Audio settings"). Admin only ; writes need the CSRF header.

| Route | Body | Response |
|---|---|---|
| `POST /api/radio/tone` | `{seconds?}` (1 to 10; absent is 5) | `200` the node status, with `radio.testTone: true` while the tone plays. Keys the transmitter with a 1 kHz test tone at the network to radio speech level, after the key-up delay. `400 bad_request` for another length; `409 node_refused` with the node's reason when there is no radio, the node is transmitting, the receiver has a carrier, or the active mode is talking. The tone stops early when anyone else starts talking. Audited as `radio.test_tone` |
| `DELETE /api/radio/tone` | | `200` the node status. Stops the test tone; nothing to stop is not an error |
| `GET /api/radio/input` | | The live receive level `{peakDb,rmsDb,...}` plus `lastRx`, the summary of the last real transmission (see below), when there is one, `levels`, the AGC targets in effect (see below), and on a DMR hat `hat`, the radio level check (see below) |
| `GET /api/radio/tune` | | The guided Audio Tune status (below). `blocker` `{code,message}` is set while a test cannot start (`no-radio`, `no-mode`, `linked`, `busy`) |
| `POST /api/radio/tune` | | Admin. `200` the status (`taking`). Starts a guided test. `409 node_refused` when a test is already running, there is no radio or no mode, the node is linked to a network, or it is receiving or transmitting. Audited as `radio.tune.start` |
| `POST /api/radio/tune/step` | `{action,codec?,verdict?}` | Admin. `200` the status. `action` is `play` (hear yourself through `codec`, results step), `stop`, `next`, `redo` (talk again), `reference` (play the reference clip through `codec`, reference step), `answer` (`verdict` `comfortable`, `quiet` or `loud`) or `undo` (after apply). `409 node_refused` when the action does not fit the step. Undo is audited as `radio.tune.undo` |
| `POST /api/radio/tune/apply` | | Admin. `200` the status (`applied`, with `previous`). Saves the suggested `rxLevelDb`, `txLevelDb` and `levelTrimDb`, clears the Audio tab targets and applies it at once. Audited as `radio.tune.apply` with the changes |
| `DELETE /api/radio/tune` | | Admin. `200` the status (`idle`). Cancels the test and stops anything it plays; nothing to cancel is not an error |
| `GET /api/radio/autoset` | | `{state,error?,result?}`. `state` is `idle`, `waiting` (no carrier yet), `measuring`, `done` or `failed`. `result` is `{step,steps,db?,speechDb,peakDb,estimated?}`: the chosen capture step, the step count, its dB when known, the measured raw speech and peak levels, and `estimated` true when the dB per step was a 1 dB fallback because the chip has no dB table |
| `POST /api/radio/autoset` | | `200` the status (`waiting`). Starts Auto-set for the receive level: the node measures raw capture, before any gain, while a carrier is active, then picks the lowest capture step whose expected speech level reaches `rxAgcTargetDb - agcMaxDb + 6` dB with the expected peak at or below -3 dBFS (no clipping wins if both cannot hold) and sets it. Failures end in `failed` with an `error`: no carrier within 15 s, less than 1.5 s of speech, or too quiet even at the highest step (nothing is changed; check the radio's volume). `409 node_refused` when there is no radio, the chip has no receive level steps, or a run is already going. Audited as `radio.autoset`. There is no transmit Auto-set: the node cannot hear what it sends |
| `DELETE /api/radio/autoset` | | `200` the status. Cancels a run; nothing to cancel is not an error |
| `POST /api/radio/tuning/dismiss` | | `200` the node status. Dismisses the "tune your audio" reminder for the radio interface in use (audited as `radio.tuning.dismiss`). It sets no level; the reminder comes back if the detected interface or sound chip changes |
| `GET /api/radio/sa818/serial` | | The Raspberry Pi serial port for an SA818 on a SHARI PiHat / Pi Zero (helper op `sa818-serial-check`): `{model,pi,pi5?,device,target?,exists,group?,mode?,nodeAccess,uartEnabled,consoleConfigured,consoleRunning,console?,probed,answered,probeError?,ready,prepared,rebootNeeded,problems?}`. `ready`: usable now (the device exists and no console runs on it); `prepared`: the boot files are right (`enable_uart=1`, no serial console), with `rebootNeeded` until a reboot applies them. On a Raspberry Pi 5 (`pi5`) the port is `/dev/ttyAMA0` and `prepared` needs `dtparam=uart0=on` in `config.txt` instead of `enable_uart=1`. `?probe=1` also sends one `AT+DMOCONNECT` (300 ms) when the port is ready and reports `answered`. `503` without the helper |
| `POST /api/radio/sa818/serial/prepare` | | `{model,method,changes,notes?,rebootNeeded,reasons?}` (helper op `sa818-serial-prepare`). Enables the serial port and removes the login console: `raspi-config nonint do_serial_hw 0` and `do_serial_cons 1` when raspi-config is installed (`method: "raspi-config"`), then makes sure `config.txt` has `enable_uart=1` and `cmdline.txt` no serial console, keeping a `.nodespot-orig` copy of each file it edits (`method: "files"` when raspi-config is missing or failed; `notes` says why). Running it again changes nothing. A reboot is needed (`rebootNeeded`). `502 helper_error` with the reason on a board that is not a Raspberry Pi; `503` without the helper. Audited as `radio.sa818.serial.prepare` |

`radio.needsTuning` in the node status is true when a radio is present, its sound chip has a receive level control (capture steps) and the audio has not been tuned for this hardware: the dashboard then shows "Your radio audio hasn't been tuned yet." . It becomes false when Auto-set succeeds, when the receive level is set by hand (`PUT /api/radio` with `rxVolume`, or a changed `radio.rxVolume` in `PUT /api/station`) or when the reminder is dismissed. The node remembers this in the config as `station.audioTuned` = `{at,interface,dismissed?}` (`at` RFC 3339; `interface` is the preset and the sound chip's USB id, `"shari:0d8c:0012"`). The node owns the record: `PUT /api/station` keeps the stored one. A config with no record counts as tuned when it already stores an audio level (`rxVolume`, `txVolume`, `rxBoost`, a static gain or an AGC target), and the node records that at its first start; a fresh config is untuned. A different interface or chip than the recorded one makes the node untuned again, a dismissal included.

`radio.lastRx` in the node status and `lastRx` in `GET /api/radio/input` hold `{at,durationMs,peakDb,speechDb,agcGainDb,outDb,agcAtMax,clipped,p56Db,p56Activity}` for the last transmission with at least 0.5 s of speech (shorter kerchunks leave the previous one). `speechDb` is the RMS of the gated speech frames and `peakDb` the highest sample, both measured after the static receive gain and before the AGC; `agcGainDb` is the mean AGC gain over the speech, `outDb` the speech level after the AGC, `agcAtMax` true when the AGC sat at its maximum gain for most of the speech, and `clipped` the count of samples at or above 32700. `p56Db` is the ITU-T P.56 (method B) active speech level of the whole input in dBov, measured at the same point as `speechDb` (-90 when there was no speech), `p56Activity` the share of the transmission that was active speech (0 to 1), and `p56OutDb` the P.56 level after the AGC, which is what is sent on (absent on older nodes). The level reports of the echo test (`audio.Report`: `peakDb,rmsDb,voicedFrames,clipped,...`) carry the same `p56Db` and `p56Activity`.

On a DMR hat the node does not level the radio's audio by itself (its AMBE frames pass to BrandMeister, TGIF, DMR+, YSF and NXDN untouched unless you set an outgoing level, below), so it measures and advises. Each RF frame is also decoded with the software AMBE vocoder, off the forwarding path and only to measure; the copy is never sent anywhere, and a slow or missing vocoder costs measurements, not frames. `lastRx` is then set for every transmission with at least 0.5 s of speech, with `source: "dmr"` (absent for a sound card) and `p56OutDb` equal to `p56Db`, since nothing is leveled. `hat` in `GET /api/radio/input` (absent without a DMR hat) is `{targetDb,othersDb,othersCalls,levelerOn,outLevelDb,ownDb?,outSuggestDb?,memoryOn,memoryStations,okDb,minSpeechSec,vocoder?,history,trend?,others,gapStats,medianGapStats}` (`others`, `gapStats` and `medianGapStats` are experimental, see below): the radio is judged against a fixed target. The node also decodes (the same way, off the forwarding path, with a bounded queue that drops when full, a decode timeout and a back-off) the calls that a DMR network (BrandMeister, TGIF, DMR+) sends to the radio as they are, and measures the P.56 level of each with at least 2 s of speech. Calls the node encoded itself (a bridged mode, announcements, test tones), the Parrot's replay, calls to the echo talkgroup or a target named like a parrot, and calls whose source ID is the radio's own are not counted. `targetDb` is the fixed target, -38 dBov (the field reading of a radio that sounds clean and normal on the network, provisional); it is what the radio is judged against, always, and `advanced.rxAgcTargetDb` does not change it. `othersDb` is the median of the last 20 such calls (kept in memory, so it starts over at a restart) and `othersCalls` how many there are (at most 20; `othersDb` is 0 with none). They are for comparison only: hot radios bias the median, so it drives no advice, no `targetDb`, no gain and no leveling. `levelerOn` is whether the DMR leveler is on and `memoryOn` whether it remembers each station's level, with `memoryStations` stations in that memory (below). `okDb` is 3 (a level within that many dB of the reference is good) and `minSpeechSec` 2 (a transmission needs that much active speech to be judged). `vocoder` is `ok` once a frame was decoded and `down` while the software AMBE vocoder does not answer (decoding is then retried every 30 s). `history` is the last five judged transmissions, newest first, `[{at,p56Db,speechSec,deltaDb,verdict}]`, each against the target: `deltaDb` is `p56Db` minus `targetDb` (positive is louder than the target) and `verdict` is `ok`, `hot` (more than 3 dB above) or `quiet` (more than 3 dB below). `trend` is `hot` or `quiet` when the last three judged transmissions all were, and absent otherwise; the status carries it as `radio.hatTrend` for the Dashboard hint. A transmission that lost more than a tenth of its frames to a busy vocoder is not judged. The same fixed target sets the hat makeup gain of the vocoder bridge (ASL, EchoLink, P25, M17 on a DMR hat): the radio's audio gets `+offset` dB before the receive gain and AGC, and the mode's audio gets `-offset` dB just before it is encoded, where `offset` is the vocoder path's receive target (-25 by default) minus `targetDb`, limited to 0 to 24 dB (13 dB with the defaults). It is read at the start of each call. While a DMR hat is present the guided test is blocked (`blocker.code` `hat`); the Audio Tuning page shows the radio level check instead. A finished, measured transmission publishes the node event `level`, after which the status is re-read.

**Experimental: the frame reading** (`hat.others`, `hat.gapStats` and four extra fields on each `history` entry; they may change or go). The node also reads each call's loudness from the gain index of its AMBE+2 frames, without decoding (the same gain recursion the decoder uses; erasure and tone frames are skipped), to see whether that free reading follows the decoded P.56 level steadily. It changes no audio. Per call: `framesDb` is the mean frame level over every counted frame (silence frames included), `activeDb` the mean over the voice frames within 20 dB of the call's loudest (about speech only), `activePowDb` the power-domain mean of the same frames, and `gapDb` is `p56Db - activePowDb`. The frame levels are in dB on the decoder's own scale, not calibrated to dBov, so `gapDb` has a constant offset: what matters is how steady it is. They are absent (all four) when a call had no active voice frame. `history` entries carry the four fields for the radio's own transmissions. `others` is the last 10 measured calls of other stations (the same calls as the median), newest first, `[{at,srcId,tg,p56Db,speechSec,levelDb,framesDb,activeDb,activePowDb,gapDb}]`; `levelDb` is the correction the DMR leveler applied to the call, in dB (0 when it was off, the call was inside the deadband or too short), and `fromMemory` is true when the station was leveled from the memory at the start of the call. Each entry and history item also carries `medianDb`, the median reading: the median level of the voice frames above a fixed absolute floor (20 dB on the decoder's scale), which does not depend on how loud the loudest frame of the call was. `medianGapStats` has the same shape for the median reading (`medianDb`, below) and counts only calls that have one. `gapStats` is `{own:{n,meanDb,sdDb,minDb,maxDb}, others:{...}, all:{...}}` over the last 20 results of each kind (`all` pools both; `sdDb` is the sample standard deviation, 0 for fewer than two; everything is 0 when there are none). All values are in memory only and start over at a restart.

**Leveler** (`station.radio.mmdvm.levelerOn`, default true (unset reads as on; only an explicit `false` turns it off), and `levelerMemoryOn`, default true, likewise; both applied live from the next call, saved with `POST /api/station` like the other MMDVM settings, and set from the Radio level check card). Incoming network calls vary a lot in loudness, so with the leveler on the node evens them out on their way to the hat, on a DMR, YSF or NXDN hat (not P25). It works on the same calls the level check measures (BrandMeister, TGIF and DMR+ as they came, and YSF and NXDN calls on a YSF or NXDN hat; never the echo talkgroup, a parrot target (YSF reflector 22022, NXDN talkgroup 10, or a name with "parrot"), the Bridge's audio, a YSF or NXDN call repacked as DMR, or a call from the radio's own callsign or ID), with separate state for each call and slot. Frames go out unchanged until the call has 50 speech frames (about 1 s; the first 5 voice frames, erasures, tones and silence are left out). The node then decides once, refines once at 150 speech frames (about 3 s) and then locks the level for the rest of the call. The estimate of the station's P.56 level is the median reading plus the mean median gap (`medianGapStats`) once at least 3 of the radio's own calls have a median reading; until then it is the power reading (`activePowDb`) plus the mean `gapDb` of own calls (at least 3 kept) or -76.5 dB. The correction is `-38 - estimate`, limited to -24 to +6 dB and set to 0 when its size is under 3 dB. A raise needs 100 speech frames (about 2 s) and an estimate at or above -50 dBov (a kerchunk, an open mic or noise reads around -60 to -70 and is never raised); otherwise a positive result counts as 0, while a cut (down to -24 dB) may apply at the first decision. The refinement moves the level by at most 3 dB and only when the new target differs from it by at least 3 dB; the first decision is not limited that way. `levelDb` of the `others` entry is the call's final correction; its `mode` is `dmr`, `ysf` or `nxdn`, and `src` is the callsign of a YSF call (`srcId` is 0 there). On YSF and NXDN the correction is applied by the same gain adjuster alone, with the total cut limited to -24 dB. The node logs a line at each decision (`by=median`, `by=power` or `by=memory`).

**Station memory.** With `levelerMemoryOn` the node keeps, in memory only (empty after a restart), an exponential moving average (weight 0.3) of the estimated level of each source station (a DMR ID, an NXDN ID or a normalized YSF callsign, in separate namespaces), for the 500 most recently heard stations in all modes. A call that reached its first decision updates it when it ends. A call from a remembered station is leveled at its header, from the remembered estimate, so even the first words are leveled, and such a call is not refined. `POST /api/radio/hat/leveler/forget` (authenticated, audited as `radio.hat.leveler.forget`) empties the memory and returns the `hat` object; it is 404 without a DMR, YSF or NXDN hat. The hat's DMR receive level (`voiceLevelDb`) and the correction are added and applied by one gain adjuster per call, which rewrites only the gain field of each AMBE+2 frame; raising is limited by the top of the codec's gain table, so a call that is already near the top cannot be raised by the full amount. The node logs a line at the first decision of a call and whenever the correction then changes by 1 dB or more. The measurement of other stations, and the `others` list, always read the frames as they arrived, before leveling.

**Outgoing level** (`station.radio.mmdvm.outLevelDb`, a number from -12 to +6 in 0.5 steps, default 0 and left out when 0; `POST /api/station` refuses a value outside the range, and the node rounds an off-step value to 0.5 dB; applied live, from the next transmission, saved like the other MMDVM settings and set from the Radio level check card). It shifts the AMBE+2 gain of your own transmissions, radio to network, by that fixed amount for the whole call, with the same gain adjuster the leveler uses, in the RF endpoint, after the level check has read the frame. It applies to a DMR network (BrandMeister, DMR+, TGIF, the echo talkgroup too), YSF and NXDN on a YSF or NXDN hat, a YSF or NXDN reflector reached from a DMR hat, and the Parrot; never to the Bridge (AllStar, EchoLink, P25, M17) nor a P25 hat. 0 sends the frames untouched. `hat.outLevelDb` is the value in force. The measurement behind `history`, `gapStats` and `medianGapStats` reads your frames before the shift, so it does not move with this setting.

`hat.ownDb` is the level of your own transmissions on the target scale (P.56 dBov, as the radio sent them): the mean of the median readings of your calibrated calls plus their mean median gap (P.56 minus median reading), the same calibration the leveler uses to turn another station's median reading into a P.56 estimate, which equals the mean P.56 level of those calls. `hat.outSuggestDb` is `targetDb` minus `ownDb`, rounded to 0.5 dB and limited to -12 to +6: the outgoing level that would bring your calls to the target, whatever the setting is now. Both are absent (not null) until at least 3 of your last 20 calls have a median reading (the same 3 the leveler needs to calibrate), and are in memory only.

The guided test (`/api/radio/tune`) walks the user through five steps. The status is `{state,reason?,blocker?,take,maxTakes,recording,takes,chosen,varied?,inDb,inPeakDb,rows?,playing?,playback?,refAgc,refAnswers,refComfortable,refNextStepDb,current?,suggested?,clearsRxOverride?,clearsTxOverride?,previous?,undone?}`. `state` is `idle`, `taking` (waiting for or recording a take), `measuring`, `results`, `reference`, `summary`, `applied`, `aborted` or `failed` (`reason` says why). While the test runs, what the radio hears is measured and is not sent to the mode. A take is judged on its P.56 level: it needs at least 2 s of speech and no clipping; `takes` is `[{n,usable,reason?,message,p56Db,peakDb,speechSec}]` with `reason` `short`, `clipped` or `quiet` for a take to repeat. The test ends the takes when the last two usable ones agree within 2 dB, else after 5 usable takes with the median (`varied`); at most 8 takes are made. `rows` has one entry per codec `{codec,modes,path,available,note?,agc,targetDb,sentDb,sentPeakDb,diffDb,codecShiftDb,trimDb,expectedDb}`: the take is run through the radio AGC and the codec round trip with the Audio tab targets and corrections left out, `sentDb` is the P.56 level that reaches the network, `trimDb` the correction that brings it to `targetDb` (0 when the AGC is off), and `available` false (with a `note`) when the software AMBE vocoder is not there. `suggested` and `current` are `{rxLevelDb,txLevelDb,levelTrimDb?,rxAgcTargetDb,txAgcTargetDb}`. The reference step is skipped when the level to the radio is not automatic (`refAgc` false). A test is cancelled on an incoming call, on linking, and after 30 minutes without a request. Undo restores `previous`; it is kept only in the node's memory.

`levels` in `GET /api/radio/input` is `{path,rxTargetDb,txTargetDb,rxOverride,txOverride}`: the AGC targets the node uses now. `path` is the active mode's audio path: `vocoder` (BrandMeister, TGIF, other DMR masters, YSF, NXDN, P25, M17, and the Parrot with the ambe, imbe or codec2 codec), `analog` (AllStar, the Parrot with the plain or ulaw codec, and no mode) or `echolink` (EchoLink, and the Parrot with the gsm codec). `rxTargetDb` (radio to network) is -25 on `vocoder` and -22 on `analog` and `echolink`; `txTargetDb` (network to radio) is -25 on every path. `advanced.rxLevelDb` and `advanced.txLevelDb` (-6 to 6 dB, default 0, omitted at 0) move the two by that much, limited to the AGC's -40 to -6 range. A target set in `advanced.rxAgcTargetDb` or `advanced.txAgcTargetDb` applies as it is on every path and the offset is ignored for that direction: `rxOverride` or `txOverride` is then true. Clearing the old field (saving it as 0) returns the direction to the automatic target.

`GET`/`PUT` of the radio levels now also report `captureSteps`, `captureStep`, `captureDb`, `playbackSteps`, `playbackStep` and `playbackDb` (zero or absent when the chip has no such control; the dB values come from the control's TLV table). `rxVolume` and `txVolume` fractions are snapped to the control's own step grid: `step / steps` selects exactly that step and reads back unchanged.

`GET`/`PUT /api/station` carry the audio settings in `advanced`: `radioAgc` and `modeAgc` (AGC radio to network and network to radio, both on by default), `rxAgcTargetDb` and `txAgcTargetDb` (-40 to -6 dBFS; when set, used in every mode; unset (0) the node picks the target by mode, see `levels` under `GET /api/radio/input`), `rxLevelDb` and `txLevelDb` (-6 to 6 dB offsets of that pick, default 0; the guided test sets them in half-dB steps), `levelTrimDb` (a map of codec to a correction in dB, -6 to 6, for `ambe`, `imbe`, `codec2`, `gsm` and `ulaw`: added to the target of that codec's modes to make up for what the codec does to the level; unset is 0, set by the guided test), `agcMaxDb`, `rxGainDb`, `txGainDb`, `flatAudio` (software pre- and de-emphasis, 6 dB per octave as on two-way radios, for a radio whose own emphasis is off: a data port, a discriminator or an SA818 with its emphasis off; unset is automatic: on for an SA818 whose own emphasis (`radio.sa818Filter.emphasis`) is off, as the SHARI manual recommends, and off for any other radio; a saved true or false is kept) and `plFilter`. The retired `agcTargetDb`, `preEmphasis` and `deEmphasis` are migrated when the config is read. `radio.sa818Filter.{emphasis,highPass,lowPass}` are "on" flags; unset ones default to emphasis off, high-pass on and low-pass on. `radio.sa818Volume` (1 to 8; unset is 8) and `radio.sa818Tail` (true opens the SA818's tail tone, false closes it; unset sends nothing and leaves the module as it is) are the other module values. Saving the station programs the SA818 when the channel, volume, tail tone or filters changed. The radio info (`radio` op, `GET /api/radio/info`) lists what was last programmed: `sa818Filters` (`{emphasis,highPass,lowPass,at}`) and `sa818Programmed` (`{squelch,volume,tail?,filters,at}`, where `tail` is absent when no tail command was sent). Both are absent until the node has programmed the module. Presets list `cosLed` (the GPIO of the board's carrier light, 4 on `shari-usb` and `shari-pihat`, absent when none) and `defaultRxBoostOff` (true on the SA818 presets: RX Boost is off unless the user sets it). On a 32-bit board `audioUnsupported` is set and the web page shows a short note for an SA818 board; the radio can still be programmed. Radio presets (`radio.presets` in the radio info, `station.radio.preset`): `shari-usb` (SHARI USB, Pi3/Pi4), `shari-pihat` (SHARI PiHat / Pi Zero) and `sa818` (generic SA818 board), listed with `group: "SA818 radio board"`, then `uri` and `none`; empty is automatic. `shari` is still accepted as the old name of `shari-usb` and is left as saved, but the node status (`radio.interface.preset`) and the radio info's `interface.preset` and `resolved.preset` now report `shari-usb`. Each interface carries `sa818Port` (`usb`, `uart` or `auto` for the SA818 boards), and `station.radio.sa818Port` takes `auto` (or empty), `usb`, `uart` (the Pi's serial port: `/dev/serial0`, else `/dev/ttyAMA0`, else `/dev/ttyS0`, at 9600 8N1) or an absolute `/dev` path (`400` otherwise). The radio info adds `guess` (what automatic resolves to: `shari-usb`, `shari-pihat` or `none`), `serialBridge` (a CH340 was found), `uart` (`{device,target?,exists,console?,probed,answered,reason?}`, the startup look at the Pi's serial port, present only without a CH340), and `sa818Device` or `sa818DeviceError` (the SA818's serial device in use, or why none was found). See [NATIVE_NODE.md](NATIVE_NODE.md), "SA818 radio boards". On a 32-bit (armhf) board the radio info also carries `audioUnsupported: true` and `audioUnsupportedReason`: analog radio interfaces (the presets with `audio: true`) are not supported there. Nothing is blocked; the radio interface picker shows the reason as a warning. The None (radioless) preset is not affected: ASL and EchoLink still connect to their networks, but no audio reaches a local radio.

`GET /api/modes` also gives a mode its `note` in its status (for example the wrong-slot message) when there is one. `GET /api/modes` gives a mode that runs on both slots of a duplex hat `slots: [1, 2]` and `slot` (the slot a target gets when none is named: last used, else 2), and its `last.slot`; a mode on a single slot has neither. `POST /api/select` and `POST /api/connect` take an optional `slot` (1 or 2) for such a mode; a single-slot connection ignores it. Such a mode that is logged in with Timeslots set to Both holds one group talkgroup per slot (docs/MMDVM.md "One talkgroup per slot"): a tune with a `slot` changes only that slot, and the mode's `status` adds `slots: [{"slot": 1, "target"?: Target, "state", "detail"?, "talker"?}, {"slot": 2, ...}]` (no `target` while the slot is not linked) and, while both slots carry a call, `talkers: [Talker]` ordered by slot (`talker` is the one that started last). `GET /api/modes` adds `lastSlots: [Target]`, the remembered talkgroup of each slot, ordered by slot (`last` is one of them), kept after either slot or both are disconnected. `GET /api/node` (and the SSE event `node`) gives the same `slots` and `talkers` on `mode`; the API fills their talkers' callsign, name and place as for `talker`. The node's control op `now_calling` adds `talkers` when there is more than one. `POST /api/disconnect` takes an optional body `{"slot": 1|2}`: with a slot only that slot is dropped (on BrandMeister with an API key through the API, with no TG 4000; else TG 4000), with none or `0` every slot. On BrandMeister over Homebrew with an API key, a slot whose talkgroup is a static in BrandMeister's profile (read from the node's cache when under 60 seconds old, else fresh) also has that static removed (`DELETE /api/bm/static/{slot}/{group}`) before it is disconnected. If BrandMeister refuses the removal, or the profile cannot be read, the disconnect still happens and the answer (the Node object) carries `notice`, a plain-words text; the audit record `node.disconnect` carries it as `notice`. A dynamic talkgroup is only dropped, as before. `POST /api/bm/static` answers a refused add with `409 node_refused` and `BrandMeister refused TG <n> as static: <BrandMeister's message>`. A slot outside 0 to 2 is `400 bad_request`; a slot that is not the linked slot of a mode with one target is `409 node_refused`. The audit record `node.disconnect` carries the `slot`. MMDVM hat (radio preset `mmdvm`, DMR mode only): `GET /api/radio/modem` is the modem, `{configured, running, connected, device, baud, detectOnly, receive, rxState, rxCall, notes, protocol, description, board, firmware, buildDate, duplexCapable, duplex, modes, state, flags: {raw, tx, rxOverflow, txOverflow, adcOverflow, dacOverflow, lockout, carrierDetect}, rxOverflows, txOverflows, space, lastStatus, reopens, naks, lastError}`; `configured` is true when the preset is mmdvm and `running` when the node runs the modem (it restarts by itself when the preset or a modem setting is saved). `receive` is true when a receive frequency is set (the node then sets the hat up in simplex and listens in simplex, receive only); `detectOnly` is true when it is not, and the node only reads the hat's status. `rxState` is `detect`, `configured` (set up, not yet open), `listening` or `receiving`, and `rxCall` is the call being heard from RF, `{slot, src, dst, private?, since}`. `notes` are plain-words remarks for the operator (no receive frequency, a duplex board that takes only UHF, the duplex note, or that RF calls are not passed to the active mode). Saving a modem setting with a frequency the modem would refuse (outside its bands, in a banned range, or below 420 MHz for a duplex hat) fails with `400` and the reason. The modem's unique ID is never returned. `POST /api/radio/modem/reset` closes the serial port and opens it again (`409 node_refused` without a modem; audited `radio.modem.reset`). `POST /api/radio/prepare` runs the helper's `rf-prepare` (serial console off, `enable_uart=1` and `dtoverlay=disable-bt` under `[all]`, `serial-getty@ttyAMA0` and `hciuart` stopped and disabled where present) and answers `{model, changes, units, rebootNeeded, reasons}` (audited `radio.prepare`); `GET /api/radio/device-check` answers `{model, pi, device, linkTarget, exists, owner, group, mode, nodeAccess, uartEnabled, btDisabled, consoleOnUart, consoleRunning, rebootNeeded, problems}`. Both give `503 system_unavailable` without the helper.

BrandMeister static talkgroups (the BrandMeister mode on the Homebrew connection, else `409 node_refused`): `GET /api/bm` answers `{deviceId, duplex, simplexSlot, info: {id, callsign, status, master, hardware, firmware}, subscriptions: [{slot, talkgroup, kind, expiresAt?}], keySet, fetchedAt, error?}`; `kind` is `static`, `dynamic`, `timed` or `autostatic`, slot 0 is simplex. The node asks BrandMeister API v2 for its own device only (DMR ID times 100 plus the ESSID) and caches the answer for 60 seconds (10 after an error); every change drops the cache. `POST /api/bm/static {slot, group}`, `DELETE /api/bm/static/{slot}/{group}`, `POST /api/bm/drop-dynamic {slot}` and `POST /api/bm/drop-call-route {slot}` answer the fresh state and need the key (audited `bm.<action>`); a group is 1 to 16777215 and never 4000 or 9990 as a static (`400 bad_group`, `bad_slot`). `PUT /api/bm/key {key}` saves the API key and `DELETE /api/bm/key` removes it (audited `bm.key.set`, `bm.key.clear`; `400 bad_key`). The key is never returned by any endpoint, only `keySet`. A refusal by BrandMeister is `409 node_refused` with its message ("API key refused" for a bad key).

DMR+ static talkgroups (the DMR+ mode, `dmr`): DMR+ has no API, so the node keeps the list in the mode's settings under the key `statics` (`"1:11,2:21"`, managed by these endpoints: a settings save keeps the saved value and moves talkgroups typed by hand as `TS1_n`/`TS2_n` in `options` into it) and sends it in the login OPTIONS string (`TS1_1=11;TS2_1=21` on a duplex hat, each slot numbered from 1; `TS2_1`, `TS2_2`, ... on a simplex hat or with no hat). `GET /api/modes` gives the DMR+ mode `statics: [{slot, group}]` (ordered by slot, then group; all on slot 2 unless `staticsDuplex`) and `staticsDuplex` (true when the hat's two slots go to DMR+). `POST /api/dmr/static {slot, group}` makes a talkgroup static and `DELETE /api/dmr/static/{slot}/{group}` removes it; both answer `{duplex, statics: [{slot, group}]}` (audited `dmr.add_static`, `dmr.remove_static`). A slot is 1 or 2 (`400 bad_slot`; on a simplex hat the talkgroup is kept on slot 2 whatever slot is sent) and a group is 1 to 16777215 (`400 bad_group`). The change saves the settings and restarts the mode on its target, which logs in again so the master gets the new options; the link drops for a moment. `409 node_refused` when the DMR+ mode has no saved settings.

Display (see [DISPLAY.md](DISPLAY.md)): `GET /api/display` answers `{type, enabled, found, error?, controller, bus, address, testing, port?, baud?, layout?, nextion?}`; `type` is `oled` or `nextion`, `port`, `baud` and `layout` are set for a Nextion, and `nextion` is `{port, modem, exists, hatPresent, problem?}` (for a serial port whether it exists, for `modem` whether the hat is present). `POST /api/display/test` shows the test pattern (OLED) or test message (Nextion) for about 10 seconds (`409` when the display is off; audited `display.test`) and answers the status. `POST /api/display/prepare` runs the helper's I2C preparation (`dtparam=i2c_arm=on`, `i2c-dev` at boot) and answers `{model, changes, rebootNeeded, reasons}` (audited `display.prepare`). `GET /api/radio/device-check` also carries `i2c` (`{model, pi, device, exists, owner, group, mode, nodeAccess, configEnabled, address, found, rebootNeeded, problems}`) and `nextion` (as above). The settings are `station.display`: `{enabled, type, controller, bus, address, rotate180, brightness, invert, idleMinutes, idleAction, nextion: {port, baud, layout, brightness, idleBrightness, clock}}`; a Nextion port equal to the MMDVM modem's port, or `modem` without the mmdvm preset, is refused with `400`.

## Backup and restore

See [BACKUP.md](BACKUP.md) for what a backup holds and how a restore works.

| Endpoint | Auth | Body | Result |
|---|---|---|---|
| `GET /api/backup/info` | session | | `{parts:[{id:"history"\|"allmon3"\|"sounds"\|"dv",present,size}],sa818}` |
| `POST /api/backup` | session, CSRF | `{history,allmon3,sounds,dv}` (booleans; `dv` is the digital modes part: the files of the previous stack (kept for the migration) and the private node record, with their passwords, unredacted) | the archive, `application/gzip`, `Content-Disposition: attachment; filename="nodespot-backup-<host>-<YYYYMMDD-HHMM>.tar.gz"` |
| `POST /api/restore/upload` | session + field `password`, or (only while setup is needed, i.e. no account exists) field `code` = the setup code | multipart, field `file` (at most 256 MiB) | `{id, preview}` |
| `POST /api/restore/{id}/apply` | session, or `code` in the body (same rule) | `{deleteMissing:[path], code?}` | `{ok, steps:[{name,ok,detail}], restarting, error?}` |
| `DELETE /api/restore/{id}` | as apply (`?code=` for the setup-code path) | | `204` |
| `GET /api/restore/result` | none while the result is under 30 minutes old, otherwise a session | | `{at, backupCreated, steps, health:{ok,pending,checks:[{name,ok,detail}]}, checklist:[{item,value}]}` or `404` |

`preview` is `{backup:{hostname,created,createdBy,nodespotVersion,asl3Version,asteriskVersion,arch,osId?,osCodename?,osName?,nodes,channel}, node:{asl3Version,asteriskVersion,arch,osId?,osCodename?,osName?}, warnings:[{code,message}], files:[{path,action,note?}], users:[{username,role}], favorites, missingPackages, installCommand, checklist:[{item,value}], radio:null|{band,freqRx,freqTx,tone,ctcssRx,ctcssTx,dcsRx,dcsTx,port,portPresent}, parts:{history,allmon3,sounds,sa818,dv}}`. Arrays (and `files`) are never `null`. `files[].action` is one of `restore`, `restore_dist`, `keep_stock`, `keep_new`, `delete_optional`, `skip`. `node` describes this node for comparison; the `os*` fields come from the manifest (or, for `osCodename`, from the `.debNN` version suffix) and are omitted when unknown. Warning codes: `asl3_version`, `asterisk_version`, `os_release` (backup and node run different Debian releases), `arch`, `sa818_port`, `dist_files`, `skipped_files`, `dv_settings_not_restored` (the backup was made by 1.x and holds the settings of the previous digital voice stack: 2.0 does not restore them; the previous stack packages are not in `missingPackages` or `installCommand`). `deleteMissing` may only list `delete_optional` paths of the preview.

Errors: `403 bad_password` / `bad_setup_code`, `400 bad_backup`, `409 backup_too_new` (the backup was made by a newer nodespot or has a newer format/schema), `413 too_large`, `404 not_found` (unknown or expired upload id; uploads expire after 1 hour, at most 3 are kept), `409 busy`, `429 rate_limited`, `401`/`403` for sessions, `503 helper_unavailable` / `backup_unavailable`, `502 backup_failed`.

An upload is checked completely (archive hashes, paths, the database) and the helper makes a dry run, but nothing on the node changes until `apply`. A successful `apply` answers first, then nodespot exits with status 75 and systemd starts it again (`restarting:true`); the restored database is swapped in at that start (the old one is kept as `nodespot.db.pre-restore`) and the page reads `GET /api/restore/result`; `health.pending` stays `true` until the post-restart checks have run (additive field). A failed `apply` answers `ok:false` with the steps and an `error`; the node keeps running with the old nodespot database. Audit entries: `backup.create` (parts, size) and `backup.restore`; never passwords, codes or file contents. In demo mode backup and restore run against temporary directories and nothing restarts.

## About

`GET /api/about` returns the data of Settings > About (Asterisk version is `""` while AMI is down):

```json
About = {
  "version": "0.1.1",
  "asterisk": "22.10.1+asl3-3.10.8-1.deb12",
  "platform": {
    "os": "linux", "arch": "arm64",                       // GOOS / GOARCH
    "model": "Raspberry Pi 4 Model B Rev 1.5",            // /proc/device-tree/model, "" if absent
    "distro": "Debian GNU/Linux 12 (bookworm)",           // PRETTY_NAME of /etc/os-release
    "kernel": "6.1.0-rpi8-rpi-v8",
    "hardware": "Raspberry Pi 4"                          // value of the bug form's hardware dropdown
  }
}
```

The UI builds the bug report link from it: `https://github.com/w1jar/nodespot/issues/new?template=bug_report.yml&version=..&asl=..&hardware=..&os=..` (the query keys are the field ids of `.github/ISSUE_TEMPLATE/bug_report.yml`).

## Diagnostics

`GET /api/diagnostics` returns a `text/plain` attachment `nodespot-diagnostics-<YYYY-MM-DD>.txt`. Sections: versions (nodespot, Asterisk, OS, kernel, hardware); uptime, load, memory, CPU temperature; AMI connection state; local nodes with link counts, link modes and states (no peer IPs) and the monitor's stale state; node list status; update/helper status; firewall status from the helper (when reachable); the configuration (the active lines of `nodespot.conf` and the effective values; values of `secret`, `password`, `token`, `key` entries are masked); and the last 200 lines of the server's own log (an in-memory ring of 500 lines).

The whole text is redacted before it is sent (`internal/diag/redact.go`):

- values of secret-like keys (`secret`, `password`, `token`, `key`, `authorization`, `cookie`, ...) in `k=v`, `k: v` and JSON forms, Bearer tokens, `user:pass@` in URLs, setup links (`?code=`), long random-looking tokens, and the resolved AMI secret wherever it occurs, even in free text, become `<redacted>`;
- email addresses become `<email>`;
- IPv4 and IPv6 addresses become `<ipv4>` / `<ipv6>`, except loopback (`127.x.x.x`, `::1`) and the unspecified address; MAC addresses become `<mac>`;
- callsign-like tokens (`[A-Z]{1,2}[0-9][A-Z]{1,4}`) become `<call>`, except the callsigns of the local nodes' own node-list entries. Node numbers are kept.

The hostname is not included. Redaction is best effort; users are asked to read the file before attaching it.

## Updates

Checking for updates needs no package manager. The server fetches `<[updates] url>/latest.json` (release channel) or `<[updates] url>/latest-beta.json` (beta channel) (HTTPS, 10 s timeout, 64 KB cap) and compares its `version` with the installed version using the Debian version algorithm (epoch, upstream, revision, `~` sorts first). The installed version is the running binary's version (the package version); a development build (`dev`, `v0.1.0-4-g...`, `...~git...`) asks the helper (`dpkg-query`) instead and otherwise reports "not installed from a package". A background check runs 1 minute after start and then every 6 hours (no cache buster); the result is cached. Installing is performed by the privileged helper (`nodespot-helper`, reached over a unix socket), never by the web process, and always needs an explicit `apply`. 

```json
Updates = {
  "available": true,             // false: nothing works (see reason)
  "reason": null,                // when available is false: "not installed from a package" | "helper not running" | "no permission to use the helper"
  "applyReason": null,           // non-null: checks work but the Update button cannot (e.g. "helper not running")
  "channel": "stable" | "beta",   // update channel: the suite of /etc/apt/sources.list.d/nodespot.list as reported by the helper; "stable" when unknown
  "installed": "0.2.0", "candidate": "0.3.0", "upgradable": true,   // candidate = version in the channel's latest json ("" before the first check and after a channel change until the next check)
  "job": "idle" | "running" | "succeeded" | "failed" | "noop",       // the detached upgrade; noop: it ran but apt had nothing to upgrade
  "jobLog": "log of the latest upgrade run (at most 50 lines)",
  "notes": "release notes (plain text, - lists, **bold**) for candidate" | null,
  "checked": "2026-11-15T12:00:00Z" | null,              // last successful check since the server started
  "os": OSUpdates                                         // system (apt) packages; omitted when the server has no helper support
}

OSUpdates = {
  "available": true, "reason": null,       // false: not usable (reason as for Updates)
  "checkedAt": "2026-11-16T04:10:00Z" | null,   // last finished check, persisted across restarts
  "checking": false,                        // a check is running (apt-get update can take minutes)
  "error": null,                            // text of the last failed check, e.g. "apt is busy, try again later"
  "packages": [{"name": "libssl3", "from": "3.0.11-1", "to": "3.0.13-1", "security": true}],   // upgradable; security when the apt origin contains "security"
  "keptBack": ["raspi-firmware"],           // not installed by a plain upgrade
  "rebootRequired": false, "rebootPkgs": [],   // /var/run/reboot-required and .pkgs
  "warnings": [],                           // non-fatal notes of the last check, e.g. that the vocoder package repository could not be refreshed (the check still succeeded)
  "job": "idle" | "running" | "succeeded" | "failed" | "noop", "jobLog": "..."   // the upgrade unit
}
```

| Method | Path | Response |
|---|---|---|
| GET | `/api/updates` | `200` `Updates`. Fast: cached state plus the helper's cheap job status (`dpkg-query` and `systemctl show`; no apt, no network). |
| POST | `/api/updates/check` | `200` `Updates`. Fetches `latest.json` now, with a `?t=<unix>` cache buster (the CDN caches it for ~10 minutes). `502 {"code":"check_failed"}` when it cannot be fetched or parsed. |
| PUT | `/api/updates/channel` | Body `{"channel":"stable"}` or `{"channel":"beta"}` (exactly these two values; anything else is `400 {"code":"bad_request"}`). Switches the update channel by asking the helper to rewrite the suite word (`stable`/`beta`) of the `nodespot` line in `/etc/apt/sources.list.d/nodespot.list`, so `apt upgrade` on the command line follows the same channel. The cached check is dropped and a fresh (cache-busted) check of the new channel's json runs. `200` `Updates`. `409 {"code":"update_running"}` while an upgrade runs, `503 {"code":"updates_unavailable"}` without helper, `502 {"code":"helper_error"}` when the file is missing or has no `nodespot` line. Switching from beta to stable never downgrades: a node with a beta installed stays on it until a release newer than it is published. |
| POST | `/api/updates/apply` | `202` `Updates` (`job: "running"`). Starts one transient systemd unit that refreshes only the nodespot apt source and runs `apt-get install --only-upgrade nodespot` (no changelog reader, no recommends); it survives the restart of nodespot. `409 {"code":"update_running"}` if one is already running. |

| GET | `/api/updates/dev?commit=<hex>` | Looks up a dev build (an on-demand build of any branch, listed in the signed `<[updates] url>/dev/index.json`; at most the 10 newest are kept). `commit` is 7 to 40 hex characters (uppercase is lowercased) and must be a unique prefix of a build's commit. `200 {"build":{"commit":"<40 hex>","branch":"try/x","subject":"first line of the commit message","notes":"","date":"2026-12-01T18:04:05Z","version":"1.0.9~dev.37.ga6c6ce2","archs":["amd64","arm64"]},"installed":"1.0.8","newer":true}` (`newer`: the build's version is newer than the installed one; only then will an install be accepted). `400 {"code":"bad_request"}` for a malformed commit, `404 {"code":"dev_not_found"}`, `409 {"code":"dev_ambiguous"}` (more than one match; type more characters), `502 {"code":"check_failed"}` when the index cannot be fetched or parsed (HTTPS, 10 s timeout, 256 KB cap, `?t=<unix>` cache buster), `503 {"code":"updates_unavailable"}`. For display only: the helper checks everything again before it installs. |
| POST | `/api/updates/dev` | Body `{"commit":"<hex>"}` (same rules). `202` `Updates` (`job: "running"`). The helper downloads and verifies the dev build (see below) and starts the same transient unit as `apply`, with `apt-get install` of the downloaded deb (no downgrades). Nodes never pull dev builds by themselves. `404 dev_not_found`, `409 dev_ambiguous`, `409 dev_not_newer` (not newer than the installed version), `409 update_running`, `400 bad_request`, `503 updates_unavailable`, `502 {"code":"helper_error"}` with the helper's message otherwise (e.g. "the dev build index signature is not valid", "no dev build for this architecture (armhf)"). The request can take minutes (the download happens before it answers). Logged as "dev build <commit> install started by <user>" and audited as `updates.dev.install`. |
| POST | `/api/updates/os/check` | `202` `Updates`. Starts a check in the background (`apt-get update`, then lists upgradable packages; 5 minute timeout); poll `GET /api/updates` until `os.checking` is false. A check already running is not restarted. `409 {"code":"update_running"}` while an upgrade runs, `409 {"code":"apt_busy"}` when another apt process holds the lock ("apt is busy, try again later"), `503 {"code":"updates_unavailable"}`. |
| POST | `/api/updates/os/apply` | `202` `Updates` (`os.job: "running"`). Starts the transient unit `nodespot-osupgrade`: `apt-get update` then plain `apt-get upgrade -y` with `--force-confdef --force-confold` (never `full-upgrade`; kept-back packages stay). Survives the restart of Asterisk or nodespot if those are upgraded. Re-checks automatically afterwards. `409 {"code":"update_running"}` if any apt job (this or the nodespot update) runs. Audited as `updates.os.apply` (package names, count, security count). |
| POST | `/api/system/reboot` | `202 {"ok":true}`. The helper runs `systemctl --no-block reboot`. `409 update_running` during an upgrade, `503 updates_unavailable` without helper. Audited as `system.reboot`. |
| POST | `/api/system/restart-nodespot` | `202 {"ok":true}`. The helper runs `systemctl --no-block restart nodespot.service`; the panel is unavailable for a few seconds. Audited as `nodespot.restart`. |

The server also checks the OS packages once a day (the first check about 5 minutes after start when the last one is older than 24 hours); the result and its time are stored, so a restart does not trigger a new check.

Channels: the apt repository has two suites, `stable` (releases `X.Y.Z`) and `beta` (prereleases `X.Y.Z~beta.N`, plus every release). `latest.json` is the newest release; `latest-beta.json` is the newest version overall (a release newer than the newest beta is what beta nodes are offered).

`job: "noop"` means the upgrade ran but apt reported `0 upgraded`: latest.json is newer than the apt index (CDN lag). The UI says "Already up to date (the package index may lag a few minutes; try again later)". The job log only contains the latest run.

`503 {"code":"updates_unavailable"}` when updates cannot be used (see `reason` of `GET`) or the helper cannot be used for `apply`, `502 {"code":"helper_error"}` when the helper reports a failure. While the upgrade runs the server restarts, so the SSE stream drops; the UI reconnects and reloads when `hello.version` changes (also after an install outside the panel, e.g. `apt install`; once per version).

## System settings

The web UI shows these under **Settings** (`#/settings/<group>/<tab>`: System has the tabs `overview`, `updates`, `network`, `wifi`, `web-port`, `asl-services`, `terminal`; Maintenance has `backup`, `logs`, `diagnostics`, `audit`). The old `#/system/<section>` and `#/updates` links redirect to the matching group and tab, for example `#/settings/system/updates`. Every endpoint here needs a signed-in session. `503 {"code":"system_unavailable"}` without a helper, `409 {"code":"update_running"}` while an apt job runs, `502 {"code":"helper_error"}` when a helper tool fails. A missing tool (timedatectl, journalctl, systemctl, ip) is not an error: the reply sets the `*Available`/`available` flag to false. The privileged work is done by fixed helper ops (see Helper protocol); the web process never builds a command line.

| Method | Path | Notes |
|---|---|---|
| GET | `/api/system/host` | `200 HostStatus`: `hostname`, `prettyHostname`, `os`, `hostnameAvailable` (a hostname could be read; true on any node that has one), `hostnamectlAvailable` (hostnamectl works or is installed, so the hostname can be changed), `hostnamectlMissing` (it is not installed), `timezone`, `ntp` (NTP service enabled), `ntpSynchronized`, `canNtp`, `localRtc`, `timeAvailable`, `now` (RFC 3339 UTC), `clock`. |
| PUT | `/api/system/host` | Body with at least one of `{"hostname":"node2001","timezone":"America/Chicago","ntp":true}`. Hostname: one RFC 1123 label (letters, digits, hyphens; 1 to 63 characters; no leading or trailing hyphen), stored lower case. Timezone: must be in `timedatectl list-timezones`. Only values that differ are applied. `200 HostStatus` after the change, `400 {"code":"bad_request"}` for an invalid value or an empty body. Audited as `system.hostname`, `system.timezone` and `system.ntp` (`{"from":..,"to":..}`). |
| GET | `/api/system/timezones` | `200 {"timezones":[...]}`. |
| POST | `/api/system/poweroff` | `202 {"ok":true}`. The helper runs `systemctl --no-block poweroff`. The node stays off until powered on by hand. Audited as `system.poweroff`. Reboot is `POST /api/system/reboot` (above), now in the System tab. |
| GET | `/api/system/logs` | Without `unit`: `200 {"units":[...]}`, the fixed allowlist (asterisk, nodespot, nodespot-helper, NetworkManager, systemd-networkd and the digital modes units `nodespot-dv` and the software vocoder's unit). With `?unit=&lines=&since=`: `200 {"unit","lines","since","text","truncated","available"}`. `lines` is clamped to 50..1000 (default 200); `since` is empty, `1h`, `24h` or `boot`; anything else, or a unit not on the list, is `400 bad_request`. Output is capped at 128 KiB (newest part kept; `truncated`). |
| GET | `/api/system/services` | `200 {"available","services":[{"unit","description","active","sub","enabled","since"}]}` for the fixed unit list. |
| GET | `/api/system/network` | `200 {"available","interfaces":[{"name","state","kind","mac","mtu","addrs":[{"family","addr","prefix","scope","dynamic"}]}],"gateways":[{"family","gateway","dev","metric"}],"dns":[...],"dnsSource"}`. Read only. |
| GET | `/api/system/asl-services` | `200 SvcStatus`: `available` (systemctl works), `scopes` (one per switch `cockpit`, `apache`, `allmon3`: `scope`, `label`, `installed`, `active`, `enabled`, `recorded` (nodespot turned it off), `units` (like `services`), `firewall` (`[{service,open}]`, only with firewalld running)), `portsAvailable` (ss works), `ports` (`[{scope,label,listening,ports,addrs}]` for 80, 443, 9090, 16080 and 16700+), `nodespotPort`, `nodespotOnPort80`, `firewalld`. |
| PUT | `/api/system/asl-services/{cockpit,apache,allmon3}` | Body `{"action":"enable"\|"disable","firewall":false}`. Fixed scope and action sets; no unit name comes from the client. Only `systemctl disable --now` / `enable --now` (a static unit is only stopped or left to its socket); units are never uninstalled. `firewall` also removes (disable) or adds (enable) the scope's firewalld services (`cockpit`; `http` and `https`); a firewalld failure does not fail the change and shows in `firewallError`. `200 {...SvcStatus, "changed":[units],"firewallChanged":[services],"firewallError"?}`. `404 not_found` for an unknown scope, `400 bad_request` for a bad action, `404 not_installed`, `409 port80_held` when enabling Apache while nodespot listens on port 80. Audited as `system.svc` (`{"scope","action","units","firewall","firewallError"}`). |
| GET | `/api/system/web-port` | `200 WebPortStatus`: `available`, `listen`, `port`, `on80`, `canMove` and `reason` (`""`, `already`, `busy` (another program listens on 80), `unchecked` (ss missing), `unavailable`), `apacheActive`, `dropIn`, `previous` (the `listen` value saved before the move), `backPort`, `pending` (`{deadline,seconds}` while a move waits for confirmation), `reverted` (text when the last move was undone by the timeout), `firewall`. |
| PUT | `/api/system/web-port` | Body `{"action":"move"\|"back"\|"confirm"}`; the port is never taken from the request. `move`: refused unless port 80 is free (`409 port80_busy`, `409 port80_unchecked`, `409 already_port80`); writes the systemd drop-in `nodespot.service.d/port80.conf` (`AmbientCapabilities` and `CapabilityBoundingSet` = `CAP_NET_BIND_SERVICE`), sets the port in `listen` (the bind address is kept), opens 80/tcp in firewalld if it runs, arms a 60 s revert timer, reloads systemd and restarts nodespot with `--no-block`. The old port is not kept open. `confirm` (sent by the page once it is served from the new port) stops the timer; without it the helper moves nodespot back. `back`: removes the drop-in, restores the saved `listen` (or 8080) and restarts (`409 not_port80`). `200 WebPortStatus`. Audited as `system.webport` (`{"action",...}`); the row for `move` and `back` is written before the restart, because the answer may never reach the old address. |
| GET | `/api/system/wifi` | `200` WiFi view: `available`, `hasWifi`, `radio`, `devices:[{name,type,state,connection,addrs}]`, `active`, `ethernet`, `hotspot:{enabled,delaySeconds,active,ssid,address,firewall}`, `networks:[{id,name,ssid,priority,autoconnect,active,hidden,secured}]` (highest priority first), `viaWifi` (this request arrived on a WiFi address), `viaHotspot` (arrived through the setup hotspot). `available:false` without NetworkManager or a WiFi device; the page then shows "not available". |
| POST | `/api/system/wifi/scan` | `200 {"networks":[{ssid,signal,channel,security,secured,supported,inUse,saved}]}`. Rescans. Enterprise (802.1X) networks are listed with `supported:false`. |
| POST | `/api/system/wifi/networks` | `{"ssid","password","hidden"}`. SSID 1 to 32 bytes; password empty (open network), 8 to 63 ASCII characters or 64 hexadecimal digits. Saves the network and connects now; on failure the change is rolled back. `200 {"result":{"ssid","updated"},"wifi":WifiView}`, `400 bad_request`, `502 helper_error` (for example a wrong password). The password goes to the helper in the request body only, never in argv, logs or the audit log. Audited as `system.wifi.add` (SSID only). |
| DELETE | `/api/system/wifi/networks/{id}` | Removes a saved WiFi network (`id` is the connection UUID from the list). `200 WifiView`. Audited as `system.wifi.forget`. |
| PUT | `/api/system/wifi/order` | `{"order":[id,...]}`, every saved network exactly once, first is tried first (writes descending `autoconnect-priority`). `200 WifiView`, `400 bad_request`. Audited as `system.wifi.order`. |
| PUT | `/api/system/wifi/hotspot` | `{"enabled":bool,"delaySeconds":180}`; `delaySeconds` is optional, 30 to 3600. Persisted by the helper. Off stops and removes the hotspot profile. `200 WifiView`. Audited as `system.wifi.hotspot`. |
| GET | `/api/system/diagnostics` | `200 {"items":[{"name","desc"}],"excluded":[...],"redacted":[...],"maxBytes","timeLimit","available","maskDefault"}`: what the bundle holds, for the preview. Static: it builds nothing and works without a helper (`available` is then false). |
| GET | `/api/system/diagnostics/bundle` | The diagnostics bundle, streamed as `application/gzip` (`Content-Disposition: attachment; filename="nodespot-diagnostics-YYYYMMDD-HHMM.tar.gz"`, no `Content-Length`, `Cache-Control: no-store`). `?mask=1` (default) or `?mask=0`: replace the node's own callsigns, public IP addresses and host names (`<callsign>`, `<own-ip>`, `<own-host>`); anything else is `400 bad_request`. `409 {"code":"diag_busy"}` while another bundle is being built, `503 system_unavailable` without a helper, `502 helper_error` for a helper failure. Audited as `system.diagnostics.download` (`{"maskIdentity":bool}`) only when the bundle was built. The tarball has `README.txt` first (files, byte counts, number of secret and identity values replaced in each, what was skipped or truncated), then `report.txt`, `versions.txt`, `system.txt`, `services.txt`, `network.txt`, `audit.txt`, `journal/<unit>.txt` and `config/...`. Never included: shadow and other password files, private keys and certificates, the nodespot database and sessions, NetworkManager connection files, the Allmon3 user list. Limits: 12 MiB uncompressed, 90 s, 256 KiB per file (the newest part of a log is kept). |
| GET | `/api/audit` | `200 {"entries":[{"id","time","user","action","detail"}],"next":id\|null}`, newest first. `?limit=` 1..200 (default 50), `?before=<id>` returns entries older than that id (pass the previous `next`), `?user=` exact, `?action=` prefix. `detail` is the stored JSON text. `400 bad_request` for a bad `limit` or `before`. |

Every mutating WiFi call is `503 {"code":"system_unavailable"}` without a helper, without NetworkManager or without a WiFi device. The setup hotspot is open (no WiFi password), has no uplink and no forwarding; the web page warns that anyone nearby can see the login.

### Browser terminal

Settings, System, Terminal (`#/settings/system/terminal`): a `login` prompt on the node in the browser. Signed-in only (anonymous gets `401`), **off by default**, switched on in the settings. No root shell is handed out: the helper has systemd start `login` in its own transient unit, so the person still has to give a Linux account name and password (PAM decides), and the shell runs as that user.

| Method | Path | Notes |
|---|---|---|
| GET | `/api/system/terminal` | `200 {"enabled","available","sessions","maxSessions","idleMinutes","maxHours"}`. `available` is false when the helper has no terminal support. |
| PUT | `/api/system/terminal` | `{"enabled":true\|false}` -> `200` the same object. Turning it off ends every open session (end reason `disabled`). Audited as `system.terminal` (`{"from","to"}`). The setting is `terminal.enabled` in the store. |
| POST | `/api/system/terminal/ticket` | Needs the session cookie and the `X-nodespot: 1` header. `200 {"ticket","expiresIn":30}`. With the body `{"session":"<id>"}` the ticket is for reattaching to one of your own detached sessions (`404 not_found`, `403 not_yours`, `409 session_in_use`). `403 {"code":"terminal_disabled"}` while off, `429 {"code":"too_many_sessions"}` at the limit, `429 {"code":"rate_limited"}` when too many tickets are unused, `503 {"code":"system_unavailable"}` without terminal support. |
| GET | `/api/system/terminal/ws?ticket=<t>&rows=<n>&cols=<n>` | WebSocket upgrade. `rows` and `cols` are optional (default 24x80, at most 500). |
| GET | `/api/system/terminal/sessions` | `200 {"sessions":[{"id","owner","mine","started","attached","detachedSince","linuxUser"}]}`: every live session, attached or detached. |
| POST | `/api/system/terminal/sessions/{id}/end` | Ends a session (any session may be ended; audit reason `admin-ended`). `404 not_found`, `400` for a malformed id. |

**Ticket flow.** A browser cannot add the CSRF header to a WebSocket handshake, so the page first POSTs for a ticket, then opens the WebSocket with `?ticket=`. A ticket is 24 random bytes (hex), valid 30 seconds, usable once (a wrong user, wrong login session or expired ticket also burns it), tied to the user and to the login session it was issued to, and held only as a hash. At most 64 unused tickets exist at a time. The upgrade also needs the session cookie and an `Origin` header that names this host (or one of the extra allowed origins of `[server]`): a missing or foreign Origin is `403 {"code":"csrf"}`. A bad ticket is `403 {"code":"bad_ticket"}`; the limit of 2 concurrent sessions is `429 {"code":"too_many_sessions"}`. The Content-Security-Policy carries `connect-src 'self' ws://<host> wss://<host>` (the request's own host, only if it is a plain host name or address).

**Messages.** Browser to server: a binary message is keyboard input; a text message is JSON: `{"type":"resize","rows":R,"cols":C}` (1..500, anything else is ignored) or `{"type":"end"}`, which ends the session for good (the Disconnect button sends it; closing or reloading the page does not). A WebSocket that just closes does not end the session: it is detached and keeps running for 2 minutes, and while apt or dpkg runs in it (at most 2 hours); reattach with a ticket for `{"session"}`. On reattach the recent output (64 KiB) is replayed first. Server to browser: binary messages are the program's output. The server closes with status 1000 and the end reason as the close reason: `closed`, `idle`, `disabled`, `logout`, `limit`, `error`. Closing the WebSocket (either side) stops the session's `nodespot-term-<id>` unit in the helper (systemd ends every process of it) and closes the PTY. A restart of the web server therefore ends open sessions too.

**Limits.** 15 minutes without keyboard input ends a session (`idle`; resizes and output do not count); 8 hours is the hard maximum (`limit`); 2 concurrent sessions. The server re-checks every 5 seconds that the login session is still valid (`logout`), and every second that the switch is on (`disabled`).

**Audit.** `system.terminal.start` (`{"ip","id"}`), `system.terminal.detach`, `system.terminal.reattach` and `system.terminal.end` (`{"seconds","reason","linuxUser","ip","id"}`; reasons `closed`, `idle`, `limit`, `disabled`, `logout`, `grace`, `apt-finished`, `admin-ended`, `error`, `exited`). `linuxUser` is the account that logged in (read by the helper from the processes of the session's unit cgroup, then utmp) or `unknown`. Keystrokes and output are never recorded anywhere, in the audit log or the logs.

## Digital modes (DMR, YSF, P25, NXDN, M17)

Design: docs/DV.md. Digital modes run on the built-in nodespot engine (`nodespot-dv`); the server talks to it over its control socket and to the root helper for the enable job and the engine config. The digital modes API moved to `/api/dv` in 2.0; the SSE event is `dv`, the backup part is `dv` and the settings keys are `dv.*`. Non-GET needs `X-nodespot: 1`. Every write is audited as `dv.*` (`dv.enable`, `dv.disable`, `dv.mode`, `dv.tune`, `dv.unlink`, `dv.favorite.*`, `dv.private.*`, `dv.node_name`, `dv.audio`, `dv.link`, `dv.resume`, `dv.lists.refresh`, `dv.userlist*`). The server also audits two actions that follow a link command of nodespot, `dv.bridge.released` (the bridge node was unlinked) and `dv.bridge.retuned` (it was linked again), as the user who made the request (`schedule` for a schedule, `system` for the permanent link); see docs/DV.md "When the bridge node is unlinked". The node connect, disconnect and disconnect-all endpoints trigger them; links made outside nodespot do not.

Errors: `503 dv_unavailable` (no helper), `503 engine_down` (the engine does not answer), `409 not_available` (the mode is not implemented in this build), `409 mode_disabled`, `409 not_enabled` (digital modes are off), `409 busy` (a call is in progress, repeat with `force`), `409 apt_busy`, `409 not_supported`, `409 clock_unset`, `409 unexpected_deps`, `400 invalid_field` (never echoes a value), `422 unknown_target` (a YSF, P25, NXDN or M17 value that no host list knows), `422 bad_config`, `502 engine_error`, `502 login_failed` (entering BrandMeister: the master refused the login or did not answer within 12 s; the mode is left; the message says why), `502 key_mismatch`, `404 no_list`, `429 too_soon`.

### Removed in 2.0

The 1.x digital modes install, setup and network write endpoints, and their helper ops, are gone; the digital modes API moved to `/api/dv`. They answer `404` (or `405` where the path still exists for another method).

### Enable and disable

| Method | Path | Reply |
|---|---|---|
| GET | `/api/dv/status` | session | `200` DVStatus |
| GET | `/api/dv/job` | `200` `{job, log, at}`: state of the enable job (`running`, `failed`, `done` or empty) and the last 200 journal lines. Cheap, polled every 2 s while a job runs |
| POST | `/api/dv/enable` | `202` DVStatus with `job: "running"`. Installs the software AMBE vocoder (its package pulls in qemu-user-static as a dependency; on arm64 the service runs the package's own emulator binary), renders the engine config, stops the units of the previous third-party digital voice stack, removes the ones nodespot installed and starts `nodespot-dv`. `409` as above; `409 not_supported` on a 32-bit (armhf) board (hotspot and network node only: no software vocoder) and on unsupported releases (the status `supported` is false with a `reason` that says which) |
| POST | `/api/dv/disable` | `200` DVStatus: stops and disables `nodespot-dv`; settings stay |

```json
DVStatus = {
  "supported": true, "reason": "...",          // reason only when supported is false
  "md380Installed": true, "enabled": true, "active": true, "md380Active": true,
  "job": "running",                            // omitted when there is no job
  "legacyUnits": ["<old unit>.service"]      // units of the old bridge stack that still exist
}
```

### Setup (read only)

`GET /api/dv/setup` -> `{"bridgeNode": {node, owned, suggested, used, localNodes, rxPort, txPort, link:{mode, localNode, bridge, exclusive}, paused, name}, "files": [{"id": "rpt_conf", "present": true, "writable": true, "sha256": "...", "history": 2}, {"id": "modules_conf", ...}]}`. There are no setup writes any more: identity, credentials, modes, networks, BrandMeister and the engine's own files are not edited through nodespot in 2.0. `POST /api/dv/rollback` (and `/private-node/rollback`) undoes the last private node change: `200 {rolledBack, problems:[], steps:[]}`, `404 no_rollback`.

### Panel (snapshot, mode, tune, unlink, favorites)

| Method | Path | Body | Reply |
|---|---|---|---|
| GET | `/api/dv` | | `200` DVSnapshot (`installed`, `modes`, ...) |
| POST | `/api/dv/mode` | `{"mode":"LOOP\|BM\|TGIF\|DMR\|YSF\|P25\|NXDN\|M17","force"?}` | `200` `{mode, switched, confirmed, left?, snapshot}`. Switches the mode; the remembered tune of that mode is sent again, if there is one |
| POST | `/api/dv/tune` | `{"mode":"LOOP","tune":"9990","force"?}` | `200` as mode. DMR networks take a talkgroup, YSF a reflector id (or `host:port`), P25 and NXDN a talkgroup, M17 a reflector and module as `M17-XXX C` (designator `M17-` plus three upper-case letters or digits, one space, a module `A`-`Z`; the reflector is looked up in the M17 host list, `422 unknown_target` when it is not there). `LOOP` (the Echo test) has no tune: switch to it with `/api/dv/mode`; the old `9990` value is still accepted |
| POST | `/api/dv/unlink` | `{}` | `200` as mode. YSF and M17 `disconnect`, DMR networks `4000`, P25 and NXDN `9999` |
| GET | `/api/dv/favorites` | | `200` `[{id,mode,value,name,sort,pinned}]` |
| POST | `/api/dv/favorites` | `{mode,value,name}` | `201` favorite; `400 bad_request` |
| PUT | `/api/dv/favorites/{id}` | `{name?,sort?,pinned?}` | `200` favorite (`pinned` puts it on the dashboard overview, like the AllStar `pinned`; new favorites are not pinned); `404 not_found` |
| DELETE | `/api/dv/favorites/{id}` | | `204`; `404 not_found` |
| GET | `/api/dv/resume` | | `200` `{"resume":false,"lastMode":"BM","perMode":{...}}` |
| PUT | `/api/dv/resume` | `{"resume":true}` | `200` as GET; `400 bad_request` |

`LOOP` is the Echo test (docs/DV.md "Echo test"), a local audio test through the bridge node: it is always enabled and available, the snapshot's `bridge.tune` is empty while it runs, and its playback is a call from "Echo test" with no `dst`. The Digital modes setup page starts it with `POST /api/dv/mode` and stops it by switching back to the previous mode. A mode the engine does not implement answers `409 not_available` to mode and tune, and its `available` flag in the snapshot is `false`; their settings and favorites are kept. A mode switched off in the engine config answers `409 mode_disabled`.

```json
DVSnapshot = {
  "installed": true, "running": true, "configured": true,
  "bridge": {"mode": "BM", "tune": "91", "slot": 2, "muted": false, "source": "nodespot-dv", "updated": "2026-11-22T00:49:17Z"},   // source "none" while disabled
  "modes": [{"id": "LOOP", "enabled": true, "available": true, "unlink": "disconnect", "label": "Echo test"},
            {"id": "BM", "enabled": true, "available": false, "unlink": "4000", "label": "BrandMeister"}],
  "services": [{"unit": "nodespot-dv", "active": true}, {"unit": "<vocoder unit>", "active": true}],
  "vocoder": {"ok": true, "timeouts": 0},
  "engine": {"version": "2.0.0", "uptime": 3600},
  "bridgeNode": {"present": true, "node": "1999", "name": "Digital modes linked node"},
  "link": {"mode": "ondemand", "localNode": "1998", "linked": true, "paused": false, "exclusive": false},
  "caller": {"id": 7, "call": "N0CALL", "name": "...", "dmrId": 1234567, "tg": 9, "at": "2026-11-22T00:49:17", "...": "..."},
  "heard": [ /* the last 10 callers */ ]
}
```

SSE event `dv` carries the snapshot, sent only when it changed.

### Now Calling and the radioid.net user list

| Method | Path | Reply |
|---|---|---|
| GET | `/api/nowcalling` | `200` `{current: Call \| null, recent: [Call], calls?: [Call]}`. `calls` is present only while two calls run at once (one per slot of a DMR mode on a duplex hat), ordered by slot; `current` is the one that started last |
| GET | `/api/dv/userlist` | `200` `{enabled, entries, updated?, checked?, error?, busy?, size?}` |
| PUT | `/api/dv/userlist` | `{"enabled": bool}`; `200` the status. Turning it on with no list downloads it. Audited as `dv.userlist` |
| POST | `/api/dv/userlist/download` | `202` the status (the download runs in the background; poll the GET while `busy`). `409` `userlist_off` or `userlist_busy`. Audited as `dv.userlist.download` |

`Call` is `{id, kind: "allstar"\|"dmr"\|"ysf"\|"m17", via?, call?, first?, name?, city?, state?, country?, location?, dmrId?, node?, desc?, local?, network?, tg?, tgName?, slot?, private?, room?, start, end?, active}`; times are RFC 3339 UTC. Only one talker is `current` (the most recently keyed); `recent` holds the last finished calls, newest first, at most 5. The state is kept in memory on the server, so it survives a page reload but not a restart of nodespot. Sources: the keyed adjacent AllStar link (the bridge link excluded), and for the digital side the old bridge stack's logs: the BrandMeister log (`ODMR Begin Tx` and `End Tx` lines, 60 ms per frame, talker alias lines ignored) and the analog log (`Begin TX:` lines, also for YSF, where `call=` is the callsign). the previous stack calls count only while the bridge node is linked to a local node (a stale monitor state does not count as linked): while it is not linked, a talk in the logs is neither current nor recorded, a talk that started before the link came up is never shown (the logs are re-read on every poll), and a digital call that is active when the link drops ends at that moment and goes to `recent` like a finished call. With no end line, the bridge link's keyed state ends the call, 5 seconds after the link unkeys (a call whose link keys again within that time goes on; its end is the moment the link first unkeyed). AllStar calls use the AllStar node list only (`call`, `desc` and `location` of the keyed node; the radioid.net list is never consulted and `first`, `name`, `city`, `state` and `country` stay empty). For M17 calls `room` is the reflector and module (`M17-XXX C`) and there is no `tg` or `slot`. For DMR and YSF, name and place come from the radioid.net list (DMR by ID, YSF by callsign; M17 by callsign), then `DMRIds.dat` (callsign only), then the bare callsign. Callsigns, names and DMR IDs are for signed-in users only, never audited. `userlist_unavailable` (`503`) when the list is not available.

#### hamdb.org lookup

| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | `/api/dv/hamdb` | session | `200` `{enabled, cached, today, dailyMax, pausedUntil?}`; `503 hamdb_unavailable` |
| PUT | `/api/dv/hamdb` | session, CSRF | `{"enabled": bool}`; `200` the status. Audited as `dv.hamdb` |

Off by default (setting `hamdb.enabled`, kept in the database and so in backups). When on, a YSF, P25, NXDN or M17 caller (no DMR ID) whose callsign looks like an amateur callsign (3 to 10 letters and digits, at least one of each) and is not in the radioid.net list gets name and place from `https://api.hamdb.org/v1/<CALL>/json/nodespot` (the unversioned path only redirects). The lookup never blocks: a callsign not in the cache is queued, and the name appears on a later snapshot (`GET /api/dv/snapshot` callers have `name` and `place`; Now Calling calls get `first`, `name`, `city`, `state`, `country` and `source: "hamdb.org"`). AllStar calls are never looked up. Limits: one request in flight, at least 10 s apart, at most 100 in 24 hours (kept over a restart), a queue of 20 that drops the rest, 5 s timeout, redirects not followed. A 429 or 503 is waited out (`Retry-After`, else 30 s doubling with jitter, at most 1 h); 5 failures in a row pause requests for 1 h. Answers are cached in `hamdb-cache.json` in the data directory: found 30 days, not found 7 days, at most 5000 entries (oldest dropped). `User-Agent: nodespot/<version>` only.

The list is the CSV `https://radioid.net/static/user.csv` (header `RADIO_ID,CALLSIGN,FIRST_NAME,LAST_NAME,CITY,STATE,COUNTRY`), on by default, checked daily with `If-Modified-Since`/`ETag` (an unchanged list answers `304`). The file `user.csv` is kept in the data directory (atomic replace; a download with a wrong header, an error or more than 64 MB keeps the old file) with a compact index in memory (about 12 bytes per row, rows are read from the file on lookup). The switch is the setting `radioid.enabled`. `User-Agent: nodespot/<version>`.

SSE event `nowcalling` carries `{current, recent}` (also sent on connect), whenever it changes.

### Digital modes private bridge node

Design: docs/DV.md "Private node and USRP". Needs `X-nodespot: 1`.

| Method | Path | Body | Reply |
|---|---|---|---|
| PUT | `/api/dv/link` | `{"exclusive": bool}` | `200` `{exclusive}`; saves "Disconnect other links first" (`dv.link_exclusive`) |
| PUT | `/api/dv/private-node` | `{"node","rxPort","txPort","linkMode":"ondemand\|permanent","localNode","linkExclusive"?,"dryRun"?,"restart"?,"base"?}` | `200` plan (dry run) or result `{ok, steps:[...], rollback}`. Steps: `disconnect`, `asterisk_config`, `engine_config`, `asterisk_restart`, `engine_reload`, `health` |
| DELETE | `/api/dv/private-node` | optional `{"dryRun"?,"restart"?,"base"?}` | removes the bridge node nodespot added; same step list |
| GET | `/api/dv/audio` | session | `200` `{agcTx,agcRx,agcTargetDb,agcMaxGainDb,gainRxDb,gainTxDb}`: the audio settings (defaults `false,true,-22,18,0,0`) |
| PUT | `/api/dv/audio` | the same fields; one left out keeps its default. `agcTargetDb` -40..-6, `agcMaxGainDb` 0..30, gains -20..20 | `200` the settings, `applied`, `applyError?`; hot reload, no restart. `400 invalid_field` |
| GET | `/api/dv/meter` | session | `200` `{running, audio?:{targetDb, tx, rx}}`; `tx` is the node audio to the network, `rx` the network audio to the node. Each: `{agc, active, peakDb, rmsDb, outPeakDb, outRmsDb, last?:{speechDb, outSpeechDb, peakDb, outPeakDb, clipped, durationMs, verdict:"low"\|"ok"\|"high", agc, at}}`. Cached 400 ms |
| PUT | `/api/dv/private-node/name` | `{"name": string}` | `200` `{name}`; the default is "Digital modes linked node" (`dv.node_name`) |
| POST | `/api/dv/private-node/adopt` | `{}` | `200` `{adopted,node,chanUsrpWas}`: saves nodespot's record for a bridge node that already exists |
| POST | `/api/dv/private-node/rollback` | `{}` | `200` `{rolledBack,problems:[],steps:[]}`; `404 no_rollback` |

The rollback state is `{available, before?, ini?}`. The engine config is rendered by the helper (`dv-config`) and the engine re-reads it with a `reload` on its control socket; if the socket does not answer, the helper restarts the unit.

### Digital modes networks and identity

Design: docs/DV.md "BrandMeister". `X-nodespot: 1` on writes. The root helper (`dv-network`) writes `networks.json`, renders the engine config and the server then sends `reload` to the engine. The password is write-only: no reply, log line or audit entry carries it; the views say only `passwordSet`.

| Method | Path | Body | Reply |
|---|---|---|---|
| GET | `/api/dv/networks` | | `200` `{identity, modes:[NetView]}` in display order (`BM`, `TGIF`, `DMR`, `YSF`, `P25`, `NXDN`, `M17`) |
| GET | `/api/dv/networks/{mode}` | | `200` NetView; `404 not_found` for a mode without settings |
| PUT | `/api/dv/networks/{mode}` | any of `{"enabled","address","port","password","clearPassword","options":{}}` | `200` NetView plus `applied` and `applyError?`. `options`, when sent, replaces all options; an empty value drops a key. `port` 0 restores the default. A `password` of `""` keeps the stored one |
| GET | `/api/dv/identity` | | `200` `{callsign, dmrId, repeaterId?}` |
| PUT | `/api/dv/identity` | `{"callsign","dmrId","repeaterId"?}` | `200` the identity plus `applied`. An empty callsign and DMR ID clear it, which also disables the networks that need one. The panel sets `repeaterId` to DMR ID × 100 + the ESSID it shows, and omits it when the ESSID is empty. |

```json
NetView = {
  "mode": "BM", "label": "BrandMeister", "available": true, "enabled": true,
  "address": "3104.master.example.net", "port": 0, "defaultAddress": "", "passwordSet": true,
  "fields": {"address": true, "port": false, "password": true}, "needsIdentity": true, "help": "...",
  "options": [{"key": "client_version", "label": "Software description", "kind": "text", "default": "nodespot-dv", "advanced": true, "help": "..."}],
  "values": {"client_version": "nodespot-dv"},
  "login": "ok", "detail": ""               // engine login state of an enabled, available mode: off, pending, ok, failed, idle (BrandMeister while another mode is active: no session on purpose, shown as "Not in use")
}
```

Validation (`422 invalid_field`, the message names the field, never a value): callsign 3 to 8 letters and digits (stored upper case); DMR ID 7 digits (1000000 to 9999999); repeater ID 0 or 1000000 to 999999999; port 1 to 65535; address a host name or an IP address; password 1 to 64 printable characters without blanks; option keys only from the per-mode table (`dvpanel.NetOptions`) and values within the spec. `422 incomplete`: enabling a network needs its address (unless the mode has a `defaultAddress`), its password (not NXDN, which has none) and, for a DMR or NXDN network, the identity; NXDN also needs `options.nxdn_id` (an enable request without it is `422 incomplete`; saving with `options.nxdn_id` cleared while NXDN is enabled succeeds and turns NXDN off). `options` replaces all options of the mode: `{}` clears them all, an empty value drops that key. Text options carry an optional `maxLen`; bool options take `true` or `false`. `applied: false` with `applyError`: the settings are saved but the engine did not take them (digital modes off, or the engine refused the file).

`M17` is enable-only like `YSF` (`fields.address`, `fields.port` and `fields.password` false; an `address`, `port` or `password` in a `PUT` is `422 invalid_field`) and needs only the identity's callsign (the identity form still asks for the DMR ID). Its options are `can` (channel access number 0 to 15, default 0), `suffix` (up to 3 characters of letters, digits, `-`, `/` or `.`, appended to the callsign, for example `R`: the node is then `N0CALL R`), and the timers `ack_timeout_ms` (2000), `timeout_ms` (30000) and `rx_timeout_ms` (1500). The reflector and module are not settings: they come from the tune. An enable request is `422 incomplete` when the callsign plus the suffix does not fit the 9 characters of an M17 callsign; changing the identity to such a callsign keeps M17 off in the engine configuration. `BM` has the option `stay_logged_in` (bool, default false: BrandMeister logs in only while it is the active mode; `"true"` keeps the session in every mode; docs/DV.md "BrandMeister"). `BM` has `fields.port: false`: a `port` in `PUT /api/dv/networks/BM` is refused (`422 invalid_field`) and a port stored by an earlier version is dropped on load. `TGIF` has `fields.address` and `fields.port` false as well (its master comes from the DMR host list, else `tgif.network:62031`), no `options` or `slot` option (always timeslot 2, no RPTO): an `address`, `port`, `options.options` or `options.slot` in a `PUT` is refused (`422 invalid_field`) and the same values stored by an earlier version are dropped on load. `YSF` and `P25` are enable-only (`fields.address` and `fields.port` false, no `p25_id` option): an `address`, `port` or `options.p25_id` in a `PUT` is refused (`422 invalid_field`), and the same fields stored by an earlier version are dropped on load. The snapshot's `modes[]` gains `login` and `detail` (an enabled, available network's login state). `available` comes from the engine (`Status.networks[].available`); while the engine is down it falls back to the static list of native modes in the build (`LOOP`, `BM`, `TGIF`, `DMR`, `YSF`, `P25`, `NXDN`, `M17`). Audit: `dv.network` (mode and the names of the changed fields) and `dv.identity`.

### Digital modes host lists

| Method | Path | Reply |
|---|---|---|
| GET | `/api/dv/lists?mode=dmr\|ysf\|p25\|nxdn\|m17\|bm\|dmr-other` | `200` DVList `{"mode","items":[{"value","name","detail"?,"address","port","password"?}],"truncated"?,"etag"}`, `ETag` header, `304` on `If-None-Match`. `404 no_list` when the list is not downloaded yet. `mode=bm` is the BrandMeister masters of the DMR list (names `BM_<id>_<Country>`), sorted by id: `value` is the master host name, `name` the label (`3104 – United States`), `port` is 0 (BrandMeister has no port setting: the engine uses 54006). `mode=dmr-other` is the DMR list without the BrandMeister (`BM_`) and TGIF entries, in list order, one per host; `password` is the list's (shared) password for the master. `GET /api/dv/networks` gives DMR - Other a `defaultPassword` (`passw0rd`), used at login when no password is stored, so it can be enabled without one |
| POST | `/api/dv/lists/refresh` | starts a download now. `200` the list status; `429 too_soon`, `409 busy`, `409 not_enabled` |

nodespot downloads the five lists itself, once a day, only while digital modes are enabled. `value` is what a pick writes: the master address (dmr), the 5-digit reflector id (ysf), the TG (p25, nxdn) or the reflector designator `M17-XXX` (m17; `name` is the same, `address` and `port` the reflector's, `detail` is empty). The M17 list has no modules: the tune is `value` plus a space and the module the operator picks, for example `M17-XXX C`. Favorites (`POST /api/dv/favorites`) take the same value for `mode` `M17`, module included.

### Favorites activity scan

`FavStats = {"enabled": bool, "rate": int, "effRate": int, "backoff": bool, "retryAt": RFC3339 | null, "backoffReason": "rate-limit" | "service-error" | "network-error" | "", "updated": RFC3339 | null, "checking": "<node>" | "", "next": "<node>" | "", "nextAt": RFC3339 | null, "checked": int, "total": int, "checkedAt": {"<node>": RFC3339}, "stats": {"<node>": Activity}, "removed": ["<node>"]}` (`removed` is always `[]` in the snapshot; `checking` is the node being requested now (kept for compatibility), `next` the node that will be requested next (same ordering as the poller; `""` when off, nobody is watching, nothing is eligible or all are in their skip period), `nextAt` when the next request is due, `total` the eligible favorites, `checked` how many have an answer in the current pass, `checkedAt` each node's last attempt including offline ones; `updated` is kept for compatibility) with `Activity = {"rxPct": int | null, "linkCnt": int, "active": bool, "webTx": bool, "keyed": bool, "txAvg": int, "lastSeen": RFC3339}`. See `docs/FAVSCAN.md`.

One server-side poller queries `https://stats.allstarlink.org/api/stats/<node>` (base URL: `[favstats] url`) for each distinct favorite in 2000..999999 (regular node numbers; EchoLink numbers 3000000..3999999 and private numbers below 2000 are skipped and show no values) that is not one of this machine's nodes, round robin, one request at a time. It runs only while the scan is on and at least one logged-in SSE client is connected; values are kept 10 minutes after the last viewer leaves. Requests are evenly paced, one every 60/rate seconds from the first one (`[favstats] rate`, default 20 per minute = one every 3 s, at most 25; never closer than 3 s) and paused with exponential backoff (15 s up to 5 min, `Retry-After` honored) after HTTP 429 or an error. The rate is adaptive: each 429 halves the rate in use (`effRate`, not below 3 per minute) and every 20 consecutive successful requests raise it by 1 per minute, up to `rate`. A 429 never replaces or clears a node's values. Nodes never queried go first, then the one queried longest ago. `retryAt` is when the current backoff ends (`null` otherwise). `[favstats] log = true` logs one line per request (node, status, duration, rate, gap, Retry-After) and each rate change to the journal. `rxPct` is `round(100*totaltxtime/apprptuptime)` and is `null` unless uptime is over 60 s and TX time over 10 s. `keyed` is derived from changes of `totalkeyups` / `totaltxtime` between polls (the API's own `keyed` flag is only used for the first sample); counter resets and implausible jumps count as no activity. `txAvg` is a moving average of the recent TX share. `active` / `webTx` are the node's own `Status == "Active"` and `access_webtransceiver`. `backoff` is true while polling is paused and `backoffReason` says why (`rate-limit` = HTTP 429, `service-error` = HTTP 5xx, `network-error` = timeout or connection error; `""` otherwise); `updated` is the time of the last successful poll. Only the fields above are read from the response; it is never stored, logged or forwarded.

## Server-Sent Events: `GET /api/events`

Every `/api/` response carries `X-nodespot-Instance`, a random id generated when the server process starts (also sent as `hello.instance`); the UI compares it to detect that the panel restarted.

Requires a session. Each message has an `event:` name and a JSON `data:` line. On connect the server sends `hello`, then a full state; afterwards only changes.

| event | data |
|---|---|
| `hello` | `{"user": User, "version": str, "instance": str, "settings": Settings}` |
| `settings` | `Settings`: the app settings changed (for now, hidden modes) |
| `nodes` | `[NodeStatus]`: full state (sent on connect and after AMI reconnects) |
| `node` | `NodeStatus`: one node changed |
| `system` | `System` (including `updateAvailable` / `updateVersion`) |
| `updates` | Admin clients only: `{"nodespot": bool, "nodespotVersion": str, "os": n, "security": n, "reboot": bool}`: counts for the header badge, never package names. Sent on connect and whenever they change. |
| `favorites` | `[Favorite]`: favorites changed (any client) |
| `nowcalling` | `{current, recent}`: the Now Calling strip (see "Now Calling and the radioid.net user list"); sent on connect and when it changes |
| `schedules` | `Snapshot` (see Schedules): sent after every change (create, edit, delete, switch, pause) and after each executed event. Not part of the initial state: fetch `GET /api/schedules` after login. |
| `favstats` | `FavStats` with only the changed nodes in `stats` and, in `removed`, the nodes whose values were just cleared (offline, no data, 404, no longer a favorite; clients delete them and show an empty row): sent when a request starts (`checking` set, `next` moved on) and when it ends, and whenever the favorites change the `next` node (`checking` cleared, the node's `checkedAt` and the progress updated; `stats` only if its values changed), and when the scan is switched on or off (then `enabled` says which; off clears all values). `checkedAt` also carries only the changed nodes. Clients merge it into the snapshot. |

The server sends a comment line (`: ping`) every 15 s. While at least one client is connected the server polls node status about once per second; otherwise it slows down.

## Configuration file

`/etc/nodespot/nodespot.conf`, Asterisk-style INI (parsed with `internal/astconf`):

```ini
[server]
; ":PORT" or "ADDR:PORT"; the default port is 8080
listen = :8080
datadir = /var/lib/nodespot

[ami]
; "auto" reads the first user from /etc/asterisk/manager.conf
host = 127.0.0.1
port = 5038
username = auto
secret = auto

[nodelist]
url = https://allmondb.allstarlink.org/
refresh = 24h

[helper]
; unix socket of the privileged helper (nodespot-helper.socket)
socket = /run/nodespot/helper.sock

[favstats]
; favorites activity scan: base URL of the stats API and requests per minute (1..25, default 20), and whether to log each request
;url = https://stats.allstarlink.org
;rate = 20
;log = false

[updates]
; base URL of the apt repository; <url>/latest.json = {"version","notes","date"}
; (empty disables release notes)
; optional override; the built-in default is https://w1jar.github.io/nodespot
;url = https://w1jar.github.io/nodespot
```

### Helper protocol (internal)

`nodespot-helper` listens on the socket (mode 0660, group `nodespot`) and also checks the peer uid (`SO_PEERCRED`: root or user `nodespot`). One JSON request per connection, one JSON response; operations are fixed and take no arguments: `update-status`, `update-check`, `update-apply` (`update-status` runs only `dpkg-query` and `systemctl show`, and reads the journal only while the job runs or once per finished job; `update-check` is kept for older servers and is the same as `update-status`, it no longer runs apt; `candidate` and `upgradable` are always empty/false; reply: `{"installed","candidate","upgradable","job","jobLog"}`) and `update-dev` (the only op of this group with an argument: `{"op":"update-dev","dev":{"commit":"<7-40 lowercase hex>"}}`; the `dev` field is accepted by this op only and nothing else of the request reaches a command line. The helper reads `[updates] url` from `nodespot.conf`, downloads `dev/index.json` and `dev/index.json.sig` over HTTPS (256 KB cap), verifies the detached signature with `gpgv --keyring /usr/share/keyrings/nodespot-archive-keyring.gpg`, picks the build whose commit starts with the given hex (unique prefix) and the deb of `dpkg --print-architecture`, requires a version of the form `X.Y.Z~dev.N.g<sha>` that `dpkg --compare-versions` finds newer than the installed one, downloads the deb over HTTPS (64 MB cap, size and sha256 must match the index) into the root-only directory `/var/cache/nodespot-helper/dev` (old `.deb` files removed first), checks `dpkg-deb -f` Package and Version, and starts the transient unit `nodespot-upgrade` running `apt-get install -y -q --no-install-recommends ... "$1"` with the deb path as `$1`; same busy rule as `update-apply`; reply like `update-apply`; the call timeout is 10 minutes) and `firewall-status`, `firewall-open` (reply: `{"present","running","serviceEnabled","port","portOpen","open"}`). The firewall operations take no arguments either: the helper reads the web port itself from `[server] listen` in `/etc/nodespot/nodespot.conf` (an invalid port is an error and nothing is changed). `firewall-status` queries the runtime and then the permanent configuration: `serviceEnabled` is the packaged `nodespot` firewalld service (TCP 8080, queried only when the port is 8080), `portOpen` is `<port>/tcp`, and `open` is true if either is. `firewall-open` adds the service for 8080 and `--add-port=<port>/tcp` for any other port, permanently, and reloads. Failures reply `{"error": "..."}`.

System update operations (fixed apt/systemd commands, no arguments and no package names from the web process): `os-check` (`apt-get -q update`, then `apt-get -q -s upgrade`, both `LC_ALL=C`, noninteractive; reply `OSStatus`: `packages`, `keptBack`, `rebootRequired`, `rebootPkgs`, `job`, `jobLog`, and `warnings` when only the vocoder repository failed to refresh; a held lock answers `apt is busy`), `os-status` (no apt), `os-apply` (transient unit `nodespot-osupgrade`), `reboot` (`systemctl --no-block reboot`) and `nodespot-restart` (`systemctl --no-block restart nodespot.service`). `os-check`, `os-apply`, `reboot`, the nodespot update and the channel switch are refused while an apt job runs.

System tab operations (typed, validated arguments in the request's `sys` object; always an argv vector, never a shell): `host-status` (`hostnamectl --json=short`, with a fallback to the kernel hostname, `/etc/hostname` and `/etc/os-release`; `timedatectl show`), `host-set-hostname` (`hostnamectl set-hostname <label>`), `host-set-timezone` (checked against `timedatectl list-timezones`, then `timedatectl set-timezone <zone>`), `host-set-ntp` (`timedatectl set-ntp true|false`), `host-timezones`, `host-poweroff` (`systemctl --no-block poweroff`), `logs-read` (`journalctl -u <allowlisted unit> -n <50..1000> --no-pager -o short-iso`, optional `--since`/`-b`), `services-status` (`systemctl show` for the fixed unit list) and `net-status` (`ip -j addr`, `ip -j route`, `ip -j -6 route`, DNS from `/etc/resolv.conf` or `resolvectl status`). WiFi (1.3.4, `wifi` request object, NetworkManager through `nmcli`): `wifi-status`, `wifi-scan`, `wifi-list`, `wifi-connect` (the password travels in the request, is written to a 0600 keyfile and never appears in argv or logs), `wifi-forget`, `wifi-priority` and `wifi-hotspot-set`. The helper binary also has a root-only subcommand, `nodespot-helper wifi-watchdog`, run by `nodespot-wifi-watchdog.timer` every 30 seconds; it starts and stops the setup hotspot and needs no running web server. Each one is one Go file per feature (`internal/helper/sys_*.go`) registered with `registerSysOp`.

ASL services and web port (`sys_svc.go`, `sys_webport.go`): `svc-status` (`systemctl show` for the fixed units, `ss -ltnH`, `firewall-cmd`), `svc-set` (`sys.svcScope` in `cockpit|apache|allmon3`, `sys.svcAction` in `enable|disable`, `sys.svcFirewall`; `systemctl disable --now` / `enable --now` / `stop` on the units of `svcScopes`; the units turned off are recorded in `/var/lib/nodespot/disabled-units`, one per line; errors `nodespot is using port 80`, `the service is not installed`), `web-port-status` and `web-port-set` (`sys.webPortAction` in `move|back|confirm`; state in `/var/lib/nodespot-webport`, the drop-in in `/etc/systemd/system/nodespot.service.d/port80.conf`; errors `port 80 is in use by another program`, `cannot check port 80 (ss is not available)`, `nodespot already uses port 80`, `nodespot is not on port 80`). The revert timer is a transient unit `nodespot-webport-guard` (`systemd-run --on-active=60s`) that runs `nodespot-helper web-port-guard` (root only, not a socket op): it moves nodespot back unless the move was confirmed. `postrm.sh` re-enables only the units in the record on `apt purge` (lines not on the allowlist are ignored) and removes `port80.conf`.

Diagnostics bundle (`diag-collect`, streaming, `internal/helper/sys_diag.go`): the request carries a `diag` object (`maskIdentity`, `version`, `report` and `audit` text built by the web process, `secrets` it knows, `callsigns` of the local nodes; any other op with a `diag` field is rejected). The request may be up to 4 MiB, like the config ops. The helper reads the config files itself (top-level `/etc/asterisk` files, `nodespot.conf`, Allmon3 `*.ini`, the digital modes files of the backup; regular files only, never a symlink, no key, certificate, database or session file), collects versions (`asterisk -V`, `uname -srm`, `dpkg-query -W`), system (`uptime`, `free -m`, `df -hP`), services (`systemctl show`, `ss -tulnH`), the network summary and the journal of the allowlisted units, redacts every file (secret keys, `register =>` passwords, PEM blocks, secrets found in the configs removed as literals everywhere, own identity when asked), builds the tarball in a private directory under `/run` or `/var/tmp`, and answers with a gzip stream, or one `{"error"}` JSON line before it (`a diagnostics bundle is already being built` maps to `diag_busy`). The temp directory is removed when the stream ends or the client disconnects.

Digital modes operations (`dv-status`, `dv-enable`, `dv-disable`, `dv-job`, `dv-config`, `dv-private`, `dv-restart`, `dv-restore-discard`; docs/DV.md): `dv-enable` runs the fixed script in the transient unit `nodespot-dv-enable` (apt install of the software AMBE vocoder, its qemu-user-static dependency, stop of the previous stack's units, start of `nodespot-dv`); `dv-job` reads its state and the last 200 journal lines; `dv-config` renders `/var/lib/nodespot-dv/config.json`; `dv-private` takes a `dv` request object (`get`, `set` or `clear` of the private node record) and is rejected on every other op; `dv-restart` restarts `nodespot-dv` when its control socket does not answer; `dv-restore-discard` deletes the settings a backup restore saved. The step helper accepts `dv-step` (and the older argv name for it).


SA818 serial port operations (`sys_sa818serial.go`): `sa818-serial-check` (takes `sys.sa818Probe`, which sends one `AT+DMOCONNECT` only when the port is ready) and `sa818-serial-prepare` (no arguments; raspi-config, then the boot files with `.nodespot-orig` copies; Raspberry Pi only).

Backup operations: `backup-info` (plain request/response: `{parts:[{id,present,size}],sa818}`), `backup-create` and `backup-restore` (streaming). `backup-create` takes `backup:{history,allmon3,sounds,dv}` and answers with one JSON line, the header (`arch`, `asl3Version`, `asteriskVersion`, `osId`, `osCodename`, `osName`, `channel`, `nodes`, `packages`, `parts`, `missingStock`, `skipped`, `entries` with per-file type, size and sha256), followed by a plain tar stream of the system files and EOF; an error before the header is an `{"error"}` line, a later failure cuts the stream short. `backup-restore` takes `restore:{dryRun,deleteMissing}` and is followed on the same connection by the gzip archive; the client half-closes after the last byte and reads one JSON result (`ok`, `files`, `steps`, node versions and Debian release, `sa818Port`/`sa818PortPresent`, `dvLegacySettings`). The helper re-validates the archive as root, classifies conffiles with `dpkg-query` (never a shell), writes to fixed destinations only (including `/etc/nodespot/nodespot.conf`, since the server cannot write there), and undoes config changes if a step fails. Streaming requests may take up to 20 minutes; the helper stays alive while one runs.

Terminal operations (`terminal.open`, `terminal.attach`, `terminal.list`, `terminal.end`; a typed `terminal: {rows?, cols?, owner?, id?, ack?}` object, rejected on every other op; sizes 1..500, default 24x80; nothing else is accepted, so no client string reaches the command line or the environment). `terminal.open` generates a 16 hex id, runs `systemd-run --unit=nodespot-term-<id> --service-type=exec --collect -- nodespot-helper term-host ...` (the session unit; `term-host` owns the PTY and runs `/bin/login -p`, see docs/DESIGN.md), waits for its root-only socket `/run/nodespot/term/<id>.sock`, and answers `{"ok":true,"id":...}`; `terminal.attach` does the same for an existing detached session (the owner must match). After the reply the same connection becomes a raw framed stream: type byte, 2-byte big-endian length, payload. Type 0 is data (both directions), 1 resize (client to helper), 2 the Linux user name (helper to client), 3 end (client to helper: end the session for good; helper to client: the session is over). Closing the connection without an end frame only detaches the session. `terminal.end` runs `systemctl stop nodespot-term-<id>`; `terminal.list` returns the live sessions and the unacknowledged ended records. When the helper starts it adopts sessions whose socket answers and stops units without one. The unprivileged web server only relays these frames to and from the WebSocket; it never sees a password prompt as anything but bytes.
