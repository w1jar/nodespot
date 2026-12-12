# ASL scan links to favorites

**Status: Removed** in 1.6.6, by the maintainer's decision. It shipped in 1.6.2 through 1.6.5.

## What it was

Every AllStar favorite showed a live dot: red while that node was keyed, pale green while it was
quiet, grey when nodespot was not watching it. The operator could see at a glance which favorite
nodes had traffic without linking to them.

## How it worked

- For each favorite, nodespot kept a **scan link**: an ordinary IAX2 link from our node to the
  favorite that never keyed and whose audio was dropped unread. It worked like app_rpt's local
  monitor (`ilink 8`). The far node saw a normal link and streamed its traffic to us whenever it
  carried any. We read only the key state.
- Every AllStar favorite was scanned while AllStar was the active mode, and only the pinned ones
  while it ran in the background. Nothing was scanned while AllStar was stopped. Nodes on the
  "Never scan these nodes" list (`scan_skip`), such as parrots, were skipped, and so was the node
  we were linked to.
- Scan links were not reported in our link list or to stats.allstarlink.org, so they never showed
  as our node's links.
- A node that ended a scan link itself was not dialed again until the mode restarted or its
  favorite was edited. A refused or unknown node waited 10 minutes before the next dial.
- When the operator left a favorite (Disconnect, or a link to another node), the call was not
  hung up. It was handed back to the scan link without redialing, because some nodes refuse a
  node that has just left them. Linking to a scanned favorite took over its scan link's call,
  even mid-transmission.
- Code: `internal/native/mode/allstar/scan.go` (link management) and `scan_test.go`. The hooks in
  `allstar.go` were `holdScan`, `leaving`, `takeScan`, `handOver`, `rescan` and `scanUnlinked`.
  Plumbing went through `mode.Scanner` and `mode.ScanNode`, `Status.Scan`, the node control op
  `scan` (`internal/native/node/scan.go`) and `internal/api/scan.go`, which pushed the favorites
  to the node. The UI side was `scanDot` in `web/src/lib/dashboard.ts`.
- Before 1.6.2, the favorites showed activity from a periodic poll of stats.allstarlink.org
  (`internal/favstats`, the "favorites activity scan"). Scan links replaced it in 1.6.2.

## Why it was removed

In the maintainer's words: *"It's one thing to scrape a public page for websocket and another is
to ask private node owners to bear the expense for our users convenience."*

- A scan link is a monitor link, and a monitor link carries the far node's full audio. The far
  node sends all of it whether or not we listen. Every favorite a nodespot user pins makes some
  node owner stream audio to that user all day, and all of that audio is thrown away.
- Most AllStar nodes are private, home-run nodes on home internet connections. A node owner would
  see a steady rise in traffic from links that never talk, caused only by our users wanting a
  status dot. That goes against the spirit of the Monitor function, which is meant for someone who
  actually listens.
- The alternative, going back to a "once in a while" poll of stats.allstarlink.org, was not
  wanted either. The maintainer chose to drop remote activity dots for AllStar entirely.

## What replaced it

The dots now show only our own node's state, for every favorite and pin in every mode:

- grey: not connected
- green: connected
- red: a call is coming through our node on it

See the 1.6.6 CHANGELOG entry.

The saved `scan_skip` setting is accepted and ignored, and dropped the next time the ASL settings
are saved. Disconnect hangs up the far node again, as before 1.6.2.

## Where the code is

The removal commit on branch `try/scrap-remote-dots` (1.6.6) took the code out of the source tree.
The full feature lives in git history:

- First commit: `66b501c` "AllStar scan links to favorites; register and report only while
  AllStar runs". It also removed `internal/favstats`.
- Follow-up commits: `286f7bb`, `14fea45`, `b52de47`, `82ec418`, `8d7a6d3`, `15b78e1`,
  `8fc1a20`, `6faf8b2`, `26227f2`. Later ones are in the 1.6.3 to 1.6.5 releases.
- Merged to `main` with PR #66 (`try/asl-scan`, merge commit `5b25806`), released in v1.6.2.
- Last state before the removal: `main` at `63b0d48` (1.6.5).

To look at it, run `git show 63b0d48:internal/native/mode/allstar/scan.go`. To get the pre-1.6.2
stats poll back, start from `git show 66b501c^:internal/favstats/`.

Unrelated to the scan links, and kept: registering with AllStarLink only while AllStar runs, the
"Keep ASL registration active" option and the refused-link banner.
