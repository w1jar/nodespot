// Timeslots of the DMR modes that run on both slots of the hat. Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { favoriteActiveAny, linkedTargets, linkedSlots, slotLocal, slotsLive, dedupeFavorites, defaultSlot, effectiveSlot, favoriteActive, favoriteBlock, favoriteSub, favoriteTargetText, findFavorite, hasSlots, sameFavorite, slotFor, slotName, slotSuffix, targetBody, targetLine } from './modes.ts';
import { sourceDetail, sourceLabel, sourceShort } from './nowcalling.ts';
import { findConflicts, emptyInput, schedSlot } from './schedules.ts';
import type { Favorite, ModeInfo, ModeStatus, NowCall, Schedule, SlotStatus } from './types';

const fav = (id: number, target: string, slot?: number, label = target, mode = 'bm'): Favorite =>
  ({ id, mode, target, label, group: '', position: id, pinned: false, info: null, ...(slot ? { slot } : {}) });
const both: ModeInfo = { name: 'bm', title: 'BrandMeister', configured: true, active: false, slots: [1, 2], slot: 2 };
const single: ModeInfo = { name: 'bm', title: 'BrandMeister', configured: true, active: false };

test('hasSlots: only a mode that runs on both slots', () => {
  assert.equal(hasSlots(both), true);
  assert.equal(hasSlots(single), false);
  assert.equal(hasSlots({ slots: [2] }), false);
  assert.equal(hasSlots(undefined), false);
});

test('default slot: the slot last used on the mode, else TS2', () => {
  assert.equal(defaultSlot(both), 2);
  assert.equal(defaultSlot({ ...both, slot: 1 }), 1);
  assert.equal(defaultSlot({ ...both, slot: undefined }), 2);
  assert.equal(defaultSlot(single), 2);
  assert.equal(defaultSlot({ ...single, slot: 1 }), 2); // a single-slot connection has no choice
  assert.equal(defaultSlot(undefined), 2);
  assert.equal(effectiveSlot(undefined), 2);
  assert.equal(effectiveSlot(0), 2);
  assert.equal(effectiveSlot(1), 1);
});

test('slotFor: sent only on a mode with both slots', () => {
  assert.equal(slotFor(both, 1), 1);
  assert.equal(slotFor(both, undefined), 2);
  assert.equal(slotFor(single, 1), undefined);
  assert.deepEqual(targetBody('91', { slot: slotFor(both, 1) }), { target: '91', slot: 1 });
  assert.deepEqual(targetBody('91', { slot: slotFor(single, 1) }), { target: '91' });
});

test('slot labels', () => {
  assert.equal(slotSuffix(1), ' · TS1');
  assert.equal(slotSuffix(2), ' · TS2');
  assert.equal(slotSuffix(0), '');
  assert.equal(slotSuffix(undefined), '');
  assert.equal(slotName(1), 'TS1');
  assert.equal(slotName(undefined), '');
  assert.equal(favoriteTargetText(fav(1, '91', 1)), '91 · TS1');
  assert.equal(favoriteTargetText(fav(1, '91')), '91');
  assert.equal(favoriteSub(fav(1, '91', 1, 'World')), '91 · TS1');
  assert.equal(favoriteSub(fav(1, '91', 1)), 'TS1'); // no separate name: the target is the label already
  assert.equal(favoriteSub(fav(1, '91', 0, 'World')), '91');
  assert.equal(favoriteSub(fav(1, '91')), '');
  assert.equal(targetLine({ id: '91', slot: 1 }, both), '91 · TS1');
  assert.equal(targetLine({ id: '91', name: 'World', slot: 2 }, both), '91 World · TS2');
  assert.equal(targetLine({ id: '91', slot: 1 }, single), '91');
  assert.equal(targetLine({ id: '91' }, both), '91');
  assert.equal(targetLine(undefined, both), '');
});

