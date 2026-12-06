# Tentative state

Working notes between sessions. Not release notes; nothing here ships.

Updated 2026-12-06.

## How the owner installs test builds

- Push the branch. CI (ci.yml) builds a zip artifact with all the debs. The owner downloads it from the CI run and installs the arm64 deb on the Pi with apt, by hand.
- Do NOT run "Publish dev build" (dev-build.yml) unless the owner asks. Claude's job ends at the push: give the commit hash and the CI run link.

## Split timeslots (1.3.0, branch try/slot-split)

- Latest commit: 56b27f0 "One station ESSID, with a separate ESSID for Duplex" (CI green: https://github.com/w1jar/nodespot/actions/runs/47677107718, 1.3.0~dev.27). Before it: 00aaf7c Connecting fix, effcfc8 status retry, 020ffb3 Auto-static dropped, ac5e518 Now calling fix.
- Not merged, no PR. Owner tests on the air tomorrow.
- The node log now has `rf: RF call slot=… src=… tg=… private=…` for every RF call passed to a mode (refused calls keep their "not passed on" line).

### Now calling bar went dark on both slots: fixed (ac5e518)

- With calls on both slots (TS1 BrandMeister, TS2 ASL), one ending cleared both halves of the Now calling bar while the slot cards stayed lit.
- Cause: `internal/nowcalling` TalkStart finished every active call of a different mode, whatever its slot. Now a call on slot 1 or 2 replaces only a call on the same slot (or with no slot).

### BrandMeister Auto-static and countdown dropped (020ffb3)

- The Auto-static badge came a minute or more late (BM profile lag, one re-read 20 s after a keyup, 60 s cache). Owner: drop it altogether.
- BM now shows the linked talkgroup with no badge, like TGIF. Real statics keep the Static badge, the lock and "(static in SelfCare)". Profile reads and the expiry check stay. DMR+ unchanged.

### Connecting… stuck until reload: fixed (00aaf7c, effcfc8)

- A command handler adopted the status from command time and could overwrite a newer one; a failed status read was dropped. adopt() now kicks a fresh read; failed reads retry up to 3 times. Never re-run failed CI jobs: the run page then hides the build artifact (fix and push instead).

### ESSID: one per station, separate for Duplex (56b27f0)

- Owner test: TG 91 static on slot 1 set in Duplex stayed listed after switching to Split but did not stream; unlocking it in Split failed ("a simplex hat uses timeslot 0").
- Owner decision: one ESSID for all DMR modes plus "ESSID (Duplex)", both in Settings > Radio at the Timeslots choice (not Identity, not per mode). Must differ (soft rule: refused only when switching to Duplex or changing an ESSID; asked the owner whether to make it strict). Migration: BM's ESSID wins, a Duplex hat gets it as the Duplex ESSID. In Split two modes logging in to the same network with one ID are refused.
- To test: Split with the new ESSID, lock TG 91, check it streams and which slot SelfCare records (settles bmapi.SimplexSlot = 0); back to Duplex, old TS1 static should return.

### Superseded: Duplex statics after switching to Split

- Switching Duplex to Split leaves BM statics untouched. In Split the node logs in to BM as a simplex hotspot (network slot 2), and can only add or remove statics on the simplex slot. A static on TS1 can only be removed in SelfCare or back in Duplex.
- Unknown (BM server side): is a static on TS1 still delivered to a simplex hotspot? `bmapi.SimplexSlot = 0` is also unverified.
- Owner tests tomorrow: TG 91 static in Duplex, switch to Split, check whether TG 91 traffic arrives. If BM ignores it, add a warning on the Talkgroups list ("set on TS1 in Duplex, may not work in Split"). Don't move statics automatically without asking.

### "TS1 reply went to TS2": resolved, not a node bug

- The hat (MMDVM_HS dual ADF7021, fw 1.6.1 WPSD, duplex) and the node report slots correctly: a keyup on a TS1 channel logged `slot=1 tg=91` and went to BrandMeister.
- Cause: the radio's Reply button transmits on the current channel's programmed timeslot, not the slot the call was heard on. Before Split this never mattered (simplex has no slots; duplex sent both slots to one network).
- Workaround for the owner: answer from a channel programmed with the right timeslot.

### Dropped idea (owner said "drop it")

- "Reply follows the call": in Split, route an RF call to the other slot's mode when its talkgroup or private ID was heard there in the last ~15 s. Not built. Keep only as a reference if the topic comes back.

## Next

- Tomorrow: owner installs 56b27f0 and tests try/slot-split on the air, including the Duplex-static-to-Split check above.
- Then: the QSO log (owner: "the next big thing").
