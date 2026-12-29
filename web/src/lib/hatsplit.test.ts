// Split timeslots helpers. Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { callInProgress, duplexFavorites, duplexSlotTiles, hatSplitShown, isDuplexHat, singleModeSlot, usesSlotText, hostSlot, isOtherSlot, modeOnSlot, networkTag, slotChoice, slotOptionText, splitFavoriteActive, splitFavorites, stopSlot, tsName } from './hatsplit.ts';
import { defaultDuplex, mmdvmConfig, mmdvmForm, setTimeslotMode, simplexBoard, timeslotDisabled, timeslotMode, timeslotsChanged, timeslotsShown } from './mmdvm.ts';
import { fieldApplies, splitSlotNote, rowModes } from './modes.ts';
import { findConflicts, schedSlot, slotFieldLabel, splitSlot, emptyInput } from './schedules.ts';
import type { Favorite, ModeField, NodeJSON, Schedule } from './types';

type St = Pick<NodeJSON, 'split' | 'slots'>;
const st = (ts1?: string, ts2?: string, extra: Partial<Record<1 | 2, object>> = {}): St => ({
  split: true,
  slots: [{ slot: 1, ...(ts1 ? { active: ts1 } : {}), ...(extra[1] ? { mode: extra[1] as never } : {}) }, { slot: 2, ...(ts2 ? { active: ts2 } : {}), ...(extra[2] ? { mode: extra[2] as never } : {}) }],
});
const title = (m: string) => ({ bm: 'BrandMeister', ysf: 'YSF', nxdn: 'NXDN' } as Record<string, string>)[m] ?? m;

test('stopSlot: the slot to stop on, never 0 when a stop is sent', () => {
  assert.equal(stopSlot(st('bm', 'ysf'), 'ysf'), 2);
  assert.equal(stopSlot(st('bm'), 'ysf', 1), 1); // the mode list says where it is
  assert.equal(stopSlot(st('bm'), 'ysf'), 0); // on neither slot: nothing to stop
  assert.equal(stopSlot(st('bm'), 'ysf', 0), 0);
});
test('hostSlot: the slot a mode runs on, 0 when none or not Split', () => {
  assert.equal(hostSlot(st('bm', 'ysf'), 'bm'), 1);
  assert.equal(hostSlot(st('bm', 'ysf'), 'ysf'), 2);
  assert.equal(hostSlot(st('bm'), 'ysf'), 0);
  assert.equal(hostSlot({ slots: st('bm', 'ysf').slots }, 'bm'), 0); // not Split
  assert.equal(hostSlot(undefined, 'bm'), 0);
  assert.equal(hostSlot(st('bm'), ''), 0);
  assert.equal(modeOnSlot(st('bm'), 1), 'bm');
  assert.equal(modeOnSlot(st('bm'), 2), '');
});

test('slotChoice rule 1: a mode already on a slot goes there', () => {
  assert.deepEqual(slotChoice(st('bm', 'ysf'), 'bm'), { kind: 'slot', slot: 1 });
  assert.deepEqual(slotChoice(st('bm', 'ysf'), 'ysf'), { kind: 'slot', slot: 2 });
});
test('slotChoice rule 2: a mode that is not running always asks, empty slots included', () => {
  const c = slotChoice(st('bm'), 'ysf');
  assert.equal(c.kind, 'ask');
  if (c.kind !== 'ask') return;
  assert.deepEqual(c.options.map((o) => slotOptionText(o, title)), ['TS1 (now BrandMeister)', 'TS2 (empty)']);
  const e = slotChoice(st(), 'ysf');
  assert.equal(e.kind, 'ask');
  if (e.kind !== 'ask') return;
  assert.deepEqual(e.options.map((o) => slotOptionText(o, title)), ['TS1 (empty)', 'TS2 (empty)']);
  const one = slotChoice(st(undefined, 'bm'), 'ysf');
  assert.equal(one.kind, 'ask');
  if (one.kind !== 'ask') return;
  assert.deepEqual(one.options.map((o) => slotOptionText(o, title)), ['TS1 (empty)', 'TS2 (now BrandMeister)']);
});
test('slotChoice rule 3: both busy asks, listing what runs now', () => {
  const c = slotChoice(st('bm', 'nxdn'), 'ysf');
  assert.equal(c.kind, 'ask');
  if (c.kind !== 'ask') return;
  assert.deepEqual(c.options.map((o) => [o.slot, o.now, o.busy]), [[1, 'bm', false], [2, 'nxdn', false]]);
  assert.deepEqual(c.options.map((o) => slotOptionText(o, title)), ['TS1 (now BrandMeister)', 'TS2 (now NXDN)']);
});
test('slotChoice rule 4: a slot with a call in progress is labeled but still offered', () => {
  const live = st('bm', 'nxdn', { 1: { talker: { since: '2026-01-01T00:00:00Z' } } });
  const c = slotChoice(live, 'ysf');
  assert.equal(c.kind, 'ask');
  if (c.kind !== 'ask') return;
  assert.equal(c.options.length, 2);
  assert.equal(slotOptionText(c.options[0], title), 'TS1 (now BrandMeister) (call in progress)');
  assert.equal(slotOptionText(c.options[1], title), 'TS2 (now NXDN)');
  // Now calling counts too
  assert.equal(callInProgress(st('bm', 'nxdn'), 2, [{ kind: 'nxdn', slot: 2, active: true }]), true);
  assert.equal(callInProgress(st('bm', 'nxdn'), 2, [{ kind: 'nxdn', slot: 2, active: false }]), false);
  assert.equal(callInProgress(st('bm'), 2), false);
});