test('favorite identity counts the slot', () => {
  const all = [fav(1, '91', 1), fav(2, '91'), fav(3, '92', 2)];
  assert.equal(findFavorite(all, 'bm', '91', 1)?.id, 1);
  assert.equal(findFavorite(all, 'bm', '91', 2)?.id, 2); // no slot saved means TS2
  assert.equal(findFavorite(all, 'bm', '92', 2)?.id, 3);
  assert.equal(findFavorite(all, 'bm', '92', 1), undefined);
  assert.equal(findFavorite(all, 'bm', '91')?.id, 1); // without a slot: the first with the target
  assert.equal(favoriteBlock(all, 'bm', '91', 1), 'Already a favorite');
  assert.equal(favoriteBlock(all, 'bm', '92', 1), '');
  assert.equal(favoriteBlock(all, 'bm', '92'), 'Already a favorite');
  assert.equal(sameFavorite(fav(1, '91'), fav(2, '91', 2)), true);
  assert.equal(sameFavorite(fav(1, '91', 1), fav(2, '91', 2)), false);
  assert.equal(sameFavorite(fav(1, '91'), { ...fav(2, '91'), mode: 'tgif' }), false);
});

test('dedupe keeps the same target on two slots', () => {
  const all = [fav(1, '91', 1), fav(2, '91', 2), fav(3, '91'), fav(4, '91', 1), fav(5, '92')];
  assert.deepEqual(dedupeFavorites(all).map((f) => f.id), [1, 2, 5]);
});

test('a favorite is active on its own slot only', () => {
  const f1 = fav(1, '91', 1), f2 = fav(2, '91');
  assert.equal(favoriteActive(f1, 'bm', { id: '91', slot: 1 }), true);
  assert.equal(favoriteActive(f2, 'bm', { id: '91', slot: 1 }), false);
  assert.equal(favoriteActive(f2, 'bm', { id: '91', slot: 2 }), true);
  assert.equal(favoriteActive(f1, 'bm', { id: '91', slot: 2 }), false);
  // a single-slot connection names no slot: the target alone decides
  assert.equal(favoriteActive(f1, 'bm', { id: '91' }), true);
  assert.equal(favoriteActive(f2, 'bm', { id: '91' }), true);
});

test('now calling names the slot when both are in use', () => {
  const call: NowCall = { id: 'a', kind: 'bm', call: 'N0CALL', target: '91', start: '2026-11-21T10:00:00Z', active: true, slot: 1 };
  assert.equal(sourceLabel(call), 'BrandMeister · TG 91');
  assert.equal(sourceLabel(call, true), 'BrandMeister · TG 91 · TS1');
  assert.equal(sourceShort(call, true), 'BrandMeister TG 91 · TS1');
  assert.equal(sourceDetail(call, true), 'BrandMeister · TG 91 · TS1');
  assert.equal(sourceLabel({ ...call, slot: undefined }, true), 'BrandMeister · TG 91');
  assert.equal(sourceLabel({ ...call, kind: 'ysf', target: 'Room' }, true), 'YSF · Room');
});

const slotSt = (a: ModeStatus['slots']): ModeStatus => ({ state: 'connected', slots: a }) as ModeStatus;
const tk = (o: object = {}) => ({ callsign: 'N0CALL', id: 1234567, since: '2026-11-21T10:00:00Z', ...o });

test('a favorite is active on any linked slot of a two-slot mode', () => {
  const st = slotSt([{ slot: 1, target: { id: '91', slot: 1 }, state: 'connected' }, { slot: 2, target: { id: '3100', slot: 2 }, state: 'connected' }]);
  const targets = linkedTargets(st);
  assert.deepEqual(targets.map((t) => t.id), ['91', '3100']);
  assert.equal(favoriteActiveAny(fav(1, '91', 1), 'bm', targets), true);
  assert.equal(favoriteActiveAny(fav(2, '3100'), 'bm', targets), true);
  assert.equal(favoriteActiveAny(fav(3, '91'), 'bm', targets), false);
  assert.equal(favoriteActiveAny(fav(4, '91', 1), 'bm', linkedTargets(slotSt([{ slot: 1, state: 'ready' }, { slot: 2, state: 'ready' }]))), false);
  assert.equal(favoriteActiveAny(fav(5, '91', 1), 'ysf', targets), false);
});

