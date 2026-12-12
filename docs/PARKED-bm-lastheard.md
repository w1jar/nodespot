# BrandMeister last-heard dots for favorites

**Status: Parked** in 1.6.6, by the maintainer's decision. It shipped in 1.6.3 through 1.6.5. The
code is out of the tree but can come back. Nothing about it was wrong. It was set aside so that
the favorite dots work the same way in every mode now that the ASL scan links are gone (see
[REMOVED-asl-scan.md](REMOVED-asl-scan.md)).

## What it was

A BrandMeister favorite's dot turned red while a call was in progress on that talkgroup anywhere
on the BrandMeister network, even when our node was not linked to it. A followed, quiet talkgroup
showed a pale green dot. The operator could see which talkgroups were busy before tuning to one.

## How it worked

- `internal/bmlh` followed BrandMeister's public last-heard feed, the one the
  brandmeister.network "Last Heard" page uses. The feed is Socket.IO (Engine.IO 4) over a
  websocket at `wss://api.brandmeister.network/lh/?EIO=4&transport=websocket`.
- After the open packet the client joined one room per favorite talkgroup
  (`42["join","dst_<TG>"]`), the same way the page does with its "Destination ID equal" filter.
  It never joined the room `everything`, which carries the whole network at about 15 calls a
  second.
- The server then sent `42["mqtt",{"topic":"LH","payload":"<json>"}]` for each call in a joined
  room. The payload's `Event` field is `Session-Start`, then `Session-Update` every 2 to 3 s, then
  `Session-Stop`.
  - A call with no update for 15 s expired, so a lost Stop could not keep a dot red.
  - `LH-Startup`, which replays recent calls on join, was ignored.
  - The client answered the server's pings ("2") with "3" every 25 s.
- The feed was read-only: it sent BrandMeister nothing but the room joins.
- `internal/api/bmlh.go` ran the feed only while BrandMeister was running (active, on a Split slot
  or in the background) and at least one BrandMeister favorite existed.
  - It followed the favorite talkgroups, except 8, 9, 4000 and 9990.
  - It re-evaluated on every change of the favorites and the node status.
  - It sent the browsers the SSE event `bmactive` `{followed: [TG…], tgs: [TG…]}`, with every
    followed talkgroup and the busy ones.
- The UI side was `bmDot` in `web/src/lib/dashboard.ts`, `app.bm` in `store.svelte.ts` and the
  `BMLive` type. It ran a four-state dot:
  - linked: green
  - busy: pulsing red
  - followed and quiet: pale green
  - not followed: grey

## Why it is parked

- The maintainer removed the ASL scan links (they made private node owners carry the bandwidth
  for our status dots) and wanted one simple dot rule for every mode. With AllStar losing its
  remote activity dot, BrandMeister keeping one would have made the modes inconsistent.
- Bandwidth was not the concern here. The feed costs BrandMeister very little, since only the
  favorite talkgroups' rooms are joined. It still depends on an undocumented public feed that
  could change at any time.
- The TGIF equivalent was researched and not built. TGIF's feed
  (`wss://tgif.network/socket.io/`) has no rooms and pushes every call on the network, about
  3.5 messages/s, or roughly 1.5–2 KB/s and 150–200 MB/day if connected all day. The research is
  in `docs/PLAN-tgif-lastheard.md` on branch `try/tgif-lastheard` (`49216d2`).

## Bringing it back

- If it comes back, it should probably cover every DMR network that offers a feed (BrandMeister
  and possibly TGIF), and maybe only while a dashboard is visible.
- The dot would then need a fourth state again ("busy on the network, not through our node"),
  which the 1.6.6 dot rule (grey / green / red, our node only) leaves out on purpose.

## Where the code is

The removal commit on branch `try/scrap-remote-dots` (1.6.6) took the code out of the source tree.
The full feature lives in git history:

- Commits: `a34d606` "BrandMeister favorites: red dot while a talkgroup is busy", `0e5fe56` (also
  while BrandMeister runs in the background) and `59898af` (four-state dot).
- Branch `try/bm-lastheard`, merged to `main` with PR #67 (merge commit `130ea96`), released in
  v1.6.3.
- Last state before the parking: `main` at `63b0d48` (1.6.5). Files:
  - `internal/bmlh/bmlh.go` and `bmlh_test.go`
  - `internal/api/bmlh.go` and `bmlh_internal_test.go`
  - the hooks in `internal/api/server.go`, `sse.go` and `node_watch.go`
  - `bmDot` and the `bmactive` listener in `web/src`

To restore it, start from `git show 63b0d48:internal/bmlh/bmlh.go` and
`git show 63b0d48:internal/api/bmlh.go`.

The BrandMeister card, the statics and the keep-statics code in `internal/native/node/bm*.go`
are a different feature, and they stay.
