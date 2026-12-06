# Tentative state

Working notes between sessions. Not release notes; nothing here ships.

Updated 2026-12-06.

## Split timeslots (1.3.0, branch try/slot-split)

- Latest commit: fc1cbaa "Log every RF call with its slot and talkgroup". Installed on the test node as 1.3.0~dev.22.gfc1cbaa.
- Not merged, no PR. Owner tests on the air tomorrow.
- The node log now has `rf: RF call slot=… src=… tg=… private=…` for every RF call passed to a mode (refused calls keep their "not passed on" line).

### "TS1 reply went to TS2": resolved, not a node bug

- The hat (MMDVM_HS dual ADF7021, fw 1.6.1 WPSD, duplex) and the node report slots correctly: a keyup on a TS1 channel logged `slot=1 tg=91` and went to BrandMeister.
- Cause: the radio's Reply button transmits on the current channel's programmed timeslot, not the slot the call was heard on. Before Split this never mattered (simplex has no slots; duplex sent both slots to one network).
- Workaround for the owner: answer from a channel programmed with the right timeslot.

### Dropped idea (owner said "drop it")

- "Reply follows the call": in Split, route an RF call to the other slot's mode when its talkgroup or private ID was heard there in the last ~15 s. Not built. Keep only as a reference if the topic comes back.

## Next

- Tomorrow: on-air test of try/slot-split.
- Then: the QSO log (owner: "the next big thing").