const fav = (id: number, mode: string, target: string, slot?: number): Favorite => ({ id, mode, target, label: target, group: '', position: id, pinned: false, pinPosition: 0, info: null, ...(slot ? { slot } : {}) });
test('split favorites: a mode never shows a target twice, the stored slot is ignored', () => {
  const all = [fav(1, 'bm', '91', 1), fav(2, 'bm', '91', 2), fav(3, 'bm', '3100'), fav(4, 'ysf', 'ROOM')];
  assert.deepEqual(splitFavorites(all, 'bm').map((f) => f.id), [1, 3]);
  assert.deepEqual(splitFavorites(all, 'p25'), []);
});
test('split favorite active: mode on a slot and linked to the target, whatever the slots', () => {
  const s = st('bm', undefined, { 1: { state: 'connected', target: { id: '91', slot: 2 } } });
  assert.equal(splitFavoriteActive(s, fav(1, 'bm', '91', 1)), true);
  assert.equal(splitFavoriteActive(s, fav(1, 'bm', '92')), false);
  assert.equal(splitFavoriteActive(s, fav(1, 'ysf', '91')), false);
});

test('network tag shows only in Split', () => {
  assert.equal(networkTag(true, 'BrandMeister'), 'BrandMeister');
  assert.equal(networkTag(false, 'BrandMeister'), '');
  assert.equal(tsName(1), 'TS1');
  assert.equal(tsName(0), 'TS2');
});
test('other-slot error', () => {
  assert.equal(isOtherSlot({ code: 'on_other_slot' }), true);
  assert.equal(isOtherSlot({ code: 'busy' }), false);
  assert.equal(isOtherSlot(null), false);
});

test('Timeslots setting: shown for a duplex DMR hat, saved only then', () => {
  const f = mmdvmForm({ split: true });
  assert.equal(f.split, true);
  assert.equal(hatSplitShown(f), true);
  assert.equal(mmdvmConfig(f).split, true);
  assert.equal(mmdvmConfig({ ...f, split: false }).split, undefined); // Duplex saves byte-identical to before
  assert.equal(hatSplitShown({ ...f, duplex: false }), false);
  assert.equal(mmdvmConfig({ ...f, duplex: false }).split, undefined);
  assert.equal(hatSplitShown({ ...f, hatMode: 'ysf' }), false);
  assert.equal(mmdvmConfig({ ...f, hatMode: 'ysf' }).split, undefined);
  assert.equal(mmdvmForm(undefined).split, false);
});
test('Timeslots switch asks for confirmation only when it changes', () => {
  assert.equal(timeslotsChanged(mmdvmForm({}), undefined), false);
  assert.equal(timeslotsChanged(mmdvmForm({ split: true }), { split: true }), false);
  assert.equal(timeslotsChanged(mmdvmForm({ split: true }), {}), true);
  assert.equal(timeslotsChanged(mmdvmForm({}), { split: true }), true);
  assert.equal(timeslotsChanged({ ...mmdvmForm({ split: true }), duplex: false }, {}), false); // hidden, not saved
});

test('Modes page: Split hides the slot fields of a DMR network and notes why', () => {
  const slot: ModeField = { key: 'slot', label: 'Timeslot', kind: 'select' };
  const slots: ModeField = { key: 'timeslots', label: 'Timeslots', kind: 'select' };
  const id: ModeField = { key: 'dmrId', label: 'DMR ID', kind: 'text' };
  assert.equal(fieldApplies(slot, { name: 'dmr' }, true), false);
  assert.equal(fieldApplies(slots, { name: 'bm' }, true), false);
  assert.equal(fieldApplies(id, { name: 'bm' }, true), true);
  assert.equal(fieldApplies(slot, { name: 'dmr' }), true); // Duplex unchanged
  assert.equal(splitSlotNote([id, slot], true), 'Split: always network TS2');
  assert.equal(splitSlotNote([id], true), '');
  assert.equal(splitSlotNote([id, slot], false), '');
});
test('Modes row keeps a hidden mode that runs on either slot', () => {
  const l = [{ name: 'bm' }, { name: 'ysf' }, { name: 'p25' }];
  assert.deepEqual(rowModes(l, [], ['bm', 'ysf']).map((m) => m.name), ['bm', 'ysf']);
  assert.deepEqual(rowModes(l, ['ysf', 'p25'], 'bm').map((m) => m.name), ['bm', 'ysf', 'p25']);
});

