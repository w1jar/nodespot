# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-11 (after the 1.5.3 promote).

## Releases

- Latest release: v1.5.3 (tagged by the owner 2026-12-11 at 788f474: Auto Listen, Arm PTT, hat Listen backlog flush; PR #62), promoted.
- Next release: 1.6.0 (owner: multiple modes connected at once).
- Idea parked by the owner: a "Run workflow" button on release.yml so releases can start from the Actions tab (owner said not now).

## In progress

- Multiple modes connected at once (1.6.0): design proposed 2026-12-11, nothing built yet; local branch `try/multi-mode` (not pushed). One active mode (two in Split) owns radio, PTT, Listen, ID; other modes "watched": connected, receive-only, frames path with voice discarded so no vocoder/codec use, activity rows, click to make active. Waiting for owner answers: (1) refuse new inbound AllStar/EchoLink links on a watched mode? (2) per-mode Watch switch vs all modes in the row (3) cap 4 watched (4) after a switch, play from the next call, not mid-call (5) watched calls in Last heard. Auto-switch to activity (scanner) proposed for later.
- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the 5 open questions (RX CTCSS 3 tones, channel step, COS/CSS polarity, AT+98 line, firmware update), the first-test checklist and what is not built. Keep branch `try/k4h818`.

## Parked / on hold

- Nothing.

## Open questions

