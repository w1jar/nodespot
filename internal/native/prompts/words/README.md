# Spoken words

The node says where it is linked ("linked to talkgroup 9 1", "linked to
reflector 1 2 3 4 5", "linked to node 1 9 9 7", "unlinked") by joining these
short word clips. They were generated the same way as the mode clips in `..`:
Kokoro (kokoro-onnx), voice `af_heart` (Apache-2.0 licensed weights), speed
0.92, American English, at 8 kHz, signed 16-bit little-endian, mono, raw PCM
with no header. Each has about 20 ms of silence at both ends and a whole
number of 20 ms frames, and the same speech level as the mode clips.

| Files | Word |
| --- | --- |
| `linked_to.pcm` | "linked to" |
| `unlinked.pcm` | "unlinked" |
| `talkgroup.pcm` | "talkgroup" (DMR networks and P25) |
| `reflector.pcm` | "reflector" (YSF, NXDN and M17) |
| `node.pcm` | "node" (ASL and EchoLink) |
| `module.pcm` | "module" (M17) |
| `not_linked.pcm` | "Not linked, transmission was not sent" (a whole sentence, said after a transmission that went nowhere) |
| `not_linked_last.pcm` | "Not linked, last" (before "node 2 0 0 1" or "talkgroup 9 1") |
| `0.pcm` to `9.pcm` | the digits |
| `a.pcm` to `z.pcm` | the letters (M17 reflector names and modules) |

That is 44 files. The word "M17" is not here: it is the mode clip `../m17.pcm`
with its leading silence trimmed.

## How they are combined

A phrase is a list of words, joined with a pause between them (counting the
silence the clips already carry): 150 ms after "linked to"; 60 ms between
"talkgroup", "reflector" or "node" and the digits, and between digits; 100 ms
before "module" and before the module letter; none after "M17". When a mode
switch also says the mode's name, a 300 ms pause follows the name. For
example, M17 reflector `M17-XXX` module B is "linked to", "reflector", "M17",
"X", "X", "X", "module", "B".

## Replacing a word

Put a file of the same name in `/etc/nodespot/prompts/words/` on the node, for
example `/etc/nodespot/prompts/words/node.pcm`. It must be raw s16le, 8000 Hz,
mono. Convert any recording with:

    ffmpeg -i say-node.wav -f s16le -ar 8000 -ac 1 /etc/nodespot/prompts/words/node.pcm

A file that is missing, empty or unreadable is ignored (the unreadable case is
logged) and the built-in word is used. The node reads the file each time it
speaks, so no restart is needed. To say "M17" differently, replace
`/etc/nodespot/prompts/m17.pcm`. To change the built-in words, replace the
files in this directory and rebuild.