test('linkedTargets: the one target of a single-target mode, none when unset', () => {
  assert.deepEqual(linkedTargets({ state: 'connected', target: { id: '91' } } as ModeStatus), [{ id: '91' }]);
  assert.deepEqual(linkedTargets({ state: 'connected' } as ModeStatus), []);
  assert.deepEqual(linkedTargets(undefined), []);
});

test('linkedSlots: only linked slots, TS1 then TS2; none for a single-target mode', () => {
  const s = slotSt([{ slot: 2, target: { id: '91', slot: 2 }, state: 'connected' }, { slot: 1, target: { id: '3100', slot: 1 }, state: 'connected' }]);
  assert.deepEqual(linkedSlots(s).map((r) => r.slot), [1, 2]);
  assert.deepEqual(linkedSlots(slotSt([{ slot: 1, state: 'ready' }, { slot: 2, target: { id: '91', slot: 2 }, state: 'connected' }])).map((r) => r.slot), [2]);
  assert.deepEqual(linkedSlots(slotSt([{ slot: 1, state: 'ready' }, { slot: 2, state: 'ready' }])), []);
  assert.deepEqual(linkedSlots({ state: 'connected' } as ModeStatus), []);
  assert.deepEqual(linkedSlots(undefined), []);
});

test('slotsLive: remote, local (RF) or none', () => {
  const idle = { slot: 1 } as SlotStatus, remote = { slot: 2, talker: tk() } as SlotStatus, rf = { slot: 1, talker: tk({ via: 'rf' }) } as SlotStatus;
  assert.equal(slotsLive([idle, idle]), undefined);
  assert.equal(slotsLive([idle, remote]), 'remote');
  assert.equal(slotsLive([rf, remote]), 'local');
  assert.equal(slotLocal(rf), true);
  assert.equal(slotLocal(remote), false);
});

test('schedule slot: label and conflicts on different slots of a slotted mode', () => {
  const sch = (id: number, o: Partial<Schedule>): Schedule => ({ ...emptyInput('bm'), target: '91', days: [2], start: '19:00', end: '20:30', ...o, id, lastRun: null, lastResult: '' });
  assert.equal(schedSlot({ slot: 1 }), ' · TS1');
  assert.equal(schedSlot({ slot: 2 }), ' · TS2');
  assert.equal(schedSlot({}), '');
  const a = sch(1, { slot: 1 }), b = emptyInput('bm');
  Object.assign(b, { target: '3100', days: [2], start: '19:30', end: '20:00', slot: 2 });
  assert.equal(findConflicts(b, [a], undefined, ['bm']).length, 0);
  assert.equal(findConflicts(b, [a]).length, 1); // not a slotted mode
  assert.equal(findConflicts({ ...b, slot: 1 }, [a], undefined, ['bm']).length, 1);
  assert.equal(findConflicts({ ...b, slot: undefined }, [a], undefined, ['bm']).length, 1);
});

// ---- A card with both slots always shown, and the remembered talkgroup of each slot.
import { lastForSlot, perSlotActive, slotViews } from './modes.ts';
import { halvesLabel, slotHalves } from './nowcalling.ts';
import type { NowCalling, Target } from './types';

const tg = (id: string, slot?: number): Target => ({ id, ...(slot ? { slot } : {}) });

test('perSlotActive: both slots in use only', () => {
  assert.equal(perSlotActive(both, undefined), true);
  assert.equal(perSlotActive(single, undefined), false);
  assert.equal(perSlotActive(single, { slots: [{ slot: 1, state: 'ready' }, { slot: 2, state: 'ready' }] }), true);
  assert.equal(perSlotActive(undefined, {}), false);
});

