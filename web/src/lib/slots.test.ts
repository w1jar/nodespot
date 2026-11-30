// Timeslots of the DMR modes that run on both slots of the hat. Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { dedupeFavorites, defaultSlot, effectiveSlot, favoriteActive, favoriteBlock, favoriteSub, favoriteTargetText, findFavorite, hasSlots, sameFavorite, slotFor, slotName, slotSuffix, targetBody, targetLine } from './modes.ts';
import { sourceDetail, sourceLabel, sourceShort } from './nowcalling.ts';
import type { Favorite, ModeInfo, NowCall } from './types';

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
