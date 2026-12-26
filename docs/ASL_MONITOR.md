# AllStar monitored nodes

Since 1.8.12. The AllStar mode can listen to up to 3 nodes while nothing is linked, as a DMR login does
to its static talkgroups ([DMR_STATICS.md](DMR_STATICS.md)). Code: `internal/native/mode/allstar/monitor.go`.

## Settings (AllStar)

| Setting | Key | Default |
|---|---|---|
| Monitor nodes | `monitor_nodes` | none; at most 3 node numbers |
| Call hang (s) | `call_hang` | 10; 0 to 300, 0 is listen only |
| Tune hold (min) | `tune_hold` | 15; 0 to 1440, 0 is no limit |

## What happens

- **Nothing linked.** Every monitored node has a link that only receives. One call plays at a time: the
  first with a voice wins, and the others are not heard until it ends (or is silent for 5 s while keyed).
  Monitored nodes never hear each other or us.
- **After a call** with at least 0.2 s of speech, the call hang starts: only that node plays, and a keyup
  (radio or browser) connects to it. Its call goes on as the link, without a new one, and the audio from
  the keyup on is sent. The other nodes are silent.
- **A keyup with no call hang** goes nowhere, also with only one monitored node (unlike DMR's only
  static): a keyup never opens a link nobody asked for. This is decided when the transmission starts, so
  a hang that starts meanwhile does not connect it in mid-sentence.
- **Back to monitoring:** Disconnect, `*4000#`, or the tune hold with no voice from either side. The tune
  hold ends only links to monitored nodes; a link to any other node stays until it is disconnected.

## "Not linked, last node"

When a transmission on an analog radio went nowhere, the node says "Not linked, last node 2 0 0 1": the
last one with a call in the past 15 minutes. When the sentence has been sent, that node's call hang
starts again, so the next keyup within it connects. It is offered once per call heard; after that, or
with nothing heard, the node says "Not linked, transmission was not sent". With the call hang at 0 the
number is said but a keyup does not connect. DMR modes do the same with "last talkgroup". A sentence that
is cut by a call offers nothing.

## Rules that must hold

- A monitor's link never transmits. `monitor.go` never keys or sends; a call becomes the link only by
  being taken over (`takeMonitor`), and goes back unkeyed (`giveBack`).
- The audio kept while a keyup connects goes to the node it was keyed for or is dropped.

## Fair to the other owners

Each monitored node streams its audio to us, which is why the scan links were removed
([REMOVED-asl-scan.md](REMOVED-asl-scan.md)). Hence:

- only nodes the operator lists, at most 3;
- a monitor hangs up after 2 minutes in which nobody could hear it (another node linked, or AllStar in
  the background), and comes back when it can be heard;
- status reports to AllStarLink list them as `R` (monitor) links;
- a node that ends the link is not called again until AllStar restarts or the operator connects to it. One
  that refuses, or hangs up within 15 s, is left alone for 10 minutes. A lost connection is retried with
  the usual growing delay.

## Known limits

- Monitors call from a free UDP port, also when an IAX2 port is set: that port is the node's own link's.
- With voice announcements off, the last node is not said and its hang is not offered.
- Schedules and DTMF codes for monitors do not exist yet.
