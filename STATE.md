# Tentative state

Working notes between sessions. Not release notes; nothing here ships.
Long-lived project notes (repo, releasing, apt, design) are in docs/HANDOVER.md on main; read that first in a new session, then this.

Updated 2026-12-08.

## How the owner installs test builds

- Push the branch. CI (ci.yml) builds a zip artifact with all the debs. The owner downloads it from the CI run and installs the arm64 deb on the Pi with apt, by hand.
- Do NOT run "Publish dev build" (dev-build.yml) unless the owner asks. Claude's job ends at the push: give the commit hash and the CI run link.
- Never re-run failed CI jobs: the run page then hides the build artifact. Fix and push instead.

## Releases

- Latest release: v1.4.5 (CW ID on the hat and its level, encrypted backups, the hat's fallback ID moved to Radio, the hat's CW ID in the station ID status, the flaky echolink test fix).
- main is at 1c0ccca (PR #35 merged). 1.4.6 is pending the owner's tag; CHANGELOG `## [1.4.6] - 2026-12-08` is in place:
  - Changed: docs/API.md backup fields and errors; the manual's backup screenshot (PDF rebuilt).
  - Fixed: duplex-hat freeze (self-deadlock on Engine.mu: `hatSampleBlocker` held mu, then `hatCallFor` → `splitOn()` locked it again once the radio had keyed; came in with 2e99fa9, v1.4.4). `hatCallFor` now takes `split bool`; regression test `TestHatSampleBlockerDuplexRadioKeyedNoDeadlock`.
- Before the owner tags 1.4.6: confirm the node runs the new build (Audio page shows the hat leveler rows again, "hat leveler" log lines keep coming, Radio page and display update). The old deadlocked process had to be killed (`systemctl kill -s KILL nodespot-node`); outcome not confirmed yet.
- CLAUDE.md rule (since 1.4.6): when a PR is ready, before the owner tags, remind the owner of docs that are out of date or missing (screenshots, API.md, MANUAL.md and its PDF, other docs, CHANGELOG section order).

## Debugging a frozen node

- Goroutine dump: `systemctl kill -s QUIT nodespot-node` (Go prints all stacks to the journal and exits; systemd restarts it). Engine.mu is not reentrant: look for a goroutine waiting on mu while already holding it further up its own stack.

## Split timeslots (shipped in 1.3.0)

- Still open from the on-air tests:
  - `bmapi.SimplexSlot = 0` is unverified (which slot SelfCare records for a simplex static).
  - Unknown whether BM still delivers a TS1 static set in Duplex to a node in Split. If not, consider a warning on the Talkgroups list; don't move statics automatically without asking.
- "TS1 reply went to TS2" is not a node bug: the radio's Reply button uses the channel's programmed timeslot. Workaround: answer from a channel on the right slot.
- Dropped (owner: "drop it"): "Reply follows the call" (route an RF call to the other slot's mode when its TG or ID was heard there in the last ~15 s). Reference only.

## Open items (offered, not requested)

- Rate-limit backup-password guesses on restore.
- Beacon Unlink in QSO One works as QSO One defines it; no change planned.

## Next

- The QSO log (owner: "the next big thing").