test('lastForSlot: lastSlots first, else last by its slot, no slot counts as TS2', () => {
  const m = { last: tg('91', 2), lastSlots: [tg('3100', 1), tg('91', 2)] };
  assert.equal(lastForSlot(m, 1)?.id, '3100');
  assert.equal(lastForSlot(m, 2)?.id, '91');
  assert.equal(lastForSlot({ last: tg('91', 1) }, 1)?.id, '91');
  assert.equal(lastForSlot({ last: tg('91', 1) }, 2), undefined);
  assert.equal(lastForSlot({ last: tg('91') }, 2)?.id, '91');
  assert.equal(lastForSlot({ last: tg('91') }, 1), undefined);
  assert.equal(lastForSlot({}, 1), undefined);
  assert.equal(lastForSlot(undefined, 2), undefined);
});

test('slotViews: both rows, linked or with the remembered talkgroup', () => {
  const st: Pick<ModeStatus, 'slots'> = { slots: [{ slot: 1, state: 'ready' }, { slot: 2, state: 'connected', target: tg('91', 2) }] };
  const v = slotViews({ last: tg('91', 2), lastSlots: [tg('3100', 1), tg('91', 2)] }, st);
  assert.equal(v.length, 2);
  assert.equal(v[0].linked, undefined);
  assert.equal(v[0].last?.id, '3100');
  assert.equal(v[1].linked?.target?.id, '91');
  const none = slotViews({}, { slots: [] });
  assert.deepEqual(none.map((x) => [x.slot, x.linked, x.last]), [[1, undefined, undefined], [2, undefined, undefined]]);
});

const call = (slot: number, call: string): NowCall => ({ id: call, kind: 'bm', call, target: '91', slot, start: '2026-11-21T10:00:00Z', active: true });

test('slotHalves: calls by slot when two run, else the current call by its slot', () => {
  const a = call(1, 'N0CALL'), b = call(2, 'N0CALL2');
  const two: NowCalling = { current: b, calls: [a, b], recent: [] };
  assert.deepEqual(slotHalves(two).map((h) => h.call?.call), ['N0CALL', 'N0CALL2']);
  assert.deepEqual(slotHalves({ current: a, recent: [] }).map((h) => h.call?.call ?? null), ['N0CALL', null]);
  assert.deepEqual(slotHalves({ current: b, recent: [] }).map((h) => h.call?.call ?? null), [null, 'N0CALL2']);
  assert.deepEqual(slotHalves({ current: { ...b, slot: undefined }, recent: [] }).map((h) => h.call?.call ?? null), [null, 'N0CALL2']);
  assert.deepEqual(slotHalves({ current: null, recent: [a] }).map((h) => h.call), [null, null]);
  assert.deepEqual(slotHalves(null).map((h) => h.slot), [1, 2]);
  const done = (slot: number | undefined, name: string): NowCall => ({ ...call(1, name), slot, active: false });
  const r = slotHalves({ current: null, recent: [done(2, 'N0CALL3'), done(1, 'N0CALL4'), done(undefined, 'N0CALL5')] });
  assert.deepEqual(r.map((h) => h.last?.call), ['N0CALL4', 'N0CALL3']);
  assert.equal(slotHalves({ current: null, recent: [done(1, 'N0CALL4')] })[1].last, null);
  assert.equal(slotHalves(null)[0].last, null);
});

test('halvesLabel names both slots', () => {
  const label = halvesLabel(slotHalves({ current: call(1, 'N0CALL'), recent: [] }), Date.parse('2026-11-21T10:00:05Z'));
  assert.match(label, /TS1: N0CALL.*00:05/);
  assert.match(label, /TS2: nobody is talking/);
  const idle = halvesLabel(slotHalves({ current: null, recent: [{ ...call(2, 'N0CALL'), active: false }] }), Date.parse('2026-11-21T10:05:00Z'));
  assert.match(idle, /TS1: nobody is talking/);
  assert.match(idle, /TS2: last N0CALL, /);
});
