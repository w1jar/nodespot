# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-13 (v1.6.11 promoted; branding proposals).

## Releases

- Latest release: v1.6.11 (tagged on 6ccde11, PR #75; promoted to stable by the owner; it includes 1.6.9 and 1.6.10, never promoted on their own). Next release: 1.7.0 (owner). The mistyped tag v.1.6.11 (same commit) can be deleted by the owner.

## In progress

- 1.7.0 (owner chose 1.7.0) PR #76 on try/new-logo MERGED 2026-12-13 as 8b51824 (head e362947), owner tested all OK; owner tagged v1.7.0, then deleted the tag/release to refresh docs. PR #77 (try/docs-1.7.0, 8f1311e, CI ok): manual screenshots + PDF rebuilt, Parrot picture = tile with Codec, MANUAL version line 1.4.0 -> 1.7.0. #77 merged as 0cb30b6. v1.7.0 tagged by owner.
- 1.7.1 in progress on try/connect-button (6cd8e786): tile's Tune button renamed Connect with the plug icon (same as dialog rows), dialog title "Connect <mode>", docs + manual screenshots/PDF regenerated. No PR yet; awaiting owner test. new logo = round-two concept 1 (hotspot with stub antenna) recoloured blue (#0ea5e9). Favicon: mark on the blue tile; header, login and setup: tile-less mark in the accent colour (Logo.svelte), name in plain text next to it; header page-name baseline fix (phones) and nav underline lifted off the border. bfa4afa: the post-reload "Tap to resume listening" offer removed; focus ring 1.5 px; drag handles no longer show a ring after click+Esc. b8c4f61: Esc stops Listen on any page unless a dialog, menu or open list is showing, a drag took the key, or a field has focus. 00641aa: Auto Listen, Arm PTT and speaker buttons blur after a pointer click (Space/Enter no longer re-press them). Owner tested 1-16 OK on b8c4f61 except this. 6f5eadc: Parrot Codec picker on the tile (no Tune button) and in Parrot settings (EchoCodec.svelte). 602df82: turning off the active mode (tile power button, or removing it in Edit modes) makes the first background mode in row order active, still linked (firstBackground + stopActive); none: no mode as before; Split unchanged. e362947: node op stop_bg (Engine.StopBackground); API stops background modes not in addedModes on row change and on node connect; web picks the next mode from the row only (a removed TGIF had come back). Manual screenshots not rebuilt since c3b9017. Manual screenshots not rebuilt after bfa4afa (the change does not show in them). Proposals stay on `design/branding` (af9fc5d; round1/ inside).
- Docs name styling (owner decided option 2, see HANDOVER Decisions): bold **nodespot** in prose across docs/*.md, README and the manual; not started, not yet asked to do.

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
