// The tile list shared by the Dashboard, the Now calling bar and the Listen keeper. Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { autoPick, bmWatched, heardKey, listenable, listenSlots, tileModels, type TileActs } from './tiles.ts';
import type { ModeInfo, NodeJSON } from './types';

const acts = { unlinkSlot() {}, unlinkMode() {}, reconnectSlot() {}, followTalker: (() => undefined) as unknown as TileActs['followTalker'] } satisfies TileActs;
const inp = (node: object, modes: object[]) => ({ node: node as NodeJSON, modes: modes as ModeInfo[], favorites: [], bm: null, nowcalling: null });
const asl = { name: 'asl', title: 'AllStar' };

test('single tile: connected is listenable, not connected is not, no mode has none', () => {
  const on = tileModels(inp({ active: 'asl', mode: { state: 'connected', target: { id: '1999' } }, radio: {} }, [asl]), acts);
  assert.deepEqual(listenSlots(on), [0]);
  const off = tileModels(inp({ active: 'asl', mode: { state: 'idle' }, radio: {} }, [asl]), acts);
  assert.equal(off.length, 1);
  assert.deepEqual(listenSlots(off), []);
  assert.deepEqual(listenSlots(tileModels(inp({ active: '', radio: {} }, [asl]), acts)), []);
});

test('split timeslots: one tile per slot, an empty slot is not listenable', () => {
  const node = { split: true, radio: {}, slots: [{ slot: 1, active: 'asl', mode: { state: 'connected', target: { id: '1999' } } }, { slot: 2 }] };
  const tiles = tileModels(inp(node, [asl]), acts);
  assert.deepEqual(tiles.map((m) => m.slot), [1, 2]);
  assert.deepEqual(listenSlots(tiles), [1]);
});

test('listenable: needs a mode, not idle, not the other slot\'s tile', () => {
  assert.equal(listenable({ mode: 'bm' }), true);
  assert.equal(listenable({ mode: '' }), false);
  assert.equal(listenable({ mode: 'bm', idle: true }), false);
  assert.equal(listenable({ mode: 'bm', uses: 'BrandMeister uses TS2' }), false);
});

test('heardKey follows mode and target of the heard tile; null when it is gone', () => {
  const a = [{ slot: 1 as const, mode: 'bm', cur: '91', head: 'TG 91' }, { slot: 2 as const, mode: 'bm', cur: '9', head: 'TG 9' }];
  assert.equal(heardKey(a, 1), 'bm|91|TG 91');
  assert.notEqual(heardKey(a, 1), heardKey([{ ...a[0], cur: '92', head: 'TG 92' }], 1));
  assert.equal(heardKey(a, 0), null);
  assert.equal(heardKey(a, -1), null);
});

test('bmWatched only for a homebrew BrandMeister mode', () => {
  const bm = { name: 'bm', connection: 'homebrew' };
  assert.equal(bmWatched({ active: 'bm', radio: {} } as unknown as NodeJSON, [bm] as unknown as ModeInfo[]), true);
  assert.equal(bmWatched({ active: 'asl', radio: {} } as unknown as NodeJSON, [bm, asl] as unknown as ModeInfo[]), false);
  assert.equal(bmWatched(null, []), false);
});

test('autoPick: the bound tile stays while listenable, else the only tile, else the first live one', () => {
  const t = (slot: 0 | 1 | 2, o: object = {}) => ({ slot, mode: 'bm', ...o });
  assert.equal(autoPick([t(1), t(2, { live: 'remote' })], 1), 1); // bound and listenable: stays even if the other is live
  assert.equal(autoPick([t(1, { idle: true }), t(2)], 1), 2); // bound tile gone, one listenable: that one
  assert.equal(autoPick([t(1), t(2)], -1), -1); // two listenable, none live: wait
  assert.equal(autoPick([t(1), t(2, { live: 'remote' })], -1), 2);
  assert.equal(autoPick([t(1, { live: 'local' }), t(2, { live: 'remote' })], -1), 1); // first in tile order
  assert.equal(autoPick([t(1, { idle: true }), t(2, { mode: '' })], -1), -1); // nothing listenable
  assert.equal(autoPick([t(0)], -1), 0); // single tile
  assert.equal(autoPick([t(0)], 0), 0);
});

test('hang: passed through only while the tile is listening', () => {
  const hang = { tg: 3100, until: '2026-01-01T00:00:10Z' };
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }] };
  const one = (mode: object) => tileModels(inp({ active: 'dmr', mode, radio: {} }, [dmr]), acts)[0];
  const on = one({ state: 'connected', hang });
  assert.equal(on.listening, true);
  assert.deepEqual(on.hang, hang);
  assert.equal('hang' in one({ state: 'connected' }), false);
  const linked = one({ state: 'connected', target: { id: '91' }, hang });
  assert.equal(linked.listening, false);
  assert.equal('hang' in linked, false);
});

test('rx: the talkgroup of the talker while the tile is listening', () => {
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }] };
  const one = (mode: object) => tileModels(inp({ active: 'dmr', mode, radio: {} }, [dmr]), acts)[0];
  const talker = (target: string) => ({ since: '2026-01-01T00:00:00Z', target });
  assert.equal(one({ state: 'connected', talker: talker('91') }).rx, 91);
  assert.equal('rx' in one({ state: 'connected' }), false);
  assert.equal('rx' in one({ state: 'connected', talker: talker('abc') }), false);
  assert.equal('rx' in one({ state: 'connected', target: { id: '91' }, talker: talker('91') }), false);
  assert.equal('rx' in one({ state: 'connected', talker: { ...talker('91'), via: 'rf' } }), false); // our own radio's call
});

test('the static order of the mode drives the statics title and list; unlisted ones follow by number', () => {
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }, { slot: 2, group: 3125 }, { slot: 2, group: 3181 }] };
  const tile = (staticOrder?: Record<string, number[]>) => tileModels({ ...inp({ active: 'dmr', mode: { state: 'connected' }, radio: {} }, [dmr]), staticOrder }, acts)[0];
  assert.equal(tile().head, 'Static 3100, 3125, 3181');
  const t = tile({ dmr: [3181, 3100], bm: [3125] });
  assert.equal(t.head, 'Static 3181, 3100, 3125');
  assert.deepEqual(t.statics, [3181, 3100, 3125]);
});

test('callTarget: the call target shows only when the slot could carry more than one', async () => {
  const { callTarget } = await import('./tiles.ts');
  // AllStar linked to 2000, the call comes through it: nothing new to say.
  assert.equal(callTarget('2000', '2000', [], 'Node'), '');
  // BrandMeister tuned to TG 91 with no statics: the call can only be on 91.
  assert.equal(callTarget('91', '91', [], 'TG'), '');
  // A single static and nothing tuned.
  assert.equal(callTarget('93', undefined, [93], 'TG'), '');
  // Tuned 91 plus static 93: which one plays is worth showing.
  assert.equal(callTarget('93', '91', [93], 'TG'), 'TG 93');
  assert.equal(callTarget('91', '91', [93], 'TG'), 'TG 91');
  // Two statics.
  assert.equal(callTarget('3100', undefined, [3100, 3181], 'TG'), 'TG 3100');
  // A call from somewhere the tile does not know (nothing linked, or another target): shown, "TG" only on talkgroup modes.
  assert.equal(callTarget('91', undefined, [], 'TG'), 'TG 91');
  assert.equal(callTarget('2001', '2000', [], 'Node'), '2001');
  assert.equal(callTarget('', '91', [93], 'TG'), '');
});
