# Spoken mode clips

After the node switches modes it can say the new mode's name on the air. The
clips here are what it says. They were generated with Kokoro (kokoro-onnx),
voice `af_heart` (Apache-2.0 licensed weights), at 8 kHz, signed 16-bit
little-endian, mono, raw PCM with no header.

| File | Mode |
| --- | --- |
| `brandmeister.pcm` | BrandMeister (`bm`) |
| `tgif.pcm` | TGIF (`tgif`) |
| `beacon.pcm` | Beacon (`beacon`) |
| `dmrplus.pcm` | DMR+ and other Homebrew masters (`dmr`) |
| `ysf.pcm` | YSF (`ysf`) |
| `nxdn.pcm` | NXDN (`nxdn`) |
| `p25.pcm` | P25 (`p25`) |
| `m17.pcm` | M17 (`m17`) |
| `allstar.pcm` | ASL (`allstar`) |
| `echolink.pcm` | EchoLink (`echolink`) |
| `parrot.pcm` | Parrot (`echotest`) |

## Replacing a clip

Put a file of the same name in `/etc/nodespot/prompts/` on the node, for
example `/etc/nodespot/prompts/tgif.pcm`. It must be raw s16le, 8000 Hz,
mono. Convert any recording with:

    ffmpeg -i say-tgif.wav -f s16le -ar 8000 -ac 1 /etc/nodespot/prompts/tgif.pcm

A file that is missing, empty or unreadable is ignored (the unreadable case is
logged) and the built-in clip is used. The audio is padded with silence or
trimmed to whole 20 ms frames. The node reads the file each time it plays, so
no restart is needed. To change the built-in clips, replace the files in this
directory and rebuild.

## Link announcements

The words that say where the node is linked ("linked to talkgroup 9 1",
"unlinked") are in `words/`; see `words/README.md`. They are replaced the same
way, in `/etc/nodespot/prompts/words/`.