const sched = (id: number, slot: number | undefined, start = '19:00', end = '20:00'): Schedule =>
  ({ ...emptyInput('bm'), id, name: '', enabled: true, mode: 'bm', target: '91', action: 'connect', days: [2], date: '', start, end, ...(slot !== undefined ? { slot } : {}), lastRun: null, lastResult: '' });
test('schedules in Split: a stored 0 is TS2, the field reads "Timeslot"', () => {
  assert.equal(splitSlot(0), 2);
  assert.equal(splitSlot(undefined), 2);
  assert.equal(splitSlot(1), 1);
  assert.equal(schedSlot({ slot: 0 }, true), ' · TS2');
  assert.equal(schedSlot({ slot: 1 }, true), ' · TS1');
  assert.equal(schedSlot({ slot: 0 }), ''); // Duplex unchanged
  assert.equal(slotFieldLabel(true), 'Timeslot');
  assert.equal(slotFieldLabel(false), 'Timeslot (optional)');
});
test('schedule conflicts in Split: windows of different modes on different slots do not conflict', () => {
  const a = { ...sched(1, 1) }, b = { ...sched(2, 2), mode: 'ysf' }, c = sched(3, 0);
  const { id: _i, lastRun: _l, lastResult: _r, ...inp } = a;
  assert.equal(findConflicts(inp, [b], undefined, [], true).length, 0);
  assert.equal(findConflicts(inp, [b], undefined, [], false).length, 1); // Duplex: the node has one radio
  assert.equal(findConflicts({ ...inp, slot: 2 }, [c], undefined, [], true).length, 1); // 0 is TS2
  assert.equal(findConflicts(inp, [sched(4, 2)], undefined, [], true).length, 1); // the same mode cannot be on both slots
});

