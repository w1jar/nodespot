# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-12 (v1.6.6 promoted; branches cleaned up: remote has main, gh-pages, claude/state, parked/qso-sync, try/k4h818).

## Releases

- Latest release: v1.6.6 (tagged 2026-12-12 on fdd771a, PR #70; promoted to stable by the owner). Next release: 1.6.7.
- 1.6.7 merged to main 2026-12-13: PR #71 (try/1.6.7), merge commit f128e3d. Manual screenshots/PDF retaken, API.md updated. Waiting for the owner to tag v1.6.7. Owner keeps the untested items open (list below).

## In progress

- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

- Timeslot arbitration for 1.6.7: pushed, branch try/ts-first-call (commit 656996d), no PR yet. Design and decisions in docs/DMR_STATICS.md. First call wins per slot; call hang (per-mode "Call hang (s)", default 10); tuned TG mutes statics; tunes expire 15 min after the last keyup (static too); static rows get Connect/Disconnect; X on a tuned BM static now only untunes (no API removal). Owner confirmed 2026-12-13: keep the "tuned N min" countdown on BM too (nodespot's own timer, not BM's expiry), and X on a tuned BM static only untunes it.
- UI fixes for 1.6.7: pushed, branch try/ui-calling-dot (commit 7525866), no PR yet. Now calling shows only the active mode; pale green mode dot when on with nothing tuned and no statics; the Tune dialog lists one timeslot at a time (TS1/TS2 switch with counts in the dialog heading, "TALKGROUPS · TS2"), "Split by timeslot" removed, row actions in the "..." menu on phones; Menu is position-fixed and flips up.
- Combined 1.6.7 build: branch try/1.6.7 = main + try/ts-first-call + try/ui-calling-dot (merge 9933a4c, CHANGELOG conflict resolved; CI green). Screenshots and manual PDF retaken, new tune-timeslots.png (duplex Tune dialog), commit d0f0495. Owner is testing this build. No PR yet.
- try/1.6.7 commit 4f666cd (owner feedback while testing, 2026-12-13): BM Homebrew and DMR+ (ctl.ModeDMR) start Open after restart/update/mode switch (remembered TG stays for Reconnect), tunes still expire after 15 min; TGIF treated as auto-static (owner chose "option 1"): tunes never expire, no countdown, restored on activation, still mute statics; Last heard bug fixed (page read /api/heard only on load, refresh was keyed to a talk_end event never sent; now re-read on every Now calling recent change, throttled); Tune switch centred, no counts/dot; idle dot bg-ok/25; tuned-static tile has X again (untune only).
- try/1.6.7 commit b4908f5: tune to the playing TG keeps the call (cutRXForTune); tile shows "tuned N min" badge; big TS1/TS2 switch; statics-only tile is Linked/green. Owner asked: no manual rebuilds while fixing; manual screenshots (tune-timeslots.png etc.) must be retaken once before the release. Owner confirmed 1, 2, 4.
- try/1.6.7 commit 233f32cc: TS1/TS2 switch back to the old look, only longer pills (owner confirmed).
- try/1.6.7 commit d44ba848: no tune kerchunk to a TG that is a static on its slot (BM/DMR+ Homebrew; relink too; DMR+ leaving a static needs no relogin). Owner asked for it ("that shouldn't happen on statics"); owner confirmed on air (no keyup on static).
- try/1.6.7 commits 8081966d + bbd38145: caller line on a tile shows "CALL · TG 91 ⟲n" (talkgroup of the call after the callsign) so with two statics the playing one is visible. Owner asked for this layout and confirmed it.
- 1.6.7 on-air checks (2026-12-13): confirmed tune expiry after 15 min, X on tuned BM static keeps it in the profile, dynamic TG still links with one keyup, Tune dialog static Connect/Disconnect, phone row menu, Now calling active mode only. Still untested: call hang, first call wins, tuned TG mutes statics, keyup restarts countdown, TGIF (no expiry, mutes, restored), DMR+, analog keyup refused.

## Open questions

- Analog keyup on an Open timeslot (nothing tuned, no call hang) is refused with "Tune a talkgroup to talk"; a UI to choose where it goes is not designed.

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
- Offered, no answer: drag-to-reorder for the dashboard Pinned row too (it still has Re-order/Done).