test('Timeslots choice: Simplex, Duplex and Split map to the two saved flags', () => {
  const f = mmdvmForm({});
  assert.equal(timeslotMode(f), 'duplex');
  assert.equal(timeslotMode({ duplex: false, split: false }), 'simplex');
  assert.equal(timeslotMode({ duplex: true, split: true }), 'split');
  assert.equal(timeslotMode({ duplex: false, split: true }), 'simplex');
  assert.deepEqual({ ...setTimeslotMode(f, 'simplex') }, { ...f, duplex: false, split: false });
  assert.equal(timeslotMode(setTimeslotMode(f, 'split')), 'split');
  assert.equal(f.duplex, true);
  assert.equal(timeslotMode(setTimeslotMode(f, 'duplex')), 'duplex');
  assert.equal(f.split, false);
  // saved config: Simplex is duplex false, Duplex saves nothing, Split saves split
  assert.deepEqual(mmdvmConfig(setTimeslotMode(mmdvmForm({}), 'simplex')), { duplex: false });
  assert.deepEqual(mmdvmConfig(setTimeslotMode(mmdvmForm({}), 'duplex')), {});
  assert.deepEqual(mmdvmConfig(setTimeslotMode(mmdvmForm({}), 'split')), { split: true });
  assert.equal(timeslotMode(mmdvmForm({ duplex: true, split: true })), 'split');
  assert.equal(timeslotsShown({ hatMode: 'dmr' }), true);
  assert.equal(timeslotsShown({ hatMode: 'ysf' }), false);
  assert.equal(timeslotsChanged(setTimeslotMode(mmdvmForm({}), 'simplex'), {}), false); // Simplex to Duplex is no disconnect here
});
test('Timeslots default follows the board when the saved config does not say', () => {
  const m = (o: object) => ({ connected: true, board: 'MMDVM_HS', duplexCapable: true, ...o });
  assert.equal(defaultDuplex(undefined, m({})), true);
  assert.equal(defaultDuplex(undefined, m({ duplexCapable: false })), false);
  assert.equal(defaultDuplex(undefined, m({ duplexCapable: false, connected: false })), true); // not connected: unknown
  assert.equal(defaultDuplex(undefined, m({ duplexCapable: false, board: '' })), true); // board not known
  assert.equal(defaultDuplex(undefined, null), true);
  assert.equal(defaultDuplex(undefined, undefined), true);
  assert.equal(defaultDuplex(true, m({ duplexCapable: false })), true); // a saved value wins
  assert.equal(defaultDuplex(false, m({})), false);
  assert.equal(mmdvmForm(undefined, m({ duplexCapable: false })).duplex, false);
  assert.equal(mmdvmForm({ duplex: true }, m({ duplexCapable: false })).duplex, true);
  assert.equal(mmdvmForm(undefined).duplex, true);
});
test('Timeslots on a simplex board: Duplex and Split are disabled unless current', () => {
  const simplex = { connected: true, board: 'ZUMspot', duplexCapable: false };
  const dual = { ...simplex, duplexCapable: true };
  const s = { duplex: false, split: false }, d = { duplex: true, split: false };
  assert.equal(simplexBoard(simplex), true);
  assert.equal(simplexBoard(dual), false);
  assert.equal(simplexBoard(null), false);
  assert.equal(timeslotDisabled(simplex, s, 'simplex'), false);
  assert.equal(timeslotDisabled(simplex, s, 'duplex'), true);
  assert.equal(timeslotDisabled(simplex, s, 'split'), true);
  assert.equal(timeslotDisabled(simplex, d, 'duplex'), false); // current: stays enabled
  assert.equal(timeslotDisabled(simplex, d, 'split'), true);
  assert.equal(timeslotDisabled(dual, s, 'split'), false);
  assert.equal(timeslotDisabled(null, s, 'split'), false);
});
test('Timeslots no longer depend on a transmit switch; the form never sends the restore hold', () => {
  const f = setTimeslotMode(mmdvmForm({ txHold: true }), 'split');
  assert.equal('allowTx' in f, false);
  assert.deepEqual(mmdvmConfig(f), { split: true }); // txHold is not in the form: a Channel Save drops it
});
test('Duplex: detection, the slot of a single-slot mode, favorites per slot', () => {
  const both = { slots: [1, 2] }, one = { slots: [1] }, none = {};
  assert.equal(isDuplexHat({}, [none, both]), true);
  assert.equal(isDuplexHat({}, [none, one]), false); // limited to one slot: not a per-slot hat
  assert.equal(isDuplexHat({}, [none]), false); // no hat
  assert.equal(isDuplexHat({ split: true }, [both]), false); // Split has its own cards
  assert.equal(singleModeSlot(none), 2);
  assert.equal(singleModeSlot(undefined), 2);
  assert.equal(singleModeSlot(one), 1);
  assert.equal(singleModeSlot({ slots: [2] }), 2);
  const fav = (id: number, mode: string, slot?: number): Favorite => ({ id, mode, target: `T${id}`, label: '', group: '', position: id, pinned: false, pinPosition: 0, info: null, ...(slot ? { slot } : {}) });
  const all = [fav(1, 'bm', 1), fav(2, 'bm', 2), fav(3, 'bm'), fav(4, 'tgif', 1), fav(5, 'ysf'), fav(6, 'ysf', 1)];
  assert.deepEqual(duplexFavorites(all, 'bm', both, 1).map((f) => f.id), [1]);
  assert.deepEqual(duplexFavorites(all, 'bm', both, 2).map((f) => f.id), [2, 3]); // no stored slot: TS2
  assert.deepEqual(duplexFavorites(all, 'ysf', none, 2).map((f) => f.id), [5, 6]); // a mode with no slots: all on the slot it uses
  assert.deepEqual(duplexFavorites(all, 'ysf', none, 1), []);
  assert.deepEqual(duplexFavorites(all, 'ysf', one, 1).map((f) => f.id), [5, 6]);
  assert.equal(usesSlotText('YSF', 2), 'YSF uses TS2');
});

test('duplex tiles: two only while the running mode has timeslots', () => {
  const modes = [{ name: 'bm', slots: [1, 2] }, { name: 'ysf' }, { name: 'dmr', slots: [2] }];
  assert.equal(duplexSlotTiles({}, modes, 'bm'), true);
  assert.equal(duplexSlotTiles({}, modes, 'ysf'), false); // no timeslots: one tile
  assert.equal(duplexSlotTiles({}, modes, 'dmr'), false); // limited to one slot
  assert.equal(duplexSlotTiles({}, modes, ''), false); // nothing runs
  assert.equal(duplexSlotTiles({}, [{ name: 'ysf' }], 'ysf'), false); // not a duplex hat
  assert.equal(duplexSlotTiles({ split: true }, modes, 'bm'), false); // Split has its own tiles
});

test('slotChoice: every mode asks when it is not running, Beacon too', () => {
  for (const m of ['bm', 'tgif', 'beacon', 'dmr', 'ysf', 'nxdn', 'p25', 'm17', 'dstar', 'asl', 'echolink', 'echotest']) {
    for (const now of [st(), st('other'), st('', 'other'), st('other', 'another')]) {
      const c = slotChoice(now, m);
      assert.equal(c.kind === 'ask' && c.options.map((o) => o.slot).join(), '1,2', m);
    }
    assert.deepEqual(slotChoice(st(m), m), { kind: 'slot', slot: 1 });
  }
});
